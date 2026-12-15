package http

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/dlukt/gobb/assets"
	appauth "github.com/dlukt/gobb/internal/auth"
	appconfig "github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/views/pages"
)

const healthBody = "ok\n"

// Config is the process configuration that affects HTTP responses.
// Addr is accepted by the listener, not by the handler.
type Config struct {
	// BaseURL is the public origin used for canonical links.
	// It must be an absolute http(s) URL with a host and no
	// userinfo, query, fragment, or path prefix.
	BaseURL string
	// Auth, when set, installs session viewer and CSRF middleware.
	Auth *appauth.Adapter
}

type handler struct {
	base *url.URL
}

// NewHandler builds the HTTP handler.
// A base URL that could leak credentials into canonical links is rejected.
func NewHandler(cfg Config) (http.Handler, error) {
	base, err := parseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	h := &handler{base: base}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.home)
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.Handle("GET /assets/", staticHandler(assets.Files))
	var root http.Handler = mux
	if cfg.Auth != nil {
		root = cfg.Auth.Middleware(root)
	}
	// Security headers and the per-request CSP nonce wrap the auth middleware
	// so nonce/context propagation remains intact for all pages.
	return withSecurityHeaders(root), nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	return appconfig.ParseBaseURL(raw)
}

// ConfigFromEnv reads BASE_URL and ADDR through the shared config package.
// Empty values use the local defaults. getenv is injectable so tests do not
// mutate the process environment.
func ConfigFromEnv(getenv func(string) string) (Config, string, error) {
	full, err := appconfig.FromEnv(getenv)
	if err != nil {
		return Config{}, "", err
	}
	return Config{BaseURL: full.BaseURL}, full.Addr, nil
}

func (h *handler) home(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if err := pages.Home(h.canonical("/")).Render(r.Context(), w); err != nil {
		http.Error(w, "render failed", http.StatusInternalServerError)
	}
}

func (h *handler) canonical(path string) string {
	u := *h.base
	u.Path = path
	return u.String()
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, healthBody)
}

func staticHandler(files fs.FS) http.Handler {
	served := http.StripPrefix("/assets/", http.FileServer(http.FS(files)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/assets/")
		if _, err := fs.Stat(files, name); err != nil {
			http.NotFound(w, r)
			return
		}
		switch {
		case strings.HasSuffix(name, ".css"):
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case strings.HasSuffix(name, ".js"):
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		w.Header().Set("Cache-Control", "public, max-age=300")
		served.ServeHTTP(w, r)
	})
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce, err := newNonce()
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy(nonce))
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		ctx := templ.WithNonce(r.Context(), nonce)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func newNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// contentSecurityPolicy allows the pinned Datastar bundle to compile
// expressions with the document nonce. It does not allow unsafe-eval
// or unsafe-inline. A full document passes the nonce via data-nonce.
func contentSecurityPolicy(nonce string) string {
	return "default-src 'none'; script-src 'self' 'nonce-" + nonce + "'; style-src 'self'; img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
}
