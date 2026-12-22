package http

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestDefaultRateLimiterInstalled(t *testing.T) {
	h, err := newHandler(Config{BaseURL: testBaseURL, Logger: discardTestLogger()})
	if err != nil {
		t.Fatal(err)
	}
	if h.rateLimiter == nil {
		t.Fatal("newHandler did not install the default in-process rate limiter")
	}
}

func TestHealthz(t *testing.T) {
	h := mustHandler(t, "http://127.0.0.1:8080")

	rec := get(t, h, "/healthz")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/plain") {
		t.Fatalf("Content-Type = %q, want text/plain", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	body, err := io.ReadAll(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "ok\n" {
		t.Fatalf("body = %q, want %q", body, "ok\n")
	}
}

func TestHomeDocument(t *testing.T) {
	const base = "http://127.0.0.1:8080"
	h := mustHandler(t, base)
	rec := get(t, h, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200\n%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", got)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"<!doctype html>",
		`<html lang="en"`,
		`<link rel="canonical" href="` + base + `/">`,
		`href="/assets/css/app.css"`,
		`href="/assets/css/tokens.css"`,
		`href="/assets/css/ui.css"`,
		`src="/assets/js/datastar.js"`,
		`src="/assets/js/shadcn-templ-`,
		`<main id="main">`,
	} {
		if !strings.Contains(strings.ToLower(body), want) {
			t.Errorf("home HTML missing %q", want)
		}
	}
	_, afterTitle, _ := strings.Cut(body, "<title>")
	title, _, ok := strings.Cut(afterTitle, "</title>")
	if !ok || title == "" || !strings.Contains(body, "<h1>"+title+"</h1>") {
		t.Fatal("home HTML must include a title and matching server-rendered heading")
	}
	if strings.Count(body, "<script ") != 2 || strings.Contains(body, "/assets/js/extensions/") {
		t.Fatal("home must load only Datastar core and the UI behavior bundle")
	}
	assertDocumentNonce(t, rec)
}

func TestLocalAssetsMatchRepoFiles(t *testing.T) {
	h := mustHandler(t, "http://127.0.0.1:8080")
	for _, tc := range []struct {
		path        string
		repo        string
		contentType string
	}{
		{path: "/assets/css/app.css", repo: "assets/css/app.css", contentType: "text/css"},
		{path: "/assets/css/tokens.css", repo: "assets/css/tokens.css", contentType: "text/css"},
		{path: "/assets/css/ui.css", repo: "assets/css/ui.css", contentType: "text/css"},
		{path: "/assets/js/extensions/query.js", repo: "assets/js/extensions/query.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/navigate.js", repo: "assets/js/extensions/navigate.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/persist.js", repo: "assets/js/extensions/persist.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/media.js", repo: "assets/js/extensions/media.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/resize.js", repo: "assets/js/extensions/resize.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/intersect.js", repo: "assets/js/extensions/intersect.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/scroll.js", repo: "assets/js/extensions/scroll.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/debounce.js", repo: "assets/js/extensions/debounce.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/clipboard.js", repo: "assets/js/extensions/clipboard.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/shortcut.js", repo: "assets/js/extensions/shortcut.js", contentType: "text/javascript"},
		{path: "/assets/js/extensions/network.js", repo: "assets/js/extensions/network.js", contentType: "text/javascript"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join(moduleRoot(t), tc.repo))
			if err != nil {
				t.Fatalf("read %s: %v", tc.repo, err)
			}
			rec := get(t, h, tc.path)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, tc.contentType) {
				t.Fatalf("Content-Type = %q, want prefix %s", got, tc.contentType)
			}
			if !bytes.Equal(rec.Body.Bytes(), want) {
				t.Fatalf("served bytes differ from %s", tc.repo)
			}
			source := strings.ToLower(string(want))
			if strings.HasPrefix(source, "/*!") {
				// Skip the generated Tailwind license banner.
				_, source, _ = strings.Cut(source, "*/")
			}
			if strings.Contains(source, "http://") || strings.Contains(source, "https://") {
				t.Fatalf("%s references a remote URL", tc.repo)
			}
		})
	}

	missing := get(t, h, "/assets/css/missing.css")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing asset status = %d, want 404", missing.Code)
	}
	listing := get(t, h, "/assets/css/")
	if listing.Code != http.StatusNotFound {
		t.Fatalf("directory listing status = %d, want 404", listing.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := mustHandler(t, "http://127.0.0.1:8080")
	for _, path := range []string{"/", "/healthz", "/assets/css/app.css", "/nope"} {
		rec := get(t, h, path)
		csp := rec.Header().Get("Content-Security-Policy")
		if csp == "" || strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "unsafe-inline") {
			t.Errorf("%s CSP = %q", path, csp)
		}
		if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "style-src 'self'") {
			t.Errorf("%s CSP = %q", path, csp)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s missing nosniff", path)
		}
		if got := rec.Header().Get("Referrer-Policy"); got != "same-origin" {
			t.Errorf("%s Referrer-Policy = %q, want same-origin", path, got)
		}
	}
}

func TestRejectsUnsafeBaseURL(t *testing.T) {
	for _, raw := range []string{
		"",
		"127.0.0.1:8080",
		"ftp://example.com",
		"http://user:secret@example.com",
		"http://example.com/app",
		"http://example.com/?q=1",
		"http://example.com/?",
		"http://example.com/#frag",
		"http://example.com/#",
		"http://:8080",
		"javascript:alert(1)",
	} {
		if _, err := NewHandler(Config{BaseURL: raw}); err == nil {
			t.Errorf("NewHandler(%q) succeeded, want error", raw)
		}
	}
	h, err := NewHandler(Config{BaseURL: "https://example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(get(t, h, "/").Body.String(), `href="https://example.com/"`) {
		t.Fatal("canonical did not use the configured origin")
	}
}

func TestConfigFromEnvDefaults(t *testing.T) {
	cfg, addr, err := ConfigFromEnv(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BaseURL != "http://127.0.0.1:8080" || addr != ":8080" {
		t.Fatalf("cfg=%+v addr=%s", cfg, addr)
	}
	_, _, err = ConfigFromEnv(func(k string) string {
		if k == "BASE_URL" {
			return "http://user:secret@example.com"
		}
		return ""
	})
	if err == nil {
		t.Fatal("credential BASE_URL was accepted")
	}
	_, _, err = ConfigFromEnv(func(k string) string {
		if k == "ADDR" {
			return "127.0.0.1: 8080"
		}
		return ""
	})
	if err == nil {
		t.Fatal("whitespace ADDR was accepted")
	}
}

func TestAuthMiddlewareWithHTTPHandler(t *testing.T) {
	h := testdb.NewSQLite(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	adapter, err := appauth.NewAdapter(appauth.AdapterConfig{
		Service:   h.Auth,
		BaseURL:   "http://127.0.0.1:8080",
		AppSecret: []byte("0123456789abcdef0123456789abcdef"),
		Logger:    logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(Config{BaseURL: "http://127.0.0.1:8080", Auth: adapter})
	if err != nil {
		t.Fatal(err)
	}

	rec := get(t, handler, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d", rec.Code)
	}
	assertDocumentNonce(t, rec)
	foundCSRF := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == adapter.CSRFCookieName() && c.HttpOnly && c.SameSite == http.SameSiteLaxMode && c.Path == "/" {
			foundCSRF = true
		}
	}
	if !foundCSRF {
		t.Fatalf("GET / did not issue CSRF cookie: %+v", rec.Result().Cookies())
	}

	req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	postRec := httptest.NewRecorder()
	handler.ServeHTTP(postRec, req)
	if postRec.Code != http.StatusForbidden {
		t.Fatalf("POST without CSRF status = %d, want 403", postRec.Code)
	}
	if postRec.Header().Get("Content-Security-Policy") == "" {
		t.Fatal("CSRF rejection lost security headers")
	}
}

func TestUnknownPathAndMethod(t *testing.T) {
	h := mustHandler(t, "http://127.0.0.1:8080")
	if rec := get(t, h, "/missing"); rec.Code != http.StatusNotFound {
		t.Fatalf("/missing = %d, want 404", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/healthz", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz = %d, want 405", rec.Code)
	}
}

func mustHandler(t *testing.T, baseURL string) http.Handler {
	t.Helper()
	h, err := NewHandler(Config{BaseURL: baseURL})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return h
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func TestSharedTokens(t *testing.T) {
	h := mustHandler(t, "http://127.0.0.1:8080")
	body := get(t, h, "/assets/css/tokens.css").Body.String()
	for _, name := range []string{
		"--background", "--foreground", "--card", "--card-foreground",
		"--popover", "--popover-foreground", "--primary", "--primary-foreground",
		"--secondary", "--muted", "--muted-foreground", "--accent",
		"--destructive", "--border", "--input", "--ring", "--radius",
		"--motion-fast", "--motion-normal", "--motion-ease",
		"--disabled-opacity", "--elevation-overlay", "--font-sans",
	} {
		if !strings.Contains(body, name+":") {
			t.Errorf("tokens.css missing %s", name)
		}
	}
	if !strings.Contains(body, ".dark") || !strings.Contains(body, "prefers-color-scheme: dark") || !strings.Contains(body, "prefers-reduced-motion: reduce") {
		t.Fatal("tokens.css missing light/dark or motion handling")
	}
	css := get(t, h, "/assets/css/app.css").Body.String()
	if !strings.Contains(css, "var(--background)") || !strings.Contains(css, "var(--foreground)") {
		t.Fatal("page styles do not use the shared color tokens")
	}
}
