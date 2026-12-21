package http

import (
	"net/http"
)

// registerScaffoldRoutes wires the planned public, account, moderation, and
// administration paths. Their handlers return a clear not-implemented page
// until the corresponding milestone replaces them. Canonical slug path
// segments (for example /t/{id}-{slug}) are captured as one segment and
// parsed by the feature handlers.
func (h *handler) registerScaffoldRoutes() {
	public := []string{
		"GET /search",
		"GET /members",
		"GET /attachments/{id}",
		"GET /avatars/{userID}",
	}
	for _, pattern := range public {
		h.mux.HandleFunc(pattern, h.notImplemented(pattern))
	}

}

func (h *handler) requireWriteAccessHandler(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.requireWriteAccess(w, r) {
			return
		}
		next(w, r)
	}
}

func (h *handler) notImplemented(string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.renderStatus(w, r, http.StatusNotImplemented, "Not implemented yet", "This section is planned but has not been built yet.")
	}
}
