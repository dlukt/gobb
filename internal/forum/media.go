package forum

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	defaultAttachmentMaxBytes  = int64(10 << 20)
	defaultAttachmentsPerPost  = int64(5)
	defaultAvatarMaxBytes      = int64(2 << 20)
	defaultAvatarMaxDimension  = int64(256)
	maxSourceImageDimension    = 8192
	maxDecodedImagePixels      = int64(64_000_000)
	maxAnimatedGIFPixels       = int64(100_000_000)
	maxAnimatedGIFFrames       = 500
	pendingAttachmentMaxAge    = 24 * time.Hour
	pendingAttachmentBatchSize = 100

	settingMaxAttachmentBytes    = "uploads.max_attachment_bytes"
	settingMaxAttachmentsPerPost = "uploads.max_attachments_per_post"
	settingAvatarMaxBytes        = "uploads.avatar_max_bytes"
	settingAvatarMaxDimension    = "uploads.avatar_max_dimension"
)

var (
	// ErrMediaUnavailable indicates disk storage has not been configured.
	ErrMediaUnavailable = errors.New("media storage is not configured")
)

// AttachmentDownload is an attachment authorized for the current viewer.
type AttachmentDownload struct {
	Attachment store.Attachment
	Post       store.Post
	Topic      store.Topic
	Forum      store.Forum
}

// ConfigureMedia installs the media storage backend and the process-wide
// per-file upload cap (MAX_UPLOAD_BYTES). A non-positive cap uses the default.
func (s *Service) ConfigureMedia(media storage.Store, maxUploadBytes int64) {
	s.media = media
	s.maxUploadBytes = maxUploadBytes
}

func (s *Service) requireMedia() error {
	if s == nil || s.media == nil {
		return ErrMediaUnavailable
	}
	return nil
}

func (s *Service) effectiveMaxUploadBytes() int64 {
	if s.maxUploadBytes > 0 {
		return s.maxUploadBytes
	}
	return defaultAttachmentMaxBytes
}

func positiveSetting(ctx context.Context, st store.Store, key string, fallback int64) (int64, error) {
	if st == nil {
		return fallback, nil
	}
	raw, err := st.GetSetting(ctx, key)
	switch {
	case err == nil:
		value, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if parseErr != nil || value <= 0 {
			return 0, fmt.Errorf("invalid %s setting", key)
		}
		return value, nil
	case errors.Is(err, store.ErrNotFound):
		return fallback, nil
	default:
		return 0, err
	}
}

func (s *Service) attachmentMaxBytes(ctx context.Context) (int64, error) {
	configured, err := positiveSetting(ctx, s.store, settingMaxAttachmentBytes, defaultAttachmentMaxBytes)
	if err != nil {
		return 0, err
	}
	if configured > s.effectiveMaxUploadBytes() {
		return s.effectiveMaxUploadBytes(), nil
	}
	return configured, nil
}

func (s *Service) maxAttachmentsPerPost(ctx context.Context) (int64, error) {
	return positiveSetting(ctx, s.store, settingMaxAttachmentsPerPost, defaultAttachmentsPerPost)
}

func (s *Service) avatarMaxBytes(ctx context.Context) (int64, error) {
	configured, err := positiveSetting(ctx, s.store, settingAvatarMaxBytes, defaultAvatarMaxBytes)
	if err != nil {
		return 0, err
	}
	if configured > s.effectiveMaxUploadBytes() {
		return s.effectiveMaxUploadBytes(), nil
	}
	return configured, nil
}

func (s *Service) avatarMaxDimension(ctx context.Context) (int64, error) {
	return positiveSetting(ctx, s.store, settingAvatarMaxDimension, defaultAvatarMaxDimension)
}

func mediaValidationError(field, message string) error {
	return &ValidationError{Field: field, Message: message}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<20 && n%(1<<20) == 0:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}

func readUploadLimited(src io.Reader, limit int64, field, label string) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(src, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, mediaValidationError(field, fmt.Sprintf("%s is too large. Maximum size is %s.", label, humanBytes(limit)))
	}
	if len(data) == 0 {
		return nil, mediaValidationError(field, fmt.Sprintf("%s is empty.", label))
	}
	return data, nil
}

func cleanOriginalName(raw string) string {
	raw = strings.ReplaceAll(raw, "\\", "/")
	name := path.Base(strings.TrimSpace(raw))
	if name == "." || name == "/" {
		return "attachment"
	}
	var out strings.Builder
	for _, r := range name {
		if r == 0 || r == 0x7f || r < 0x20 || unicode.Is(unicode.Cf, r) {
			continue
		}
		out.WriteRune(r)
	}
	name = strings.TrimSpace(out.String())
	name = strings.TrimLeft(name, ".")
	if name == "" {
		return "attachment"
	}
	runes := []rune(name)
	if len(runes) > 200 {
		name = string(runes[:200])
	}
	return name
}

func isZipMagic(data []byte) bool {
	if len(data) < 4 || data[0] != 'P' || data[1] != 'K' {
		return false
	}
	return (data[2] == 0x03 && data[3] == 0x04) ||
		(data[2] == 0x05 && data[3] == 0x06) ||
		(data[2] == 0x07 && data[3] == 0x08)
}

func validPlainText(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	for _, b := range data {
		if b == 0 {
			return false
		}
	}
	return true
}

func sniffAttachmentMIME(data []byte) string {
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		return "application/pdf"
	}
	if isZipMagic(data) {
		return "application/zip"
	}
	detected := http.DetectContentType(data)
	switch {
	case strings.HasPrefix(detected, "text/plain"):
		if !validPlainText(data) {
			return ""
		}
		trimmed := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff")))
		if strings.HasPrefix(trimmed, "<svg") || strings.HasPrefix(trimmed, "<?xml") ||
			strings.HasPrefix(trimmed, "<!doctype html") || strings.HasPrefix(trimmed, "<html") {
			return ""
		}
		return "text/plain"
	case detected == "image/jpeg", detected == "image/png", detected == "image/gif", detected == "image/webp":
		return detected
	default:
		return ""
	}
}

type processedUpload struct {
	data     []byte
	mimeType string
	width    *int64
	height   *int64
}

func validateAttachmentBytes(data []byte, maxBytes int64) (processedUpload, error) {
	mimeType := sniffAttachmentMIME(data)
	if mimeType == "" {
		return processedUpload{}, mediaValidationError("attachment", "That file type is not allowed.")
	}
	switch mimeType {
	case "application/pdf", "application/zip", "text/plain":
		return processedUpload{data: data, mimeType: mimeType}, nil
	default:
		return processAttachmentImage(data, mimeType, maxBytes)
	}
}

func validateSourceImage(data []byte) (image.Config, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return image.Config{}, mediaValidationError("attachment", "That image could not be read.")
	}
	if config.Width <= 0 || config.Height <= 0 {
		return image.Config{}, mediaValidationError("attachment", "That image could not be read.")
	}
	if config.Width > maxSourceImageDimension || config.Height > maxSourceImageDimension ||
		int64(config.Width)*int64(config.Height) > maxDecodedImagePixels {
		return image.Config{}, mediaValidationError("attachment", "That image dimensions are too large.")
	}
	return config, nil
}

func processAttachmentImage(data []byte, mimeType string, maxBytes int64) (processedUpload, error) {
	config, err := validateSourceImage(data)
	if err != nil {
		return processedUpload{}, err
	}
	width := int64(config.Width)
	height := int64(config.Height)
	if mimeType == "image/gif" {
		decoded, err := gif.DecodeAll(bytes.NewReader(data))
		if err != nil || len(decoded.Image) == 0 {
			return processedUpload{}, mediaValidationError("attachment", "That image could not be read.")
		}
		if len(decoded.Image) > maxAnimatedGIFFrames {
			return processedUpload{}, mediaValidationError("attachment", "That image has too many frames.")
		}
		var pixels int64
		for _, frame := range decoded.Image {
			bounds := frame.Bounds()
			fw, fh := bounds.Dx(), bounds.Dy()
			if fw <= 0 || fh <= 0 || fw > maxSourceImageDimension || fh > maxSourceImageDimension {
				return processedUpload{}, mediaValidationError("attachment", "That image dimensions are too large.")
			}
			pixels += int64(fw) * int64(fh)
			if pixels > maxAnimatedGIFPixels {
				return processedUpload{}, mediaValidationError("attachment", "That image is too large.")
			}
		}
		var out bytes.Buffer
		if err := gif.EncodeAll(&out, decoded); err != nil {
			return processedUpload{}, mediaValidationError("attachment", "That image could not be read.")
		}
		if int64(out.Len()) > maxBytes {
			return processedUpload{}, mediaValidationError("attachment", fmt.Sprintf("Attachment is too large. Maximum size is %s.", humanBytes(maxBytes)))
		}
		return processedUpload{
			data:     out.Bytes(),
			mimeType: "image/gif",
			width:    &width,
			height:   &height,
		}, nil
	}

	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return processedUpload{}, mediaValidationError("attachment", "That image could not be read.")
	}
	bounds := img.Bounds()
	decodedWidth, decodedHeight := int64(bounds.Dx()), int64(bounds.Dy())
	if decodedWidth <= 0 || decodedHeight <= 0 ||
		decodedWidth > maxSourceImageDimension || decodedHeight > maxSourceImageDimension ||
		decodedWidth*decodedHeight > maxDecodedImagePixels {
		return processedUpload{}, mediaValidationError("attachment", "That image dimensions are too large.")
	}
	var out bytes.Buffer
	switch mimeType {
	case "image/jpeg":
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
			return processedUpload{}, mediaValidationError("attachment", "That image could not be processed.")
		}
	case "image/png", "image/webp":
		if err := png.Encode(&out, img); err != nil {
			return processedUpload{}, mediaValidationError("attachment", "That image could not be processed.")
		}
		mimeType = "image/png"
	default:
		return processedUpload{}, mediaValidationError("attachment", "That file type is not allowed.")
	}
	if int64(out.Len()) > maxBytes {
		return processedUpload{}, mediaValidationError("attachment", fmt.Sprintf("Attachment is too large. Maximum size is %s.", humanBytes(maxBytes)))
	}
	return processedUpload{
		data:     out.Bytes(),
		mimeType: mimeType,
		width:    &decodedWidth,
		height:   &decodedHeight,
	}, nil
}

func processAvatarImage(data []byte, maxBytes, maxDimension int64) ([]byte, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, mediaValidationError("avatar", "That image could not be read.")
	}
	if config.Width <= 0 || config.Height <= 0 {
		return nil, mediaValidationError("avatar", "That image could not be read.")
	}
	if config.Width > maxSourceImageDimension || config.Height > maxSourceImageDimension ||
		int64(config.Width)*int64(config.Height) > maxDecodedImagePixels {
		return nil, mediaValidationError("avatar", "That image dimensions are too large.")
	}
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, mediaValidationError("avatar", "That image could not be read.")
	}
	switch format {
	case "jpeg", "png", "gif", "webp":
	default:
		return nil, mediaValidationError("avatar", "That image type is not allowed.")
	}
	bounds := img.Bounds()
	sourceWidth, sourceHeight := bounds.Dx(), bounds.Dy()
	if sourceWidth <= 0 || sourceHeight <= 0 {
		return nil, mediaValidationError("avatar", "That image could not be read.")
	}
	targetWidth, targetHeight := sourceWidth, sourceHeight
	if maxDimension > 0 && (int64(sourceWidth) > maxDimension || int64(sourceHeight) > maxDimension) {
		scale := math.Min(float64(maxDimension)/float64(sourceWidth), float64(maxDimension)/float64(sourceHeight))
		targetWidth = int(math.Round(float64(sourceWidth) * scale))
		targetHeight = int(math.Round(float64(sourceHeight) * scale))
		if targetWidth < 1 {
			targetWidth = 1
		}
		if targetHeight < 1 {
			targetHeight = 1
		}
		if int64(targetWidth) > maxDimension {
			targetWidth = int(maxDimension)
		}
		if int64(targetHeight) > maxDimension {
			targetHeight = int(maxDimension)
		}
	}
	if targetWidth != sourceWidth || targetHeight != sourceHeight {
		dst := image.NewNRGBA(image.Rect(0, 0, targetWidth, targetHeight))
		xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, xdraw.Over, nil)
		img = dst
	}
	var out bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestCompression}
	if err := encoder.Encode(&out, img); err != nil {
		return nil, mediaValidationError("avatar", "That image could not be processed.")
	}
	if int64(out.Len()) > maxBytes {
		return nil, mediaValidationError("avatar", fmt.Sprintf("Avatar is too large. Maximum size is %s.", humanBytes(maxBytes)))
	}
	return out.Bytes(), nil
}

// UploadAttachment validates and stores a pending attachment owned by viewer.
// It does not bind the attachment to a post; post creation/editing binds it
// transactionally after re-checking forum permissions.
func (s *Service) UploadAttachment(ctx context.Context, viewer *auth.Viewer, filename string, src io.Reader) (store.Attachment, error) {
	effective, err := revalidateViewer(ctx, s.store, viewer)
	if err != nil {
		return store.Attachment{}, err
	}
	if err := s.requireMedia(); err != nil {
		return store.Attachment{}, err
	}
	maxBytes, err := s.attachmentMaxBytes(ctx)
	if err != nil {
		return store.Attachment{}, err
	}
	data, err := readUploadLimited(src, maxBytes, "attachment", "Attachment")
	if err != nil {
		return store.Attachment{}, err
	}
	processed, err := validateAttachmentBytes(data, maxBytes)
	if err != nil {
		return store.Attachment{}, err
	}
	key, err := storage.NewKey()
	if err != nil {
		return store.Attachment{}, err
	}
	if err := s.media.Put(ctx, storage.BucketUploads, key, processed.data); err != nil {
		return store.Attachment{}, err
	}
	sum := sha256.Sum256(processed.data)
	attachment, err := s.store.CreateAttachment(ctx, store.Attachment{
		UploaderUserID: string(effective.User.ID),
		OriginalName:   cleanOriginalName(filename),
		StorageKey:     key,
		MIMEType:       processed.mimeType,
		SizeBytes:      int64(len(processed.data)),
		Width:          processed.width,
		Height:         processed.height,
		ChecksumSHA256: hex.EncodeToString(sum[:]),
		CreatedAt:      time.Now().UTC(),
	})
	if err != nil {
		_ = s.media.Delete(ctx, storage.BucketUploads, key)
		return store.Attachment{}, err
	}
	return attachment, nil
}

// UploadAvatar validates, bounds, re-encodes, and stores a user's avatar.
func (s *Service) UploadAvatar(ctx context.Context, viewer *auth.Viewer, src io.Reader) (store.UserProfile, error) {
	effective, err := revalidateViewer(ctx, s.store, viewer)
	if err != nil {
		return store.UserProfile{}, err
	}
	if err := s.requireMedia(); err != nil {
		return store.UserProfile{}, err
	}
	maxBytes, err := s.avatarMaxBytes(ctx)
	if err != nil {
		return store.UserProfile{}, err
	}
	maxDimension, err := s.avatarMaxDimension(ctx)
	if err != nil {
		return store.UserProfile{}, err
	}
	data, err := readUploadLimited(src, maxBytes, "avatar", "Avatar")
	if err != nil {
		return store.UserProfile{}, err
	}
	detected := http.DetectContentType(data)
	switch detected {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		return store.UserProfile{}, mediaValidationError("avatar", "That image type is not allowed.")
	}
	processed, err := processAvatarImage(data, maxBytes, maxDimension)
	if err != nil {
		return store.UserProfile{}, err
	}
	key, err := storage.NewKey()
	if err != nil {
		return store.UserProfile{}, err
	}
	if err := s.media.Put(ctx, storage.BucketAvatars, key, processed); err != nil {
		return store.UserProfile{}, err
	}
	userID := string(effective.User.ID)
	var oldKey string
	var updated store.UserProfile
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		if _, err := tx.EnsureUserProfile(ctx, userID); err != nil {
			return err
		}
		profile, err := tx.GetUserProfile(ctx, userID)
		if err != nil {
			return err
		}
		if profile.AvatarKey != nil {
			oldKey = *profile.AvatarKey
		}
		updated, err = tx.UpdateUserAvatar(ctx, userID, key, time.Now().UTC())
		return err
	})
	if err != nil {
		_ = s.media.Delete(ctx, storage.BucketAvatars, key)
		return store.UserProfile{}, err
	}
	if oldKey != "" && oldKey != key {
		_ = s.media.Delete(ctx, storage.BucketAvatars, oldKey)
	}
	return updated, nil
}

// DiscardPendingAttachments best-effort removes unbound uploads owned by the
// viewer, for example when a post submission fails after uploading files.
func (s *Service) DiscardPendingAttachments(ctx context.Context, viewer *auth.Viewer, ids []int64) error {
	if s == nil || s.media == nil || viewer == nil || !viewer.IsAuthenticated() || len(ids) == 0 {
		return nil
	}
	uploaderID := string(viewer.User.ID)
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		attachment, err := s.store.GetAttachmentByID(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if attachment.UploaderUserID != uploaderID || attachment.PostID != nil || attachment.DeletedAt != nil {
			continue
		}
		deleted, err := s.store.DeletePendingAttachment(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if err := s.media.Delete(ctx, storage.BucketUploads, deleted.StorageKey); err != nil && !errors.Is(err, storage.ErrNotFound) {
			return err
		}
	}
	return nil
}

// OpenAttachment opens an authorized attachment's stored bytes.
func (s *Service) OpenAttachment(ctx context.Context, attachment store.Attachment) (storage.Object, error) {
	if err := s.requireMedia(); err != nil {
		return storage.Object{}, err
	}
	return s.media.Open(ctx, storage.BucketUploads, attachment.StorageKey)
}

// OpenAvatar opens a stored avatar by key.
func (s *Service) OpenAvatar(ctx context.Context, key string) (storage.Object, error) {
	if err := s.requireMedia(); err != nil {
		return storage.Object{}, err
	}
	return s.media.Open(ctx, storage.BucketAvatars, key)
}

// GetAttachmentForDownload authorizes an attachment against its owning post's
// topic/forum and returns the attachment plus placement context. The result is
// always store.ErrNotFound when the viewer cannot see it, even for deleted
// posts/topics in otherwise visible forums.
func (s *Service) GetAttachmentForDownload(ctx context.Context, viewer *auth.Viewer, id int64) (AttachmentDownload, error) {
	attachment, err := s.store.GetAttachmentByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return AttachmentDownload{}, store.ErrNotFound
	}
	if err != nil {
		return AttachmentDownload{}, err
	}
	if attachment.PostID == nil {
		return AttachmentDownload{}, store.ErrNotFound
	}
	post, err := s.store.GetPostByID(ctx, *attachment.PostID)
	if errors.Is(err, store.ErrNotFound) {
		return AttachmentDownload{}, store.ErrNotFound
	}
	if err != nil {
		return AttachmentDownload{}, err
	}
	topic, err := s.store.GetTopicByID(ctx, post.TopicID)
	if errors.Is(err, store.ErrNotFound) {
		return AttachmentDownload{}, store.ErrNotFound
	}
	if err != nil {
		return AttachmentDownload{}, err
	}
	if topic.ForumID != post.ForumID || topic.MergedIntoTopicID != nil {
		return AttachmentDownload{}, store.ErrNotFound
	}
	forum, err := s.store.GetForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return AttachmentDownload{}, store.ErrNotFound
	}
	if err != nil {
		return AttachmentDownload{}, err
	}
	permissions, err := s.permissionsForForum(ctx, viewer, forum)
	if err != nil {
		return AttachmentDownload{}, err
	}
	if !permissions.Has(PermissionView) {
		return AttachmentDownload{}, store.ErrNotFound
	}
	hidden := attachment.DeletedAt != nil || post.DeletedAt != nil || topic.DeletedAt != nil
	if hidden && !permissions.Has(PermissionModerate) {
		return AttachmentDownload{}, store.ErrNotFound
	}
	return AttachmentDownload{
		Attachment: attachment,
		Post:       post,
		Topic:      topic,
		Forum:      forum,
	}, nil
}

func bindAttachmentsToPost(ctx context.Context, tx store.Store, uploaderID string, postID int64, ids []int64, max int64) error {
	if len(ids) == 0 {
		return nil
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return mediaValidationError("attachments", "One or more attachments are no longer available.")
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	existing, err := tx.CountAttachmentsByPost(ctx, postID)
	if err != nil {
		return err
	}
	if existing+int64(len(unique)) > max {
		return mediaValidationError("attachments", fmt.Sprintf("You can attach at most %d files to a post.", max))
	}
	for _, id := range unique {
		if _, err := tx.BindAttachmentToPost(ctx, id, uploaderID, postID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return mediaValidationError("attachments", "One or more attachments are no longer available.")
			}
			return err
		}
	}
	return nil
}

// CleanupOrphanUploads removes pending attachment rows and files older than
// 24 hours. Rows bound concurrently are skipped.
func (s *Service) CleanupOrphanUploads(ctx context.Context, now time.Time) (int64, error) {
	if err := s.requireMedia(); err != nil {
		return 0, err
	}
	return CleanupOrphanUploads(ctx, s.store, s.media, now)
}

// CleanupOrphanUploads removes expired pending uploads using the provided
// store and media backend.
func CleanupOrphanUploads(ctx context.Context, st store.Store, media storage.Store, now time.Time) (int64, error) {
	if st == nil || media == nil {
		return 0, ErrMediaUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	cutoff := now.UTC().Add(-pendingAttachmentMaxAge)
	var removed int64
	for {
		rows, err := st.ListPendingAttachmentsBefore(ctx, cutoff, pendingAttachmentBatchSize)
		if err != nil {
			return removed, err
		}
		if len(rows) == 0 {
			return removed, nil
		}
		batchRemoved := 0
		for _, row := range rows {
			deleted, err := st.DeletePendingAttachment(ctx, row.ID)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return removed, err
			}
			if err := media.Delete(ctx, storage.BucketUploads, deleted.StorageKey); err != nil && !errors.Is(err, storage.ErrNotFound) {
				return removed, err
			}
			removed++
			batchRemoved++
		}
		if batchRemoved == 0 || len(rows) < pendingAttachmentBatchSize {
			return removed, nil
		}
	}
}
