package http

import (
	"net/http"

	"github.com/dlukt/gobb/internal/auth"
)

// registerScaffoldRoutes wires the planned public, account, moderation, and
// administration paths. Their handlers return a clear not-implemented page
// until the corresponding milestone replaces them. Canonical slug path
// segments (for example /t/{id}-{slug}) are captured as one segment and
// parsed by the feature handlers.
func (h *handler) registerScaffoldRoutes() {
	public := []string{
		"GET /c/{idSlug}",
		"GET /f/{idSlug}",
		"GET /t/{idSlug}",
		"GET /p/{id}",
		"GET /new-topic",
		"GET /search",
		"GET /members",
		"GET /u/{idUsername}",
		"GET /attachments/{id}",
		"GET /avatars/{userID}",
		"GET /bookmarks",
		"GET /subscriptions",
	}
	for _, pattern := range public {
		h.mux.HandleFunc(pattern, h.notImplemented(pattern))
	}

	account := []string{
		"GET /register",
		"POST /register",
		"GET /login",
		"POST /login",
		"POST /logout",
		"GET /verify-email",
		"POST /verify-email",
		"GET /resend-verification",
		"POST /resend-verification",
		"GET /forgot-password",
		"POST /forgot-password",
		"GET /reset-password",
		"POST /reset-password",
		"GET /settings/profile",
		"POST /settings/profile",
		"GET /settings/account",
		"POST /settings/account",
		"GET /settings/password",
		"POST /settings/password",
		"GET /settings/notifications",
		"POST /settings/sessions/revoke-all",
		"GET /notifications",
		"POST /notifications/{id}/read",
		"POST /notifications/read-all",
		"GET /messages",
		"GET /messages/new",
		"POST /messages/new",
		"GET /messages/{id}",
		"POST /messages/{id}/replies",
		"POST /f/{id}/topics",
		"POST /t/{id}/replies",
		"GET /posts/{id}/edit",
		"POST /posts/{id}/edit",
		"POST /posts/{id}/delete",
		"POST /posts/{id}/report",
		"POST /markdown/preview",
		"POST /topics/{id}/bookmark",
		"POST /topics/{id}/subscribe",
		"POST /forums/{id}/mark-read",
	}
	for _, pattern := range account {
		h.mux.HandleFunc(pattern, h.notImplemented(pattern))
	}

	moderation := []string{
		"GET /mod/reports",
		"POST /mod/reports/{id}/resolve",
		"POST /mod/topics/{id}/{action}",
		"POST /mod/posts/{id}/{action}",
	}
	for _, pattern := range moderation {
		h.mux.HandleFunc(pattern, h.notImplemented(pattern))
	}

	for _, pattern := range []string{
		"GET /admin",
		"GET /admin/{rest...}",
		"POST /admin",
		"POST /admin/{rest...}",
	} {
		h.mux.HandleFunc(pattern, h.adminStub(pattern))
	}
}

func (h *handler) notImplemented(string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.renderStatus(w, r, http.StatusNotImplemented, "Not implemented yet", "This section is planned but has not been built yet.")
	}
}

func (h *handler) adminStub(string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !auth.ViewerFromContext(r.Context()).IsAdmin() {
			h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
			return
		}
		h.renderStatus(w, r, http.StatusNotImplemented, "Not implemented yet", "This section is planned but has not been built yet.")
	}
}
