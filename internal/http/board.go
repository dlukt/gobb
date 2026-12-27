package http

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

const (
	defaultTopicsPerPage   int64 = 30
	defaultPostsPerPage    int64 = 20
	defaultMinPostsPerPage int64 = 5
	defaultMaxPostsPerPage int64 = 100
	defaultDateFormat            = "2006-01-02 15:04"
)

func (h *handler) home(w http.ResponseWriter, r *http.Request) {
	viewer := appauth.ViewerFromContext(r.Context())
	var groups []forum.CategoryGroup
	var canSearch bool
	if h.forums != nil {
		var err error
		groups, err = h.forums.ListCategoryGroups(r.Context(), viewer)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		if len(groups) > 0 {
			canSearch, err = h.forums.Authorizer().CanGlobal(r.Context(), viewer, forum.GlobalPermissionSearch)
			if err != nil {
				h.renderBoardError(w, r, err)
				return
			}
		}
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	sections := make([]pages.CategorySection, 0, len(groups))
	var stats pages.BoardStatistics
	for _, group := range groups {
		forums := make([]pages.ForumSummary, 0, len(group.Forums))
		for _, listing := range group.Forums {
			summary := forumSummary(listing, formatter)
			forums = append(forums, summary)
			stats.ForumCount++
			stats.TopicCount += summary.TopicCount
			stats.PostCount += summary.PostCount
		}
		sections = append(sections, pages.CategorySection{
			HeadingID:   fmt.Sprintf("category-%d", group.Category.ID),
			Title:       group.Category.Title,
			Href:        categoryHref(group.Category),
			Description: group.Category.Description,
			Forums:      forums,
		})
	}
	h.renderPage(w, r, http.StatusOK, "", "", "/", func(page layouts.Page) templ.Component {
		return pages.Home(pages.HomeData{
			Page:              page,
			Breadcrumbs:       []partials.Breadcrumb{{Label: "Board index"}},
			Categories:        sections,
			Statistics:        stats,
			CanSearch:         canSearch,
			CanMarkAllRead:    viewer.IsAuthenticated(),
			MarkAllReadAction: "/forums/mark-all-read",
		})
	})
}

func (h *handler) category(w http.ResponseWriter, r *http.Request) {
	id, _, ok := parseIDSlug(r.PathValue("idSlug"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	category, ok := h.requireVisibleCategory(w, r, id)
	if !ok {
		return
	}
	canonical := categoryHref(category)
	if r.URL.Path != canonical {
		redirectCanonical(w, r, canonical)
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	group, err := h.forums.GetCategoryGroup(r.Context(), viewer, category.ID)
	if err != nil {
		h.renderLookupError(w, r, err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	forums := make([]pages.ForumSummary, 0, len(group.Forums))
	for _, listing := range group.Forums {
		forums = append(forums, forumSummary(listing, formatter))
	}
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: group.Category.Title},
	}
	h.renderPage(w, r, http.StatusOK, group.Category.Title, group.Category.Description, canonical, func(page layouts.Page) templ.Component {
		return pages.Category(pages.CategoryData{
			Page:                page,
			Breadcrumbs:         breadcrumbs,
			CategoryTitle:       group.Category.Title,
			CategoryDescription: group.Category.Description,
			Forums:              forums,
		})
	})
}

func (h *handler) forum(w http.ResponseWriter, r *http.Request) {
	id, _, ok := parseIDSlug(r.PathValue("idSlug"))
	if !ok {
		h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		return
	}
	board, ok := h.requireVisibleForum(w, r, id)
	if !ok {
		return
	}
	canonical := forumHref(board)
	if r.URL.Path != canonical {
		redirectCanonical(w, r, canonical)
		return
	}
	pageNumber := parsePageNumber(r.URL.Query().Get("page"))
	perPage, err := h.topicsPerPage(r.Context())
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	result, err := h.forums.GetForumTopicsPage(r.Context(), viewer, board.ID, pageNumber, perPage)
	if err != nil {
		if errors.Is(err, forum.ErrPageOutOfRange) || errors.Is(err, store.ErrNotFound) {
			h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
			return
		}
		h.renderBoardError(w, r, err)
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	topics := make([]pages.TopicRow, 0, len(result.Topics))
	for _, listing := range result.Topics {
		row := pages.TopicRow{
			Title:     listing.Topic.Title,
			Href:      topicHref(listing.Topic),
			IsPinned:  listing.Topic.IsPinned,
			IsLocked:  listing.Topic.IsLocked,
			IsDeleted: listing.Topic.DeletedAt != nil,
			Replies:   listing.Topic.ReplyCount,
			Views:     listing.Topic.ViewCount,
			Unread:    listing.Unread,
		}
		if result.CanModerate && listing.Topic.DeletedAt != nil {
			row.RestoreAction = fmt.Sprintf("/mod/topics/%d/restore", listing.Topic.ID)
		}
		if listing.Author != nil {
			row.AuthorName = listing.Author.Username
			row.AuthorHref = userHref(*listing.Author)
		}
		if listing.LastPoster != nil {
			row.LastPosterName = listing.LastPoster.Username
			row.LastPosterHref = userHref(*listing.LastPoster)
		}
		lastPostAt := listing.Topic.LastPostAt
		if lastPostAt == nil {
			created := listing.Topic.CreatedAt
			lastPostAt = &created
		}
		row.LastPostTime = formatter.Time(lastPostAt)
		topics = append(topics, row)
	}
	canonicalPath := canonical
	if result.Page > 1 {
		canonicalPath = fmt.Sprintf("%s?page=%d", canonical, result.Page)
	}
	canPostTopic := false
	if viewer.IsAuthenticated() && viewer.CanWrite() && !result.Forum.IsArchived {
		allowed, err := h.forums.Authorizer().Can(r.Context(), viewer, result.Forum.ID, forum.PermissionPostTopic)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		canPostTopic = allowed
	}
	var (
		canSubscribe  bool
		subscribeData pages.ForumSubscribeData
	)
	if viewer.IsAuthenticated() {
		subscribed, err := h.forums.IsForumSubscribed(r.Context(), viewer, result.Forum.ID)
		if err != nil {
			h.renderBoardError(w, r, err)
			return
		}
		canSubscribe = true
		subscribeData = pages.ForumSubscribeData{
			Subscribed: subscribed,
			Action:     fmt.Sprintf("/forums/%d/subscribe", result.Forum.ID),
		}
	}
	newTopicHref := fmt.Sprintf("/new-topic?forum=%d", result.Forum.ID)
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: result.Category.Title, Href: categoryHref(result.Category)},
	}
	if result.ParentForum != nil {
		breadcrumbs = append(breadcrumbs, partials.Breadcrumb{Label: result.ParentForum.Title, Href: forumHref(*result.ParentForum)})
	}
	breadcrumbs = append(breadcrumbs, partials.Breadcrumb{Label: result.Forum.Title})
	pagination := paginationData(canonical, result.Page, result.TotalPages)
	h.renderPage(w, r, http.StatusOK, result.Forum.Title, result.Forum.Description, canonicalPath, func(page layouts.Page) templ.Component {
		return pages.Forum(pages.ForumData{
			Page:             page,
			Breadcrumbs:      breadcrumbs,
			ForumTitle:       result.Forum.Title,
			ForumDescription: result.Forum.Description,
			TotalTopics:      result.TotalTopics,
			Topics:           topics,
			Pagination:       pagination,
			HasTopics:        len(topics) > 0,
			CanPostTopic:     canPostTopic,
			NewTopicHref:     newTopicHref,
			CanMarkRead:      viewer.IsAuthenticated(),
			MarkReadAction:   fmt.Sprintf("/forums/%d/mark-read", result.Forum.ID),
			CanSubscribe:     canSubscribe,
			Subscribe:        subscribeData,
			IsArchived:       result.Forum.IsArchived,
		})
	})
}

func (h *handler) renderBoardError(w http.ResponseWriter, r *http.Request, err error) {
	h.logger.Error("load board page failed", "method", r.Method, "path", r.URL.Path, "error", err)
	h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
}

type dateFormatter struct {
	layout   string
	location *time.Location
}

func (f dateFormatter) Time(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.In(f.location).Format(f.layout)
}

func (f dateFormatter) TimeValue(value time.Time) string {
	return value.In(f.location).Format(f.layout)
}

func (h *handler) displayFormatter(ctx context.Context, viewer *appauth.Viewer) (dateFormatter, error) {
	layout, err := h.dateLayout(ctx)
	if err != nil {
		return dateFormatter{}, err
	}
	timezone := ""
	if h.store != nil && viewer != nil && viewer.IsAuthenticated() {
		settings, err := h.store.GetUserSettings(ctx, string(viewer.User.ID))
		switch {
		case err == nil:
			timezone = strings.TrimSpace(settings.Timezone)
		case errors.Is(err, store.ErrNotFound):
		default:
			return dateFormatter{}, err
		}
	}
	if timezone == "" {
		timezone, err = h.stringSetting(ctx, "locale.default_timezone", "UTC")
		if err != nil {
			return dateFormatter{}, err
		}
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		location = time.UTC
	}
	return dateFormatter{layout: layout, location: location}, nil
}

func (h *handler) dateLayout(ctx context.Context) (string, error) {
	layout := defaultDateFormat
	if h.store == nil {
		return layout, nil
	}
	raw, err := h.store.GetSetting(ctx, "locale.date_format")
	switch {
	case err == nil:
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			layout = trimmed
		}
	case errors.Is(err, store.ErrNotFound):
	default:
		return "", err
	}
	return layout, nil
}

func (h *handler) topicsPerPage(ctx context.Context) (int64, error) {
	return h.positiveIntSetting(ctx, "pagination.topics_per_page", defaultTopicsPerPage)
}

func (h *handler) positiveIntSetting(ctx context.Context, key string, fallback int64) (int64, error) {
	if h.store == nil {
		return fallback, nil
	}
	raw, err := h.store.GetSetting(ctx, key)
	switch {
	case err == nil:
		if n, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); parseErr == nil && n > 0 {
			return n, nil
		}
	case errors.Is(err, store.ErrNotFound):
	default:
		return 0, err
	}
	return fallback, nil
}

func (h *handler) postsPerPage(ctx context.Context, viewer *appauth.Viewer) (int64, error) {
	perPage, err := h.positiveIntSetting(ctx, "pagination.posts_per_page", defaultPostsPerPage)
	if err != nil {
		return 0, err
	}
	if h.store == nil || viewer == nil || !viewer.IsAuthenticated() {
		return perPage, nil
	}
	settings, err := h.store.GetUserSettings(ctx, string(viewer.User.ID))
	if errors.Is(err, store.ErrNotFound) {
		return perPage, nil
	}
	if err != nil {
		return 0, err
	}
	if settings.PostsPerPage == nil || *settings.PostsPerPage <= 0 {
		return perPage, nil
	}
	override := *settings.PostsPerPage
	minPerPage, err := h.positiveIntSetting(ctx, "pagination.min_posts_per_page", defaultMinPostsPerPage)
	if err != nil {
		return 0, err
	}
	maxPerPage, err := h.positiveIntSetting(ctx, "pagination.max_posts_per_page", defaultMaxPostsPerPage)
	if err != nil {
		return 0, err
	}
	if override < minPerPage {
		override = minPerPage
	}
	if maxPerPage >= minPerPage && override > maxPerPage {
		override = maxPerPage
	}
	return override, nil
}

func parseIDSlug(segment string) (int64, string, bool) {
	rawID, slug, _ := strings.Cut(segment, "-")
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || id <= 0 {
		return 0, "", false
	}
	return id, slug, true
}

func parsePageNumber(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 1
	}
	page, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || page < 1 {
		return 1
	}
	return page
}

func redirectCanonical(w http.ResponseWriter, r *http.Request, canonical string) {
	if r.URL.RawQuery != "" && safeRedirectQuery(r.URL.RawQuery) {
		canonical += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, canonical, http.StatusMovedPermanently)
}

// safeRedirectQuery rejects ASCII control characters so an invalid or
// hand-crafted request target cannot inject headers through Location.
func safeRedirectQuery(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x20 || raw[i] == 0x7f {
			return false
		}
	}
	return true
}

func paginationData(base string, page, totalPages int64) partials.PaginationData {
	data := partials.PaginationData{Page: page, TotalPages: totalPages}
	if page > 1 {
		data.PrevHref = pageHref(base, page-1)
	}
	if page < totalPages {
		data.NextHref = pageHref(base, page+1)
	}
	return data
}

func pageHref(base string, page int64) string {
	if page <= 1 {
		return base
	}
	separator := "?"
	if strings.Contains(base, "?") {
		separator = "&"
	}
	return fmt.Sprintf("%s%spage=%d", base, separator, page)
}

func (h *handler) parentForumBreadcrumb(r *http.Request, viewer *appauth.Viewer, board store.Forum) (partials.Breadcrumb, bool, error) {
	if board.ParentForumID == nil || h.forums == nil {
		return partials.Breadcrumb{}, false, nil
	}
	parent, err := h.forums.GetForum(r.Context(), viewer, *board.ParentForumID)
	if errors.Is(err, store.ErrNotFound) {
		return partials.Breadcrumb{}, false, nil
	}
	if err != nil {
		return partials.Breadcrumb{}, false, err
	}
	if parent.CategoryID != board.CategoryID {
		return partials.Breadcrumb{}, false, nil
	}
	return partials.Breadcrumb{Label: parent.Title, Href: forumHref(parent)}, true, nil
}

func forumSummary(listing forum.ForumListing, formatter dateFormatter) pages.ForumSummary {
	summary := pages.ForumSummary{
		Title:       listing.Forum.Title,
		Href:        forumHref(listing.Forum),
		Description: listing.Forum.Description,
		TopicCount:  listing.Forum.TopicCount,
		PostCount:   listing.Forum.PostCount,
		IsArchived:  listing.Forum.IsArchived,
		Unread:      listing.Unread,
		Depth:       listing.Depth,
	}
	if listing.LastPost != nil {
		summary.HasLastPost = true
		summary.LastTopicTitle = listing.LastPost.TopicTitle
		summary.LastTopicHref = fmt.Sprintf("/t/%d-%s", listing.LastPost.TopicID, url.PathEscape(listing.LastPost.TopicSlug))
		if listing.LastPost.PostID != nil {
			summary.LastPostHref = fmt.Sprintf("/p/%d", *listing.LastPost.PostID)
		}
		if listing.LastPost.At != nil {
			summary.LastPostTime = formatter.TimeValue(*listing.LastPost.At)
			summary.LastPostDateTime = listing.LastPost.At.UTC().Format(time.RFC3339)
		}
		if listing.LastPost.Author != nil {
			summary.LastPosterName = listing.LastPost.Author.Username
			summary.LastPosterHref = userHref(*listing.LastPost.Author)
		}
	}
	return summary
}

func categoryHref(category store.Category) string {
	return fmt.Sprintf("/c/%d-%s", category.ID, url.PathEscape(category.Slug))
}

func forumHref(board store.Forum) string {
	return fmt.Sprintf("/f/%d-%s", board.ID, url.PathEscape(board.Slug))
}

func topicHref(topic store.Topic) string {
	return fmt.Sprintf("/t/%d-%s", topic.ID, url.PathEscape(topic.Slug))
}

func userHref(user forum.UserSummary) string {
	return fmt.Sprintf("/u/%s-%s", url.PathEscape(user.ID), url.PathEscape(user.Username))
}
