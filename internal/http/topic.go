package http

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

type topicReplyState struct {
	Body          string
	ReplyToPostID int64
	Error         string
}

func (h *handler) topic(w http.ResponseWriter, r *http.Request) {
	id, _, ok := parseIDSlug(r.PathValue("idSlug"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	topic, ok := h.requireVisibleTopic(w, r, id)
	if !ok {
		return
	}
	if topic.MergedIntoTopicID != nil {
		viewer := appauth.ViewerFromContext(r.Context())
		target, err := h.forums.GetTopic(r.Context(), viewer, *topic.MergedIntoTopicID)
		if err != nil {
			h.renderLookupError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		http.Redirect(w, r, topicHref(target), http.StatusMovedPermanently)
		return
	}
	canonical := topicHref(topic)
	if r.URL.Path != canonical {
		redirectCanonical(w, r, canonical)
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	pageNumber := parsePageNumber(r.URL.Query().Get("page"))
	state, err := h.topicQuoteState(r, topic)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	h.renderTopicView(w, r, viewer, topic, pageNumber, state, http.StatusOK)
}

func (h *handler) topicQuoteState(r *http.Request, topic store.Topic) (topicReplyState, error) {
	raw := r.URL.Query().Get("quote")
	if raw == "" {
		return topicReplyState{}, nil
	}
	postID, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || postID <= 0 {
		return topicReplyState{}, nil
	}
	viewer := appauth.ViewerFromContext(r.Context())
	post, err := h.forums.GetPost(r.Context(), viewer, postID)
	if errors.Is(err, store.ErrNotFound) {
		return topicReplyState{}, nil
	}
	if err != nil {
		return topicReplyState{}, err
	}
	if post.TopicID != topic.ID || post.DeletedAt != nil || post.ForumID != topic.ForumID {
		return topicReplyState{}, nil
	}
	usernames, err := h.store.LookupUsernames(r.Context(), []string{post.AuthorUserID})
	if err != nil {
		return topicReplyState{}, err
	}
	return topicReplyState{
		Body:          forum.FormatQuoteMarkdown(usernames[post.AuthorUserID], post.BodyMD),
		ReplyToPostID: post.ID,
	}, nil
}

func (h *handler) renderTopicView(w http.ResponseWriter, r *http.Request, viewer *appauth.Viewer, topic store.Topic, pageNumber int64, state topicReplyState, status int) {
	perPage, err := h.postsPerPage(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	result, err := h.forums.GetTopicPage(r.Context(), viewer, topic.ID, pageNumber, perPage)
	if err != nil {
		if errors.Is(err, forum.ErrPageOutOfRange) || errors.Is(err, store.ErrNotFound) {
			h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
			return
		}
		h.renderBoardError(w, r, err)
		return
	}
	now := time.Now().UTC()
	topicLive := result.Topic.DeletedAt == nil && result.Topic.MergedIntoTopicID == nil
	canonical := topicHref(result.Topic)
	canonicalPath := canonical
	if result.Page > 1 {
		canonicalPath = fmt.Sprintf("%s?page=%d", canonical, result.Page)
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	canReply, replyNotice, err := h.replyAvailability(r, viewer, result.Topic, result.Forum)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	canModerate := false
	canAttach := false
	editWindowMinutes := int64(60)
	if viewer.IsAuthenticated() && viewer.CanWrite() {
		permissions, err := h.forums.Authorizer().ForumPermissions(r.Context(), viewer, result.Forum.ID)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		canModerate = permissions.Has(forum.PermissionModerate)
		canAttach = permissions.Has(forum.PermissionAttach) && topicLive
		editWindowMinutes, err = h.forums.EditWindowMinutes(r.Context())
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
	}
	maxAttachments, err := h.maxAttachmentsPerPost(r)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	var (
		canTrack bool
		actions  pages.TopicActionsData
	)
	if viewer.IsAuthenticated() && result.Topic.DeletedAt == nil && result.Topic.MergedIntoTopicID == nil {
		tracking, err := h.forums.GetTopicTracking(r.Context(), viewer, result.Topic.ID)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		canTrack = true
		actions = topicActionsData(result.Topic.ID, tracking, "")
	}
	ranks, err := h.store.ListRanks(r.Context())
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	markdownConfig, err := markdown.ConfigFromStore(r.Context(), h.store)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	var (
		moveForums  []pages.ModerationForumOption
		splitForums []pages.ModerationForumOption
		splitPosts  []pages.ModerationPostOption
	)
	if canModerate {
		options, err := h.moderationForumOptions(r.Context(), viewer)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		moveForums = filterModerationForums(options, result.Forum.ID)
		splitForums = options
	}
	posts := make([]pages.PostCard, 0, len(result.Posts))
	for _, listing := range result.Posts {
		post := listing.Post
		card := pages.PostCard{
			ID:         post.ID,
			PostNumber: post.PostNumber,
			Anchor:     fmt.Sprintf("post-%d", post.ID),
			Permalink:  fmt.Sprintf("/p/%d", post.ID),
			BodyHTML:   post.BodyHTML,
			PostedAt:   formatter.Time(&post.CreatedAt),
		}
		isOwner := viewer.IsAuthenticated() && string(viewer.User.ID) == post.AuthorUserID
		if post.DeletedAt != nil {
			card.Deleted = true
			if canModerate {
				card.RestoreAction = fmt.Sprintf("/mod/posts/%d/restore", post.ID)
			}
		} else {
			if canReply {
				card.QuoteHref = fmt.Sprintf("%s?quote=%d", canonical, post.ID)
			}
			if topicLive && viewer.IsAuthenticated() && viewer.CanWrite() {
				card.ReportAction = fmt.Sprintf("/posts/%d/report", post.ID)
				if (isOwner && forum.CanEditAt(post.CreatedAt, now, editWindowMinutes)) || canModerate {
					card.EditHref = fmt.Sprintf("/posts/%d/edit", post.ID)
				}
				switch {
				case post.PostNumber > 1 && canModerate:
					card.DeleteAction = fmt.Sprintf("/mod/posts/%d/delete", post.ID)
				case isOwner && !canModerate && listing.TopicDeleteBlocked:
					card.TopicDeleteBlocked = true
				case isOwner && !canModerate:
					card.DeleteAction = fmt.Sprintf("/posts/%d/delete", post.ID)
				}
			}
			if post.EditedAt != nil && post.EditCount > 0 {
				card.EditedAt = formatter.Time(post.EditedAt)
			}
			if canModerate && post.PostNumber > 1 {
				splitPosts = append(splitPosts, pages.ModerationPostOption{
					ID:         post.ID,
					PostNumber: post.PostNumber,
					Label:      fmt.Sprintf("Post #%d", post.PostNumber),
				})
			}
		}
		if post.DeletedAt == nil {
			card.Attachments = attachmentCards(listing.Attachments)
		}
		if listing.Author != nil {
			card.AuthorName = listing.Author.User.Username
			card.AuthorHref = userHref(listing.Author.User)
			if listing.Author.User.ID != "" && listing.Author.User.AvatarKey != nil {
				card.AuthorAvatarHref = "/avatars/" + url.PathEscape(listing.Author.User.ID)
			}
			card.AuthorPostCount = listing.Author.PostCount
			card.AuthorRank = forum.RankTitle(ranks, listing.Author.PostCount)
			joined := listing.Author.JoinedAt
			card.AuthorJoined = formatter.Time(&joined)
			card.AuthorSignatureMD = listing.Author.SignatureMD
			card.AuthorSignatureHTML = listing.Author.SignatureHTML
		}
		posts = append(posts, card)
	}
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: result.Category.Title, Href: categoryHref(result.Category)},
	}
	if result.ParentForum != nil {
		breadcrumbs = append(breadcrumbs, partials.Breadcrumb{Label: result.ParentForum.Title, Href: forumHref(*result.ParentForum)})
	}
	breadcrumbs = append(breadcrumbs, partials.Breadcrumb{Label: result.Forum.Title, Href: forumHref(result.Forum)}, partials.Breadcrumb{Label: result.Topic.Title})
	pagination := paginationData(canonical, result.Page, result.TotalPages)
	replyAction := fmt.Sprintf("/t/%d/replies", result.Topic.ID)
	if status == http.StatusOK && r.Method == http.MethodGet {
		h.recordTopicView(w, r, viewer, result, now)
	}
	topicAction := func(action string) string {
		return fmt.Sprintf("/mod/topics/%d/%s", result.Topic.ID, action)
	}
	h.renderPage(w, r, status, result.Topic.Title, "", canonicalPath, func(page layouts.Page) templ.Component {
		return pages.Topic(pages.TopicData{
			Page:           page,
			Breadcrumbs:    breadcrumbs,
			MarkdownConfig: markdownConfig,
			TopicTitle:     result.Topic.Title,
			IsPinned:       result.Topic.IsPinned,
			IsLocked:       result.Topic.IsLocked,
			IsDeleted:      result.Topic.DeletedAt != nil,
			CanTrack:       canTrack,
			Actions:        actions,
			Posts:          posts,
			Pagination:     pagination,
			HasPosts:       len(posts) > 0,
			CanReply:       canReply,
			CanAttach:      canAttach,
			MaxAttachments: maxAttachments,
			ReplyAction:    replyAction,
			ReplyBody:      state.Body,
			ReplyToPostID:  state.ReplyToPostID,
			ReplyError:     state.Error,
			ReplyNotice:    replyNotice,
			CanModerate:    canModerate,
			PinAction:      topicAction("pin"),
			LockAction:     topicAction("lock"),
			DeleteAction:   topicAction("delete"),
			RestoreAction:  topicAction("restore"),
			MoveAction:     topicAction("move"),
			SplitAction:    topicAction("split"),
			MergeAction:    topicAction("merge"),
			MoveForums:     moveForums,
			SplitForums:    splitForums,
			SplitPosts:     splitPosts,
		})
	})
}

func (h *handler) replyAvailability(r *http.Request, viewer *appauth.Viewer, topic store.Topic, board store.Forum) (bool, string, error) {
	if !viewer.IsAuthenticated() {
		return false, "Sign in to reply to this topic.", nil
	}
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
		return false, "", nil
	}
	allowed, err := h.forums.Authorizer().Can(r.Context(), viewer, board.ID, forum.PermissionReply)
	if err != nil {
		return false, "", err
	}
	if !allowed {
		return false, "", nil
	}
	if board.IsArchived {
		return false, "This forum is archived and no longer accepts replies.", nil
	}
	if topic.IsLocked {
		return false, "This topic is locked and no longer accepts replies.", nil
	}
	if !viewer.CanWrite() {
		return false, "Verify your email address before you can reply.", nil
	}
	return true, "", nil
}

func (h *handler) postPermalink(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	if !h.requireBoardService(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	perPage, err := h.postsPerPage(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	result, err := h.forums.GetPostPermalink(r.Context(), viewer, id, perPage)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
			return
		}
		h.renderBoardError(w, r, err)
		return
	}
	location := topicHref(result.Topic)
	if result.Page > 1 {
		location = fmt.Sprintf("%s?page=%d", location, result.Page)
	}
	location = fmt.Sprintf("%s#post-%d", location, result.Post.ID)
	// The target page depends on the viewer's posts-per-page setting, so keep
	// this a non-cacheable temporary redirect instead of a permanent one.
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Add("Vary", "Cookie")
	http.Redirect(w, r, location, http.StatusFound)
}
