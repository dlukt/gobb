package http

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

type uploadFile struct {
	name string
	data []byte
}

func httpAPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 23), G: uint8(y * 29), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (c *accountClient) postMultipart(path string, fields url.Values, files map[string][]uploadFile) *httptest.ResponseRecorder {
	c.ensureCSRF()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("csrf_token", c.csrfToken)
	for key, values := range fields {
		for _, value := range values {
			_ = writer.WriteField(key, value)
		}
	}
	for field, list := range files {
		for _, file := range list {
			part, err := writer.CreateFormFile(field, file.name)
			if err == nil {
				_, _ = part.Write(file.data)
			}
		}
	}
	_ = writer.Close()
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return c.serve(req)
}

func httpTopicIDFromLocation(t *testing.T, location string) int64 {
	t.Helper()
	return topicIDFromLocation(t, location)
}

func TestAttachmentsHTTPUploadRenderDownloadAndAccess(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		general := wf.board.Forums["general"]
		generalPath := "/f/" + strconv.FormatInt(general.ID, 10) + "/topics"

		pngData := httpAPNG(t, 6, 4)
		textData := []byte("attachment text content\n")
		rec := wf.alice.postMultipart(generalPath, url.Values{
			"title": {"HTTP attachment topic"},
			"body":  {"Body with **files**"},
		}, map[string][]uploadFile{
			"attachments": {
				{name: "photo.png", data: pngData},
				{name: "../../notes.txt", data: textData},
			},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("multipart create topic status = %d, body = %s", rec.Code, rec.Body.String())
		}
		topicID := httpTopicIDFromLocation(t, rec.Header().Get("Location"))
		posts, err := fx.store.ListPostsByTopic(ctx, topicID, 10, 0)
		if err != nil || len(posts) != 1 {
			t.Fatalf("posts after create = %+v, err = %v", posts, err)
		}
		attachments, err := fx.store.ListAttachmentsByPost(ctx, posts[0].ID)
		if err != nil || len(attachments) != 2 {
			t.Fatalf("attachments after create = %+v, err = %v", attachments, err)
		}
		imageAtt, textAtt := attachments[0], attachments[1]
		if imageAtt.MIMEType != "image/png" || imageAtt.Width == nil || *imageAtt.Width != 6 ||
			imageAtt.Height == nil || *imageAtt.Height != 4 {
			t.Fatalf("image attachment = %+v", imageAtt)
		}
		if textAtt.MIMEType != "text/plain" || textAtt.OriginalName != "notes.txt" ||
			textAtt.SizeBytes != int64(len(textData)) {
			t.Fatalf("text attachment = %+v", textAtt)
		}
		if len(imageAtt.StorageKey) != 32 || strings.Contains(imageAtt.StorageKey, "photo") {
			t.Fatalf("storage key = %q", imageAtt.StorageKey)
		}

		// Topic view renders inline image attachments and download cards.
		topicPage := wf.alice.get(topicHref(mustTopic(t, fx, topicID)))
		if topicPage.Code != http.StatusOK {
			t.Fatalf("topic page status = %d, body = %s", topicPage.Code, topicPage.Body.String())
		}
		imageHref := "/attachments/" + strconv.FormatInt(imageAtt.ID, 10)
		textHref := "/attachments/" + strconv.FormatInt(textAtt.ID, 10)
		mustContainAll(t, topicPage.Body.String(),
			`<img src="`+imageHref+`"`,
			`alt="photo.png"`,
			`href="`+imageHref+`"`,
			`href="`+textHref+`"`,
			`class="attachment-card`,
			"notes.txt",
			`name="attachments"`,
			`enctype="multipart/form-data"`,
		)

		// Guest can download from a public forum with safe headers.
		guest := newAccountClient(fx)
		imageRec := guest.get(imageHref)
		if imageRec.Code != http.StatusOK {
			t.Fatalf("GET image attachment status = %d, body = %s", imageRec.Code, imageRec.Body.String())
		}
		if got := imageRec.Header().Get("Content-Type"); got != "image/png" {
			t.Fatalf("image Content-Type = %q", got)
		}
		if got := imageRec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "inline") || !strings.Contains(got, "photo.png") {
			t.Fatalf("image Content-Disposition = %q", got)
		}
		if got := imageRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("image nosniff = %q", got)
		}
		if got := imageRec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("image Cache-Control = %q", got)
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(imageRec.Body.Bytes()))
		if err != nil || format != "png" || config.Width != 6 || config.Height != 4 {
			t.Fatalf("download image config = %+v format=%q err=%v", config, format, err)
		}

		textRec := guest.get(textHref)
		if textRec.Code != http.StatusOK {
			t.Fatalf("GET text attachment status = %d", textRec.Code)
		}
		if got := textRec.Header().Get("Content-Type"); got != "text/plain" {
			t.Fatalf("text Content-Type = %q", got)
		}
		if got := textRec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "attachment") ||
			!strings.Contains(got, "notes.txt") || strings.Contains(got, "..") {
			t.Fatalf("text Content-Disposition = %q", got)
		}
		if !bytes.Equal(textRec.Body.Bytes(), textData) {
			t.Fatalf("text attachment body = %q, want %q", textRec.Body.Bytes(), textData)
		}
		if got := textRec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("text nosniff = %q", got)
		}

		// Pending uploads and bad IDs are not downloadable.
		pendingKey := "cccccccccccccccccccccccccccccccc"
		if err := os.MkdirAll(filepath.Join(fx.harness.Config.DataDir, "uploads"), 0o700); err != nil {
			t.Fatal(err)
		}
		pending, err := fx.store.CreateAttachment(ctx, store.Attachment{
			UploaderUserID: wf.aliceID, OriginalName: "pending.txt", StorageKey: pendingKey,
			MIMEType: "text/plain", SizeBytes: 7, ChecksumSHA256: "x", CreatedAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if rec := guest.get("/attachments/" + strconv.FormatInt(pending.ID, 10)); rec.Code != http.StatusNotFound {
			t.Fatalf("pending attachment status = %d, want 404", rec.Code)
		}
		for _, path := range []string{"/attachments/999999", "/attachments/abc", "/attachments/0"} {
			if rec := guest.get(path); rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want 404", path, rec.Code)
			}
		}

		// Private forum attachments are denied to guests but available to members
		// with view permission.
		privateForum, err := fx.store.CreateForum(ctx, store.Forum{
			CategoryID: wf.board.Categories["general"].ID, Title: "Private media", Slug: "private-media",
		})
		if err != nil {
			t.Fatal(err)
		}
		registered := wf.board.Groups["registered"]
		for _, perm := range []forum.Permission{
			forum.PermissionView, forum.PermissionPostTopic, forum.PermissionReply, forum.PermissionAttach,
		} {
			if err := fx.store.EnsureForumPermission(ctx, privateForum.ID, registered.ID, string(perm)); err != nil {
				t.Fatal(err)
			}
		}
		privateRec := wf.alice.postMultipart("/f/"+strconv.FormatInt(privateForum.ID, 10)+"/topics", url.Values{
			"title": {"Private attachment topic"}, "body": {"Private body"},
		}, map[string][]uploadFile{
			"attachments": {{name: "secret.txt", data: []byte("secret")}},
		})
		if privateRec.Code != http.StatusSeeOther {
			t.Fatalf("private multipart topic status = %d, body = %s", privateRec.Code, privateRec.Body.String())
		}
		privateTopicID := httpTopicIDFromLocation(t, privateRec.Header().Get("Location"))
		privatePosts, err := fx.store.ListPostsByTopic(ctx, privateTopicID, 10, 0)
		if err != nil || len(privatePosts) != 1 {
			t.Fatalf("private posts = %+v, %v", privatePosts, err)
		}
		privateAtts, err := fx.store.ListAttachmentsByPost(ctx, privatePosts[0].ID)
		if err != nil || len(privateAtts) != 1 {
			t.Fatalf("private attachments = %+v, %v", privateAtts, err)
		}
		privateHref := "/attachments/" + strconv.FormatInt(privateAtts[0].ID, 10)
		if rec := guest.get(privateHref); rec.Code != http.StatusNotFound {
			t.Fatalf("guest private attachment status = %d, want 404", rec.Code)
		}
		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		if rec := bob.get(privateHref); rec.Code != http.StatusOK {
			t.Fatalf("member private attachment status = %d, body = %s", rec.Code, rec.Body.String())
		}

		// Reply and edit forms support adding attachments.
		recent := wf.board.Topics["recent"]
		replyRec := wf.alice.postMultipart("/t/"+strconv.FormatInt(recent.ID, 10)+"/replies", url.Values{
			"body": {"Reply with a file"},
		}, map[string][]uploadFile{
			"attachments": {{name: "reply.txt", data: []byte("reply file")}},
		})
		if replyRec.Code != http.StatusSeeOther {
			t.Fatalf("multipart reply status = %d, body = %s", replyRec.Code, replyRec.Body.String())
		}
		replyPostID := postIDFromLocation(t, replyRec.Header().Get("Location"))
		replyAtts, err := fx.store.ListAttachmentsByPost(ctx, replyPostID)
		if err != nil || len(replyAtts) != 1 || replyAtts[0].OriginalName != "reply.txt" {
			t.Fatalf("reply attachments = %+v, %v", replyAtts, err)
		}
		editRec := wf.alice.postMultipart("/posts/"+strconv.FormatInt(replyPostID, 10)+"/edit", url.Values{
			"body": {"Edited reply with another file"},
		}, map[string][]uploadFile{
			"attachments": {{name: "edit.txt", data: []byte("edit file")}},
		})
		if editRec.Code != http.StatusSeeOther {
			t.Fatalf("multipart edit status = %d, body = %s", editRec.Code, editRec.Body.String())
		}
		editAtts, err := fx.store.ListAttachmentsByPost(ctx, replyPostID)
		if err != nil || len(editAtts) != 2 {
			t.Fatalf("edit attachments = %+v, %v", editAtts, err)
		}

		// Security: invalid file type, too many files, oversized files, missing
		// attach permission, and unverified accounts are rejected without creating
		// topics.
		topicsBefore, err := fx.store.CountTopicsByForum(ctx, general.ID)
		if err != nil {
			t.Fatal(err)
		}
		badType := wf.alice.postMultipart(generalPath, url.Values{"title": {"Bad type"}, "body": {"Body"}}, map[string][]uploadFile{
			"attachments": {{name: "evil.svg", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)}},
		})
		if badType.Code != http.StatusBadRequest {
			t.Fatalf("invalid attachment upload status = %d, body = %s", badType.Code, badType.Body.String())
		}
		mustContainAll(t, badType.Body.String(), "not allowed")
		if count, err := fx.store.CountTopicsByForum(ctx, general.ID); err != nil || count != topicsBefore {
			t.Fatalf("invalid attachment created topic: count=%d err=%v", count, err)
		}

		if err := fx.store.SetSetting(ctx, "uploads.max_attachments_per_post", "1"); err != nil {
			t.Fatal(err)
		}
		tooMany := wf.alice.postMultipart(generalPath, url.Values{"title": {"Too many"}, "body": {"Body"}}, map[string][]uploadFile{
			"attachments": {
				{name: "a.txt", data: []byte("a")},
				{name: "b.txt", data: []byte("b")},
			},
		})
		if tooMany.Code != http.StatusBadRequest {
			t.Fatalf("too many attachments status = %d, body = %s", tooMany.Code, tooMany.Body.String())
		}
		mustContainAll(t, tooMany.Body.String(), "at most 1 files")
		_ = fx.store.SetSetting(ctx, "uploads.max_attachments_per_post", "5")

		if err := fx.store.SetSetting(ctx, "uploads.max_attachment_bytes", "50"); err != nil {
			t.Fatal(err)
		}
		tooLarge := wf.alice.postMultipart(generalPath, url.Values{"title": {"Too large"}, "body": {"Body"}}, map[string][]uploadFile{
			"attachments": {{name: "big.png", data: pngData}},
		})
		if tooLarge.Code != http.StatusBadRequest {
			t.Fatalf("oversized attachment status = %d, body = %s", tooLarge.Code, tooLarge.Body.String())
		}
		mustContainAll(t, tooLarge.Body.String(), "too large")
		_ = fx.store.SetSetting(ctx, "uploads.max_attachment_bytes", "10485760")

		announcements := wf.board.Forums["announcements"]
		noPerm := wf.alice.postMultipart("/f/"+strconv.FormatInt(announcements.ID, 10)+"/topics", url.Values{
			"title": {"No attach"}, "body": {"Body"},
		}, map[string][]uploadFile{
			"attachments": {{name: "x.txt", data: []byte("x")}},
		})
		if noPerm.Code != http.StatusForbidden {
			t.Fatalf("no attach permission status = %d, body = %s", noPerm.Code, noPerm.Body.String())
		}

		fx.registerUser(t, "unverified-upload@example.com", "unverifiedupload", testboard.TestPassword, false)
		unverified := loginAccountClient(t, fx, "unverified-upload@example.com", testboard.TestPassword)
		unverifiedRec := unverified.postMultipart(generalPath, url.Values{"title": {"Unverified"}, "body": {"Body"}}, map[string][]uploadFile{
			"attachments": {{name: "x.txt", data: []byte("x")}},
		})
		if unverifiedRec.Code != http.StatusForbidden {
			t.Fatalf("unverified upload status = %d, body = %s", unverifiedRec.Code, unverifiedRec.Body.String())
		}

		// Upload rate-limit hook blocks uploads with 429 and Retry-After.
		if err := fx.store.SetSetting(ctx, "posting.flood_interval_seconds", "0"); err != nil {
			t.Fatal(err)
		}
		fx.limiter.reset()
		fx.limiter.allow = false
		limited := wf.alice.postMultipart(generalPath, url.Values{"title": {"Limited"}, "body": {"Body"}}, map[string][]uploadFile{
			"attachments": {{name: "lim.txt", data: []byte("lim")}},
		})
		if limited.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited upload status = %d, body = %s", limited.Code, limited.Body.String())
		}
		if got := limited.Header().Get("Retry-After"); got != "3600" {
			t.Fatalf("rate-limited Retry-After = %q, want 3600", got)
		}
		call := fx.limiter.lastCall()
		if call.key != "upload:user:"+wf.aliceID || call.limit != 30 || call.window != time.Hour {
			t.Fatalf("upload rate-limit call = %+v", call)
		}
		fx.limiter.allow = true
		fx.limiter.reset()
	})
}

func mustTopic(t *testing.T, fx *accountFixture, id int64) store.Topic {
	t.Helper()
	topic, err := fx.store.GetTopicByID(context.Background(), id)
	if err != nil {
		t.Fatalf("GetTopicByID(%d): %v", id, err)
	}
	return topic
}

func TestAvatarsHTTPUploadServeAndGating(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		aliceID := wf.aliceID
		avatarPath := "/avatars/" + aliceID
		guest := newAccountClient(fx)

		// Initials fallback is a generated SVG served through the same endpoint.
		fallback := guest.get(avatarPath)
		if fallback.Code != http.StatusOK {
			t.Fatalf("GET fallback avatar status = %d", fallback.Code)
		}
		if got := fallback.Header().Get("Content-Type"); !strings.HasPrefix(got, "image/svg+xml") {
			t.Fatalf("fallback avatar Content-Type = %q", got)
		}
		mustContainAll(t, fallback.Body.String(), "<svg", ">A<")
		if got := fallback.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("avatar nosniff = %q", got)
		}
		for _, path := range []string{"/avatars/not-a-uuid", "/avatars/00000000-0000-0000-0000-000000000000"} {
			if rec := guest.get(path); rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want 404", path, rec.Code)
			}
		}

		settingsPage := wf.alice.get("/settings/profile")
		if settingsPage.Code != http.StatusOK {
			t.Fatalf("settings profile status = %d", settingsPage.Code)
		}
		mustContainAll(t, settingsPage.Body.String(),
			`enctype="multipart/form-data"`,
			`name="avatar"`,
			`id="profile-avatar"`,
		)

		source := httpAPNG(t, 600, 300)
		upload := wf.alice.postMultipart("/settings/profile", url.Values{"bio": {"Avatar bio"}}, map[string][]uploadFile{
			"avatar": {{name: "avatar.png", data: source}},
		})
		if upload.Code != http.StatusSeeOther {
			t.Fatalf("avatar upload status = %d, body = %s", upload.Code, upload.Body.String())
		}
		profile, err := fx.store.GetUserProfile(ctx, aliceID)
		if err != nil {
			t.Fatal(err)
		}
		if profile.AvatarKey == nil || len(*profile.AvatarKey) != 32 || profile.AvatarUpdatedAt == nil {
			t.Fatalf("profile after avatar upload = %+v", profile)
		}
		if profile.Bio != "Avatar bio" {
			t.Fatalf("profile bio after avatar upload = %q", profile.Bio)
		}
		firstKey := *profile.AvatarKey
		storedPath := filepath.Join(fx.harness.Config.DataDir, "avatars", firstKey)
		if _, err := os.Stat(storedPath); err != nil {
			t.Fatalf("stored avatar missing: %v", err)
		}

		served := guest.get(avatarPath)
		if served.Code != http.StatusOK {
			t.Fatalf("GET uploaded avatar status = %d", served.Code)
		}
		if got := served.Header().Get("Content-Type"); got != "image/png" {
			t.Fatalf("uploaded avatar Content-Type = %q", got)
		}
		if got := served.Header().Get("Content-Disposition"); !strings.HasPrefix(got, "inline") {
			t.Fatalf("uploaded avatar Content-Disposition = %q", got)
		}
		if got := served.Header().Get("Cache-Control"); !strings.HasPrefix(got, "public") {
			t.Fatalf("uploaded avatar Cache-Control = %q", got)
		}
		if bytes.Equal(served.Body.Bytes(), source) {
			t.Fatal("avatar was served without re-encoding")
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(served.Body.Bytes()))
		if err != nil || format != "png" || cfg.Width != 256 || cfg.Height != 128 {
			t.Fatalf("avatar config = %+v format=%q err=%v, want 256x128 png", cfg, format, err)
		}
		publicProfile := guest.get("/u/" + aliceID + "-alice")
		if publicProfile.Code != http.StatusOK {
			t.Fatalf("public profile status = %d", publicProfile.Code)
		}
		mustContainAll(t, publicProfile.Body.String(), `src="`+avatarPath+`"`)

		// Invalid and oversized avatars leave the existing avatar intact.
		invalidAvatar := wf.alice.postMultipart("/settings/profile", url.Values{"bio": {"Still bio"}}, map[string][]uploadFile{
			"avatar": {{name: "avatar.svg", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}},
		})
		if invalidAvatar.Code != http.StatusBadRequest {
			t.Fatalf("invalid avatar status = %d, body = %s", invalidAvatar.Code, invalidAvatar.Body.String())
		}
		mustContainAll(t, invalidAvatar.Body.String(), "not allowed")
		profile, err = fx.store.GetUserProfile(ctx, aliceID)
		if err != nil || profile.AvatarKey == nil || *profile.AvatarKey != firstKey {
			t.Fatalf("invalid avatar changed profile: %+v, %v", profile, err)
		}
		if err := fx.store.SetSetting(ctx, "uploads.avatar_max_bytes", "10"); err != nil {
			t.Fatal(err)
		}
		oversizedAvatar := wf.alice.postMultipart("/settings/profile", url.Values{}, map[string][]uploadFile{
			"avatar": {{name: "avatar.png", data: source}},
		})
		if oversizedAvatar.Code != http.StatusBadRequest {
			t.Fatalf("oversized avatar status = %d, body = %s", oversizedAvatar.Code, oversizedAvatar.Body.String())
		}
		mustContainAll(t, oversizedAvatar.Body.String(), "too large")
		_ = fx.store.SetSetting(ctx, "uploads.avatar_max_bytes", "2097152")

		// Unverified users cannot upload avatars.
		fx.registerUser(t, "unverified-avatar-http@example.com", "unverifiedavatarhttp", testboard.TestPassword, false)
		unverified := loginAccountClient(t, fx, "unverified-avatar-http@example.com", testboard.TestPassword)
		unverifiedRec := unverified.postMultipart("/settings/profile", url.Values{"bio": {"Unverified"}}, map[string][]uploadFile{
			"avatar": {{name: "avatar.png", data: httpAPNG(t, 10, 10)}},
		})
		if unverifiedRec.Code != http.StatusForbidden {
			t.Fatalf("unverified avatar status = %d, body = %s", unverifiedRec.Code, unverifiedRec.Body.String())
		}
		mustContainAll(t, unverifiedRec.Body.String(), "Verify your email address")

		// Upload rate limit applies to avatar uploads.
		fx.limiter.reset()
		fx.limiter.allow = false
		limited := wf.alice.postMultipart("/settings/profile", url.Values{}, map[string][]uploadFile{
			"avatar": {{name: "avatar.png", data: httpAPNG(t, 10, 10)}},
		})
		if limited.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited avatar status = %d, body = %s", limited.Code, limited.Body.String())
		}
		call := fx.limiter.lastCall()
		if call.key != "upload:user:"+aliceID || call.limit != 30 || call.window != time.Hour {
			t.Fatalf("avatar rate-limit call = %+v", call)
		}
		fx.limiter.allow = true
		fx.limiter.reset()
	})
}
