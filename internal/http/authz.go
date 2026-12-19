package http

import (
	"errors"
	"net/http"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
)

// requireVisibleCategory resolves a category visible to the request viewer,
// rendering a 404 page when it is missing or hidden.
func (h *handler) requireVisibleCategory(w http.ResponseWriter, r *http.Request, id int64) (store.Category, bool) {
	if !h.requireBoardService(w, r) {
		return store.Category{}, false
	}
	category, err := h.forums.GetCategory(r.Context(), auth.ViewerFromContext(r.Context()), id)
	if err != nil {
		h.renderLookupError(w, r, err)
		return store.Category{}, false
	}
	return category, true
}

// requireVisibleForum resolves a forum visible to the request viewer,
// rendering a 404 page when it is missing or hidden.
func (h *handler) requireVisibleForum(w http.ResponseWriter, r *http.Request, id int64) (store.Forum, bool) {
	if !h.requireBoardService(w, r) {
		return store.Forum{}, false
	}
	board, err := h.forums.GetForum(r.Context(), auth.ViewerFromContext(r.Context()), id)
	if err != nil {
		h.renderLookupError(w, r, err)
		return store.Forum{}, false
	}
	return board, true
}

// requireVisibleTopic resolves a topic visible to the request viewer,
// rendering a 404 page when it is missing or hidden.
func (h *handler) requireVisibleTopic(w http.ResponseWriter, r *http.Request, id int64) (store.Topic, bool) {
	if !h.requireBoardService(w, r) {
		return store.Topic{}, false
	}
	topic, err := h.forums.GetTopic(r.Context(), auth.ViewerFromContext(r.Context()), id)
	if err != nil {
		h.renderLookupError(w, r, err)
		return store.Topic{}, false
	}
	return topic, true
}

// requireVisiblePost resolves a post visible to the request viewer, rendering
// a 404 page when it is missing or hidden.
func (h *handler) requireVisiblePost(w http.ResponseWriter, r *http.Request, id int64) (store.Post, bool) {
	if !h.requireBoardService(w, r) {
		return store.Post{}, false
	}
	post, err := h.forums.GetPost(r.Context(), auth.ViewerFromContext(r.Context()), id)
	if err != nil {
		h.renderLookupError(w, r, err)
		return store.Post{}, false
	}
	return post, true
}

// requireForumPermission checks a forum-scoped permission for the request
// viewer. Hidden or missing forums produce a 404; an insufficient permission on
// a visible forum produces a 403.
func (h *handler) requireForumPermission(w http.ResponseWriter, r *http.Request, forumID int64, permission forum.Permission) (store.Forum, bool) {
	board, ok := h.requireVisibleForum(w, r, forumID)
	if !ok {
		return store.Forum{}, false
	}
	viewer := auth.ViewerFromContext(r.Context())
	if err := h.forums.Authorizer().Require(r.Context(), viewer, forumID, permission); err != nil {
		if errors.Is(err, forum.ErrForbidden) {
			h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to perform that action.")
			return store.Forum{}, false
		}
		h.renderLookupError(w, r, err)
		return store.Forum{}, false
	}
	return board, true
}

// requireWriteAccess enforces authentication and the active email-verification
// policy for actions that create content, upload media, report content, or use
// private messages.
func (h *handler) requireWriteAccess(w http.ResponseWriter, r *http.Request) bool {
	viewer := auth.ViewerFromContext(r.Context())
	if !viewer.IsAuthenticated() {
		h.renderStatus(w, r, http.StatusForbidden, "Sign in required", "You must sign in before you can perform that action.")
		return false
	}
	if !viewer.CanWrite() {
		h.renderStatus(w, r, http.StatusForbidden, "Verify your email address", "Verify your email address before you can perform that action.")
		return false
	}
	if h.store != nil {
		banned, err := h.store.HasActiveBan(r.Context(), store.BanCheck{
			UserID: string(viewer.User.ID),
			Email:  viewer.User.Email,
			IP:     h.clientIP(r),
		}, time.Now().UTC())
		if err != nil {
			h.logger.Error("ban check failed", "method", r.Method, "path", r.URL.Path, "error", err)
			h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
			return false
		}
		if banned {
			h.renderStatus(w, r, http.StatusForbidden, "Account banned", "Your account or network is banned from posting.")
			return false
		}
	}
	return true
}

func (h *handler) requireBoardService(w http.ResponseWriter, r *http.Request) bool {
	if h.forums != nil {
		return true
	}
	h.logger.Error("board service is not configured", "method", r.Method, "path", r.URL.Path)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	return false
}

func (h *handler) renderLookupError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	h.logger.Error("load board resource failed", "method", r.Method, "path", r.URL.Path, "error", err)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
}
