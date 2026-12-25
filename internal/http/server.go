package http

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/a-h/templ"
	authpkg "github.com/deicod/auth"
	"github.com/dlukt/gobb/assets"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	appconfig "github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/ratelimit"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const (
	healthBody       = "ok\n"
	defaultSiteName  = "gobb"
	healthCheckLimit = 2 * time.Second
)

// Config is the process configuration that affects HTTP responses.
// Addr is accepted by the listener, not by the handler.
type Config struct {
	// BaseURL is the public origin used for canonical links.
	// It must be an absolute http(s) URL with a host and no
	// userinfo, query, fragment, or path prefix.
	BaseURL string
	// Auth, when set, installs session viewer and CSRF middleware.
	Auth *appauth.Adapter
	// Store supplies site settings for the layout. Nil uses defaults.
	Store store.Store
	// Ping is the readiness probe used by GET /healthz. Nil means ready.
	Ping func(context.Context) error
	// AppSecret signs flash cookies. When empty, an ephemeral secret is
	// generated for the process.
	AppSecret []byte
	// Logger receives server-side diagnostics. Nil uses slog.Default.
	Logger *slog.Logger
	// TrustedProxies lists proxy prefixes whose forwarding headers are trusted
	// for client IP resolution (rate limits, IP bans, logging).
	TrustedProxies []netip.Prefix
	// RateLimiter, when set, receives abuse-control checks for sensitive
	// account actions. Nil installs an in-process default limiter.
	RateLimiter RateLimiter
	// DataDir is the runtime data root. When Storage is nil and Store is set,
	// a local disk media store is created under DataDir.
	DataDir string
	// MaxUploadBytes is the configured MAX_UPLOAD_BYTES per-file cap.
	MaxUploadBytes int64
	// Storage overrides the local media store (primarily for tests).
	Storage storage.Store
}

type handler struct {
	base             *url.URL
	mux              *http.ServeMux
	store            store.Store
	forums           *forum.Service
	adminBoard       *adminpkg.BoardService
	adminGroups      *adminpkg.GroupService
	adminUsers       *adminpkg.UserService
	adminRanks       *adminpkg.RankService
	adminBans        *adminpkg.BanService
	adminAudit       *adminpkg.AuditService
	adminSettings    *adminpkg.SettingsService
	adminMaintenance *adminpkg.MaintenanceService
	auth             *appauth.Adapter
	ping             func(context.Context) error
	trustedProxies   []netip.Prefix
	flash            *flashCodec
	logger           *slog.Logger
	rateLimiter      RateLimiter
}

// NewHandler builds the HTTP handler.
// A base URL that could leak credentials into canonical links is rejected.
func NewHandler(cfg Config) (http.Handler, error) {
	h, err := newHandler(cfg)
	if err != nil {
		return nil, err
	}
	var root http.Handler = http.HandlerFunc(h.route)
	if cfg.Auth != nil {
		root = cfg.Auth.Middleware(root)
	}
	root = h.withRecovery(root)
	// Security headers and the per-request CSP nonce wrap the auth middleware
	// so nonce/context propagation remains intact for all pages.
	root = withSecurityHeaders(root)
	if strings.EqualFold(h.base.Scheme, "https") {
		root = withHSTS(root)
	}
	return root, nil
}

func newHandler(cfg Config) (*handler, error) {
	base, err := parseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	secure := strings.EqualFold(base.Scheme, "https")
	secret := cfg.AppSecret
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, err
		}
	}
	flash, err := newFlashCodec(secret, secure)
	if err != nil {
		return nil, err
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	rateLimiter := cfg.RateLimiter
	if rateLimiter == nil {
		rateLimiter = ratelimit.New()
	}
	var forums *forum.Service
	var adminBoard *adminpkg.BoardService
	var adminGroups *adminpkg.GroupService
	var adminUsers *adminpkg.UserService
	var adminRanks *adminpkg.RankService
	var adminBans *adminpkg.BanService
	var adminAudit *adminpkg.AuditService
	var adminSettings *adminpkg.SettingsService
	var adminMaintenance *adminpkg.MaintenanceService
	if cfg.Store != nil {
		mediaStore := cfg.Storage
		if mediaStore == nil && strings.TrimSpace(cfg.DataDir) != "" {
			local, storageErr := storage.NewLocal(cfg.DataDir)
			if storageErr != nil {
				return nil, storageErr
			}
			mediaStore = local
		}
		forums = forum.NewService(cfg.Store)
		if mediaStore != nil {
			forums.ConfigureMedia(mediaStore, cfg.MaxUploadBytes)
		}
		adminBoard = adminpkg.NewBoardService(cfg.Store)
		var authSvc authpkg.ManagementService
		if cfg.Auth != nil {
			authSvc = cfg.Auth.Management()
		}
		adminGroups = adminpkg.NewGroupService(cfg.Store, authSvc)
		adminUsers = adminpkg.NewUserService(cfg.Store, authSvc)
		adminRanks = adminpkg.NewRankService(cfg.Store)
		adminBans = adminpkg.NewBanService(cfg.Store, authSvc)
		adminAudit = adminpkg.NewAuditService(cfg.Store)
		adminSettings = adminpkg.NewSettingsService(cfg.Store)
		adminMaintenance = adminpkg.NewMaintenanceService(cfg.Store)
		adminMaintenance.ConfigureMedia(mediaStore)
	}
	h := &handler{
		base:             base,
		mux:              http.NewServeMux(),
		store:            cfg.Store,
		forums:           forums,
		adminBoard:       adminBoard,
		adminGroups:      adminGroups,
		adminUsers:       adminUsers,
		adminRanks:       adminRanks,
		adminBans:        adminBans,
		adminAudit:       adminAudit,
		adminSettings:    adminSettings,
		adminMaintenance: adminMaintenance,
		auth:             cfg.Auth,
		ping:             cfg.Ping,
		trustedProxies:   append([]netip.Prefix(nil), cfg.TrustedProxies...),
		flash:            flash,
		logger:           logger,
		rateLimiter:      rateLimiter,
	}
	h.registerRoutes()
	return h, nil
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
	return Config{BaseURL: full.BaseURL, AppSecret: full.AppSecret, TrustedProxies: full.TrustedProxies}, full.Addr, nil
}

func (h *handler) registerRoutes() {
	h.mux.HandleFunc("GET /{$}", h.home)
	h.mux.HandleFunc("GET /c/{idSlug}", h.category)
	h.mux.HandleFunc("GET /f/{idSlug}", h.forum)
	h.mux.HandleFunc("GET /t/{idSlug}", h.topic)
	h.mux.HandleFunc("GET /p/{id}", h.postPermalink)
	h.mux.HandleFunc("GET /healthz", h.healthz)
	h.mux.Handle("GET /assets/", staticHandler(assets.Files))
	h.registerAccountRoutes()
	h.registerProfileRoutes()
	h.registerSearchRoutes()
	h.registerWriteRoutes()
	h.registerReadRoutes()
	h.registerModerationRoutes()
	h.registerReportRoutes()
	h.registerCommunityRoutes()
	h.registerMessageRoutes()
	h.registerMediaRoutes()
	h.registerAdminRoutes()
	h.registerScaffoldRoutes()
}

func (h *handler) route(w http.ResponseWriter, r *http.Request) {
	next, pattern := h.mux.Handler(r)
	if pattern != "" {
		// ServeMux.ServeHTTP populates Request path values for patterns such as
		// /f/{idSlug}; ServeMux.Handler does not mutate the request.
		h.mux.ServeHTTP(w, r)
		return
	}
	probe := &responseProbe{header: make(http.Header)}
	next.ServeHTTP(probe, r)
	if probe.status == http.StatusMethodNotAllowed {
		for key, values := range probe.header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write(probe.body.Bytes())
		return
	}
	h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
}

type responseProbe struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (p *responseProbe) Header() http.Header { return p.header }

func (p *responseProbe) WriteHeader(status int) {
	if p.status == 0 {
		p.status = status
	}
}

func (p *responseProbe) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return p.body.Write(b)
}

func (h *handler) siteSettings(ctx context.Context) (name, tagline string, err error) {
	name = defaultSiteName
	if h.store == nil {
		return name, "", nil
	}
	raw, err := h.store.GetSetting(ctx, "site.name")
	switch {
	case err == nil:
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			name = trimmed
		}
	case errors.Is(err, store.ErrNotFound):
	default:
		return "", "", err
	}
	raw, err = h.store.GetSetting(ctx, "site.tagline")
	switch {
	case err == nil:
		tagline = strings.TrimSpace(raw)
	case errors.Is(err, store.ErrNotFound):
	default:
		return "", "", err
	}
	return name, tagline, nil
}

func (h *handler) basePage(w http.ResponseWriter, r *http.Request, section, description, canonicalPath string) (layouts.Page, error) {
	siteName, tagline, err := h.siteSettings(r.Context())
	if err != nil {
		return layouts.Page{}, err
	}
	title := siteName
	if section != "" {
		title = section + " — " + siteName
	}
	if description == "" {
		description = tagline
	}
	var unread int64
	viewer := appauth.ViewerFromContext(r.Context())
	theme, err := h.resolvePageTheme(r, viewer)
	if err != nil {
		return layouts.Page{}, err
	}
	if viewer.IsAuthenticated() {
		if cookieTheme, ok := h.cookieTheme(r); !ok || cookieTheme != theme {
			h.setThemeCookie(w, theme)
		}
	}
	if h.forums != nil && viewer.IsAuthenticated() {
		count, err := h.forums.UnreadNotificationCount(r.Context(), viewer)
		if err != nil {
			h.logger.Warn("load unread notification count failed", "error", err)
		} else {
			unread = count
		}
	}
	return layouts.Page{
		Title:               title,
		Description:         description,
		Canonical:           h.canonical(canonicalPath),
		SiteName:            siteName,
		Tagline:             tagline,
		ActivePath:          r.URL.Path,
		CurrentPath:         r.URL.RequestURI(),
		Theme:               theme,
		Viewer:              viewerForLayout(r),
		UnreadNotifications: unread,
		Flash:               h.takeFlash(w, r),
	}, nil
}

func (h *handler) fallbackPage(r *http.Request, section, description string) layouts.Page {
	title := defaultSiteName
	if section != "" {
		title = section + " — " + defaultSiteName
	}
	return layouts.Page{
		Title:       title,
		Description: description,
		Canonical:   h.canonical(r.URL.Path),
		SiteName:    defaultSiteName,
		ActivePath:  r.URL.Path,
		CurrentPath: r.URL.RequestURI(),
		Theme:       h.requestTheme(r),
		Viewer:      viewerForLayout(r),
	}
}

func (h *handler) renderPage(w http.ResponseWriter, r *http.Request, status int, section, description, canonicalPath string, build func(layouts.Page) templ.Component) {
	data, err := h.basePage(w, r, section, description, canonicalPath)
	if err != nil {
		h.logger.Error("load page data failed", "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return
	}
	h.renderComponent(w, r, status, build(data))
}

func (h *handler) renderStatus(w http.ResponseWriter, r *http.Request, status int, heading, message string) {
	data, err := h.basePage(w, r, heading, "", r.URL.Path)
	if err != nil {
		h.logger.Error("load error page data failed", "error", err)
		status = http.StatusInternalServerError
		heading = "Something went wrong"
		message = "An unexpected error occurred. Please try again."
		data = h.fallbackPage(r, heading, "")
		data.Canonical = h.canonical(r.URL.Path)
	}
	h.renderComponent(w, r, status, pages.StatusPage(data, status, heading, message))
}

func (h *handler) renderComponent(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	var buf bytes.Buffer
	if err := component.Render(r.Context(), &buf); err != nil {
		h.logger.Error("render page failed", "method", r.Method, "path", r.URL.Path, "error", err)
		http.Error(w, "render failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if w.Header().Get("Cache-Control") == "" {
		switch {
		case status >= http.StatusBadRequest:
			w.Header().Set("Cache-Control", "no-store")
		case appauth.ViewerFromContext(r.Context()).IsAuthenticated():
			// Authenticated pages embed per-viewer state (CSRF token, identity,
			// notification counts), so keep them out of shared caches.
			w.Header().Set("Cache-Control", accountPageCacheControl)
		default:
			w.Header().Set("Cache-Control", "no-cache")
			// Guest HTML embeds the theme preference from the cookie, so shared
			// caches must key the response by cookie.
			w.Header().Add("Vary", "Cookie")
		}
	}
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func viewerForLayout(r *http.Request) layouts.Viewer {
	viewer := appauth.ViewerFromContext(r.Context())
	if !viewer.IsAuthenticated() {
		return layouts.Viewer{}
	}
	return layouts.Viewer{
		Authenticated:            true,
		Admin:                    viewer.IsAdmin(),
		Verified:                 viewer.IsVerified(),
		CanWrite:                 viewer.CanWrite(),
		RequireEmailVerification: viewer.RequireEmailVerification(),
		UserID:                   string(viewer.User.ID),
		Username:                 viewer.User.Username,
	}
}

func (h *handler) canonical(path string) string {
	u := *h.base
	if path == "" {
		path = "/"
	}
	if ref, err := url.Parse(path); err == nil && strings.HasPrefix(path, "/") && ref.Host == "" && !ref.IsAbs() {
		u.Path = ref.Path
		u.RawPath = ref.RawPath
		u.RawQuery = ref.RawQuery
		u.Fragment = ""
		return u.String()
	}
	u.Path = path
	return u.String()
}

func (h *handler) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if h.ping != nil {
		ctx, cancel := context.WithTimeout(r.Context(), healthCheckLimit)
		defer cancel()
		if err := h.ping(ctx); err != nil {
			h.logger.Warn("readiness check failed", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, "unavailable\n")
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, healthBody)
}

func (h *handler) withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				h.logger.Error("request panic", "method", r.Method, "path", r.URL.Path, "panic", rec)
				h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
			}
		}()
		next.ServeHTTP(w, r)
	})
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

func withHSTS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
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
