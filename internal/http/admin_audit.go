package http

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

func (h *handler) registerAdminAuditRoutes() {
	h.mux.HandleFunc("GET /admin/audit", h.requireAdmin(h.adminAuditPage))
}

func (h *handler) requireAdminAuditService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminAudit != nil {
		return true
	}
	h.logger.Error("admin audit service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func prettyAuditMetadata(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "{}"
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(raw), "", "  "); err != nil {
		return raw
	}
	return buf.String()
}

func (h *handler) renderAdminAuditError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	case errors.Is(err, adminpkg.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The requested page is too large.")
	default:
		h.logger.Error("admin audit action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func (h *handler) adminAuditPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminAuditService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	query := r.URL.Query()
	filter := adminpkg.AuditListFilter{
		Actor:      strings.TrimSpace(query.Get("actor")),
		Action:     strings.TrimSpace(query.Get("action")),
		TargetType: strings.TrimSpace(query.Get("target_type")),
		TargetID:   strings.TrimSpace(query.Get("target_id")),
		Page:       parsePageNumber(query.Get("page")),
		PerPage:    adminpkg.DefaultAuditPerPage,
	}
	page, err := h.adminAudit.ListAudit(r.Context(), viewer, filter)
	if err != nil {
		h.renderAdminAuditError(w, r, "admin_audit", err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderAdminAuditError(w, r, "admin_audit", err)
		return
	}
	actorIDs := make([]string, 0, len(page.Entries))
	for _, entry := range page.Entries {
		if entry.ActorUserID != "" {
			actorIDs = append(actorIDs, entry.ActorUserID)
		}
	}
	usernames, err := h.store.LookupUsernames(r.Context(), actorIDs)
	if err != nil {
		h.renderAdminAuditError(w, r, "admin_audit", err)
		return
	}
	rows := make([]pages.AdminAuditRow, 0, len(page.Entries))
	for _, entry := range page.Entries {
		actorName := usernames[entry.ActorUserID]
		if actorName == "" {
			actorName = entry.ActorUserID
		}
		if actorName == "" {
			actorName = "Unknown actor"
		}
		actorHref := ""
		if entry.ActorUserID != "" {
			actorHref = "/admin/users/" + url.PathEscape(entry.ActorUserID)
		}
		forumID := ""
		if entry.ForumID != nil {
			forumID = strconv.FormatInt(*entry.ForumID, 10)
		}
		rows = append(rows, pages.AdminAuditRow{
			ID:         entry.ID,
			CreatedAt:  formatter.TimeValue(entry.CreatedAt),
			ActorName:  actorName,
			ActorID:    entry.ActorUserID,
			ActorHref:  actorHref,
			Action:     entry.Action,
			TargetType: entry.TargetType,
			TargetID:   entry.TargetID,
			ForumID:    forumID,
			Metadata:   prettyAuditMetadata(entry.Metadata),
		})
	}
	filterQuery := url.Values{}
	if filter.Actor != "" {
		filterQuery.Set("actor", filter.Actor)
	}
	if filter.Action != "" {
		filterQuery.Set("action", filter.Action)
	}
	if filter.TargetType != "" {
		filterQuery.Set("target_type", filter.TargetType)
	}
	if filter.TargetID != "" {
		filterQuery.Set("target_id", filter.TargetID)
	}
	data := pages.AdminAuditData{
		Actor:      filter.Actor,
		Action:     filter.Action,
		TargetType: filter.TargetType,
		TargetID:   filter.TargetID,
		Entries:    rows,
		Total:      page.Total,
		Pagination: paginationDataWithQuery("/admin/audit", filterQuery, page.Page, page.TotalPages),
		ClearHref:  "/admin/audit",
	}
	h.renderAdminPage(w, r, http.StatusOK, "Audit log", "Inspect administrative and moderation audit entries.", "/admin/audit", func(layoutPage layouts.Page) templ.Component {
		data.Page = layoutPage
		return pages.AdminAudit(data)
	})
}
