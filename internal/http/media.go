package http

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/google/uuid"
)

const (
	defaultMaxAttachments = int64(5)
	defaultUploadsPerHour = int64(30)
	uploadFormMemory      = int64(32 << 20)
	avatarInitialsSize    = 64
)

func (h *handler) registerMediaRoutes() {
	h.mux.HandleFunc("GET /attachments/{id}", h.attachmentDownload)
	h.mux.HandleFunc("GET /avatars/{userID}", h.avatarImage)
}

func (h *handler) attachmentDownload(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	download, err := h.forums.GetAttachmentForDownload(r.Context(), viewer, id)
	if err != nil {
		h.renderLookupError(w, r, err)
		return
	}
	object, err := h.forums.OpenAttachment(r.Context(), download.Attachment)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) || errors.Is(err, store.ErrNotFound) {
			h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
			return
		}
		h.logger.Error("open attachment failed", "attachment_id", download.Attachment.ID, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return
	}
	defer object.Reader.Close()

	mimeType := download.Attachment.MIMEType
	if !safeAttachmentMIME(mimeType) {
		mimeType = "application/octet-stream"
	}
	disposition := "attachment"
	if strings.HasPrefix(mimeType, "image/") {
		disposition = "inline"
	}
	filename := download.Attachment.OriginalName
	contentDisposition := mime.FormatMediaType(disposition, map[string]string{"filename": filename})
	if contentDisposition == "" {
		contentDisposition = disposition
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Content-Disposition", contentDisposition)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Vary", "Cookie")
	http.ServeContent(w, r, filename, object.ModTime, object.Reader)
}

func safeAttachmentMIME(mimeType string) bool {
	switch mimeType {
	case "image/jpeg", "image/png", "image/gif", "image/webp",
		"application/pdf", "text/plain", "application/zip":
		return true
	default:
		return false
	}
}

func (h *handler) avatarImage(w http.ResponseWriter, r *http.Request) {
	if h.store == nil {
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return
	}
	parsed, err := uuid.Parse(strings.TrimSpace(r.PathValue("userID")))
	if err != nil {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	userID := parsed.String()
	usernames, err := h.store.LookupUsernames(r.Context(), []string{userID})
	if err != nil {
		h.logger.Error("lookup avatar user failed", "user_id", userID, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return
	}
	username, ok := usernames[userID]
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	profile, err := h.store.GetUserProfile(r.Context(), userID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.logger.Error("load avatar profile failed", "user_id", userID, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return
	}
	if err == nil && profile.AvatarKey != nil && h.forums != nil {
		object, openErr := h.forums.OpenAvatar(r.Context(), *profile.AvatarKey)
		switch {
		case openErr == nil:
			defer object.Reader.Close()
			modTime := object.ModTime
			if profile.AvatarUpdatedAt != nil {
				modTime = *profile.AvatarUpdatedAt
			}
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Disposition", "inline")
			w.Header().Set("Cache-Control", "public, max-age=300")
			http.ServeContent(w, r, "", modTime, object.Reader)
			return
		case errors.Is(openErr, storage.ErrNotFound), errors.Is(openErr, store.ErrNotFound), errors.Is(openErr, forum.ErrMediaUnavailable):
			// Fall back to generated initials when the file is missing.
		default:
			h.logger.Warn("open avatar failed", "user_id", userID, "error", openErr)
		}
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(initialsAvatarSVG(username))
}

func initialsAvatarSVG(username string) []byte {
	initials := avatarInitials(username)
	palette := []string{"#0f766e", "#1d4ed8", "#7c3aed", "#be123c", "#b45309", "#047857", "#4338ca", "#9d174d"}
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(username))))
	color := palette[int(sum[0])%len(palette)]
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img"><rect width="%d" height="%d" rx="%d" fill="%s"/><text x="%d" y="%d" text-anchor="middle" font-family="system-ui, -apple-system, sans-serif" font-size="26" font-weight="600" fill="#ffffff">%s</text></svg>`,
		avatarInitialsSize, avatarInitialsSize, avatarInitialsSize, avatarInitialsSize,
		avatarInitialsSize, avatarInitialsSize, avatarInitialsSize/2, color,
		avatarInitialsSize/2, avatarInitialsSize*2/3, html.EscapeString(initials)))
}

func avatarInitials(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "?"
	}
	parts := strings.FieldsFunc(name, func(r rune) bool {
		return unicode.IsSpace(r) || r == '_' || r == '-' || r == '.'
	})
	var initials []rune
	for _, part := range parts {
		runes := []rune(part)
		if len(runes) == 0 {
			continue
		}
		initials = append(initials, unicode.ToUpper(runes[0]))
		if len(initials) == 2 {
			break
		}
	}
	if len(initials) == 0 {
		return "?"
	}
	return string(initials)
}

// parseFormOrMultipart parses both urlencoded and multipart form submissions.
func parseFormOrMultipart(r *http.Request) error {
	contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if r.MultipartForm != nil {
			return nil
		}
		return r.ParseMultipartForm(uploadFormMemory)
	}
	return r.ParseForm()
}

func cleanupMultipartForm(r *http.Request) {
	if r.MultipartForm != nil {
		_ = r.MultipartForm.RemoveAll()
	}
}

func (h *handler) parseUploadForm(w http.ResponseWriter, r *http.Request) bool {
	if err := parseFormOrMultipart(r); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			h.renderStatus(w, r, http.StatusRequestEntityTooLarge, "Upload too large", "The submitted upload is too large.")
			return false
		}
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return false
	}
	return true
}

func multipartFiles(r *http.Request, names ...string) []*multipart.FileHeader {
	if r.MultipartForm == nil {
		return nil
	}
	for _, name := range names {
		if files := r.MultipartForm.File[name]; len(files) > 0 {
			return files
		}
	}
	return nil
}

func attachmentFiles(r *http.Request) []*multipart.FileHeader {
	return multipartFiles(r, "attachments", "attachment", "files")
}

func avatarFile(r *http.Request) *multipart.FileHeader {
	files := multipartFiles(r, "avatar", "avatar_file")
	if len(files) == 0 {
		return nil
	}
	if files[0].Filename == "" && files[0].Size == 0 {
		return nil
	}
	return files[0]
}

func (h *handler) maxAttachmentsPerPost(r *http.Request) (int64, error) {
	return h.positiveIntSetting(r.Context(), "uploads.max_attachments_per_post", defaultMaxAttachments)
}

func (h *handler) checkUploadRateLimit(w http.ResponseWriter, r *http.Request, count int) bool {
	if h.rateLimiter == nil || count <= 0 {
		return true
	}
	limit, err := h.positiveIntSetting(r.Context(), "rate_limit.uploads_per_hour", defaultUploadsPerHour)
	if err != nil {
		h.renderAccountInternalError(w, r, "upload", err)
		return false
	}
	key := "upload:" + h.rateLimitSubject(r)
	for i := 0; i < count; i++ {
		allowed, err := h.rateLimiter.Allow(r.Context(), key, int(limit), time.Hour)
		if err != nil {
			h.renderAccountInternalError(w, r, "upload", err)
			return false
		}
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(time.Hour/time.Second)))
			h.renderStatus(w, r, http.StatusTooManyRequests, "Too many requests", "Please wait before uploading again.")
			return false
		}
	}
	return true
}

// uploadAttachmentFiles stores each submitted file as a pending attachment and
// returns their IDs. When handled is true a response has already been written.
func (h *handler) uploadAttachmentFiles(w http.ResponseWriter, r *http.Request, viewer *appauth.Viewer, files []*multipart.FileHeader) (ids []int64, handled bool, err error) {
	if len(files) == 0 {
		return nil, false, nil
	}
	if !h.checkUploadRateLimit(w, r, len(files)) {
		return nil, true, nil
	}
	ids = make([]int64, 0, len(files))
	for _, header := range files {
		file, openErr := header.Open()
		if openErr != nil {
			h.logger.Error("open multipart upload failed", "error", openErr)
			h.renderStatus(w, r, http.StatusBadRequest, "Upload failed", "The uploaded file could not be read.")
			return nil, true, openErr
		}
		attachment, uploadErr := h.forums.UploadAttachment(r.Context(), viewer, header.Filename, file)
		_ = file.Close()
		if uploadErr != nil {
			_ = h.forums.DiscardPendingAttachments(r.Context(), viewer, ids)
			if errors.Is(uploadErr, forum.ErrValidation) || errors.Is(uploadErr, forum.ErrForbidden) {
				return nil, false, uploadErr
			}
			if errors.Is(uploadErr, forum.ErrMediaUnavailable) {
				h.logger.Error("media storage is not configured", "path", r.URL.Path)
				h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
				return nil, true, uploadErr
			}
			h.logger.Error("upload attachment failed", "error", uploadErr)
			h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
			return nil, true, uploadErr
		}
		ids = append(ids, attachment.ID)
	}
	return ids, false, nil
}

func attachmentCards(attachments []store.Attachment) []pages.AttachmentCard {
	if len(attachments) == 0 {
		return nil
	}
	cards := make([]pages.AttachmentCard, 0, len(attachments))
	for _, attachment := range attachments {
		cards = append(cards, pages.AttachmentCard{
			ID:        attachment.ID,
			Href:      "/attachments/" + strconv.FormatInt(attachment.ID, 10),
			Name:      attachment.OriginalName,
			SizeLabel: fileSizeLabel(attachment.SizeBytes),
			MIMEType:  attachment.MIMEType,
			IsImage:   strings.HasPrefix(attachment.MIMEType, "image/"),
		})
	}
	return cards
}

func fileSizeLabel(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}
