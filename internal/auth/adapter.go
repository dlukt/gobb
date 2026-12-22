package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/clientip"
	"github.com/dlukt/gobb/internal/config"
)

// Hooks integrates application policy that arrives in later milestones:
// ban enforcement (M4) and the verification-required write policy (M3).
type Hooks struct {
	// IsBanned reports whether an authenticated user or client IP is currently
	// banned. A banned session is cleared and treated as an anonymous guest.
	IsBanned func(ctx context.Context, user core.UserPublic, clientIP string) (bool, error)
	// RequireEmailVerification reports whether unverified users are blocked
	// from write actions.
	RequireEmailVerification func(ctx context.Context) (bool, error)
}

// AdapterConfig configures the request-facing auth adapter.
type AdapterConfig struct {
	Service        authpkg.ManagementService
	BaseURL        string
	AppSecret      []byte
	TrustedProxies []netip.Prefix
	// MaxMultipartBytes bounds multipart upload request bodies before CSRF
	// validation parses the form. Non-positive uses defaultMaxMultipartBytes.
	MaxMultipartBytes int64
	Hooks             Hooks
	Logger            *slog.Logger
}

// Adapter owns cookie sessions, CSRF protection, and viewer middleware around
// the external auth management service.
type Adapter struct {
	svc               authpkg.ManagementService
	sessions          *CookieManager
	csrf              *csrfProtection
	trustedProxies    []netip.Prefix
	maxMultipartBytes int64
	hooks             Hooks
	logger            *slog.Logger
}

const defaultMaxMultipartBytes = int64(64 << 20)

// NewAdapter validates configuration and builds the auth request adapter.
func NewAdapter(cfg AdapterConfig) (*Adapter, error) {
	if cfg.Service == nil {
		return nil, errors.New("auth service is required")
	}
	base, err := config.ParseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	secure := strings.EqualFold(base.Scheme, "https")
	csrf, err := newCSRF(cfg.AppSecret, base, secure)
	if err != nil {
		return nil, err
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	maxMultipartBytes := cfg.MaxMultipartBytes
	if maxMultipartBytes <= 0 {
		maxMultipartBytes = defaultMaxMultipartBytes
	}
	return &Adapter{
		svc:               cfg.Service,
		sessions:          NewCookieManager(cfg.Service, secure),
		csrf:              csrf,
		trustedProxies:    append([]netip.Prefix(nil), cfg.TrustedProxies...),
		maxMultipartBytes: maxMultipartBytes,
		hooks:             cfg.Hooks,
		logger:            logger,
	}, nil
}

// Management returns the wrapped auth management service for account flows.
func (a *Adapter) Management() authpkg.ManagementService {
	if a == nil {
		return nil
	}
	return a.svc
}

// SessionCookieName returns the session cookie name for the configured origin.
func (a *Adapter) SessionCookieName() string {
	return a.sessions.SessionCookieName()
}

// CSRFCookieName returns the CSRF cookie name for the configured origin.
func (a *Adapter) CSRFCookieName() string {
	return a.csrf.CookieName()
}

// SetSession writes the auth result's session token into the session cookie.
func (a *Adapter) SetSession(w http.ResponseWriter, result core.AuthResult) {
	a.sessions.SetSession(w, result)
}

// ClearSession expires and removes the session cookie.
func (a *Adapter) ClearSession(w http.ResponseWriter) {
	a.sessions.ClearSession(w)
}

// Logout revokes the current session and always clears the cookie.
func (a *Adapter) Logout(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	return a.sessions.Logout(ctx, w, r)
}

// Middleware ensures a CSRF token, validates unsafe requests, loads the viewer
// from the session cookie, applies ban/verification hooks, and injects both
// the viewer and CSRF token into the request context.
func (a *Adapter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		token, err := a.csrf.ensure(w, r)
		if err != nil {
			a.logger.Error("issue csrf token failed")
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		ctx = WithCSRFToken(ctx, token)

		clientIP := clientip.Resolve(r, a.trustedProxies)
		var viewer *Viewer
		viewerLoaded := false
		loadViewer := func() (*Viewer, bool) {
			if viewerLoaded {
				return viewer, true
			}
			viewerLoaded = true
			v := &Viewer{}
			if sessionToken := a.sessions.Token(r); sessionToken != "" {
				user, session, err := a.sessions.Authenticate(ctx, r)
				switch {
				case err == nil:
					banned := false
					if a.hooks.IsBanned != nil {
						banned, err = a.hooks.IsBanned(ctx, user, clientIP)
						if err != nil {
							a.logger.Error("ban check failed", "user_id", string(user.ID))
							http.Error(w, "internal error", http.StatusInternalServerError)
							return nil, false
						}
					}
					if banned {
						a.sessions.ClearSession(w)
						a.logger.Warn("banned session rejected", "user_id", string(user.ID))
						break
					}
					requireVerification := false
					if a.hooks.RequireEmailVerification != nil {
						requireVerification, err = a.hooks.RequireEmailVerification(ctx)
						if err != nil {
							a.logger.Error("verification policy check failed")
							http.Error(w, "internal error", http.StatusInternalServerError)
							return nil, false
						}
					}
					v = &Viewer{
						User:                     &user,
						Session:                  &session,
						ClientIP:                 clientIP,
						requireEmailVerification: requireVerification,
					}
				case errors.Is(err, core.ErrSessionNotFound), errors.Is(err, core.ErrUserNotFound):
					a.sessions.ClearSession(w)
				default:
					a.logger.Error("authenticate session failed")
					http.Error(w, "internal error", http.StatusInternalServerError)
					return nil, false
				}
			}
			viewer = v
			return viewer, true
		}

		if !isSafeMethod(r.Method) {
			// Bound form parsing before CSRF middleware reads a form token so an
			// oversized body cannot be parsed ahead of per-handler form limits.
			// Only authenticated viewers allowed to write get the larger multipart
			// upload budget; anonymous, banned, and unverified requests stay on the
			// small form cap so they cannot force large upload parsing before auth.
			limit := int64(maxFormBytes)
			if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
				if a.sessions.Token(r) != "" {
					v, ok := loadViewer()
					if !ok {
						return
					}
					if v.IsAuthenticated() && v.CanWrite() {
						limit = a.maxMultipartBytes
						if limit <= 0 {
							limit = defaultMaxMultipartBytes
						}
					}
				}
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, limit)
			}
			if err := a.csrf.validate(r); err != nil {
				http.Error(w, "invalid csrf token", http.StatusForbidden)
				return
			}
		}

		if _, ok := loadViewer(); !ok {
			return
		}
		ctx = WithViewer(ctx, viewer)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
