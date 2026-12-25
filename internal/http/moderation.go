package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/pages"
)

func (h *handler) registerModerationRoutes() {
	h.mux.HandleFunc("POST /mod/topics/{id}/pin", h.requireWriteAccessHandler(h.modTopicPin))
	h.mux.HandleFunc("POST /mod/topics/{id}/unpin", h.requireWriteAccessHandler(h.modTopicUnpin))
	h.mux.HandleFunc("POST /mod/topics/{id}/lock", h.requireWriteAccessHandler(h.modTopicLock))
	h.mux.HandleFunc("POST /mod/topics/{id}/unlock", h.requireWriteAccessHandler(h.modTopicUnlock))
	h.mux.HandleFunc("POST /mod/topics/{id}/move", h.requireWriteAccessHandler(h.modTopicMove))
	h.mux.HandleFunc("POST /mod/topics/{id}/delete", h.requireWriteAccessHandler(h.modTopicDelete))
	h.mux.HandleFunc("POST /mod/topics/{id}/restore", h.requireWriteAccessHandler(h.modTopicRestore))
	h.mux.HandleFunc("GET /mod/topics/{id}/split", h.requireWriteAccessHandler(h.modTopicSplitPicker))
	h.mux.HandleFunc("POST /mod/topics/{id}/split", h.requireWriteAccessHandler(h.modTopicSplit))
	h.mux.HandleFunc("GET /mod/topics/{id}/merge", h.requireWriteAccessHandler(h.modTopicMergePicker))
	h.mux.HandleFunc("POST /mod/topics/{id}/merge", h.requireWriteAccessHandler(h.modTopicMerge))
	h.mux.HandleFunc("POST /mod/posts/{id}/delete", h.requireWriteAccessHandler(h.modPostDelete))
	h.mux.HandleFunc("POST /mod/posts/{id}/restore", h.requireWriteAccessHandler(h.modPostRestore))
}

func parseModerationForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxWriteFormBytes)
	if err := r.ParseForm(); err != nil {
		return false
	}
	return true
}

func parseOptionalFormBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "on", "yes":
		return true, true
	case "0", "false", "off", "no":
		return false, true
	default:
		return false, false
	}
}

func (h *handler) parseModerationTopicID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.notFound(r, w)
		return 0, false
	}
	return id, true
}

// notFound is a small helper to keep moderation handlers concise.
func (h *handler) notFound(r *http.Request, w http.ResponseWriter) {
	h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
}

func (h *handler) modTopicPin(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "pin_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	var (
		topic store.Topic
		err   error
	)
	raw := strings.TrimSpace(r.PostFormValue("pinned"))
	if raw == "" {
		topic, err = h.forums.ToggleTopicPinned(r.Context(), viewer, id)
	} else {
		value, valid := parseOptionalFormBool(raw)
		if !valid {
			h.renderModerationError(w, r, "pin_topic", &forum.ValidationError{Field: "pinned", Message: "Invalid pin value."})
			return
		}
		topic, err = h.forums.SetTopicPinned(r.Context(), viewer, id, value)
	}
	if err != nil {
		h.renderModerationError(w, r, "pin_topic", err)
		return
	}
	message := "Topic pinned."
	if !topic.IsPinned {
		message = "Topic unpinned."
	}
	h.redirectWithFlash(w, r, topicHref(topic), "success", message)
}

func (h *handler) modTopicUnpin(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "unpin_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	topic, err := h.forums.SetTopicPinned(r.Context(), appauth.ViewerFromContext(r.Context()), id, false)
	if err != nil {
		h.renderModerationError(w, r, "unpin_topic", err)
		return
	}
	h.redirectWithFlash(w, r, topicHref(topic), "success", "Topic unpinned.")
}

func (h *handler) modTopicLock(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "lock_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	var (
		topic store.Topic
		err   error
	)
	raw := strings.TrimSpace(r.PostFormValue("locked"))
	if raw == "" {
		topic, err = h.forums.ToggleTopicLocked(r.Context(), viewer, id)
	} else {
		value, valid := parseOptionalFormBool(raw)
		if !valid {
			h.renderModerationError(w, r, "lock_topic", &forum.ValidationError{Field: "locked", Message: "Invalid lock value."})
			return
		}
		topic, err = h.forums.SetTopicLocked(r.Context(), viewer, id, value)
	}
	if err != nil {
		h.renderModerationError(w, r, "lock_topic", err)
		return
	}
	message := "Topic locked."
	if !topic.IsLocked {
		message = "Topic unlocked."
	}
	h.redirectWithFlash(w, r, topicHref(topic), "success", message)
}

func (h *handler) modTopicUnlock(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "unlock_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	topic, err := h.forums.SetTopicLocked(r.Context(), appauth.ViewerFromContext(r.Context()), id, false)
	if err != nil {
		h.renderModerationError(w, r, "unlock_topic", err)
		return
	}
	h.redirectWithFlash(w, r, topicHref(topic), "success", "Topic unlocked.")
}

func (h *handler) modTopicMove(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "move_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	rawForum := firstNonEmpty(
		r.PostFormValue("forum_id"),
		r.PostFormValue("destination_forum_id"),
		r.PostFormValue("to_forum_id"),
	)
	forumID, valid := parsePositiveInt(rawForum)
	if !valid {
		h.renderModerationError(w, r, "move_topic", &forum.ValidationError{Field: "forum_id", Message: "Choose a destination forum."})
		return
	}
	result, err := h.forums.MoveTopic(r.Context(), appauth.ViewerFromContext(r.Context()), id, forumID)
	if err != nil {
		h.renderModerationError(w, r, "move_topic", err)
		return
	}
	h.redirectWithFlash(w, r, topicHref(result.Topic), "success", "Topic moved.")
}

func (h *handler) modTopicDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "delete_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	result, err := h.forums.DeleteTopic(r.Context(), appauth.ViewerFromContext(r.Context()), id)
	if err != nil {
		h.renderModerationError(w, r, "delete_topic", err)
		return
	}
	h.redirectWithFlash(w, r, forumHref(result.Forum), "success", "Topic deleted.")
}

func (h *handler) modTopicRestore(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "restore_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	result, err := h.forums.RestoreTopic(r.Context(), appauth.ViewerFromContext(r.Context()), id)
	if err != nil {
		h.renderModerationError(w, r, "restore_topic", err)
		return
	}
	h.redirectWithFlash(w, r, topicHref(result.Topic), "success", "Topic restored.")
}

func parseModerationPostIDs(values []string) ([]int64, bool) {
	ids := make([]int64, 0, len(values))
	for _, raw := range values {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
			id, ok := parsePositiveInt(part)
			if !ok {
				return nil, false
			}
			ids = append(ids, id)
		}
	}
	return ids, true
}

func (h *handler) modTopicSplit(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "split_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	rawForum := firstNonEmpty(
		r.PostFormValue("forum_id"),
		r.PostFormValue("destination_forum_id"),
		r.PostFormValue("to_forum_id"),
	)
	forumID, forumValid := parsePositiveInt(rawForum)
	pickerPage, _ := parsePositiveInt(r.PostFormValue("picker_page"))
	rawIDs := make([]string, 0, len(r.PostForm["post_ids"]))
	rawIDs = append(rawIDs, r.PostForm["post_ids"]...)
	rawIDs = append(rawIDs, r.PostForm["post_id"]...)
	rawIDs = append(rawIDs, r.PostForm["posts"]...)
	postIDs, valid := parseModerationPostIDs(rawIDs)
	if !valid {
		h.renderModerationError(w, r, "split_topic", &forum.ValidationError{Field: "posts", Message: "Select live posts from this topic."})
		return
	}
	draft := splitTopicDraft{title: r.PostFormValue("title"), forumID: forumID, postIDs: postIDs, page: pickerPage}
	if next := r.PostFormValue("selection_page"); next != "" {
		var ok bool
		draft.page, ok = parsePositiveInt(next)
		if !ok {
			h.notFound(r, w)
			return
		}
		h.renderSplitPicker(w, r, id, draft, http.StatusOK, "")
		return
	}
	if pickerPage > 0 && r.PostFormValue("clear_selection") == "1" {
		draft.postIDs = nil
		h.renderSplitPicker(w, r, id, draft, http.StatusOK, "")
		return
	}
	if !forumValid {
		err := &forum.ValidationError{Field: "forum_id", Message: "Choose a destination forum."}
		if pickerPage > 0 {
			h.renderSplitPicker(w, r, id, draft, http.StatusBadRequest, err.Error())
		} else {
			h.renderModerationError(w, r, "split_topic", err)
		}
		return
	}
	result, err := h.forums.SplitTopic(r.Context(), appauth.ViewerFromContext(r.Context()), id, draft.title, forumID, postIDs)
	if err != nil {
		if pickerPage > 0 && errors.Is(err, forum.ErrValidation) {
			h.renderSplitPicker(w, r, id, draft, http.StatusBadRequest, err.Error())
		} else {
			h.renderModerationError(w, r, "split_topic", err)
		}
		return
	}
	h.redirectWithFlash(w, r, topicHref(result.NewTopic), "success", "Posts split into a new topic.")
}

func (h *handler) modTopicMerge(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok || !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "merge_topic", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	rawTarget := firstNonEmpty(
		r.PostFormValue("target_topic_id"),
		r.PostFormValue("target_id"),
		r.PostFormValue("merge_into"),
	)
	targetID, valid := parsePositiveInt(rawTarget)
	if !valid {
		h.renderModerationError(w, r, "merge_topic", &forum.ValidationError{Field: "target_topic_id", Message: "Choose a topic to merge into."})
		return
	}
	result, err := h.forums.MergeTopic(r.Context(), appauth.ViewerFromContext(r.Context()), id, targetID)
	if err != nil {
		h.renderModerationError(w, r, "merge_topic", err)
		return
	}
	h.redirectWithFlash(w, r, topicHref(result.TargetTopic), "success", "Topics merged.")
}

func (h *handler) modPostDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.notFound(r, w)
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "delete_post", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	result, err := h.forums.ModerateDeletePost(r.Context(), appauth.ViewerFromContext(r.Context()), id)
	if err != nil {
		h.renderModerationError(w, r, "delete_post", err)
		return
	}
	if result.TopicDeleted {
		h.redirectWithFlash(w, r, forumHref(result.Forum), "success", "Topic deleted.")
		return
	}
	h.redirectWithFlash(w, r, topicHref(result.Topic), "success", "Post deleted.")
}

func (h *handler) modPostRestore(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.notFound(r, w)
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	if !parseModerationForm(w, r) {
		h.renderModerationError(w, r, "restore_post", &forum.ValidationError{Field: "form", Message: "The submitted form could not be parsed."})
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	result, err := h.forums.ModerateRestorePost(r.Context(), viewer, id)
	if err != nil {
		h.renderModerationError(w, r, "restore_post", err)
		return
	}
	location := topicHref(result.Topic)
	if perPage, err := h.postsPerPage(r.Context(), viewer); err == nil {
		if permalink, err := h.forums.GetPostPermalink(r.Context(), viewer, result.Post.ID, perPage); err == nil {
			location = topicHref(permalink.Topic)
			if permalink.Page > 1 {
				location = fmt.Sprintf("%s?page=%d", location, permalink.Page)
			}
		}
	}
	location = fmt.Sprintf("%s#post-%d", location, result.Post.ID)
	message := "Post restored."
	if result.TopicRestored {
		message = "Topic and post restored."
	}
	h.redirectWithFlash(w, r, location, "success", message)
}

func (h *handler) renderModerationError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, forum.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to perform that action.")
	case errors.Is(err, forum.ErrForumArchived):
		h.renderStatus(w, r, http.StatusForbidden, "Forum is archived", "This forum is archived and no longer accepts content.")
	case errors.Is(err, forum.ErrTopicLocked):
		h.renderStatus(w, r, http.StatusForbidden, "Topic is locked", "This topic is locked.")
	case errors.Is(err, forum.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Check your input", err.Error())
	default:
		h.logger.Error("moderation action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func (h *handler) moderationForumOptions(ctx context.Context, viewer *appauth.Viewer) ([]pages.ModerationForumOption, error) {
	forums, err := h.store.ListForums(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]pages.ModerationForumOption, 0, len(forums))
	for _, board := range forums {
		if board.IsArchived {
			continue
		}
		permissions, err := h.forums.Authorizer().ForumPermissions(ctx, viewer, board.ID)
		if err != nil {
			return nil, err
		}
		if !permissions.Has(forum.PermissionView) || !permissions.Has(forum.PermissionModerate) {
			continue
		}
		options = append(options, pages.ModerationForumOption{ID: board.ID, Title: board.Title})
	}
	return options, nil
}

func filterModerationForums(options []pages.ModerationForumOption, excludeID int64) []pages.ModerationForumOption {
	filtered := make([]pages.ModerationForumOption, 0, len(options))
	for _, option := range options {
		if option.ID == excludeID {
			continue
		}
		filtered = append(filtered, option)
	}
	return filtered
}
