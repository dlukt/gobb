package forum_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func testImagePNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 17), G: uint8(y * 31), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testImageJPEG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 200, G: uint8(x * 9), B: uint8(y * 11), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testImageGIF(t *testing.T, width, height int) []byte {
	t.Helper()
	palette := color.Palette{color.Black, color.White}
	img := image.NewPaletted(image.Rect(0, 0, width, height), palette)
	for i := range img.Pix {
		img.Pix[i] = uint8(i % 2)
	}
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestMediaUploadsBindingDownloadAndCleanup(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		media, err := storage.NewLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		svc := forum.NewService(fx.Store)
		svc.ConfigureMedia(media, 10<<20)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		guest := fx.Viewers["guest"]
		general := fx.Forums["general"]

		pngData := testImagePNG(t, 4, 2)
		pic, err := svc.UploadAttachment(ctx, alice, `..\..\pics\photo.png`, bytes.NewReader(pngData))
		if err != nil {
			t.Fatalf("UploadAttachment png: %v", err)
		}
		if pic.ID == 0 || pic.PostID != nil || pic.UploaderUserID != fx.Users["alice"].ID ||
			pic.OriginalName != "photo.png" || pic.MIMEType != "image/png" ||
			pic.Width == nil || *pic.Width != 4 || pic.Height == nil || *pic.Height != 2 ||
			pic.SizeBytes <= 0 || len(pic.StorageKey) != 32 ||
			len(pic.ChecksumSHA256) != 64 {
			t.Fatalf("uploaded png attachment = %+v", pic)
		}
		stored, err := media.Open(ctx, storage.BucketUploads, pic.StorageKey)
		if err != nil {
			t.Fatalf("open stored png: %v", err)
		}
		storedBytes, _ := io.ReadAll(stored.Reader)
		_ = stored.Reader.Close()
		sum := sha256.Sum256(storedBytes)
		if hex.EncodeToString(sum[:]) != pic.ChecksumSHA256 {
			t.Fatalf("stored checksum mismatch")
		}
		if int64(len(storedBytes)) != pic.SizeBytes {
			t.Fatalf("stored size = %d, want %d", len(storedBytes), pic.SizeBytes)
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(storedBytes))
		if err != nil || format != "png" || config.Width != 4 || config.Height != 2 {
			t.Fatalf("stored png config = %+v format=%q err=%v", config, format, err)
		}

		// JPEG/GIF/WebP-ish images are validated and accepted/re-encoded.
		jpegAtt, err := svc.UploadAttachment(ctx, alice, "photo.jpg", bytes.NewReader(testImageJPEG(t, 30, 20)))
		if err != nil || jpegAtt.MIMEType != "image/jpeg" || jpegAtt.Width == nil || *jpegAtt.Width != 30 {
			t.Fatalf("upload jpeg = %+v, %v", jpegAtt, err)
		}
		gifAtt, err := svc.UploadAttachment(ctx, alice, "anim.gif", bytes.NewReader(testImageGIF(t, 5, 4)))
		if err != nil || gifAtt.MIMEType != "image/gif" || gifAtt.Width == nil || *gifAtt.Width != 5 {
			t.Fatalf("upload gif = %+v, %v", gifAtt, err)
		}
		webpBytes, _ := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=")
		webpAtt, err := svc.UploadAttachment(ctx, alice, "tiny.webp", bytes.NewReader(webpBytes))
		if err != nil || webpAtt.MIMEType != "image/png" || webpAtt.Width == nil || *webpAtt.Width != 1 {
			t.Fatalf("upload webp = %+v, %v", webpAtt, err)
		}

		textBytes := []byte("hello attachment\n<script>alert(1)</script>\n")
		textAtt, err := svc.UploadAttachment(ctx, alice, "notes.txt", bytes.NewReader(textBytes))
		if err != nil || textAtt.MIMEType != "text/plain" || textAtt.Width != nil ||
			textAtt.SizeBytes != int64(len(textBytes)) || textAtt.OriginalName != "notes.txt" {
			t.Fatalf("upload text = %+v, %v", textAtt, err)
		}
		pdfAtt, err := svc.UploadAttachment(ctx, alice, "doc.pdf", strings.NewReader("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"))
		if err != nil || pdfAtt.MIMEType != "application/pdf" {
			t.Fatalf("upload pdf = %+v, %v", pdfAtt, err)
		}
		zipAtt, err := svc.UploadAttachment(ctx, alice, "archive.zip", bytes.NewReader([]byte{'P', 'K', 0x03, 0x04, 0, 0, 0, 0}))
		if err != nil || zipAtt.MIMEType != "application/zip" {
			t.Fatalf("upload zip = %+v, %v", zipAtt, err)
		}

		// Content sniffing rejects unsafe or mismatched types regardless of name.
		for _, tc := range []struct {
			name string
			data []byte
		}{
			{"page.html", []byte("<!DOCTYPE html><html><body><script>alert(1)</script></body></html>")},
			{"image.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)},
			{"shell.sh", []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}},
			{"empty.txt", nil},
		} {
			if _, err := svc.UploadAttachment(ctx, alice, tc.name, bytes.NewReader(tc.data)); !errors.Is(err, forum.ErrValidation) {
				t.Errorf("UploadAttachment(%s) error = %v, want validation error", tc.name, err)
			}
		}

		// Unverified accounts may not upload.
		unverified, err := fx.Harness.Auth.Register(ctx, core.RegisterCommand{
			Email: "unverified-media@example.com", Username: "unverifiedmedia", Password: "TestPassword123!",
		})
		if err != nil {
			t.Fatal(err)
		}
		unverifiedViewer := &appauth.Viewer{User: &core.UserPublic{
			ID: unverified.User.ID, Email: unverified.User.Email, Username: unverified.User.Username,
			Role: unverified.User.Role, IsVerified: unverified.User.IsVerified,
		}}
		if _, err := svc.UploadAttachment(ctx, unverifiedViewer, "x.txt", strings.NewReader("x")); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unverified upload error = %v, want ErrForbidden", err)
		}

		// Bind the PNG and text attachments to a new topic.
		created, err := svc.CreateTopic(ctx, alice, general.ID, "Attachment topic", "Body with files", pic.ID, textAtt.ID)
		if err != nil {
			t.Fatalf("CreateTopic with attachments: %v", err)
		}
		attachments, err := fx.Store.ListAttachmentsByPost(ctx, created.Post.ID)
		if err != nil || len(attachments) != 2 || attachments[0].ID != pic.ID || attachments[1].ID != textAtt.ID {
			t.Fatalf("bound attachments = %+v, err = %v", attachments, err)
		}

		// Pending/bound ownership and duplicate binding checks.
		if _, err := svc.GetAttachmentForDownload(ctx, guest, pdfAtt.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("pending attachment download error = %v, want ErrNotFound", err)
		}
		beforeTopic, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateTopic(ctx, bob, general.ID, "Steal", "Body", pic.ID); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("binding already-bound attachment error = %v, want ErrValidation", err)
		}
		// Bob cannot bind Alice's pending attachment.
		otherPending, err := svc.UploadAttachment(ctx, alice, "other.txt", strings.NewReader("other"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateTopic(ctx, bob, general.ID, "Steal pending", "Body", otherPending.ID); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("binding foreign attachment error = %v, want ErrValidation", err)
		}
		if topic, err := fx.Store.GetTopicByID(ctx, created.Topic.ID); err != nil || topic.ID != beforeTopic.ID || topic.Title != beforeTopic.Title {
			t.Fatalf("topic changed after failed binding: %+v, %v", topic, err)
		}

		// Per-post limit is enforced transactionally (and on HTTP before upload).
		if err := fx.Store.SetSetting(ctx, "uploads.max_attachments_per_post", "1"); err != nil {
			t.Fatal(err)
		}
		one, err := svc.UploadAttachment(ctx, alice, "one.txt", strings.NewReader("one"))
		if err != nil {
			t.Fatal(err)
		}
		two, err := svc.UploadAttachment(ctx, alice, "two.txt", strings.NewReader("two"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateTopic(ctx, alice, general.ID, "Too many", "Body", one.ID, two.ID); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("too many attachments error = %v, want ErrValidation", err)
		}
		if err := fx.Store.SetSetting(ctx, "uploads.max_attachments_per_post", "5"); err != nil {
			t.Fatal(err)
		}

		// Reply in a forum without attach permission is forbidden even when the
		// viewer may reply.
		noAttachBoard := addWriteForum(t, fx, "No Attach", "no-attach", false)
		noAttachTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID: noAttachBoard.ID, AuthorUserID: fx.Users["alice"].ID, Title: "No attach", Slug: "no-attach-topic", NextPostNumber: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID: noAttachTopic.ID, ForumID: noAttachBoard.ID, AuthorUserID: fx.Users["alice"].ID,
			PostNumber: 1, BodyMD: "body", BodyHTML: "<p>body</p>",
		}); err != nil {
			t.Fatal(err)
		}
		// Revoke only attach by recreating a forum with explicit permissions.
		noAttachBoard2, err := fx.Store.CreateForum(ctx, store.Forum{
			CategoryID: fx.Categories["general"].ID, Title: "Reply only", Slug: "reply-only",
		})
		if err != nil {
			t.Fatal(err)
		}
		registered := fx.Groups["registered"]
		for _, perm := range []forum.Permission{forum.PermissionView, forum.PermissionReply} {
			if err := fx.Store.EnsureForumPermission(ctx, noAttachBoard2.ID, registered.ID, string(perm)); err != nil {
				t.Fatal(err)
			}
		}
		replyTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID: noAttachBoard2.ID, AuthorUserID: fx.Users["alice"].ID, Title: "Reply only topic", Slug: "reply-only-topic", NextPostNumber: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID: replyTopic.ID, ForumID: noAttachBoard2.ID, AuthorUserID: fx.Users["alice"].ID,
			PostNumber: 1, BodyMD: "body", BodyHTML: "<p>body</p>",
		}); err != nil {
			t.Fatal(err)
		}
		extra, err := svc.UploadAttachment(ctx, alice, "extra.txt", strings.NewReader("extra"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, alice, replyTopic.ID, "reply with file", nil, extra.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("reply with attachment without attach permission error = %v, want ErrForbidden", err)
		}

		// Download authorization: public okay, private forum denied to guests,
		// deleted posts hidden from guests but visible to moderators.
		publicDL, err := svc.GetAttachmentForDownload(ctx, guest, pic.ID)
		if err != nil || publicDL.Attachment.ID != pic.ID || publicDL.Post.ID != created.Post.ID {
			t.Fatalf("guest public download = %+v, %v", publicDL, err)
		}
		obj, err := svc.OpenAttachment(ctx, publicDL.Attachment)
		if err != nil {
			t.Fatal(err)
		}
		_ = obj.Reader.Close()

		privateTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID: fx.Forums["private"].ID, AuthorUserID: fx.Users["alice"].ID, Title: "Private file", Slug: "private-file", NextPostNumber: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		privatePost, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID: privateTopic.ID, ForumID: privateTopic.ForumID, AuthorUserID: fx.Users["alice"].ID,
			PostNumber: 1, BodyMD: "private", BodyHTML: "<p>private</p>",
		})
		if err != nil {
			t.Fatal(err)
		}
		privateKey := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		if err := media.Put(ctx, storage.BucketUploads, privateKey, []byte("private")); err != nil {
			t.Fatal(err)
		}
		postID := privatePost.ID
		privateAtt, err := fx.Store.CreateAttachment(ctx, store.Attachment{
			UploaderUserID: fx.Users["alice"].ID, PostID: &postID, OriginalName: "private.txt",
			StorageKey: privateKey, MIMEType: "text/plain", SizeBytes: 7, ChecksumSHA256: "x",
			CreatedAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.GetAttachmentForDownload(ctx, guest, privateAtt.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest private attachment error = %v, want ErrNotFound", err)
		}
		if _, err := svc.GetAttachmentForDownload(ctx, bob, privateAtt.ID); err != nil {
			t.Fatalf("member private attachment = %v", err)
		}
		if _, err := svc.GetAttachmentForDownload(ctx, admin, privateAtt.ID); err != nil {
			t.Fatalf("admin private attachment = %v", err)
		}

		deleted, err := svc.DeletePost(ctx, alice, created.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost attachment topic: %v", err)
		}
		_ = deleted
		if _, err := svc.GetAttachmentForDownload(ctx, guest, pic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("guest deleted post attachment error = %v, want ErrNotFound", err)
		}
		if _, err := svc.GetAttachmentForDownload(ctx, admin, pic.ID); err != nil {
			t.Fatalf("admin deleted post attachment = %v", err)
		}

		// Orphan cleanup removes pending rows and files older than 24h and leaves
		// bound attachments intact.
		pendingKey := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		if err := media.Put(ctx, storage.BucketUploads, pendingKey, []byte("orphan")); err != nil {
			t.Fatal(err)
		}
		orphan, err := fx.Store.CreateAttachment(ctx, store.Attachment{
			UploaderUserID: fx.Users["alice"].ID, OriginalName: "orphan.txt",
			StorageKey: pendingKey, MIMEType: "text/plain", SizeBytes: 6, ChecksumSHA256: "y",
			CreatedAt: time.Now().UTC().Add(-25 * time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		removed, err := svc.CleanupOrphanUploads(ctx, time.Now().UTC())
		if err != nil || removed < 1 {
			t.Fatalf("CleanupOrphanUploads = %d, %v", removed, err)
		}
		if _, err := fx.Store.GetAttachmentByID(ctx, orphan.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("orphan attachment after cleanup = %v", err)
		}
		if _, err := media.Open(ctx, storage.BucketUploads, pendingKey); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("orphan file after cleanup = %v, want ErrNotFound", err)
		}
		if _, err := fx.Store.GetAttachmentByID(ctx, pic.ID); err != nil {
			t.Fatalf("bound attachment removed by cleanup: %v", err)
		}
	})
}

func TestMediaAvatarProcessingAndPermissions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		media, err := storage.NewLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		svc := forum.NewService(fx.Store)
		svc.ConfigureMedia(media, 10<<20)
		alice := fx.Users["alice"].Viewer()

		if _, err := svc.UploadAvatar(ctx, alice, bytes.NewReader([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("svg avatar error = %v, want ErrValidation", err)
		}
		source := testImagePNG(t, 600, 300)
		profile, err := svc.UploadAvatar(ctx, alice, bytes.NewReader(source))
		if err != nil {
			t.Fatalf("UploadAvatar: %v", err)
		}
		if profile.AvatarKey == nil || len(*profile.AvatarKey) != 32 || profile.AvatarUpdatedAt == nil {
			t.Fatalf("avatar profile = %+v", profile)
		}
		firstKey := *profile.AvatarKey
		obj, err := svc.OpenAvatar(ctx, firstKey)
		if err != nil {
			t.Fatal(err)
		}
		stored, _ := io.ReadAll(obj.Reader)
		_ = obj.Reader.Close()
		if bytes.Equal(stored, source) {
			t.Fatal("avatar was stored without re-encoding")
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(stored))
		if err != nil || format != "png" || cfg.Width != 256 || cfg.Height != 128 {
			t.Fatalf("processed avatar = %dx%d format=%q err=%v, want 256x128 png", cfg.Width, cfg.Height, format, err)
		}

		// Dimension setting bounds output preserve aspect; no upscaling.
		if err := fx.Store.SetSetting(ctx, "uploads.avatar_max_dimension", "64"); err != nil {
			t.Fatal(err)
		}
		profile2, err := svc.UploadAvatar(ctx, alice, bytes.NewReader(testImageJPEG(t, 200, 100)))
		if err != nil {
			t.Fatal(err)
		}
		if profile2.AvatarKey == nil || *profile2.AvatarKey == firstKey {
			t.Fatalf("avatar key was not replaced: %+v", profile2)
		}
		obj, err = svc.OpenAvatar(ctx, *profile2.AvatarKey)
		if err != nil {
			t.Fatal(err)
		}
		stored, _ = io.ReadAll(obj.Reader)
		_ = obj.Reader.Close()
		cfg, _, err = image.DecodeConfig(bytes.NewReader(stored))
		if err != nil || cfg.Width != 64 || cfg.Height != 32 {
			t.Fatalf("bounded jpeg avatar = %dx%d err=%v, want 64x32", cfg.Width, cfg.Height, err)
		}
		if _, err := svc.OpenAvatar(ctx, firstKey); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("old avatar file still exists: %v", err)
		}

		webpBytes, _ := base64.StdEncoding.DecodeString("UklGRiQAAABXRUJQVlA4IBgAAAAwAQCdASoBAAEAAwA0JaQAA3AA/vuUAAA=")
		webpProfile, err := svc.UploadAvatar(ctx, alice, bytes.NewReader(webpBytes))
		if err != nil || webpProfile.AvatarKey == nil {
			t.Fatalf("webp avatar = %+v, %v", webpProfile, err)
		}
		webpObj, err := svc.OpenAvatar(ctx, *webpProfile.AvatarKey)
		if err != nil {
			t.Fatal(err)
		}
		webpStored, _ := io.ReadAll(webpObj.Reader)
		_ = webpObj.Reader.Close()
		if cfg, format, err := image.DecodeConfig(bytes.NewReader(webpStored)); err != nil || format != "png" || cfg.Width != 1 || cfg.Height != 1 {
			t.Fatalf("webp avatar output = %+v format=%q err=%v", cfg, format, err)
		}

		if err := fx.Store.SetSetting(ctx, "uploads.avatar_max_dimension", "256"); err != nil {
			t.Fatal(err)
		}
		smallProfile, err := svc.UploadAvatar(ctx, alice, bytes.NewReader(testImageGIF(t, 20, 10)))
		if err != nil {
			t.Fatal(err)
		}
		obj, err = svc.OpenAvatar(ctx, *smallProfile.AvatarKey)
		if err != nil {
			t.Fatal(err)
		}
		stored, _ = io.ReadAll(obj.Reader)
		_ = obj.Reader.Close()
		cfg, format, _ = image.DecodeConfig(bytes.NewReader(stored))
		if format != "png" || cfg.Width != 20 || cfg.Height != 10 {
			t.Fatalf("upscaled gif avatar = %dx%d format=%q, want 20x10 png", cfg.Width, cfg.Height, format)
		}

		if err := fx.Store.SetSetting(ctx, "uploads.avatar_max_bytes", "10"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.UploadAvatar(ctx, alice, bytes.NewReader(testImagePNG(t, 10, 10))); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("oversized avatar error = %v, want ErrValidation", err)
		}

		unverified, err := fx.Harness.Auth.Register(ctx, core.RegisterCommand{
			Email: "unverified-avatar@example.com", Username: "unverifiedavatar", Password: "TestPassword123!",
		})
		if err != nil {
			t.Fatal(err)
		}
		unverifiedViewer := &appauth.Viewer{User: &core.UserPublic{
			ID: unverified.User.ID, Email: unverified.User.Email, Username: unverified.User.Username,
			Role: unverified.User.Role, IsVerified: unverified.User.IsVerified,
		}}
		if _, err := svc.UploadAvatar(ctx, unverifiedViewer, bytes.NewReader(testImagePNG(t, 10, 10))); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unverified avatar error = %v, want ErrForbidden", err)
		}
	})
}
