package http

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
)

type stubSettings struct {
	store.Store
	values map[string]string
	err    error
}

func (s stubSettings) GetSetting(_ context.Context, key string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	value, ok := s.values[key]
	if !ok {
		return "", store.ErrNotFound
	}
	return value, nil
}

func (stubSettings) ListCategories(context.Context) ([]store.Category, error) {
	return nil, nil
}

func (stubSettings) ListForums(context.Context) ([]store.Forum, error) {
	return nil, nil
}

func discardTestLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestHomeEmptyBoardShell(t *testing.T) {
	settings := stubSettings{values: map[string]string{
		"site.name":    "Example Forum",
		"site.tagline": "A friendly place",
	}}
	h, err := NewHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Store:   settings,
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := get(t, h, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<title>Example Forum</title>",
		"<h1>Example Forum</h1>",
		"A friendly place",
		"<h2 id=\"board-heading",
		"Forums",
		"No forums yet",
		"board is empty",
		`href="/search"`,
		`href="/members"`,
		`href="/login"`,
		`href="/register"`,
		`href="#main"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("home missing %q", want)
		}
	}
	for _, unwanted := range []string{`href="/admin"`, `href="/notifications"`, `action="/logout"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("guest home unexpectedly contains %q", unwanted)
		}
	}
	assertDocumentNonce(t, rec)
}

func TestHomeEscapesSiteSettings(t *testing.T) {
	settings := stubSettings{values: map[string]string{
		"site.name":    `<script>alert(1)</script>`,
		"site.tagline": `<b>tagline</b>`,
	}}
	h, err := NewHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Store:   settings,
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	body := get(t, h, "/").Body.String()
	if strings.Contains(body, "<script>alert(1)</script>") || strings.Contains(body, "<b>tagline</b>") {
		t.Fatalf("site settings were not escaped: %s", body)
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatal("escaped site name missing")
	}
}

func TestAuthenticatedNavigation(t *testing.T) {
	h, err := newHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	viewer := &appauth.Viewer{User: &core.UserPublic{
		ID:         "018f0000-0000-7000-8000-000000000001",
		Username:   "alice",
		Role:       core.RoleAdmin,
		IsVerified: true,
	}}
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.route(w, r.WithContext(appauth.WithViewer(r.Context(), viewer)))
	})
	rec := get(t, wrapped, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		`href="/notifications"`,
		`href="/messages"`,
		`href="/admin"`,
		`href="/u/018f0000-0000-7000-8000-000000000001-alice"`,
		`href="/settings/profile"`,
		`action="/logout"`,
		`name="csrf_token"`,
		"alice",
		"Log out",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("authenticated nav missing %q", want)
		}
	}
	for _, unwanted := range []string{`href="/login"`, `href="/register"`} {
		if strings.Contains(body, unwanted) {
			t.Errorf("authenticated nav unexpectedly contains %q", unwanted)
		}
	}
}

func TestFlashMessagesRoundTrip(t *testing.T) {
	h, err := newHandler(Config{
		BaseURL:   "http://127.0.0.1:8080",
		AppSecret: []byte("0123456789abcdef0123456789abcdef"),
		Logger:    discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	setRec := httptest.NewRecorder()
	if err := h.setFlash(setRec, layouts.Flash{Kind: "success", Message: "Saved <ok>"}); err != nil {
		t.Fatal(err)
	}
	if len(setRec.Result().Cookies()) != 1 {
		t.Fatalf("flash cookies = %+v", setRec.Result().Cookies())
	}
	cookie := setRec.Result().Cookies()[0]
	if cookie.Name != "gobb_flash" || !cookie.HttpOnly || cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.MaxAge <= 0 {
		t.Fatalf("unexpected flash cookie: %+v", cookie)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	h.route(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Saved &lt;ok&gt;") || strings.Contains(body, "Saved <ok>") {
		t.Fatalf("flash message was not escaped/rendered: %s", body)
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == "gobb_flash" {
			cleared = c.MaxAge < 0 && c.Value == ""
		}
	}
	if !cleared {
		t.Fatalf("flash cookie was not cleared: %+v", rec.Result().Cookies())
	}

	// Tampered cookies are ignored and cleared.
	tampered := *cookie
	tampered.Value = cookie.Value + "x"
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&tampered)
	rec = httptest.NewRecorder()
	h.route(rec, req)
	if strings.Contains(rec.Body.String(), "Saved") {
		t.Fatal("tampered flash message was displayed")
	}
}

func TestFlashCookieSecurePrefix(t *testing.T) {
	h, err := newHandler(Config{
		BaseURL:   "https://example.com",
		AppSecret: []byte("0123456789abcdef0123456789abcdef"),
		Logger:    discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := h.setFlash(rec, layouts.Flash{Kind: "info", Message: "Hello"}); err != nil {
		t.Fatal(err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %+v", cookies)
	}
	if cookies[0].Name != "__Host-gobb_flash" || !cookies[0].Secure {
		t.Fatalf("secure flash cookie = %+v", cookies[0])
	}
}

func TestHealthzReadiness(t *testing.T) {
	var called bool
	h, err := NewHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Ping: func(context.Context) error {
			called = true
			return nil
		},
		Logger: discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := get(t, h, "/healthz")
	if rec.Code != http.StatusOK || rec.Body.String() != "ok\n" || !called {
		t.Fatalf("ready health status=%d body=%q called=%t", rec.Code, rec.Body.String(), called)
	}

	h, err = NewHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Ping: func(context.Context) error {
			return errors.New("database offline")
		},
		Logger: discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = get(t, h, "/healthz")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("failed ping status = %d, want 503", rec.Code)
	}
	if rec.Body.String() != "unavailable\n" {
		t.Fatalf("failed ping body = %q", rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("failed ping Cache-Control = %q", got)
	}
	if strings.Contains(rec.Body.String(), "database offline") {
		t.Fatal("healthz leaked ping error")
	}
}

func TestCustomNotFoundAndMethodNotAllowed(t *testing.T) {
	h := mustHandler(t, "http://127.0.0.1:8080")
	rec := get(t, h, "/missing")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Page not found") || !strings.Contains(rec.Body.String(), `href="/search"`) {
		t.Fatalf("missing page body = %s", rec.Body.String())
	}
	assertDocumentNonce(t, rec)

	req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz status = %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("Allow = %q", allow)
	}

	req = httptest.NewRequest(http.MethodPost, "/missing", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "Page not found") {
		t.Fatalf("POST /missing = %d %s", rec.Code, rec.Body.String())
	}
}

func TestServerErrorPageAndRecovery(t *testing.T) {
	h, err := NewHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Store:   stubSettings{err: errors.New("settings secret failure")},
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := get(t, h, "/")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("store failure status = %d, want 500", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Something went wrong") {
		t.Fatalf("500 page body = %s", body)
	}
	if strings.Contains(body, "settings secret failure") {
		t.Fatal("500 page leaked internal error")
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("500 Cache-Control = %q", got)
	}
	assertDocumentNonce(t, rec)

	h2, err := newHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	panicHandler := withSecurityHeaders(h2.withRecovery(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom secret")
	})))
	rec = get(t, panicHandler, "/panic")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("panic status = %d, want 500", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Something went wrong") || strings.Contains(rec.Body.String(), "boom secret") {
		t.Fatalf("panic page = %s", rec.Body.String())
	}
	assertDocumentNonce(t, rec)
}

func TestScaffoldRoutesAndAdminGuard(t *testing.T) {
	h, err := newHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	routeHandler := http.HandlerFunc(h.route)
	for _, path := range []string{
		"/search",
		"/members",
		"/attachments/1",
		"/avatars/1",
		"/bookmarks",
		"/subscriptions",
		"/notifications",
	} {
		rec := get(t, routeHandler, path)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("GET %s status = %d, want 501", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Not implemented yet") {
			t.Errorf("GET %s missing placeholder page", path)
		}
	}

	for _, path := range []string{"/new-topic?forum=1", "/messages", "/messages/new", "/messages/1", "/mod/reports"} {
		rec := get(t, routeHandler, path)
		if rec.Code != http.StatusForbidden {
			t.Errorf("guest GET %s status = %d, want 403", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Sign in required") {
			t.Errorf("guest GET %s missing sign-in notice", path)
		}
	}

	for _, path := range []string{
		"/c/1-general", "/f/1-general", "/t/1-hello", "/p/42",
		"/u/018f0000-0000-7000-8000-000000000001-alice",
	} {
		rec := get(t, routeHandler, path)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("GET %s without store status = %d, want 500", path, rec.Code)
		}
	}
	for _, path := range []string{"/u/1-alice", "/u/018f0000-0000-7000-8000-000000000001-"} {
		rec := get(t, routeHandler, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s malformed profile status = %d, want 404", path, rec.Code)
		}
	}

	for _, path := range []string{"/register", "/login"} {
		rec := get(t, routeHandler, path)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("GET %s without auth status = %d, want 500", path, rec.Code)
		}
	}
	for _, path := range []string{"/settings/account", "/settings/password", "/settings/profile", "/settings/notifications"} {
		rec := get(t, routeHandler, path)
		if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
			t.Errorf("guest GET %s status = %d location = %q, want 303 to /login", path, rec.Code, rec.Header().Get("Location"))
		}
	}

	for _, path := range []string{
		"/f/1/topics",
		"/t/1/replies",
		"/posts/1/edit",
		"/posts/1/delete",
		"/posts/1/report",
		"/markdown/preview",
		"/messages/new",
		"/forums/1/mark-read",
		"/forums/mark-all-read",
		"/mod/topics/1/pin",
		"/mod/topics/1/lock",
		"/mod/topics/1/move",
		"/mod/topics/1/delete",
		"/mod/topics/1/restore",
		"/mod/topics/1/split",
		"/mod/topics/1/merge",
		"/mod/posts/1/delete",
		"/mod/posts/1/restore",
		"/mod/reports/1/resolve",
	} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		h.route(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("guest POST %s status = %d, want 403", path, rec.Code)
		}
	}

	for _, path := range []string{
		"/topics/1/bookmark",
		"/topics/1/subscribe",
		"/notifications/read-all",
	} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		h.route(rec, req)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("POST %s status = %d, want 501", path, rec.Code)
		}
	}

	for _, path := range []string{"/admin", "/admin/users"} {
		rec := get(t, routeHandler, path)
		if rec.Code != http.StatusForbidden {
			t.Errorf("guest GET %s status = %d, want 403", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Administrator access required") {
			t.Errorf("guest GET %s missing forbidden page", path)
		}
	}

	viewer := &appauth.Viewer{User: &core.UserPublic{
		ID:         "018f0000-0000-7000-8000-000000000001",
		Username:   "admin",
		Role:       core.RoleAdmin,
		IsVerified: true,
	}}
	verifiedViewer := &appauth.Viewer{User: &core.UserPublic{
		ID:         "018f0000-0000-7000-8000-000000000002",
		Username:   "member",
		Role:       core.RoleUser,
		IsVerified: true,
	}}
	adminHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.route(w, r.WithContext(appauth.WithViewer(r.Context(), viewer)))
	})
	if rec := get(t, adminHandler, "/admin"); rec.Code != http.StatusOK {
		t.Errorf("admin GET /admin status = %d, want 200", rec.Code)
	}
	for _, path := range []string{"/admin/ranks", "/admin/bans", "/admin/reports", "/admin/audit", "/admin/settings"} {
		rec := get(t, adminHandler, path)
		want := http.StatusInternalServerError
		if rec.Code != want {
			t.Errorf("admin GET %s status = %d, want %d", path, rec.Code, want)
		}
	}
	if rec := get(t, adminHandler, "/admin/maintenance"); rec.Code != http.StatusNotImplemented {
		t.Errorf("admin GET /admin/maintenance status = %d, want 501", rec.Code)
	}
	if rec := get(t, adminHandler, "/admin/users"); rec.Code != http.StatusInternalServerError {
		t.Errorf("admin GET /admin/users without store status = %d, want 500", rec.Code)
	}

	verifiedHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.route(w, r.WithContext(appauth.WithViewer(r.Context(), verifiedViewer)))
	})
	for _, path := range []string{"/messages", "/messages/new", "/messages/1"} {
		rec := get(t, verifiedHandler, path)
		if rec.Code != http.StatusNotImplemented {
			t.Errorf("verified GET %s status = %d, want 501", path, rec.Code)
		}
	}
	for _, path := range []string{"/posts/1/edit", "/posts/1/delete"} {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		verifiedHandler(rec, req.WithContext(appauth.WithViewer(req.Context(), verifiedViewer)))
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("verified POST %s without store status = %d, want 500", path, rec.Code)
		}
	}
}
