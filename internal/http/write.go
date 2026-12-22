package http

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/datastar"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

const (
	maxWriteFormBytes    = 2 << 20
	defaultFloodSeconds  = 30
	defaultPreviewPerMin = 60
)

func (h *handler) registerWriteRoutes() {
	h.mux.HandleFunc("GET /new-topic", h.requireWriteAccessHandler(h.newTopicForm))
	h.mux.HandleFunc("POST /f/{id}/topics", h.requireWriteAccessHandler(h.newTopicSubmit))
	h.mux.HandleFunc("POST /t/{id}/replies", h.requireWriteAccessHandler(h.replySubmit))
	h.mux.HandleFunc("GET /posts/{id}/edit", h.requireWriteAccessHandler(h.editPostForm))
	h.mux.HandleFunc("POST /posts/{id}/edit", h.requireWriteAccessHandler(h.editPostSubmit))
	h.mux.HandleFunc("POST /posts/{id}/delete", h.requireWriteAccessHandler(h.deletePost))
	h.mux.HandleFunc("POST /markdown/preview", h.requireWriteAccessHandler(h.markdownPreview))
}

func (h *handler) newTopicForm(w http.ResponseWriter, r *http.Request) {
	forumID, ok := parsePositiveInt(r.URL.Query().Get("forum"))
	if !ok {
		h.renderStatus(w, r, http.StatusBadRequest, "Choose a forum", "Select a forum before starting a new topic.")
		return
	}
	board, ok := h.requireForumPermission(w, r, forumID, forum.PermissionPostTopic)
	if !ok {
		return
	}
	if board.IsArchived {
		h.renderStatus(w, r, http.StatusForbidden, "Forum is archived", "This forum is archived and no longer accepts new topics.")
		return
	}
	h.renderNewTopicForm(w, r, http.StatusOK, board, "", "", "", "", "")
}

func (h *handler) renderNewTopicForm(w http.ResponseWriter, r *http.Request, status int, board store.Forum, title, body, titleError, bodyError, attachmentError string) {
	viewer := appauth.ViewerFromContext(r.Context())
	category, err := h.forums.GetCategory(r.Context(), viewer, board.CategoryID)
	if err != nil {
		h.renderLookupError(w, r, err)
		return
	}
	canAttach, err := h.forums.Authorizer().Can(r.Context(), viewer, board.ID, forum.PermissionAttach)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	canAttach = canAttach && viewer.IsAuthenticated() && viewer.CanWrite()
	maxAttachments, err := h.maxAttachmentsPerPost(r)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	action := fmt.Sprintf("/f/%d/topics", board.ID)
	canonical := fmt.Sprintf("/new-topic?forum=%d", board.ID)
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: category.Title, Href: categoryHref(category)},
	}
	if parent, ok, err := h.parentForumBreadcrumb(r, viewer, board); err != nil {
		h.renderBoardError(w, r, err)
		return
	} else if ok {
		breadcrumbs = append(breadcrumbs, parent)
	}
	breadcrumbs = append(breadcrumbs,
		partials.Breadcrumb{Label: board.Title, Href: forumHref(board)},
		partials.Breadcrumb{Label: "New topic"},
	)
	w.Header().Set("Cache-Control", "private, no-store")
	h.renderPage(w, r, status, "New topic", "", canonical, func(page layouts.Page) templ.Component {
		return pages.NewTopic(pages.NewTopicData{
			Page:            page,
			Breadcrumbs:     breadcrumbs,
			ForumTitle:      board.Title,
			ForumHref:       forumHref(board),
			Action:          action,
			Title:           title,
			Body:            body,
			TitleError:      titleError,
			BodyError:       bodyError,
			CanAttach:       canAttach,
			MaxAttachments:  maxAttachments,
			AttachmentError: attachmentError,
		})
	})
}

func (h *handler) newTopicSubmit(w http.ResponseWriter, r *http.Request) {
	forumID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	board, ok := h.requireForumPermission(w, r, forumID, forum.PermissionPostTopic)
	if !ok {
		return
	}
	if board.IsArchived {
		h.renderStatus(w, r, http.StatusForbidden, "Forum is archived", "This forum is archived and no longer accepts new topics.")
		return
	}
	defer cleanupMultipartForm(r)
	if !h.parseUploadForm(w, r) {
		return
	}
	titleRaw := r.PostFormValue("title")
	bodyRaw := postBodyFormValue(r)
	title, titleErr := forum.ValidateTopicTitle(titleRaw)
	body, bodyErr := forum.ValidatePostBody(bodyRaw)
	if titleErr != nil || bodyErr != nil {
		h.renderNewTopicForm(w, r, http.StatusBadRequest, board, titleRaw, bodyRaw, errorMessage(titleErr), errorMessage(bodyErr), "")
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	files := attachmentFiles(r)
	maxAttachments, err := h.maxAttachmentsPerPost(r)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	if int64(len(files)) > maxAttachments {
		h.renderNewTopicForm(w, r, http.StatusBadRequest, board, titleRaw, bodyRaw, "", "", fmt.Sprintf("You can attach at most %d files to a post.", maxAttachments))
		return
	}
	if len(files) > 0 {
		allowed, err := h.forums.Authorizer().Can(r.Context(), viewer, board.ID, forum.PermissionAttach)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		if !allowed {
			h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to upload attachments in this forum.")
			return
		}
	}
	if !h.checkPostingFlood(w, r) {
		return
	}
	attachmentIDs, handled, uploadErr := h.uploadAttachmentFiles(w, r, viewer, files)
	if handled {
		return
	}
	if uploadErr != nil {
		if errors.Is(uploadErr, forum.ErrValidation) || errors.Is(uploadErr, forum.ErrForbidden) {
			h.renderNewTopicForm(w, r, http.StatusBadRequest, board, titleRaw, bodyRaw, "", "", errorMessage(uploadErr))
			return
		}
		h.renderWriteError(w, r, "create_topic", uploadErr)
		return
	}
	result, err := h.forums.CreateTopic(r.Context(), viewer, board.ID, title, body, attachmentIDs...)
	if err != nil {
		if errors.Is(err, forum.ErrValidation) {
			titleError, bodyError, attachmentError := "", "", ""
			switch validationField(err) {
			case "title":
				titleError = errorMessage(err)
			case "attachments":
				attachmentError = errorMessage(err)
			default:
				bodyError = errorMessage(err)
			}
			h.renderNewTopicForm(w, r, http.StatusBadRequest, board, titleRaw, bodyRaw, titleError, bodyError, attachmentError)
			return
		}
		h.renderWriteError(w, r, "create_topic", err)
		return
	}
	h.redirectWithFlash(w, r, topicHref(result.Topic), "success", "Topic created.")
}

func (h *handler) replySubmit(w http.ResponseWriter, r *http.Request) {
	topicID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	topic, ok := h.requireVisibleTopic(w, r, topicID)
	if !ok {
		return
	}
	board, ok := h.requireForumPermission(w, r, topic.ForumID, forum.PermissionReply)
	if !ok {
		return
	}
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if board.IsArchived {
		h.renderStatus(w, r, http.StatusForbidden, "Forum is archived", "This forum is archived and no longer accepts replies.")
		return
	}
	if topic.IsLocked {
		h.renderStatus(w, r, http.StatusForbidden, "Topic is locked", "This topic is locked and no longer accepts replies.")
		return
	}
	defer cleanupMultipartForm(r)
	if !h.parseUploadForm(w, r) {
		return
	}
	bodyRaw := postBodyFormValue(r)
	body, bodyErr := forum.ValidatePostBody(bodyRaw)
	var replyToPostID *int64
	quoteErr := error(nil)
	rawQuote := firstNonEmpty(
		r.PostFormValue("reply_to_post_id"),
		r.PostFormValue("quote_post_id"),
		r.PostFormValue("quote"),
	)
	if rawQuote != "" {
		if id, err := strconv.ParseInt(strings.TrimSpace(rawQuote), 10, 64); err != nil || id <= 0 {
			quoteErr = forum.ErrInvalidQuote
		} else {
			replyToPostID = &id
		}
	}
	if bodyErr != nil || quoteErr != nil {
		state := topicReplyState{Body: bodyRaw, Error: errorMessage(bodyErr)}
		if state.Error == "" {
			state.Error = "The quoted post could not be found."
		}
		if replyToPostID != nil {
			state.ReplyToPostID = *replyToPostID
		}
		viewer := appauth.ViewerFromContext(r.Context())
		h.renderTopicView(w, r, viewer, topic, 1, state, http.StatusBadRequest)
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	files := attachmentFiles(r)
	maxAttachments, err := h.maxAttachmentsPerPost(r)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	if int64(len(files)) > maxAttachments {
		state := topicReplyState{Body: bodyRaw, Error: fmt.Sprintf("You can attach at most %d files to a post.", maxAttachments)}
		if replyToPostID != nil {
			state.ReplyToPostID = *replyToPostID
		}
		h.renderTopicView(w, r, viewer, topic, 1, state, http.StatusBadRequest)
		return
	}
	if len(files) > 0 {
		allowed, err := h.forums.Authorizer().Can(r.Context(), viewer, board.ID, forum.PermissionAttach)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		if !allowed {
			h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to upload attachments in this forum.")
			return
		}
	}
	if !h.checkPostingFlood(w, r) {
		return
	}
	attachmentIDs, handled, uploadErr := h.uploadAttachmentFiles(w, r, viewer, files)
	if handled {
		return
	}
	if uploadErr != nil {
		if errors.Is(uploadErr, forum.ErrValidation) {
			state := topicReplyState{Body: bodyRaw, Error: errorMessage(uploadErr)}
			if replyToPostID != nil {
				state.ReplyToPostID = *replyToPostID
			}
			h.renderTopicView(w, r, viewer, topic, 1, state, http.StatusBadRequest)
			return
		}
		h.renderWriteError(w, r, "create_reply", uploadErr)
		return
	}
	result, err := h.forums.CreateReply(r.Context(), viewer, topic.ID, body, replyToPostID, attachmentIDs...)
	if err != nil {
		if errors.Is(err, forum.ErrValidation) {
			state := topicReplyState{Body: bodyRaw, Error: errorMessage(err)}
			if replyToPostID != nil {
				state.ReplyToPostID = *replyToPostID
			}
			h.renderTopicView(w, r, viewer, topic, 1, state, http.StatusBadRequest)
			return
		}
		if errors.Is(err, forum.ErrInvalidQuote) {
			state := topicReplyState{Body: bodyRaw, Error: "The quoted post could not be found."}
			if replyToPostID != nil {
				state.ReplyToPostID = *replyToPostID
			}
			h.renderTopicView(w, r, viewer, topic, 1, state, http.StatusBadRequest)
			return
		}
		h.renderWriteError(w, r, "create_reply", err)
		return
	}
	location := topicHref(result.Topic)
	perPage, err := h.postsPerPage(r.Context(), viewer)
	if err == nil {
		if permalink, err := h.forums.GetPostPermalink(r.Context(), viewer, result.Post.ID, perPage); err == nil {
			location = topicHref(permalink.Topic)
			if permalink.Page > 1 {
				location = fmt.Sprintf("%s?page=%d", location, permalink.Page)
			}
		}
	}
	location = fmt.Sprintf("%s#post-%d", location, result.Post.ID)
	h.redirectWithFlash(w, r, location, "success", "Reply posted.")
}

func (h *handler) markdownPreview(w http.ResponseWriter, r *http.Request) {
	if !h.checkRateLimit(w, r, "markdown_preview", "rate_limit.markdown_preview_per_minute", defaultPreviewPerMin, time.Minute) {
		return
	}
	raw, err := previewBodyFromRequest(r)
	if err != nil {
		writePreviewError(w, http.StatusBadRequest, "Could not read the Markdown preview request.")
		return
	}
	if !validPreviewText(raw) {
		writePreviewError(w, http.StatusBadRequest, "Message contains characters that are not allowed.")
		return
	}
	if utf8.RuneCountInString(raw) > forum.MaxPostBodyRunes {
		writePreviewError(w, http.StatusBadRequest, fmt.Sprintf("Message must be at most %d characters.", forum.MaxPostBodyRunes))
		return
	}
	markdownConfig, err := markdown.ConfigFromStore(r.Context(), h.store)
	if err != nil {
		h.logger.Error("load markdown settings failed", "error", err)
		writePreviewError(w, http.StatusInternalServerError, "Could not render the preview.")
		return
	}
	html := markdown.RenderWithConfig(raw, markdownConfig)
	if h.forums != nil {
		html, err = h.forums.RenderMarkdownPreview(r.Context(), raw)
		if err != nil {
			h.logger.Error("render markdown preview failed", "error", err)
			writePreviewError(w, http.StatusInternalServerError, "Could not render the preview.")
			return
		}
	}
	component := partials.MarkdownPreview(html)
	if datastar.IsRequest(r) {
		if err := datastar.WritePatch(w, r, http.StatusOK, "markdown-preview", component); err != nil {
			h.logger.Error("write markdown preview patch failed", "error", err)
			writePreviewError(w, http.StatusInternalServerError, "Could not render the preview.")
		}
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	h.renderComponent(w, r, http.StatusOK, component)
}

func writePreviewError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, message)
}

func previewBodyFromRequest(r *http.Request) (string, error) {
	contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(contentType, "application/json") {
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxWriteFormBytes+1))
		if err != nil {
			return "", err
		}
		if len(raw) > maxWriteFormBytes {
			return "", errors.New("preview request too large")
		}
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return "", err
		}
		for _, key := range []string{"body", "body_md", "markdown", "content"} {
			encoded, ok := values[key]
			if !ok {
				continue
			}
			var value string
			if err := json.Unmarshal(encoded, &value); err == nil {
				return value, nil
			}
		}
		return "", nil
	}
	if err := r.ParseForm(); err != nil {
		return "", err
	}
	return postBodyFormValue(r), nil
}

func postBodyFormValue(r *http.Request) string {
	return firstNonEmpty(
		r.PostFormValue("body"),
		r.PostFormValue("body_md"),
		r.PostFormValue("markdown"),
		r.PostFormValue("content"),
	)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func validPreviewText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r == 0 || r == 0x7f || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}

func (h *handler) checkPostingFlood(w http.ResponseWriter, r *http.Request) bool {
	if h.rateLimiter == nil {
		return true
	}
	seconds, err := h.nonNegativeIntSetting(r.Context(), "posting.flood_interval_seconds", defaultFloodSeconds)
	if err != nil {
		h.renderAccountInternalError(w, r, "posting_flood", err)
		return false
	}
	if seconds == 0 {
		return true
	}
	window := time.Duration(seconds) * time.Second
	allowed, err := h.rateLimiter.Allow(r.Context(), "posting:"+h.rateLimitSubject(r), 1, window)
	if err != nil {
		h.renderAccountInternalError(w, r, "posting_flood", err)
		return false
	}
	if !allowed {
		w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		h.renderStatus(w, r, http.StatusTooManyRequests, "Too many requests", "Please wait before posting again.")
		return false
	}
	return true
}

func (h *handler) nonNegativeIntSetting(ctx context.Context, key string, fallback int64) (int64, error) {
	if h.store == nil {
		return fallback, nil
	}
	raw, err := h.store.GetSetting(ctx, key)
	switch {
	case err == nil:
		value, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if parseErr != nil {
			return 0, fmt.Errorf("invalid %s setting: %w", key, parseErr)
		}
		if value < 0 {
			return 0, fmt.Errorf("invalid %s setting: must not be negative", key)
		}
		return value, nil
	case errors.Is(err, store.ErrNotFound):
		return fallback, nil
	default:
		return 0, err
	}
}

func (h *handler) renderWriteError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, forum.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to perform that action.")
	case errors.Is(err, forum.ErrTopicLocked):
		h.renderStatus(w, r, http.StatusForbidden, "Topic is locked", "This topic is locked and no longer accepts replies.")
	case errors.Is(err, forum.ErrForumArchived):
		h.renderStatus(w, r, http.StatusForbidden, "Forum is archived", "This forum is archived and no longer accepts posts.")
	case errors.Is(err, forum.ErrInvalidQuote):
		h.renderStatus(w, r, http.StatusBadRequest, "Invalid quote", "The quoted post could not be found.")
	case errors.Is(err, forum.ErrValidation):
		h.renderStatus(w, r, http.StatusBadRequest, "Check your input", err.Error())
	default:
		h.logger.Error("write action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}

func parsePositiveInt(raw string) (int64, bool) {
	raw = strings.TrimSpace(raw)
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

func errorMessage(err error) string {
	if err == nil {
		return ""
	}
	var validation *forum.ValidationError
	if errors.As(err, &validation) {
		return validation.Message
	}
	return err.Error()
}

func validationField(err error) string {
	var validation *forum.ValidationError
	if errors.As(err, &validation) {
		return validation.Field
	}
	return ""
}
