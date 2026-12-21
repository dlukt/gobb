package http

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	adminpkg "github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

var adminSettingsTestKeys = []string{
	adminpkg.SettingSiteName,
	adminpkg.SettingSiteTagline,
	adminpkg.SettingRegistrationEnabled,
	adminpkg.SettingRequireEmailVerification,
	adminpkg.SettingTopicsPerPage,
	adminpkg.SettingPostsPerPage,
	adminpkg.SettingMinPostsPerPage,
	adminpkg.SettingMaxPostsPerPage,
	adminpkg.SettingFloodIntervalSeconds,
	adminpkg.SettingEditWindowMinutes,
	adminpkg.SettingRegisterPerHour,
	adminpkg.SettingLoginPerMinute,
	adminpkg.SettingPasswordResetPerHour,
	adminpkg.SettingVerificationResendPerHour,
	adminpkg.SettingEmailChangePerHour,
	adminpkg.SettingChangePasswordPerMinute,
	adminpkg.SettingReportPerHour,
	adminpkg.SettingPMPerMinute,
	adminpkg.SettingSearchPerMinute,
	adminpkg.SettingMarkdownPreviewPerMinute,
	adminpkg.SettingUploadsPerHour,
	adminpkg.SettingMaxAttachmentBytes,
	adminpkg.SettingMaxAttachmentsPerPost,
	adminpkg.SettingAvatarMaxBytes,
	adminpkg.SettingAvatarMaxDimension,
	adminpkg.SettingSignatureMaxLength,
	adminpkg.SettingLocaleLanguage,
	adminpkg.SettingLocaleDefaultTimezone,
	adminpkg.SettingLocaleDateFormat,
	adminpkg.SettingSearchMinQueryLength,
	adminpkg.SettingSearchMaxQueryLength,
	adminpkg.SettingSearchResultsPerPage,
	adminpkg.SettingSearchExcerptLength,
	adminpkg.SettingMarkdownAllowImages,
	adminpkg.SettingMarkdownEnableTables,
	adminpkg.SettingMarkdownEnableTaskLists,
	adminpkg.SettingMarkdownEnableStrikethrough,
	adminpkg.SettingMarkdownLinkify,
}

func adminSettingsFormFromStore(t *testing.T, st store.Store) url.Values {
	t.Helper()
	ctx := context.Background()
	form := url.Values{}
	for _, setting := range seed.DefaultSettings {
		raw, err := st.GetSetting(ctx, setting.Key)
		if err != nil {
			t.Fatalf("read setting %s: %v", setting.Key, err)
		}
		if raw == "true" || raw == "false" {
			if raw == "true" {
				form.Set(setting.Key, "1")
			}
			continue
		}
		form.Set(setting.Key, raw)
	}
	return form
}

func adminSettingsSnapshot(t *testing.T, st store.Store) map[string]string {
	t.Helper()
	values, err := st.ListSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return values
}

func adminSettingsSnapshotsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func adminSettingsAuditCount(t *testing.T, st store.Store, adminID string) int64 {
	t.Helper()
	_, total, err := st.ListAuditPage(context.Background(), store.AuditFilter{
		Action:       adminpkg.ActionSettingsUpdate,
		ViewerUserID: adminID,
		Limit:        10,
	})
	if err != nil {
		t.Fatalf("ListAuditPage settings: %v", err)
	}
	return total
}

func TestAdminSettingsHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		admin, adminID := loginHTTPAdmin(t, fx)
		guest := newAccountClient(fx)
		member := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		general := wf.board.Forums["general"]
		generalPath := forumHref(general)
		generalID := strconv.FormatInt(general.ID, 10)

		for name, client := range map[string]*accountClient{"guest": guest, "member": member} {
			for _, path := range []string{"/admin/settings", "/admin/maintenance"} {
				rec := client.get(path)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("%s GET %s status = %d, want 403", name, path, rec.Code)
				}
				mustContainAll(t, rec.Body.String(), "Administrator access required")
			}
			if rec := client.postForm("/admin/settings", nil); rec.Code != http.StatusForbidden {
				t.Fatalf("%s POST settings status = %d, want 403", name, rec.Code)
			}
			if rec := client.postForm("/admin/maintenance", nil); rec.Code != http.StatusForbidden {
				t.Fatalf("%s POST maintenance status = %d, want 403", name, rec.Code)
			}
		}

		// Search maintenance action is available while other maintenance tools
		// remain for task 5.5.
		maintenance := admin.get("/admin/maintenance")
		if maintenance.Code != http.StatusOK {
			t.Fatalf("GET /admin/maintenance status = %d, want 200", maintenance.Code)
		}
		if got := maintenance.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("maintenance Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, maintenance)
		mustContainAll(t, maintenance.Body.String(),
			"Maintenance",
			"Rebuild search index",
			`action="/admin/maintenance/search/rebuild"`,
			`name="csrf_token"`,
			`aria-label="Administration"`,
		)
		if !activeLink(maintenance.Body.String(), "/admin/maintenance") {
			t.Error("maintenance page did not mark its sidebar link active")
		}
		maintenancePost := admin.postForm("/admin/maintenance/search/rebuild", nil)
		if maintenancePost.Code != http.StatusSeeOther || maintenancePost.Header().Get("Location") != "/admin/maintenance" {
			t.Fatalf("POST rebuild search status = %d location = %q", maintenancePost.Code, maintenancePost.Header().Get("Location"))
		}

		// Admin settings form shows every editable setting.
		rec := admin.get("/admin/settings")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /admin/settings status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("settings Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, rec)
		body := rec.Body.String()
		mustContainAll(t, body,
			"Site settings",
			`id="settings-form"`,
			`action="/admin/settings"`,
			`name="csrf_token"`,
			`value="gobb"`,
			"Site identity",
			"Registration and access",
			"Pagination",
			"Posting and flood control",
			"Rate limits",
			"Uploads and profiles",
			"Locale and formatting",
			"Search",
			"Markdown",
			"Save settings",
		)
		for _, key := range adminSettingsTestKeys {
			if !strings.Contains(body, `name="`+key+`"`) {
				t.Errorf("settings form missing field %q", key)
			}
		}
		if !activeLink(body, "/admin/settings") {
			t.Error("settings page did not mark its sidebar link active")
		}
		mustContainAll(t, body, `id="settings-markdown-images"`, `id="settings-markdown-tables"`)

		baseForm := adminSettingsFormFromStore(t, fx.store)
		if rec := admin.postFormWithoutToken("/admin/settings", baseForm); rec.Code != http.StatusForbidden {
			t.Fatalf("settings update without CSRF status = %d, want 403", rec.Code)
		}

		// Invalid input re-renders with field errors and persists nothing.
		snapshot := adminSettingsSnapshot(t, fx.store)
		invalidForm := cloneValues(baseForm)
		invalidForm.Set(adminpkg.SettingSiteName, "   ")
		invalidForm.Set(adminpkg.SettingTopicsPerPage, "0")
		invalidForm.Set(adminpkg.SettingPostsPerPage, "abc")
		invalidForm.Set(adminpkg.SettingFloodIntervalSeconds, "-1")
		invalidForm.Set(adminpkg.SettingMaxAttachmentBytes, "0")
		invalidForm.Set(adminpkg.SettingLocaleDefaultTimezone, "Mars/Olympus")
		rec = admin.postForm("/admin/settings", invalidForm)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid settings status = %d, want 400, body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(),
			"Enter a site name.",
			"Topics per page must be between 1 and 1000.",
			"Posts per page must be a whole number.",
			"Flood-control interval must be between 0 and 31536000.",
			"Maximum attachment size must be between 1 and 1099511627776.",
			"Enter a valid IANA timezone, for example UTC.",
			`value="abc"`,
		)
		if after := adminSettingsSnapshot(t, fx.store); !adminSettingsSnapshotsEqual(snapshot, after) {
			t.Fatal("invalid settings update changed stored settings")
		}
		if count := adminSettingsAuditCount(t, fx.store, adminID); count != 0 {
			t.Fatalf("invalid settings update wrote %d audit rows", count)
		}

		// Markdown content created before the options change.
		markdownBody := "**Bold** ![pic](https://example.com/a.png)\n\n" +
			"| A | B |\n| - | - |\n| 1 | 2 |\n\n" +
			"- [x] done\n\n~~gone~~\n\nhttps://example.com/bare"
		createRec := wf.alice.postForm("/f/"+generalID+"/topics", url.Values{
			"title": {"Markdown options topic"},
			"body":  {markdownBody},
		})
		if createRec.Code != http.StatusSeeOther {
			t.Fatalf("create markdown topic status = %d, body = %s", createRec.Code, createRec.Body.String())
		}
		markdownTopicID := topicIDFromLocation(t, createRec.Header().Get("Location"))
		markdownTopicPath := "/t/" + strconv.FormatInt(markdownTopicID, 10) + "-markdown-options-topic"
		topicPage := wf.alice.get(markdownTopicPath)
		if topicPage.Code != http.StatusOK {
			t.Fatalf("markdown topic page status = %d", topicPage.Code)
		}
		mustContainAll(t, topicPage.Body.String(),
			`<img src="https://example.com/a.png" alt="pic"/>`,
			"<table>",
			"<del>gone</del>",
			`type="checkbox"`,
			`<a href="https://example.com/bare"`,
		)
		markdownPosts, err := fx.store.ListPostsByTopic(ctx, markdownTopicID, 10, 0)
		if err != nil || len(markdownPosts) != 1 || !strings.Contains(markdownPosts[0].BodyHTML, "<img") || !strings.Contains(markdownPosts[0].BodyHTML, "<table>") {
			t.Fatalf("stored markdown post = %+v, err = %v", markdownPosts, err)
		}

		// Expired fixture post before changing the edit window.
		oldPost := wf.board.Posts["pinned-1"]
		oldEditPath := "/posts/" + strconv.FormatInt(oldPost.ID, 10) + "/edit"
		if rec := wf.alice.get(oldEditPath); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Edit window expired") {
			t.Fatalf("expired edit form status = %d, body = %s", rec.Code, rec.Body.String())
		}
		// Unverified write gating before disabling verification requirement.
		fx.registerUser(t, "unverified-settings@example.com", "unverifiedsettings", "TestPassword123!", false)
		unverified := loginAccountClient(t, fx, "unverified-settings@example.com", "TestPassword123!")
		newTopicPath := "/new-topic?forum=" + generalID
		if rec := unverified.get(newTopicPath); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Verify your email address") {
			t.Fatalf("unverified new-topic before toggle status = %d, body = %s", rec.Code, rec.Body.String())
		}

		// Valid update changes every task 4.7 category.
		form := cloneValues(baseForm)
		form.Set(adminpkg.SettingSiteName, "Example Board")
		form.Set(adminpkg.SettingSiteTagline, "Community tagline")
		form.Del(adminpkg.SettingRegistrationEnabled)
		form.Del(adminpkg.SettingRequireEmailVerification)
		form.Set(adminpkg.SettingTopicsPerPage, "1")
		form.Set(adminpkg.SettingPostsPerPage, "1")
		form.Set(adminpkg.SettingMinPostsPerPage, "1")
		form.Set(adminpkg.SettingMaxPostsPerPage, "5")
		form.Set(adminpkg.SettingFloodIntervalSeconds, "12")
		form.Set(adminpkg.SettingEditWindowMinutes, "0")
		form.Set(adminpkg.SettingMaxAttachmentBytes, "2048")
		form.Set(adminpkg.SettingMaxAttachmentsPerPost, "3")
		form.Set(adminpkg.SettingAvatarMaxBytes, "4096")
		form.Set(adminpkg.SettingAvatarMaxDimension, "128")
		form.Del(adminpkg.SettingMarkdownAllowImages)
		form.Del(adminpkg.SettingMarkdownEnableTables)
		form.Del(adminpkg.SettingMarkdownEnableTaskLists)
		form.Del(adminpkg.SettingMarkdownEnableStrikethrough)
		form.Del(adminpkg.SettingMarkdownLinkify)
		rec = admin.postForm("/admin/settings", form)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/admin/settings" {
			t.Fatalf("valid settings update status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		for key, want := range map[string]string{
			adminpkg.SettingSiteName:                    "Example Board",
			adminpkg.SettingSiteTagline:                 "Community tagline",
			adminpkg.SettingRegistrationEnabled:         "false",
			adminpkg.SettingRequireEmailVerification:    "false",
			adminpkg.SettingTopicsPerPage:               "1",
			adminpkg.SettingPostsPerPage:                "1",
			adminpkg.SettingFloodIntervalSeconds:        "12",
			adminpkg.SettingEditWindowMinutes:           "0",
			adminpkg.SettingMaxAttachmentBytes:          "2048",
			adminpkg.SettingMaxAttachmentsPerPost:       "3",
			adminpkg.SettingAvatarMaxBytes:              "4096",
			adminpkg.SettingAvatarMaxDimension:          "128",
			adminpkg.SettingMarkdownAllowImages:         "false",
			adminpkg.SettingMarkdownEnableTables:        "false",
			adminpkg.SettingMarkdownEnableTaskLists:     "false",
			adminpkg.SettingMarkdownEnableStrikethrough: "false",
			adminpkg.SettingMarkdownLinkify:             "false",
		} {
			got, err := fx.store.GetSetting(ctx, key)
			if err != nil || got != want {
				t.Fatalf("stored %s = %q, %v; want %q", key, got, err, want)
			}
		}
		if count := adminSettingsAuditCount(t, fx.store, adminID); count != 1 {
			t.Fatalf("valid settings update audit rows = %d, want 1", count)
		}
		rec = admin.get("/admin/settings")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET settings after update status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(),
			"Site settings updated.",
			`value="Example Board"`,
			`value="Community tagline"`,
			`value="12"`,
			`value="2048"`,
		)

		// Site identity takes effect in page metadata and headers.
		home := guest.get("/")
		if home.Code != http.StatusOK {
			t.Fatalf("home after site name update status = %d", home.Code)
		}
		mustContainAll(t, home.Body.String(), "Example Board", "Community tagline")
		mustContainNone(t, home.Body.String(), "<title>gobb</title>")

		// Registration toggle takes effect on the form and submission.
		registerPage := guest.get("/register")
		if registerPage.Code != http.StatusOK {
			t.Fatalf("GET /register while disabled status = %d", registerPage.Code)
		}
		mustContainAll(t, registerPage.Body.String(), "Registration is disabled")
		registerPost := guest.postForm("/register", url.Values{
			"email": {"closed@example.com"}, "username": {"closeduser"}, "password": {"TestPassword123!"},
		})
		if registerPost.Code != http.StatusForbidden {
			t.Fatalf("POST /register while disabled status = %d, want 403", registerPost.Code)
		}
		mustContainAll(t, registerPost.Body.String(), "Registration is disabled")

		// Verification toggle takes effect for an unverified writer.
		unverifiedTopic := unverified.get(newTopicPath)
		if unverifiedTopic.Code != http.StatusOK {
			t.Fatalf("unverified new-topic after disabling verification status = %d, body = %s", unverifiedTopic.Code, unverifiedTopic.Body.String())
		}
		mustContainAll(t, unverifiedTopic.Body.String(), "New topic")

		// Edit window setting takes effect.
		editForm := wf.alice.get(oldEditPath)
		if editForm.Code != http.StatusOK {
			t.Fatalf("edit form after unlimited window status = %d, body = %s", editForm.Code, editForm.Body.String())
		}
		mustContainAll(t, editForm.Body.String(), "Edit post")

		// Pagination settings take effect in forum and topic handlers.
		forumPage := guest.get(generalPath)
		if forumPage.Code != http.StatusOK {
			t.Fatalf("forum page with topics_per_page=1 status = %d", forumPage.Code)
		}
		mustContainAll(t, forumPage.Body.String(), "Pinned rules", `aria-label="Pagination"`)
		mustContainNone(t, forumPage.Body.String(), "Recent discussion", "Middle topic", "Old topic")
		recentTopic := wf.board.Topics["recent"]
		recentPath := "/t/" + strconv.FormatInt(recentTopic.ID, 10) + "-recent-discussion"
		topicPageOne := guest.get(recentPath)
		if topicPageOne.Code != http.StatusOK {
			t.Fatalf("topic page one with posts_per_page=1 status = %d", topicPageOne.Code)
		}
		mustContainAll(t, topicPageOne.Body.String(), "Body for Recent discussion", `?page=2`)
		mustContainNone(t, topicPageOne.Body.String(), ">Reply<")
		topicPageTwo := guest.get(recentPath + "?page=2")
		if topicPageTwo.Code != http.StatusOK {
			t.Fatalf("topic page two with posts_per_page=1 status = %d", topicPageTwo.Code)
		}
		mustContainAll(t, topicPageTwo.Body.String(), "Reply")

		// Flood-control interval takes effect through the posting limiter.
		fx.limiter.reset()
		createFlood := wf.alice.postForm("/f/"+generalID+"/topics", url.Values{
			"title": {"Flood settings topic"}, "body": {"Flood body"},
		})
		if createFlood.Code != http.StatusSeeOther {
			t.Fatalf("create topic after flood setting status = %d, body = %s", createFlood.Code, createFlood.Body.String())
		}
		call := fx.limiter.lastCall()
		if call.key != "posting:user:"+wf.aliceID || call.limit != 1 || call.window != 12*time.Second {
			t.Fatalf("posting flood limiter call = %+v", call)
		}

		// Markdown options take effect for preview, stored HTML, and display.
		preview := wf.alice.postForm("/markdown/preview", url.Values{"body": {markdownBody}})
		if preview.Code != http.StatusOK {
			t.Fatalf("markdown preview with disabled options status = %d, body = %s", preview.Code, preview.Body.String())
		}
		mustContainAll(t, preview.Body.String(), "<strong>Bold</strong>")
		mustContainNone(t, preview.Body.String(), "<img", "<table", "<del>", `type="checkbox"`, `href="https://example.com/bare"`)
		disabledTopicPage := guest.get(markdownTopicPath)
		if disabledTopicPage.Code != http.StatusOK {
			t.Fatalf("markdown topic page with disabled options status = %d", disabledTopicPage.Code)
		}
		mustContainNone(t, disabledTopicPage.Body.String(), "<img", "<table", "<del>", `type="checkbox"`, `href="https://example.com/bare"`)
		disabledCreate := wf.alice.postForm("/f/"+generalID+"/topics", url.Values{
			"title": {"Disabled markdown topic"},
			"body":  {"![pic](https://example.com/b.png)\n\n| A | B |\n| - | - |\n| 1 | 2 |"},
		})
		if disabledCreate.Code != http.StatusSeeOther {
			t.Fatalf("create topic with disabled markdown status = %d, body = %s", disabledCreate.Code, disabledCreate.Body.String())
		}
		disabledTopicID := topicIDFromLocation(t, disabledCreate.Header().Get("Location"))
		disabledTopic, err := fx.store.GetTopicByID(ctx, disabledTopicID)
		if err != nil {
			t.Fatal(err)
		}
		disabledTopicPath := topicHref(disabledTopic)
		disabledPosts, err := fx.store.ListPostsByTopic(ctx, disabledTopicID, 10, 0)
		if err != nil || len(disabledPosts) != 1 {
			t.Fatalf("disabled markdown stored posts = %+v, err = %v", disabledPosts, err)
		}
		if !strings.Contains(disabledPosts[0].BodyHTML, "<img") || !strings.Contains(disabledPosts[0].BodyHTML, "<table>") {
			t.Fatalf("stored canonical post HTML lost markdown elements: %s", disabledPosts[0].BodyHTML)
		}
		disabledNewPage := guest.get(disabledTopicPath)
		if disabledNewPage.Code != http.StatusOK {
			t.Fatalf("new disabled-markdown topic page status = %d", disabledNewPage.Code)
		}
		mustContainNone(t, disabledNewPage.Body.String(), "<img", "<table")

		// Settings updates appear in the audit log.
		auditPage := admin.get("/admin/audit?action=" + url.QueryEscape(adminpkg.ActionSettingsUpdate))
		if auditPage.Code != http.StatusOK {
			t.Fatalf("settings audit page status = %d", auditPage.Code)
		}
		mustContainAll(t, auditPage.Body.String(),
			adminpkg.ActionSettingsUpdate,
			"Example Board",
			"&#34;site.name&#34;",
			"httpadmin",
		)

		// Re-enabling a subset of options takes effect immediately.
		form2 := adminSettingsFormFromStore(t, fx.store)
		form2.Set(adminpkg.SettingRegistrationEnabled, "1")
		form2.Set(adminpkg.SettingRequireEmailVerification, "1")
		form2.Set(adminpkg.SettingMarkdownAllowImages, "1")
		form2.Set(adminpkg.SettingMarkdownEnableTables, "1")
		form2.Set(adminpkg.SettingMarkdownEnableTaskLists, "1")
		form2.Set(adminpkg.SettingMarkdownEnableStrikethrough, "1")
		form2.Set(adminpkg.SettingMarkdownLinkify, "1")
		rec = admin.postForm("/admin/settings", form2)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("re-enable settings status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := unverified.get(newTopicPath); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Verify your email address") {
			t.Fatalf("unverified new-topic after re-enabling verification status = %d, body = %s", rec.Code, rec.Body.String())
		}
		reenabledRegister := guest.get("/register")
		if reenabledRegister.Code != http.StatusOK {
			t.Fatalf("GET /register after re-enable status = %d", reenabledRegister.Code)
		}
		mustContainAll(t, reenabledRegister.Body.String(), "Create an account")
		reenabledPreview := wf.alice.postForm("/markdown/preview", url.Values{"body": {markdownBody}})
		if reenabledPreview.Code != http.StatusOK {
			t.Fatalf("markdown preview after re-enable status = %d", reenabledPreview.Code)
		}
		mustContainAll(t, reenabledPreview.Body.String(),
			`<img src="https://example.com/a.png" alt="pic"/>`,
			"<table>",
			`type="checkbox"`,
			"<del>gone</del>",
			`<a href="https://example.com/bare"`,
		)
		restoredTopicPage := guest.get(markdownTopicPath)
		if restoredTopicPage.Code != http.StatusOK {
			t.Fatalf("restored markdown topic page status = %d", restoredTopicPage.Code)
		}
		mustContainAll(t, restoredTopicPage.Body.String(),
			`<img src="https://example.com/a.png" alt="pic"/>`,
			"<table>",
			`type="checkbox"`,
			"<del>gone</del>",
			`href="https://example.com/bare"`,
		)
		restoredNewTopicPage := guest.get(disabledTopicPath)
		if restoredNewTopicPage.Code != http.StatusOK {
			t.Fatalf("restored new markdown topic page status = %d", restoredNewTopicPage.Code)
		}
		mustContainAll(t, restoredNewTopicPage.Body.String(), `<img src="https://example.com/b.png" alt="pic"/>`, "<table>")

		// Invalid persisted settings still open the form with field errors so an
		// administrator can correct them.
		if err := fx.store.SetSetting(ctx, adminpkg.SettingLocaleDefaultTimezone, "Mars/Olympus"); err != nil {
			t.Fatal(err)
		}
		brokenSettings := admin.get("/admin/settings")
		if brokenSettings.Code != http.StatusOK {
			t.Fatalf("GET settings with invalid stored value status = %d, body = %s", brokenSettings.Code, brokenSettings.Body.String())
		}
		mustContainAll(t, brokenSettings.Body.String(), `value="Mars/Olympus"`, "Enter a valid IANA timezone, for example UTC.")
		recoveryForm := adminSettingsFormFromStore(t, fx.store)
		recoveryForm.Set(adminpkg.SettingLocaleDefaultTimezone, "UTC")
		rec = admin.postForm("/admin/settings", recoveryForm)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("settings recovery update status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got, err := fx.store.GetSetting(ctx, adminpkg.SettingLocaleDefaultTimezone); err != nil || got != "UTC" {
			t.Fatalf("timezone after recovery = %q, %v", got, err)
		}
	})
}
