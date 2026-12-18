package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/testboard"
)

func newPublicProfileHandler(t *testing.T, fx *accountFixture) (*testboard.Fixture, http.Handler) {
	t.Helper()
	fixture := testboard.New(t, fx.harness)
	handler, err := NewHandler(Config{
		BaseURL: testBaseURL,
		Store:   fx.store,
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return fixture, handler
}

func profileGet(t *testing.T, handler http.Handler, viewer *appauth.Viewer, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if viewer != nil {
		req = req.WithContext(appauth.WithViewer(req.Context(), viewer))
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func setProfileCounts(t *testing.T, fx *accountFixture, userID string, postCount, topicCount int64) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch fx.harness.Config.DatabaseDriver {
	case "sqlite":
		_, err = fx.harness.DB.SQLite.ExecContext(ctx,
			`UPDATE user_profiles SET post_count = ?, topic_count = ? WHERE user_id = ?`,
			postCount, topicCount, userID)
	case "postgres":
		_, err = fx.harness.DB.Postgres.Exec(ctx,
			`UPDATE user_profiles SET post_count = $1, topic_count = $2 WHERE user_id = $3::uuid`,
			postCount, topicCount, userID)
	default:
		t.Fatalf("unexpected driver %q", fx.harness.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("set profile counts: %v", err)
	}
}

func TestPublicProfileRenderingFieldsAndPermissions(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		fixture, handler := newPublicProfileHandler(t, fx)
		alice := fixture.Users["alice"]
		profile, err := fx.store.EnsureUserProfile(ctx, alice.ID)
		if err != nil {
			t.Fatal(err)
		}
		signatureMD := "**Bold sig** <script>alert('sig')</script> [bad](javascript:alert(1))"
		profile.Bio = "Hello <script>alert('bio')</script>\nSecond line"
		profile.Location = "<b>Earth</b>"
		profile.Website = "https://example.com/alice"
		profile.SignatureMD = signatureMD
		profile.SignatureHTML = markdown.Render(signatureMD)
		if _, err := fx.store.UpdateUserProfile(ctx, profile); err != nil {
			t.Fatal(err)
		}
		setProfileCounts(t, fx, alice.ID, 130, 3)

		profileHref := "/u/" + alice.ID + "-" + alice.Username
		guest := profileGet(t, handler, nil, profileHref)
		if guest.Code != http.StatusOK {
			t.Fatalf("guest profile status = %d, body = %s", guest.Code, guest.Body.String())
		}
		body := guest.Body.String()
		mustContainAll(t, body,
			"alice",
			"Member",
			"Joined",
			"Posts",
			"Topics",
			">130<",
			">3<",
			"Hello &lt;script&gt;alert(",
			"Second line",
			"&lt;b&gt;Earth&lt;/b&gt;",
			`href="https://example.com/alice"`,
			`rel="nofollow ugc noopener"`,
			`target="_blank"`,
			"<strong>Bold sig</strong>",
			"Recent topics",
			"Recent posts",
			"Recent discussion",
			"Pinned rules",
			"Old topic",
			"Body for Recent discussion",
			"Body for Pinned rules",
			"Body for Old topic",
			`href="/p/`+strconv.FormatInt(fixture.Posts["recent-1"].ID, 10)+`"`,
		)
		mustContainNone(t, body,
			"<script>alert('bio')</script>",
			"<script>alert('sig')</script>",
			"onerror",
			"javascript:",
			"alice@example.com",
			"Edit profile",
			"Private topic",
			"Body for Private topic",
			"Hidden topic",
			"Body for Hidden topic",
		)
		// "No visible topics yet" appears only when a section is empty; guest has topics.
		if strings.Contains(body, "No visible topics yet.") {
			t.Fatal("guest profile unexpectedly rendered empty topic state")
		}

		self := profileGet(t, handler, fixture.Users["alice"].Viewer(), profileHref)
		if self.Code != http.StatusOK {
			t.Fatalf("self profile status = %d", self.Code)
		}
		mustContainAll(t, self.Body.String(), "Edit profile")

		registered := profileGet(t, handler, fixture.Users["bob"].Viewer(), profileHref)
		if registered.Code != http.StatusOK {
			t.Fatalf("registered profile status = %d", registered.Code)
		}
		registeredBody := registered.Body.String()
		mustContainAll(t, registeredBody,
			"Private topic",
			"Body for Private topic",
		)
		mustContainNone(t, registeredBody, "Hidden topic", "Body for Hidden topic")

		admin := profileGet(t, handler, fixture.Users["admin"].Viewer(), profileHref)
		if admin.Code != http.StatusOK {
			t.Fatalf("admin profile status = %d", admin.Code)
		}
		mustContainAll(t, admin.Body.String(),
			"Hidden topic",
			"Body for Hidden topic",
			"Private topic",
			"Body for Private topic",
		)

		// Missing or stale username slugs redirect to the canonical profile URL.
		base := "/u/" + alice.ID
		cases := []struct {
			path     string
			status   int
			location string
		}{
			{base, http.StatusMovedPermanently, profileHref},
			{base + "-wrong?x=1", http.StatusMovedPermanently, profileHref + "?x=1"},
			{profileHref, http.StatusOK, ""},
			{"/u/not-a-uuid-alice", http.StatusNotFound, ""},
			{"/u/00000000-0000-0000-0000-000000000000-alice", http.StatusNotFound, ""},
		}
		for _, tc := range cases {
			rec := profileGet(t, handler, nil, tc.path)
			if rec.Code != tc.status {
				t.Errorf("GET %s status = %d, want %d", tc.path, rec.Code, tc.status)
				continue
			}
			if tc.location != "" {
				if got := rec.Header().Get("Location"); got != tc.location {
					t.Errorf("GET %s Location = %q, want %q", tc.path, got, tc.location)
				}
			}
		}

		// Stored sanitized HTML is still defensively re-sanitized when rendered.
		profile.SignatureHTML = `<p>Stored bio</p><script>alert(9)</script><img src="javascript:alert(8)" onerror="alert(7)">`
		if _, err := fx.store.UpdateUserProfile(ctx, profile); err != nil {
			t.Fatal(err)
		}
		maliciousProfile := profileGet(t, handler, nil, profileHref)
		if maliciousProfile.Code != http.StatusOK {
			t.Fatalf("malicious signature profile status = %d", maliciousProfile.Code)
		}
		mustContainAll(t, maliciousProfile.Body.String(), "<p>Stored bio</p>")
		mustContainNone(t, maliciousProfile.Body.String(), "<script>alert(9)</script>", "onerror", "javascript:")

		// Signatures render under the author's posts in the topic view.
		recent := fixture.Topics["recent"]
		topicRec := profileGet(t, handler, nil, topicHref(recent))
		if topicRec.Code != http.StatusOK {
			t.Fatalf("topic status = %d, body = %s", topicRec.Code, topicRec.Body.String())
		}
		topicBody := topicRec.Body.String()
		mustContainAll(t, topicBody, `aria-label="Signature"`, "<p>Stored bio</p>")
		mustContainNone(t, topicBody, "<script>alert(9)</script>", "onerror", "javascript:")

		// A profile with no signature/website does not render those blocks or unsafe links.
		bobProfile, err := fx.store.EnsureUserProfile(ctx, fixture.Users["bob"].ID)
		if err != nil {
			t.Fatal(err)
		}
		bobProfile.Website = "javascript:alert(1)"
		if _, err := fx.store.UpdateUserProfile(ctx, bobProfile); err != nil {
			t.Fatal(err)
		}
		bobRec := profileGet(t, handler, nil, "/u/"+fixture.Users["bob"].ID+"-bob")
		if bobRec.Code != http.StatusOK {
			t.Fatalf("bob profile status = %d", bobRec.Code)
		}
		mustContainNone(t, bobRec.Body.String(), `aria-label="Signature"`, "javascript:", "Website")
	})
}

func TestProfileSettingsAndNotifications(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		fx.registerUser(t, "settings@example.com", "settingsuser", "TestPassword123!", true)
		userID := fx.userIDByUsername(t, "settingsuser")

		guest := newAccountClient(fx)
		for _, path := range []string{"/settings/profile", "/settings/notifications"} {
			rec := guest.get(path)
			if rec.Code != http.StatusSeeOther {
				t.Fatalf("guest GET %s status = %d, want 303", path, rec.Code)
			}
			wantLocation := "/login?next=" + url.QueryEscape(path)
			if got := rec.Header().Get("Location"); got != wantLocation {
				t.Fatalf("guest GET %s Location = %q, want %q", path, got, wantLocation)
			}
		}

		c := newAccountClient(fx)
		rec := c.postForm("/login", url.Values{
			"email": {"settings@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("login status = %d, body = %s", rec.Code, rec.Body.String())
		}

		rec = c.get("/settings/profile")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /settings/profile status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("profile settings Cache-Control = %q", got)
		}
		mustContainAll(t, rec.Body.String(),
			"Profile settings",
			`action="/settings/profile"`,
			`name="bio"`,
			`name="location"`,
			`name="website"`,
			`name="signature"`,
			`name="timezone"`,
			`name="theme"`,
			`name="posts_per_page"`,
			`name="csrf_token"`,
			`list="timezone-options"`,
			"Maximum 500 characters",
			`href="/settings/notifications"`,
			`href="/settings/account"`,
			`href="/settings/password"`,
		)
		assertDocumentNonce(t, rec)

		rec = c.postFormWithoutToken("/settings/profile", url.Values{"bio": {"no csrf"}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("profile without CSRF status = %d, want 403", rec.Code)
		}

		invalid := url.Values{
			"bio":            {strings.Repeat("b", profileBioMaxRunes+1)},
			"location":       {strings.Repeat("l", profileLocationMaxRunes+1)},
			"website":        {"javascript:alert(1)"},
			"signature":      {strings.Repeat("s", defaultSignatureMax+1)},
			"timezone":       {"Mars/Olympus"},
			"theme":          {"neon"},
			"posts_per_page": {"1"},
		}
		rec = c.postForm("/settings/profile", invalid)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid profile settings status = %d, want 400; body = %s", rec.Code, rec.Body.String())
		}
		invalidBody := rec.Body.String()
		mustContainAll(t, invalidBody,
			"Bio must be at most",
			"Location must be at most",
			"Enter a valid http(s) website URL.",
			"Signature must be at most 500 characters.",
			"Choose a valid IANA timezone",
			"Choose system, light, or dark.",
			"Posts per page must be between 5 and 100.",
		)
		profile, err := fx.store.GetUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		settings, err := fx.store.GetUserSettings(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Bio != "" || profile.Location != "" || profile.Website != "" ||
			profile.SignatureMD != "" || profile.SignatureHTML != "" ||
			settings.Timezone != "UTC" || settings.Theme != "system" || settings.PostsPerPage != nil {
			t.Fatalf("invalid profile settings persisted: profile=%+v settings=%+v", profile, settings)
		}

		signature := "**Hello** <script>alert(1)</script> [click](javascript:alert(2))"
		rec = c.postForm("/settings/profile", url.Values{
			"bio":            {"Hi <script>alert('bio')</script>\nline two"},
			"location":       {"Berlin <b>!</b>"},
			"website":        {" https://example.com/me "},
			"signature":      {signature},
			"timezone":       {"Europe/Berlin"},
			"theme":          {"dark"},
			"posts_per_page": {"25"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("valid profile settings status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Location"); got != "/settings/profile" {
			t.Fatalf("profile settings Location = %q, want /settings/profile", got)
		}
		profile, err = fx.store.GetUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Bio != "Hi <script>alert('bio')</script>\nline two" ||
			profile.Location != "Berlin <b>!</b>" ||
			profile.Website != "https://example.com/me" ||
			profile.SignatureMD != signature {
			t.Fatalf("profile fields = %+v", profile)
		}
		if !strings.Contains(profile.SignatureHTML, "<strong>Hello</strong>") ||
			strings.Contains(profile.SignatureHTML, "<script") ||
			strings.Contains(profile.SignatureHTML, "javascript:") {
			t.Fatalf("stored sanitized signature = %q", profile.SignatureHTML)
		}
		settings, err = fx.store.GetUserSettings(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if settings.Timezone != "Europe/Berlin" || settings.Theme != "dark" ||
			settings.PostsPerPage == nil || *settings.PostsPerPage != 25 {
			t.Fatalf("settings after update = %+v", settings)
		}

		rec = c.get("/settings/profile")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET updated settings status = %d", rec.Code)
		}
		updatedBody := rec.Body.String()
		mustContainAll(t, updatedBody,
			"Your profile has been updated.",
			`class="dark"`,
			`value="Europe/Berlin"`,
			`value="https://example.com/me"`,
			`value="25"`,
			"&lt;script&gt;alert(&#39;bio&#39;)&lt;/script&gt;",
		)
		mustContainNone(t, updatedBody, "<script>alert('bio')</script>")

		profileRec := c.get("/u/" + userID + "-settingsuser")
		if profileRec.Code != http.StatusOK {
			t.Fatalf("GET public profile after settings status = %d, body = %s", profileRec.Code, profileRec.Body.String())
		}
		profileBody := profileRec.Body.String()
		mustContainAll(t, profileBody,
			`class="dark"`,
			"Hi &lt;script&gt;alert(",
			`href="https://example.com/me"`,
			"<strong>Hello</strong>",
			"Edit profile",
		)
		mustContainNone(t, profileBody,
			"<script>alert('bio')</script>",
			"<script>alert(1)</script>",
			"javascript:",
		)

		// Partial POSTs preserve fields that were not submitted.
		rec = c.postForm("/settings/profile", url.Values{"bio": {"Only bio"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("partial profile update status = %d, body = %s", rec.Code, rec.Body.String())
		}
		profile, err = fx.store.GetUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Bio != "Only bio" || profile.Website != "https://example.com/me" ||
			profile.SignatureMD != signature || profile.Location != "Berlin <b>!</b>" {
			t.Fatalf("partial profile update = %+v", profile)
		}

		// Clearing the signature also clears its stored sanitized HTML cache.
		rec = c.postForm("/settings/profile", url.Values{"signature": {""}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("clear signature status = %d, body = %s", rec.Code, rec.Body.String())
		}
		profile, err = fx.store.GetUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if profile.SignatureMD != "" || profile.SignatureHTML != "" {
			t.Fatalf("cleared signature = %q / %q", profile.SignatureMD, profile.SignatureHTML)
		}

		rec = c.get("/settings/notifications")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET notifications status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("notifications Cache-Control = %q", got)
		}
		mustContainAll(t, rec.Body.String(),
			"Notification preferences",
			`action="/settings/notifications"`,
			`name="auto_subscribe_own"`,
			`name="notify_reply"`,
			`name="notify_quote"`,
			`name="notify_mention"`,
			`name="notify_pm"`,
			`name="csrf_token"`,
			`href="/settings/profile"`,
		)
		assertDocumentNonce(t, rec)

		rec = c.postFormWithoutToken("/settings/notifications", url.Values{"notify_reply": {"1"}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("notifications without CSRF status = %d, want 403", rec.Code)
		}

		rec = c.postForm("/settings/notifications", url.Values{
			"auto_subscribe_own": {"1"},
			"notify_pm":          {"on"},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings/notifications" {
			t.Fatalf("notifications update status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		settings, err = fx.store.GetUserSettings(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if !settings.AutoSubscribeOwn || settings.NotifyReply || settings.NotifyQuote ||
			settings.NotifyMention || !settings.NotifyPM ||
			settings.Timezone != "Europe/Berlin" || settings.Theme != "dark" ||
			settings.PostsPerPage == nil || *settings.PostsPerPage != 25 {
			t.Fatalf("settings after notification update = %+v", settings)
		}
		rec = c.get("/settings/notifications")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET updated notifications status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Your notification preferences have been updated.")

		// Unverified accounts may still manage their profile and preferences.
		fx.registerUser(t, "unverified@example.com", "unverified", "TestPassword123!", false)
		unverified := newAccountClient(fx)
		rec = unverified.postForm("/login", url.Values{
			"email": {"unverified@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("unverified login status = %d, body = %s", rec.Code, rec.Body.String())
		}
		rec = unverified.get("/settings/profile")
		if rec.Code != http.StatusOK {
			t.Fatalf("unverified GET settings status = %d", rec.Code)
		}
		rec = unverified.postForm("/settings/profile", url.Values{"bio": {"Unverified bio"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("unverified profile update status = %d, body = %s", rec.Code, rec.Body.String())
		}
		unverifiedID := fx.userIDByUsername(t, "unverified")
		unverifiedProfile, err := fx.store.GetUserProfile(ctx, unverifiedID)
		if err != nil {
			t.Fatal(err)
		}
		if unverifiedProfile.Bio != "Unverified bio" {
			t.Fatalf("unverified profile bio = %q", unverifiedProfile.Bio)
		}
	})
}
