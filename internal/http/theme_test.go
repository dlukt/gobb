package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/views/layouts"
)

func TestThemeCookieAndToggleHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		guest := newAccountClient(fx)

		home := guest.get("/")
		if home.Code != http.StatusOK {
			t.Fatalf("guest home status = %d, body = %s", home.Code, home.Body.String())
		}
		mustContainAll(t, home.Body.String(),
			`action="/theme"`,
			`name="theme" value="light"`,
			`name="return_path" value="/"`,
			`aria-label="Theme: System. Switch to light theme."`,
		)

		rec := guest.postForm("/theme", url.Values{"theme": {"dark"}, "return_path": {"/search?q=test"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/search?q=test" {
			t.Fatalf("guest theme response = %d %q", rec.Code, rec.Header().Get("Location"))
		}
		cookie := guest.cookie(themeCookieBaseName)
		if cookie == nil || cookie.Value != "dark" || !cookie.HttpOnly || cookie.Secure ||
			cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.MaxAge <= 0 {
			t.Fatalf("guest theme cookie = %+v", cookie)
		}
		guestHome := guest.get("/")
		mustContainAll(t, guestHome.Body.String(),
			`class="dark"`,
			`aria-label="Theme: Dark. Switch to system theme."`,
			`name="theme" value="system"`,
		)
		if got := guestHome.Header().Get("Vary"); !strings.Contains(got, "Cookie") {
			t.Fatalf("guest page Vary = %q, want Cookie", got)
		}
		if noCSRF := guest.postFormWithoutToken("/theme", url.Values{"theme": {"light"}}); noCSRF.Code != http.StatusForbidden {
			t.Fatalf("guest theme without CSRF status = %d, want 403", noCSRF.Code)
		}
		if guest.cookie(themeCookieBaseName).Value != "dark" {
			t.Fatal("CSRF-rejected guest theme changed the cookie")
		}

		// Invalid values and unsafe return paths are rejected or neutralized.
		bad := guest.postForm("/theme", url.Values{"theme": {"neon"}})
		if bad.Code != http.StatusBadRequest {
			t.Fatalf("invalid theme status = %d, want 400", bad.Code)
		}
		if guest.cookie(themeCookieBaseName).Value != "dark" {
			t.Fatal("invalid theme changed the cookie")
		}
		unsafe := guest.postForm("/theme", url.Values{"theme": {"light"}, "return_path": {"//evil.example/"}})
		if unsafe.Code != http.StatusSeeOther || unsafe.Header().Get("Location") != "/" {
			t.Fatalf("unsafe theme return = %d %q", unsafe.Code, unsafe.Header().Get("Location"))
		}
		if guest.cookie(themeCookieBaseName).Value != "light" {
			t.Fatal("light theme was not stored")
		}

		// Authenticated toggles persist to user settings and reject missing CSRF.
		fx.registerUser(t, "theme@example.com", "themeuser", "TestPassword123!", true)
		user := newAccountClient(fx)
		if rec := user.postForm("/theme", url.Values{"theme": {"dark"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("pre-login guest theme status = %d", rec.Code)
		}
		login := user.postForm("/login", url.Values{
			"email": {"theme@example.com"}, "password": {"TestPassword123!"},
		})
		if login.Code != http.StatusSeeOther {
			t.Fatalf("theme login status = %d, body = %s", login.Code, login.Body.String())
		}
		userID := fx.userIDByUsername(t, "themeuser")
		settings, err := fx.store.GetUserSettings(ctx, userID)
		if err != nil || settings.Theme != "system" {
			t.Fatalf("default theme settings = %+v, %v", settings, err)
		}
		if got := user.cookie(themeCookieBaseName); got == nil || got.Value != "system" {
			t.Fatalf("login theme cookie = %+v, want system", got)
		}

		if noCSRF := user.postFormWithoutToken("/theme", url.Values{"theme": {"dark"}}); noCSRF.Code != http.StatusForbidden {
			t.Fatalf("theme without CSRF status = %d, want 403", noCSRF.Code)
		}
		if settings, err := fx.store.GetUserSettings(ctx, userID); err != nil || settings.Theme != "system" {
			t.Fatalf("CSRF-rejected theme settings = %+v, %v", settings, err)
		}

		dark := user.postForm("/theme", url.Values{"theme": {"dark"}, "return_path": {"/settings/profile"}})
		if dark.Code != http.StatusSeeOther || dark.Header().Get("Location") != "/settings/profile" {
			t.Fatalf("authenticated theme response = %d %q", dark.Code, dark.Header().Get("Location"))
		}
		settings, err = fx.store.GetUserSettings(ctx, userID)
		if err != nil || settings.Theme != "dark" {
			t.Fatalf("authenticated theme settings = %+v, %v", settings, err)
		}
		if got := user.cookie(themeCookieBaseName); got == nil || got.Value != "dark" {
			t.Fatalf("authenticated theme cookie = %+v, want dark", got)
		}
		userHome := user.get("/")
		mustContainAll(t, userHome.Body.String(), `class="dark"`, `aria-label="Theme: Dark. Switch to system theme."`)

		// Profile updates also synchronize the cookie.
		update := user.postForm("/settings/profile", url.Values{"theme": {"light"}})
		if update.Code != http.StatusSeeOther {
			t.Fatalf("profile theme update status = %d, body = %s", update.Code, update.Body.String())
		}
		if got := user.cookie(themeCookieBaseName); got == nil || got.Value != "light" {
			t.Fatalf("profile theme cookie = %+v, want light", got)
		}

		// A guest-selected theme is applied when that guest registers.
		newGuest := newAccountClient(fx)
		newGuest.ensureCSRF()
		if rec := newGuest.postForm("/theme", url.Values{"theme": {"dark"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("guest register theme status = %d", rec.Code)
		}
		register := newGuest.postForm("/register", url.Values{
			"email": {"themeregister@example.com"}, "username": {"themeregister"}, "password": {"TestPassword123!"},
		})
		if register.Code != http.StatusSeeOther {
			t.Fatalf("register with theme status = %d, body = %s", register.Code, register.Body.String())
		}
		registeredID := fx.userIDByUsername(t, "themeregister")
		registeredSettings, err := fx.store.GetUserSettings(ctx, registeredID)
		if err != nil || registeredSettings.Theme != "dark" {
			t.Fatalf("registered user theme = %+v, %v", registeredSettings, err)
		}
	})
}

func TestThemeCookieSecurePrefix(t *testing.T) {
	h, err := newHandler(Config{BaseURL: "https://forum.example.com", Logger: discardTestLogger()})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.setThemeCookie(rec, "dark")
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %+v", cookies)
	}
	cookie := cookies[0]
	if cookie.Name != "__Host-gobb_theme" || cookie.Value != "dark" || !cookie.Secure ||
		!cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" ||
		cookie.MaxAge <= 0 {
		t.Fatalf("secure theme cookie = %+v", cookie)
	}

	pageRec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-gobb_theme", Value: "dark"})
	h.route(pageRec, req)
	if pageRec.Code != http.StatusOK || !strings.Contains(pageRec.Body.String(), `class="dark"`) {
		t.Fatalf("secure theme request = %d %s", pageRec.Code, pageRec.Body.String())
	}
}

func TestLayoutThemeHelpers(t *testing.T) {
	cases := []struct {
		theme, label, next, class string
	}{
		{"", "System", "light", ""},
		{"system", "System", "light", ""},
		{"light", "Light", "dark", "light"},
		{"dark", "Dark", "system", "dark"},
		{"invalid", "System", "light", ""},
	}
	for _, tc := range cases {
		p := layouts.Page{Theme: tc.theme, ActivePath: "/f/1", CurrentPath: "/f/1?page=2"}
		if got := p.ThemeLabel(); got != tc.label {
			t.Errorf("ThemeLabel(%q) = %q, want %q", tc.theme, got, tc.label)
		}
		if got := p.NextTheme(); got != tc.next {
			t.Errorf("NextTheme(%q) = %q, want %q", tc.theme, got, tc.next)
		}
		if got := p.HTMLClass(); got != tc.class {
			t.Errorf("HTMLClass(%q) = %q, want %q", tc.theme, got, tc.class)
		}
		if got := p.ThemeNext(); got != "/f/1?page=2" {
			t.Errorf("ThemeNext(%q) = %q", tc.theme, got)
		}
	}
}

func TestResponsiveAccessibilityMarkupHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		topic := wf.board.Topics["recent"]
		topicPage := wf.alice.get(topicHref(topic))
		if topicPage.Code != http.StatusOK {
			t.Fatalf("topic page status = %d, body = %s", topicPage.Code, topicPage.Body.String())
		}
		mustContainAll(t, topicPage.Body.String(),
			`id="mobile-nav"`,
			`aria-label="Mobile navigation"`,
			`aria-label="Navigation menu"`,
			`id="notification-badge-mobile"`,
			`id="notification-badge-menu"`,
			`action="/theme"`,
			`name="return_path"`,
			`data-indicator="previewPending"`,
			`role="status"`,
			`Updating preview…`,
		)

		forumPage := wf.alice.get(forumHref(wf.board.Forums["general"]))
		if forumPage.Code != http.StatusOK {
			t.Fatalf("forum page status = %d, body = %s", forumPage.Code, forumPage.Body.String())
		}
		mustContainAll(t, forumPage.Body.String(),
			`data-slot="topic-cards"`,
			`class="hidden overflow-x-auto md:block"`,
			`class="divide-y divide-border md:hidden"`,
			`data-indicator="forumSubscribePending"`,
			`Saving…`,
		)
	})
}
