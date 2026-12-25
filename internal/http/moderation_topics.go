package http

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
)

const mergeTargetsPerPage int64 = 20

type splitTopicDraft struct {
	title   string
	forumID int64
	postIDs []int64
	page    int64
}

func (h *handler) requireModerationPickerTopic(w http.ResponseWriter, r *http.Request, id int64) (store.Topic, store.Forum, bool) {
	topic, ok := h.requireVisibleTopic(w, r, id)
	if !ok {
		return store.Topic{}, store.Forum{}, false
	}
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
		h.notFound(r, w)
		return store.Topic{}, store.Forum{}, false
	}
	board, ok := h.requireForumPermission(w, r, topic.ForumID, forum.PermissionModerate)
	return topic, board, ok
}

func moderationTopicData(topic store.Topic, forumTitle string) pages.ModerationTopic {
	return pages.ModerationTopic{ID: topic.ID, Title: topic.Title, Href: topicHref(topic), Forum: forumTitle}
}

func (h *handler) modTopicSplitPicker(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok {
		return
	}
	draft := splitTopicDraft{page: parsePageNumber(r.URL.Query().Get("page"))}
	h.renderSplitPicker(w, r, id, draft, http.StatusOK, "")
}

func (h *handler) renderSplitPicker(w http.ResponseWriter, r *http.Request, id int64, draft splitTopicDraft, status int, message string) {
	source, board, ok := h.requireModerationPickerTopic(w, r, id)
	if !ok {
		return
	}

	ctx := r.Context()
	viewer := appauth.ViewerFromContext(ctx)
	perPage, err := h.postsPerPage(ctx, viewer)
	if err != nil {
		h.renderModerationError(w, r, "split_picker", err)
		return
	}
	result, err := h.forums.GetTopicPage(ctx, viewer, id, draft.page, perPage)
	if errors.Is(err, forum.ErrPageOutOfRange) {
		h.notFound(r, w)
		return
	}
	if err != nil {
		h.renderModerationError(w, r, "split_picker", err)
		return
	}
	if result.Topic.ForumID != source.ForumID || result.Topic.DeletedAt != nil || result.Topic.MergedIntoTopicID != nil {
		h.notFound(r, w)
		return
	}
	forums, err := h.moderationForumOptions(ctx, viewer)
	if err != nil {
		h.renderModerationError(w, r, "split_picker", err)
		return
	}
	formatter, err := h.displayFormatter(ctx, viewer)
	if err != nil {
		h.renderModerationError(w, r, "split_picker", err)
		return
	}
	markdownConfig, err := markdown.ConfigFromStore(ctx, h.store)
	if err != nil {
		h.renderModerationError(w, r, "split_picker", err)
		return
	}

	selected := make(map[int64]bool, len(draft.postIDs))
	for _, postID := range draft.postIDs {
		selected[postID] = true
	}
	replies := make([]pages.SplitReplyOption, 0, len(result.Posts))
	for _, listing := range result.Posts {
		post := listing.Post
		if post.PostNumber <= 1 || post.DeletedAt != nil || post.ForumID != source.ForumID {
			continue
		}
		author := "Unknown author"
		if listing.Author != nil {
			author = listing.Author.User.Username
		}
		replies = append(replies, pages.SplitReplyOption{
			ID:         post.ID,
			PostNumber: post.PostNumber,
			Author:     author,
			PostedAt:   formatter.Time(&post.CreatedAt),
			Excerpt:    reportExcerpt(post.BodyMD, markdownConfig),
			Selected:   selected[post.ID],
		})
		delete(selected, post.ID)
	}
	otherIDs := make([]int64, 0, len(selected))
	for _, postID := range draft.postIDs {
		if selected[postID] {
			otherIDs = append(otherIDs, postID)
			delete(selected, postID)
		}
	}
	path := topicModerationPath(id, "split")
	if draft.forumID == 0 {
		draft.forumID = source.ForumID
	}
	w.Header().Set("Cache-Control", accountPageCacheControl)
	h.renderPage(w, r, status, "Split topic", "", path, func(page layouts.Page) templ.Component {
		return pages.SplitTopic(pages.SplitTopicData{
			Page:              page,
			Source:            moderationTopicData(result.Topic, board.Title),
			Action:            path,
			Title:             draft.title,
			Destination:       draft.forumID,
			Forums:            forums,
			Replies:           replies,
			SelectedElsewhere: otherIDs,
			CurrentPage:       result.Page,
			TotalPages:        result.TotalPages,
			Error:             message,
		})
	})
}

func (h *handler) modTopicMergePicker(w http.ResponseWriter, r *http.Request) {
	id, ok := h.parseModerationTopicID(w, r)
	if !ok {
		return
	}
	source, sourceForum, ok := h.requireModerationPickerTopic(w, r, id)
	if !ok {
		return
	}
	ctx := r.Context()
	path := topicModerationPath(id, "merge")
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(query) > 200 {
		h.renderModerationError(w, r, "merge_picker", &forum.ValidationError{Field: "q", Message: "Enter at most 200 characters to search topic titles."})
		return
	}
	page := parsePageNumber(r.URL.Query().Get("page"))
	if page-1 > math.MaxInt64/mergeTargetsPerPage {
		h.notFound(r, w)
		return
	}
	searchParams := url.Values{}
	if query != "" {
		searchParams.Set("q", query)
	}
	if page > 1 {
		searchParams.Set("page", strconv.FormatInt(page, 10))
	}
	data := pages.MergeTopicData{
		Source:     moderationTopicData(source, sourceForum.Title),
		Action:     path,
		PickerHref: path,
		Query:      query,
	}
	if search := searchParams.Encode(); search != "" {
		data.PickerHref += "?" + search
	}
	if rawTarget := r.URL.Query().Get("target"); rawTarget != "" {
		targetID, valid := parsePositiveInt(rawTarget)
		if !valid || targetID == id {
			h.renderModerationError(w, r, "merge_picker", &forum.ValidationError{Field: "target_topic_id", Message: "Choose a different topic to merge into."})
			return
		}
		target, targetForum, ok := h.requireModerationPickerTopic(w, r, targetID)
		if !ok {
			return
		}
		if targetForum.IsArchived {
			h.renderModerationError(w, r, "merge_picker", forum.ErrForumArchived)
			return
		}
		destination := moderationTopicData(target, targetForum.Title)
		data.Destination = &destination
	} else {
		options, err := h.moderationForumOptions(ctx, appauth.ViewerFromContext(ctx))
		if err != nil {
			h.renderModerationError(w, r, "merge_picker", err)
			return
		}
		forumIDs := make([]int64, 0, len(options))
		forumNames := make(map[int64]string, len(options))
		for _, option := range options {
			forumIDs = append(forumIDs, option.ID)
			forumNames[option.ID] = option.Title
		}
		targets, total, err := h.store.ListMergeTargets(ctx, id, forumIDs, query, mergeTargetsPerPage, (page-1)*mergeTargetsPerPage)
		if err != nil {
			h.renderModerationError(w, r, "merge_picker", err)
			return
		}
		if len(targets) == 0 && page > 1 {
			h.notFound(r, w)
			return
		}
		var totalPages int64
		if total > 0 {
			totalPages = 1 + (total-1)/mergeTargetsPerPage
		}
		data.Pagination = paginationDataWithQuery(path, searchParams, page, totalPages)
		for _, target := range targets {
			searchParams.Set("target", strconv.FormatInt(target.ID, 10))
			data.Targets = append(data.Targets, pages.MergeTargetOption{
				Topic:       moderationTopicData(target, forumNames[target.ForumID]),
				PreviewHref: path + "?" + searchParams.Encode(),
			})
		}
	}
	w.Header().Set("Cache-Control", accountPageCacheControl)
	h.renderPage(w, r, http.StatusOK, "Merge topic", "", path, func(page layouts.Page) templ.Component {
		data.Page = page
		return pages.MergeTopic(data)
	})
}

func topicModerationPath(id int64, action string) string {
	return fmt.Sprintf("/mod/topics/%d/%s", id, action)
}
