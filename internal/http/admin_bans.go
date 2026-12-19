package http

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

func (h *handler) registerAdminBanRoutes() {
	h.mux.HandleFunc("GET /admin/bans", h.requireAdmin(h.adminBansList))
	h.mux.HandleFunc("POST /admin/bans", h.requireAdmin(h.adminBanCreate))
	h.mux.HandleFunc("POST /admin/bans/{id}/revoke", h.requireAdmin(h.adminBanRevoke))
}

func (h *handler) requireAdminBanService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminBans != nil {
		return true
	}
	h.logger.Error("admin ban service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func (h *handler) renderAdminBanError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, adminpkg.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", err.Error())
	default:
		h.logger.Error("admin ban action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func adminBanValuesFromRequest(r *http.Request) pages.AdminBanValues {
	return pages.AdminBanValues{
		User:      r.PostFormValue("user"),
		Email:     r.PostFormValue("email"),
		IP:        r.PostFormValue("ip"),
		Reason:    r.PostFormValue("reason"),
		ExpiresAt: strings.TrimSpace(r.PostFormValue("expires_at")),
	}
}

func adminBanFormErrors(err error) (pages.AdminBanErrors, bool) {
	var validation *adminpkg.ValidationError
	if !errors.As(err, &validation) {
		if errors.Is(err, adminpkg.ErrValidation) {
			return pages.AdminBanErrors{}, true
		}
		return pages.AdminBanErrors{}, false
	}
	var errs pages.AdminBanErrors
	switch validation.Field {
	case "target":
		errs.Target = validation.Message
	case "user":
		errs.User = validation.Message
	case "email":
		errs.Email = validation.Message
	case "ip":
		errs.IP = validation.Message
	case "reason":
		errs.Reason = validation.Message
	case "expires_at":
		errs.ExpiresAt = validation.Message
	default:
		errs.Target = validation.Message
	}
	return errs, true
}

func (h *handler) adminBansList(w http.ResponseWriter, r *http.Request) {
	h.renderAdminBans(w, r, http.StatusOK, pages.AdminBanValues{}, pages.AdminBanErrors{}, "")
}

func (h *handler) renderAdminBans(w http.ResponseWriter, r *http.Request, status int, values pages.AdminBanValues, errs pages.AdminBanErrors, formError string) {
	if !h.requireAdminBanService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	bans, err := h.adminBans.ListBans(r.Context(), viewer)
	if err != nil {
		h.renderAdminBanError(w, r, "admin_bans", err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderAdminBanError(w, r, "admin_bans", err)
		return
	}
	ids := make([]string, 0, len(bans)*3)
	for _, ban := range bans {
		if ban.UserID != nil {
			ids = append(ids, *ban.UserID)
		}
		if ban.CreatedBy != "" {
			ids = append(ids, ban.CreatedBy)
		}
		if ban.RevokedBy != nil {
			ids = append(ids, *ban.RevokedBy)
		}
	}
	usernames, err := h.store.LookupUsernames(r.Context(), ids)
	if err != nil {
		h.renderAdminBanError(w, r, "admin_bans", err)
		return
	}
	now := time.Now().UTC()
	rows := make([]pages.AdminBanRow, 0, len(bans))
	for _, ban := range bans {
		active := ban.RevokedAt == nil && (ban.ExpiresAt == nil || ban.ExpiresAt.After(now))
		statusText := "Active"
		if ban.RevokedAt != nil {
			statusText = "Revoked"
		} else if ban.ExpiresAt != nil && !ban.ExpiresAt.After(now) {
			statusText = "Expired"
		}
		targets := make([]string, 0, 3)
		if ban.UserID != nil {
			label := *ban.UserID
			if username := usernames[*ban.UserID]; username != "" {
				label = "@" + username
			}
			targets = append(targets, label)
		}
		if ban.Email != nil && *ban.Email != "" {
			targets = append(targets, *ban.Email)
		}
		if ban.IP != nil && *ban.IP != "" {
			targets = append(targets, *ban.IP)
		}
		targetLabel := strings.Join(targets, " · ")
		if targetLabel == "" {
			targetLabel = "Unknown target"
		}
		createdBy := ban.CreatedBy
		if username := usernames[ban.CreatedBy]; username != "" {
			createdBy = "@" + username
		}
		revokedBy := ""
		if ban.RevokedBy != nil {
			revokedBy = *ban.RevokedBy
			if username := usernames[*ban.RevokedBy]; username != "" {
				revokedBy = "@" + username
			}
		}
		rows = append(rows, pages.AdminBanRow{
			ID:           ban.ID,
			TargetLabel:  targetLabel,
			Reason:       ban.Reason,
			Status:       statusText,
			IsActive:     active,
			CreatedAt:    formatter.TimeValue(ban.CreatedAt),
			CreatedBy:    createdBy,
			ExpiresAt:    formatBanExpiry(ban.ExpiresAt),
			RevokedAt:    formatter.Time(ban.RevokedAt),
			RevokedBy:    revokedBy,
			RevokeAction: fmt.Sprintf("/admin/bans/%d/revoke", ban.ID),
		})
	}
	h.renderAdminPage(w, r, status, "Bans", "Review and manage user, email, and IP bans.", "/admin/bans", func(page layouts.Page) templ.Component {
		return pages.AdminBans(pages.AdminBansData{
			Page:   page,
			Bans:   rows,
			Values: values,
			Errors: errs,
			Error:  formError,
		})
	})
}

func formatBanExpiry(expires *time.Time) string {
	if expires == nil {
		return ""
	}
	return expires.UTC().Format("2006-01-02 15:04 UTC")
}

func (h *handler) adminBanCreate(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminBanService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	values := adminBanValuesFromRequest(r)
	errs := pages.AdminBanErrors{}
	expires, err := parseBanExpiry(values.ExpiresAt)
	if err != nil {
		errs.ExpiresAt = "Enter a valid expiry date in the future, or leave it blank."
		h.renderAdminBans(w, r, http.StatusBadRequest, values, errs, "")
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if _, err := h.adminBans.CreateBan(r.Context(), viewer, adminpkg.BanInput{
		User:      values.User,
		Email:     values.Email,
		IP:        values.IP,
		Reason:    values.Reason,
		ExpiresAt: expires,
	}); err != nil {
		if mapped, ok := adminBanFormErrors(err); ok {
			h.renderAdminBans(w, r, http.StatusBadRequest, values, mapped, "")
			return
		}
		h.renderAdminBanError(w, r, "admin_ban_create", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/bans", "success", "Ban created.")
}

func (h *handler) adminBanRevoke(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireAdminBanService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	if _, err := h.adminBans.RevokeBan(r.Context(), viewer, id); err != nil {
		h.renderAdminBanError(w, r, "admin_ban_revoke", err)
		return
	}
	h.redirectWithFlash(w, r, "/admin/bans", "success", "Ban revoked.")
}
