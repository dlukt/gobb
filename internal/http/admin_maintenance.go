package http

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

func (h *handler) registerAdminMaintenanceRoutes() {
	h.mux.HandleFunc("GET /admin/maintenance", h.requireAdmin(h.adminMaintenancePage))
	h.mux.HandleFunc("POST /admin/maintenance/counters/recount", h.requireAdmin(h.adminMaintenanceRecountCounters))
	h.mux.HandleFunc("POST /admin/maintenance/search/rebuild", h.requireAdmin(h.adminMaintenanceRebuildSearch))
	h.mux.HandleFunc("POST /admin/maintenance/uploads/cleanup", h.requireAdmin(h.adminMaintenanceCleanupUploads))
}

func (h *handler) requireAdminMaintenanceService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminMaintenance != nil {
		return true
	}
	h.logger.Error("admin maintenance service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func (h *handler) renderAdminMaintenanceError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	default:
		h.logger.Error("admin maintenance action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func (h *handler) adminMaintenancePage(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminMaintenanceService(w, r) {
		return
	}
	h.renderAdminPage(w, r, http.StatusOK, "Maintenance", "Run counter recounts, search reindexing, and upload cleanup.", "/admin/maintenance", func(page layouts.Page) templ.Component {
		return pages.AdminMaintenance(pages.AdminMaintenanceData{Page: page})
	})
}

func (h *handler) adminMaintenanceRebuildSearch(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminMaintenanceService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	indexed, err := h.adminMaintenance.RebuildSearchIndex(r.Context(), viewer)
	if err != nil {
		h.renderAdminMaintenanceError(w, r, "maintenance_rebuild_search", err)
		return
	}
	noun := "posts"
	if indexed == 1 {
		noun = "post"
	}
	h.redirectWithFlash(w, r, "/admin/maintenance", "success", "Search index rebuilt for "+strconv.FormatInt(indexed, 10)+" "+noun+".")
}

func maintenanceCount(n int64, singular, plural string) string {
	text := strconv.FormatInt(n, 10)
	if n == 1 {
		return text + " " + singular
	}
	return text + " " + plural
}

func (h *handler) adminMaintenanceRecountCounters(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminMaintenanceService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	result, err := h.adminMaintenance.RecountCounters(r.Context(), viewer)
	if err != nil {
		h.renderAdminMaintenanceError(w, r, "maintenance_recount_counters", err)
		return
	}
	message := "Counters recounted for " +
		maintenanceCount(result.Forums, "forum", "forums") + ", " +
		maintenanceCount(result.Topics, "topic", "topics") + ", and " +
		maintenanceCount(result.Users, "user", "users") + "."
	h.redirectWithFlash(w, r, "/admin/maintenance", "success", message)
}

func (h *handler) adminMaintenanceCleanupUploads(w http.ResponseWriter, r *http.Request) {
	if !h.requireAdminMaintenanceService(w, r) {
		return
	}
	if !h.parseAdminForm(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	removed, err := h.adminMaintenance.CleanupOrphanUploads(r.Context(), viewer)
	if err != nil {
		h.renderAdminMaintenanceError(w, r, "maintenance_cleanup_uploads", err)
		return
	}
	noun := "uploads"
	if removed == 1 {
		noun = "upload"
	}
	h.redirectWithFlash(w, r, "/admin/maintenance", "success", "Cleaned up "+strconv.FormatInt(removed, 10)+" orphan "+noun+".")
}
