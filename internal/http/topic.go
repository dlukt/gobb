package http

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/a-h/templ"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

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
	canonical := topicHref(topic)
	if r.URL.Path != canonical {
		redirectCanonical(w, r, canonical)
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	pageNumber := parsePageNumber(r.URL.Query().Get("page"))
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
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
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
		if post.EditedAt != nil && post.EditCount > 0 {
			card.EditedAt = formatter.Time(post.EditedAt)
		}
		if listing.Author != nil {
			card.AuthorName = listing.Author.User.Username
			card.AuthorHref = userHref(listing.Author.User)
			card.AuthorPostCount = listing.Author.PostCount
			joined := listing.Author.JoinedAt
			card.AuthorJoined = formatter.Time(&joined)
			card.AuthorSignatureMD = listing.Author.SignatureMD
			card.AuthorSignatureHTML = listing.Author.SignatureHTML
		}
		posts = append(posts, card)
	}
	canonicalPath := canonical
	if result.Page > 1 {
		canonicalPath = fmt.Sprintf("%s?page=%d", canonical, result.Page)
	}
	breadcrumbs := []partials.Breadcrumb{
		{Label: "Forums", Href: "/"},
		{Label: result.Category.Title, Href: categoryHref(result.Category)},
		{Label: result.Forum.Title, Href: forumHref(result.Forum)},
		{Label: result.Topic.Title},
	}
	pagination := paginationData(canonical, result.Page, result.TotalPages)
	h.renderPage(w, r, http.StatusOK, result.Topic.Title, "", canonicalPath, func(page layouts.Page) templ.Component {
		return pages.Topic(pages.TopicData{
			Page:        page,
			Breadcrumbs: breadcrumbs,
			TopicTitle:  result.Topic.Title,
			IsPinned:    result.Topic.IsPinned,
			IsLocked:    result.Topic.IsLocked,
			Posts:       posts,
			Pagination:  pagination,
			HasPosts:    len(posts) > 0,
		})
	})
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
