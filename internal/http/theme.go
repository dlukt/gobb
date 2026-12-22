package http

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	themeCookieBaseName = "gobb_theme"
	themeCookieMaxAge   = 365 * 24 * 60 * 60
)

func normalizeTheme(raw string) (string, bool) {
	switch strings.TrimSpace(raw) {
	case "system":
		return "system", true
	case "light":
		return "light", true
	case "dark":
		return "dark", true
	default:
		return "", false
	}
}

func (h *handler) themeCookieName() string {
	if h != nil && h.base != nil && strings.EqualFold(h.base.Scheme, "https") {
		return "__Host-" + themeCookieBaseName
	}
	return themeCookieBaseName
}

func (h *handler) cookieTheme(r *http.Request) (string, bool) {
	if r == nil {
		return "", false
	}
	cookie, err := r.Cookie(h.themeCookieName())
	if err != nil {
		return "", false
	}
	return normalizeTheme(cookie.Value)
}

// requestTheme returns the theme selected by the guest cookie, defaulting to
// the system preference. Authenticated pages apply the stored user setting on
// top of this in basePage.
func (h *handler) requestTheme(r *http.Request) string {
	if theme, ok := h.cookieTheme(r); ok {
		return theme
	}
	return "system"
}

func (h *handler) setThemeCookie(w http.ResponseWriter, theme string) {
	if normalized, ok := normalizeTheme(theme); ok {
		theme = normalized
	} else {
		theme = "system"
	}
	secure := h != nil && h.base != nil && strings.EqualFold(h.base.Scheme, "https")
	http.SetCookie(w, &http.Cookie{
		Name:     h.themeCookieName(),
		Value:    theme,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   themeCookieMaxAge,
		Expires:  time.Now().Add(themeCookieMaxAge * time.Second).UTC(),
	})
}

func (h *handler) updateUserTheme(ctx context.Context, userID, theme string) error {
	if h.store == nil {
		return nil
	}
	normalized, ok := normalizeTheme(theme)
	if !ok {
		return errors.New("invalid theme")
	}
	return h.store.WithTx(ctx, func(tx store.Store) error {
		settings, err := tx.EnsureUserSettings(ctx, userID)
		if err != nil {
			return err
		}
		settings.Theme = normalized
		settings.UpdatedAt = time.Now().UTC()
		_, err = tx.UpdateUserSettings(ctx, settings)
		return err
	})
}

func (h *handler) syncThemeCookieFromStore(w http.ResponseWriter, r *http.Request, userID string) {
	if h.store == nil || userID == "" {
		return
	}
	settings, err := h.store.GetUserSettings(r.Context(), userID)
	if err != nil {
		return
	}
	if theme, ok := normalizeTheme(settings.Theme); ok {
		h.setThemeCookie(w, theme)
	}
}

func (h *handler) resolvePageTheme(r *http.Request, viewer *appauth.Viewer) (string, error) {
	theme := h.requestTheme(r)
	if h.store == nil || !viewer.IsAuthenticated() {
		return theme, nil
	}
	settings, err := h.store.GetUserSettings(r.Context(), string(viewer.User.ID))
	switch {
	case err == nil:
		if normalized, ok := normalizeTheme(settings.Theme); ok {
			theme = normalized
		}
	case errors.Is(err, store.ErrNotFound):
	default:
		return "", err
	}
	return theme, nil
}

func (h *handler) themeSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid theme", "Choose system, light, or dark.")
		return
	}
	theme, ok := normalizeTheme(r.PostFormValue("theme"))
	if !ok {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid theme", "Choose system, light, or dark.")
		return
	}
	if viewer := appauth.ViewerFromContext(r.Context()); viewer.IsAuthenticated() {
		if err := h.updateUserTheme(r.Context(), string(viewer.User.ID), theme); err != nil {
			h.renderAccountInternalError(w, r, "theme", err)
			return
		}
	}
	h.setThemeCookie(w, theme)
	next := safeNext(r.PostFormValue("return_path"))
	if next == "" {
		next = "/"
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}
