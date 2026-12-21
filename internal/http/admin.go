package http

import (
	"mime"
	"net/http"
	"strings"

	"github.com/a-h/templ"
	adminpkg "github.com/dlukt/gobb/internal/admin"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const maxAdminFormBytes = 2 << 20

func (h *handler) parseAdminForm(w http.ResponseWriter, r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAdminFormBytes)
	if err := r.ParseForm(); err != nil {
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", "The submitted form could not be parsed.")
		return false
	}
	return true
}

func (h *handler) registerAdminRoutes() {
	h.mux.HandleFunc("GET /admin", h.requireAdmin(h.adminDashboard))
	h.registerAdminCategoryRoutes()
	h.registerAdminForumRoutes()
	h.registerAdminGroupRoutes()
	h.registerAdminUserRoutes()
	h.registerAdminRankRoutes()
	h.registerAdminBanRoutes()
	h.registerAdminReportRoutes()
	h.registerAdminAuditRoutes()
	h.registerAdminSettingsRoutes()
	h.registerAdminMaintenanceRoutes()
	for _, section := range layouts.AdminSections {
		switch section.Key {
		case "categories", "forums", "groups", "users", "ranks", "bans", "reports", "audit", "settings", "maintenance":
			continue
		}
		h.mux.HandleFunc("GET "+section.Href, h.requireAdmin(h.adminSectionPlaceholder(section)))
	}
	// Guard arbitrary /admin descendants so non-admins do not learn which
	// routes exist. Section-specific routes added by later tasks take
	// precedence over these protected fallbacks.
	h.mux.HandleFunc("GET /admin/{rest...}", h.requireAdmin(h.adminNotFound))
	h.mux.HandleFunc("POST /admin", h.requireAdmin(h.adminNotFound))
	h.mux.HandleFunc("POST /admin/{rest...}", h.requireAdmin(h.adminActionPlaceholder))
}

// requireAdmin enforces the administrator auth role before any admin handler
// runs. Anonymous and non-admin viewers receive the same 403 response.
func (h *handler) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := adminpkg.RequireAdmin(appauth.ViewerFromContext(r.Context())); err != nil {
			h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
			return
		}
		next(w, r)
	}
}

func (h *handler) renderAdminPage(w http.ResponseWriter, r *http.Request, status int, heading, description, canonical string, build func(layouts.Page) templ.Component) {
	w.Header().Set("Cache-Control", accountPageCacheControl)
	h.renderPage(w, r, status, heading, description, canonical, build)
}

func (h *handler) adminDashboard(w http.ResponseWriter, r *http.Request) {
	viewer := appauth.ViewerFromContext(r.Context())
	adminName := ""
	if viewer.IsAuthenticated() {
		adminName = viewer.User.Username
	}
	h.renderAdminPage(w, r, http.StatusOK, "Administration", "Manage board structure, members, permissions, and site settings.", "/admin", func(page layouts.Page) templ.Component {
		return pages.AdminDashboard(pages.AdminDashboardData{
			Page:      page,
			AdminName: adminName,
		})
	})
}

func (h *handler) adminSectionPlaceholder(section layouts.AdminSection) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.renderAdminSectionPlaceholder(w, r, section, http.StatusNotImplemented)
	}
}

func (h *handler) renderAdminSectionPlaceholder(w http.ResponseWriter, r *http.Request, section layouts.AdminSection, status int) {
	h.renderAdminPage(w, r, status, section.Label, section.Description, section.Href, func(page layouts.Page) templ.Component {
		return pages.AdminSectionPlaceholder(pages.AdminSectionPlaceholderData{
			Page:    page,
			Section: section,
		})
	})
}

func (h *handler) adminActionPlaceholder(w http.ResponseWriter, r *http.Request) {
	for _, section := range layouts.AdminSections {
		switch section.Key {
		case "categories", "forums", "groups", "users", "ranks", "bans", "reports", "audit", "settings", "maintenance":
			continue
		}
		if r.URL.Path == section.Href || strings.HasPrefix(r.URL.Path, section.Href+"/") {
			h.renderAdminSectionPlaceholder(w, r, section, http.StatusNotImplemented)
			return
		}
	}
	h.adminNotFound(w, r)
}

func (h *handler) adminNotFound(w http.ResponseWriter, r *http.Request) {
	h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
}
