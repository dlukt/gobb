package auth

import (
	"context"
	"errors"
	"net/http"
	"time"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
)

const (
	sessionCookieBaseName = "gobb_session"
	csrfCookieBaseName    = "gobb_csrf"
	hostCookiePrefix      = "__Host-"
)

func cookieName(base string, secure bool) string {
	if secure {
		return hostCookiePrefix + base
	}
	return base
}

// CookieManager translates auth sessions into browser cookies. Cookies are
// HttpOnly, SameSite=Lax, Path=/, and Secure with the __Host- prefix when the
// configured public origin uses HTTPS.
type CookieManager struct {
	svc    authpkg.ManagementService
	secure bool
}

// NewCookieManager creates a session cookie manager for the active auth service.
func NewCookieManager(svc authpkg.ManagementService, secure bool) *CookieManager {
	return &CookieManager{svc: svc, secure: secure}
}

// SessionCookieName returns the session cookie name, including __Host- for
// secure (HTTPS) deployments.
func (m *CookieManager) SessionCookieName() string {
	return cookieName(sessionCookieBaseName, m.secure)
}

// SetSession writes the opaque auth session token into the session cookie.
func (m *CookieManager) SetSession(w http.ResponseWriter, result core.AuthResult) {
	m.SetSessionToken(w, result.Token, result.Session.ExpiresAt)
}

// SetSessionToken writes a session token and its absolute expiry.
func (m *CookieManager) SetSessionToken(w http.ResponseWriter, token string, expires time.Time) {
	cookie := &http.Cookie{
		Name:     m.SessionCookieName(),
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
	}
	if !expires.IsZero() {
		cookie.Expires = expires.UTC()
		if maxAge := int(time.Until(expires).Seconds()); maxAge > 0 {
			cookie.MaxAge = maxAge
		}
	}
	http.SetCookie(w, cookie)
}

// ClearSession expires and clears the session cookie.
func (m *CookieManager) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     m.SessionCookieName(),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   m.secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0).UTC(),
		MaxAge:   -1,
	})
}

// Token returns the raw session token from the request cookie, if any.
func (m *CookieManager) Token(r *http.Request) string {
	cookie, err := r.Cookie(m.SessionCookieName())
	if err != nil {
		return ""
	}
	return cookie.Value
}

// Authenticate resolves the request's session cookie to the current user and
// session. A missing cookie is reported as core.ErrSessionNotFound.
func (m *CookieManager) Authenticate(ctx context.Context, r *http.Request) (core.UserPublic, core.SessionPublic, error) {
	token := m.Token(r)
	if token == "" {
		return core.UserPublic{}, core.SessionPublic{}, core.ErrSessionNotFound
	}
	if m.svc == nil {
		return core.UserPublic{}, core.SessionPublic{}, core.ErrSessionNotFound
	}
	return m.svc.AuthenticateSession(ctx, token)
}

// Logout revokes the current session when present and always clears the
// session cookie. A missing or already-revoked session is not an error.
func (m *CookieManager) Logout(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
	token := m.Token(r)
	m.ClearSession(w)
	if token == "" || m.svc == nil {
		return nil
	}
	err := m.svc.Logout(ctx, token)
	if errors.Is(err, core.ErrSessionNotFound) {
		return nil
	}
	return err
}
