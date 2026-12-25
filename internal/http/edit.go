package http

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

func (h *handler) editPostForm(w http.ResponseWriter, r *http.Request) {
	postID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	view, err := h.forums.GetEditablePost(r.Context(), viewer, postID)
	if err != nil {
		h.renderEditPostError(w, r, "load_edit_post", err)
		return
	}
	h.renderEditPostForm(w, r, http.StatusOK, viewer, view, view.Post.BodyMD, "", "", "", "")
}

func (h *handler) editPostSubmit(w http.ResponseWriter, r *http.Request) {
	postID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	view, err := h.forums.GetEditablePostForSubmission(r.Context(), viewer, postID)
	if err != nil {
		h.renderEditPostError(w, r, "load_edit_post", err)
		return
	}
	defer cleanupMultipartForm(r)
	if !h.parseUploadForm(w, r) {
		return
	}
	bodyRaw := postBodyFormValue(r)
	reasonRaw := r.PostFormValue("edit_reason")
	_, bodyErr := forum.ValidatePostBody(bodyRaw)
	_, reasonErr := forum.ValidateEditReason(reasonRaw)
	loadRevisions := func() {
		if full, err := h.forums.GetEditablePost(r.Context(), viewer, postID); err == nil {
			view = full
		}
	}
	if bodyErr != nil || reasonErr != nil {
		loadRevisions()
		h.renderEditPostForm(w, r, http.StatusBadRequest, viewer, view, bodyRaw, reasonRaw, errorMessage(bodyErr), errorMessage(reasonErr), "")
		return
	}
	files := attachmentFiles(r)
	maxAttachments, err := h.maxAttachmentsPerPost(r)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	if int64(len(view.Attachments))+int64(len(files)) > maxAttachments {
		h.renderEditPostForm(w, r, http.StatusBadRequest, viewer, view, bodyRaw, reasonRaw, "", "", fmt.Sprintf("You can attach at most %d files to a post.", maxAttachments))
		return
	}
	if len(files) > 0 {
		allowed, err := h.forums.Authorizer().Can(r.Context(), viewer, view.Forum.ID, forum.PermissionAttach)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		if !allowed {
			h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to upload attachments in this forum.")
			return
		}
	}
	attachmentIDs, handled, uploadErr := h.uploadAttachmentFiles(w, r, viewer, files)
	if handled {
		return
	}
	if uploadErr != nil {
		if errors.Is(uploadErr, forum.ErrValidation) {
			h.renderEditPostForm(w, r, http.StatusBadRequest, viewer, view, bodyRaw, reasonRaw, "", "", errorMessage(uploadErr))
			return
		}
		h.renderEditPostError(w, r, "edit_post", uploadErr)
		return
	}
	result, err := h.forums.EditPost(r.Context(), viewer, postID, bodyRaw, reasonRaw, attachmentIDs...)
	if err != nil {
		if errors.Is(err, forum.ErrValidation) {
			bodyError, reasonError, attachmentError := "", "", ""
			switch validationField(err) {
			case "edit_reason":
				reasonError = errorMessage(err)
			case "attachments":
				attachmentError = errorMessage(err)
			default:
				bodyError = errorMessage(err)
			}
			loadRevisions()
			h.renderEditPostForm(w, r, http.StatusBadRequest, viewer, view, bodyRaw, reasonRaw, bodyError, reasonError, attachmentError)
			return
		}
		h.renderEditPostError(w, r, "edit_post", err)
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
	h.redirectWithFlash(w, r, location, "success", "Post updated.")
}

func (h *handler) deletePost(w http.ResponseWriter, r *http.Request) {
	postID, ok := parsePositiveInt(r.PathValue("id"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	_ = r.ParseForm()
	viewer := appauth.ViewerFromContext(r.Context())
	result, err := h.forums.DeletePost(r.Context(), viewer, postID)
	if err != nil {
		h.renderEditPostError(w, r, "delete_post", err)
		return
	}
	if result.TopicDeleted {
		h.redirectWithFlash(w, r, forumHref(result.Forum), "success", "Topic deleted.")
		return
	}
	h.redirectWithFlash(w, r, topicHref(result.Topic), "success", "Post deleted.")
}

func (h *handler) renderEditPostForm(w http.ResponseWriter, r *http.Request, status int, viewer *appauth.Viewer, view forum.PostEditView, body, reason, bodyError, reasonError, attachmentError string) {
	category, err := h.forums.GetCategory(r.Context(), viewer, view.Forum.CategoryID)
	if err != nil {
		h.renderLookupError(w, r, err)
		return
	}
	canAttach, err := h.forums.Authorizer().Can(r.Context(), viewer, view.Forum.ID, forum.PermissionAttach)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	maxAttachments, err := h.maxAttachmentsPerPost(r)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	markdownConfig, err := markdown.ConfigFromStore(r.Context(), h.store)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	revisions := make([]pages.PostRevisionCard, 0, len(view.Revisions))
	if view.CanModerate && len(view.Revisions) > 0 {
		editorIDs := make([]string, 0, len(view.Revisions))
		for _, revision := range view.Revisions {
			editorIDs = append(editorIDs, revision.EditorUserID)
		}
		usernames, err := h.store.LookupUsernames(r.Context(), editorIDs)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		for i, revision := range view.Revisions {
			createdAt := revision.CreatedAt
			revisions = append(revisions, pages.PostRevisionCard{
				Number:     i + 1,
				EditorName: usernames[revision.EditorUserID],
				CreatedAt:  formatter.TimeValue(createdAt),
				EditReason: revision.EditReason,
				BodyHTML:   markdown.RenderWithConfig(revision.BodyMD, markdownConfig),
			})
		}
	}
	action := fmt.Sprintf("/posts/%d/edit", view.Post.ID)
	canonical := fmt.Sprintf("/posts/%d/edit", view.Post.ID)
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: category.Title, Href: categoryHref(category)},
	}
	if parent, ok, err := h.parentForumBreadcrumb(r, viewer, view.Forum); err != nil {
		h.renderBoardError(w, r, err)
		return
	} else if ok {
		breadcrumbs = append(breadcrumbs, parent)
	}
	breadcrumbs = append(breadcrumbs,
		partials.Breadcrumb{Label: view.Forum.Title, Href: forumHref(view.Forum)},
		partials.Breadcrumb{Label: view.Topic.Title, Href: topicHref(view.Topic)},
		partials.Breadcrumb{Label: "Edit post"},
	)
	w.Header().Set("Cache-Control", accountPageCacheControl)
	h.renderPage(w, r, status, "Edit post", "", canonical, func(page layouts.Page) templ.Component {
		return pages.EditPost(pages.EditPostData{
			Page:            page,
			Breadcrumbs:     breadcrumbs,
			MarkdownConfig:  markdownConfig,
			TopicTitle:      view.Topic.Title,
			TopicHref:       topicHref(view.Topic),
			PostNumber:      view.Post.PostNumber,
			Action:          action,
			Body:            body,
			EditReason:      reason,
			BodyError:       bodyError,
			ReasonError:     reasonError,
			Attachments:     attachmentCards(view.Attachments),
			CanAttach:       canAttach && viewer.IsAuthenticated() && viewer.CanWrite(),
			MaxAttachments:  maxAttachments,
			AttachmentError: attachmentError,
			Revisions:       revisions,
			ShowRevisions:   view.CanModerate,
		})
	})
}

func (h *handler) renderEditPostError(w http.ResponseWriter, r *http.Request, action string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
	case errors.Is(err, forum.ErrTopicHasOtherAuthors):
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", pages.TopicDeleteRestriction)
	case errors.Is(err, forum.ErrForbidden):
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to edit or delete that post.")
	case errors.Is(err, forum.ErrEditWindowExpired):
		h.renderStatus(w, r, http.StatusForbidden, "Edit window expired", "The edit window for this post has expired.")
	default:
		h.logger.Error("post edit action failed", "action", action, "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
	}
}
