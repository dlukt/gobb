package http

import (
	"errors"
	"net/http"

	adminpkg "github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/store"
)

func (h *handler) requireAdminBoardService(w http.ResponseWriter, r *http.Request) bool {
	if h.adminBoard != nil {
		return true
	}
	h.logger.Error("admin board service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func (h *handler) renderAdminBoardError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, adminpkg.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Administrator access required", "You do not have permission to access the administration area.")
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, adminpkg.ErrCategoryNotEmpty):
		h.renderStatus(w, r, http.StatusConflict, "Category is not empty", "Move or delete all forums in this category before deleting it.")
	case errors.Is(err, adminpkg.ErrForumNotEmpty):
		h.renderStatus(w, r, http.StatusConflict, "Forum is not empty", "Forums with subforums or retained topics (including soft-deleted or merged topics) cannot be deleted.")
	case errors.Is(err, adminpkg.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid request", err.Error())
	default:
		h.logger.Error("admin board action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}
