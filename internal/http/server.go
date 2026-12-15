package http

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/dlukt/templ-datastar-starter/assets"
	"github.com/dlukt/templ-datastar-starter/internal/views/pages"
)

const healthBody = "ok\n"

// Config is the process configuration that affects HTTP responses.
// Addr is accepted by the listener, not by the handler.
type Config struct {
	// BaseURL is the public origin used for canonical links.
	// It must be an absolute http(s) URL with a host and no
	// userinfo, query, fragment, or path prefix.
	BaseURL string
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
	return withSecurityHeaders(mux), nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") ||
		(u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("BASE_URL must be an absolute http(s) origin without userinfo, query, fragment, or path")
	}
	u.Path = ""
	u.RawPath = ""
	return u, nil
}

// ConfigFromEnv reads BASE_URL and ADDR. Empty values use the local defaults.
// getenv is injectable so tests do not mutate the process environment.
func ConfigFromEnv(getenv func(string) string) (Config, string, error) {
	base := getenv("BASE_URL")
	if strings.TrimSpace(base) == "" {
		base = "http://127.0.0.1:8080"
	}
	addr := getenv("ADDR")
	if strings.TrimSpace(addr) == "" {
		addr = ":8080"
	}
	if strings.ContainsAny(addr, " 	\r\n") {
		return Config{}, "", fmt.Errorf("ADDR must not contain whitespace")
	}
	cfg := Config{BaseURL: base}
	if _, err := parseBaseURL(base); err != nil {
		return Config{}, "", err
	}
	return cfg, addr, nil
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
