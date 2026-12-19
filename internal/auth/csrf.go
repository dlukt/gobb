package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// ErrInvalidCSRF is returned when a state-changing request lacks a valid
// signed double-submit CSRF token or has a mismatched Origin/Referer.
var ErrInvalidCSRF = errors.New("invalid csrf token")

const (
	csrfNonceBytes = 32
	csrfFormField  = "csrf_token"
	csrfHeader     = "X-CSRF-Token"
	maxFormBytes   = 2 << 20
)

type csrfProtection struct {
	secret []byte
	base   *url.URL
	secure bool
}

func newCSRF(secret []byte, base *url.URL, secure bool) (*csrfProtection, error) {
	if len(secret) < 32 {
		return nil, errors.New("csrf secret must be at least 32 bytes")
	}
	if base == nil || base.Hostname() == "" {
		return nil, errors.New("csrf base URL is required")
	}
	return &csrfProtection{secret: append([]byte(nil), secret...), base: base, secure: secure}, nil
}

func (c *csrfProtection) CookieName() string {
	return cookieName(csrfCookieBaseName, c.secure)
}

func (c *csrfProtection) issue(w http.ResponseWriter) (string, error) {
	token, err := c.generate()
	if err != nil {
		return "", err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     c.CookieName(),
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   c.secure,
		SameSite: http.SameSiteLaxMode,
	})
	return token, nil
}

func (c *csrfProtection) ensure(w http.ResponseWriter, r *http.Request) (string, error) {
	if cookie, err := r.Cookie(c.CookieName()); err == nil && c.valid(cookie.Value) {
		return cookie.Value, nil
	}
	return c.issue(w)
}

func (c *csrfProtection) generate() (string, error) {
	nonce := make([]byte, csrfNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(nonce)
	sig := c.sign(payload)
	return payload + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (c *csrfProtection) sign(payload string) []byte {
	mac := hmac.New(sha256.New, c.secret)
	_, _ = mac.Write([]byte("csrf:"))
	_, _ = mac.Write([]byte(payload))
	return mac.Sum(nil)
}

func (c *csrfProtection) valid(token string) bool {
	payload, encodedSig, ok := strings.Cut(token, ".")
	if !ok || payload == "" || encodedSig == "" || strings.Contains(encodedSig, ".") {
		return false
	}
	nonce, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || len(nonce) != csrfNonceBytes {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(encodedSig)
	if err != nil || len(sig) != sha256.Size {
		return false
	}
	return hmac.Equal(sig, c.sign(payload))
}

func (c *csrfProtection) validate(r *http.Request) error {
	cookie, err := r.Cookie(c.CookieName())
	if err != nil || !c.valid(cookie.Value) {
		return ErrInvalidCSRF
	}
	submitted := r.Header.Get(csrfHeader)
	if submitted == "" {
		if err := parseForm(r); err != nil {
			return ErrInvalidCSRF
		}
		submitted = r.PostForm.Get(csrfFormField)
	}
	if submitted == "" {
		return ErrInvalidCSRF
	}
	if subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(submitted)) != 1 {
		return ErrInvalidCSRF
	}
	return c.checkOrigin(r)
}

func parseForm(r *http.Request) error {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		if r.MultipartForm != nil {
			return nil
		}
		return r.ParseMultipartForm(32 << 20)
	}
	return r.ParseForm()
}

func (c *csrfProtection) checkOrigin(r *http.Request) error {
	raw := r.Header.Get("Origin")
	if raw == "" {
		raw = r.Header.Get("Referer")
	}
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ErrInvalidCSRF
	}
	if !strings.EqualFold(u.Scheme, c.base.Scheme) || !strings.EqualFold(u.Host, c.base.Host) {
		return ErrInvalidCSRF
	}
	return nil
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	default:
		return false
	}
}
