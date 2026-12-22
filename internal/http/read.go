package http

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
)

const (
	guestViewCookieName = "gobb_guest"
	guestViewIDBytes    = 16
)

func (h *handler) registerReadRoutes() {
	h.mux.HandleFunc("POST /forums/{id}/mark-read", h.markForumRead)
	h.mux.HandleFunc("POST /forums/mark-all-read", h.markAllRead)
}

func (h *handler) requireReadStateViewer(w http.ResponseWriter, r *http.Request) (*appauth.Viewer, bool) {
	viewer := appauth.ViewerFromContext(r.Context())
	if !viewer.IsAuthenticated() {
		h.renderStatus(w, r, http.StatusForbidden, "Sign in required", "You must sign in before you can perform that action.")
		return nil, false
	}
	return viewer, true
}

func (h *handler) markForumRead(w http.ResponseWriter, r *http.Request) {
	forumID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	viewer, ok := h.requireReadStateViewer(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	board, err := h.forums.GetForum(r.Context(), viewer, forumID)
	if err != nil {
		h.renderLookupError(w, r, err)
		return
	}
	if err := h.forums.MarkForumRead(r.Context(), viewer, board.ID, time.Now().UTC()); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		case errors.Is(err, forum.ErrForbidden):
			h.renderStatus(w, r, http.StatusForbidden, "Sign in required", "You must sign in before you can perform that action.")
		default:
			h.renderBoardError(w, r, err)
		}
		return
	}
	h.redirectWithFlash(w, r, forumHref(board), "success", "Forum marked as read.")
}

func (h *handler) markAllRead(w http.ResponseWriter, r *http.Request) {
	viewer, ok := h.requireReadStateViewer(w, r)
	if !ok {
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	if err := h.forums.MarkAllRead(r.Context(), viewer, time.Now().UTC()); err != nil {
		if errors.Is(err, forum.ErrForbidden) {
			h.renderStatus(w, r, http.StatusForbidden, "Sign in required", "You must sign in before you can perform that action.")
			return
		}
		h.renderBoardError(w, r, err)
		return
	}
	h.redirectWithFlash(w, r, "/", "success", "All forums marked as read.")
}

func (h *handler) recordTopicView(w http.ResponseWriter, r *http.Request, viewer *appauth.Viewer, result forum.TopicViewPage, now time.Time) {
	if result.Topic.DeletedAt != nil || result.Topic.MergedIntoTopicID != nil {
		return
	}
	if _, err := h.forums.RecordTopicView(r.Context(), h.topicViewKey(w, r, viewer), result.Topic.ID, now); err != nil && !errors.Is(err, store.ErrNotFound) {
		h.logger.Warn("record topic view failed", "topic_id", result.Topic.ID, "error", err)
	}
	if !viewer.IsAuthenticated() {
		return
	}
	var postID, postNumber *int64
	if len(result.Posts) > 0 {
		last := result.Posts[len(result.Posts)-1].Post
		postID, postNumber = &last.ID, &last.PostNumber
	}
	// Mark only activity that was actually part of this page: the last visible
	// post on a partial page, or the topic's snapshot activity on its last
	// page. A reply committed after this page was loaded therefore stays unread.
	readAt := topicReadMark(result)
	if err := h.forums.MarkTopicRead(r.Context(), viewer, result.Topic.ID, postID, postNumber, readAt); err != nil && !errors.Is(err, store.ErrNotFound) {
		h.logger.Warn("mark topic read failed", "topic_id", result.Topic.ID, "error", err)
	}
}

// topicReadMark bounds a read mark to activity observed in result. The topic
// snapshot is used on the last page (or for empty topics), while earlier pages
// use only the last displayed post so later pages remain unread.
func topicReadMark(result forum.TopicViewPage) time.Time {
	mark := result.Topic.CreatedAt
	if result.Topic.LastPostAt != nil && result.Topic.LastPostAt.After(mark) {
		mark = *result.Topic.LastPostAt
	}
	if result.Page < result.TotalPages && len(result.Posts) > 0 {
		mark = result.Posts[len(result.Posts)-1].Post.CreatedAt
	}
	return mark.UTC()
}

func (h *handler) guestViewCookieName() string {
	if h != nil && h.base != nil && strings.EqualFold(h.base.Scheme, "https") {
		return "__Host-" + guestViewCookieName
	}
	return guestViewCookieName
}

func (h *handler) topicViewKey(w http.ResponseWriter, r *http.Request, viewer *appauth.Viewer) string {
	if viewer.IsAuthenticated() {
		return "user:" + string(viewer.User.ID)
	}
	name := h.guestViewCookieName()
	if cookie, err := r.Cookie(name); err == nil && validGuestViewID(cookie.Value) {
		return "guest:" + cookie.Value
	}
	id := make([]byte, guestViewIDBytes)
	if _, err := rand.Read(id); err == nil {
		value := hex.EncodeToString(id)
		secure := h.base != nil && strings.EqualFold(h.base.Scheme, "https")
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    value,
			Path:     "/",
			HttpOnly: true,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
		})
		return "guest:" + value
	}
	// Fallback if the system random source is unavailable.
	sum := sha256.Sum256([]byte(h.clientIP(r) + "\x00" + r.UserAgent()))
	return "guest:" + hex.EncodeToString(sum[:guestViewIDBytes])
}

func validGuestViewID(value string) bool {
	if len(value) != guestViewIDBytes*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
