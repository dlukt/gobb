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
	h.mux.HandleFunc("POST /admin/maintenance/search/rebuild", h.requireAdmin(h.adminMaintenanceRebuildSearch))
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
