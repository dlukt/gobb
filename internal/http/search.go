package http

import (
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
	appsearch "github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/views/layouts"
	"github.com/dlukt/gobb/internal/views/pages"
	"github.com/dlukt/gobb/internal/views/partials"
)

const (
	defaultSearchPerMinute = 20
)

func (h *handler) registerSearchRoutes() {
	h.mux.HandleFunc("GET /search", h.searchPage)
}

func (h *handler) requireSearchPermission(w http.ResponseWriter, r *http.Request) bool {
	if !h.requireBoardService(w, r) {
		return false
	}
	viewer := appauth.ViewerFromContext(r.Context())
	allowed, err := h.forums.Authorizer().CanGlobal(r.Context(), viewer, forum.GlobalPermissionSearch)
	if err != nil {
		h.logger.Error("check search permission failed", "method", r.Method, "path", r.URL.Path, "error", err)
		h.renderStatus(w, r, http.StatusInternalServerError, "Something went wrong", "An unexpected error occurred. Please try again.")
		return false
	}
	if !allowed {
		h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to use search.")
		return false
	}
	return true
}

func searchQueryValues(query, forumValue, author, sortMode string) url.Values {
	values := url.Values{}
	if query != "" {
		values.Set("q", query)
	}
	if forumValue != "" {
		values.Set("forum", forumValue)
	}
	if author != "" {
		values.Set("author", author)
	}
	if sortMode != "" && sortMode != appsearch.SortRelevance {
		values.Set("sort", sortMode)
	}
	return values
}

func cloneSearchValues(values url.Values) url.Values {
	clone := make(url.Values, len(values))
	for key, vals := range values {
		clone[key] = append([]string(nil), vals...)
	}
	return clone
}

func searchPageHref(values url.Values, page int64) string {
	clone := cloneSearchValues(values)
	if page > 1 {
		clone.Set("page", strconv.FormatInt(page, 10))
	} else {
		clone.Del("page")
	}
	encoded := clone.Encode()
	if encoded == "" {
		return "/search"
	}
	return "/search?" + encoded
}

func (h *handler) searchPage(w http.ResponseWriter, r *http.Request) {
	if !h.requireSearchPermission(w, r) {
		return
	}
	viewer := appauth.ViewerFromContext(r.Context())
	visibleForums, err := h.forums.ListForums(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	forumOptions := make([]pages.Option, 0, len(visibleForums)+1)
	forumOptions = append(forumOptions, pages.Option{Value: "", Label: "All forums"})
	for _, board := range visibleForums {
		forumOptions = append(forumOptions, pages.Option{Value: strconv.FormatInt(board.ID, 10), Label: board.Title})
	}
	rawQuery := r.URL.Query().Get("q")
	rawForum := strings.TrimSpace(r.URL.Query().Get("forum"))
	rawAuthor := r.URL.Query().Get("author")
	rawSort := r.URL.Query().Get("sort")
	pageNumber := parsePageNumber(r.URL.Query().Get("page"))
	sortOptions := []pages.Option{
		{Value: appsearch.SortRelevance, Label: "Relevance"},
		{Value: appsearch.SortRecent, Label: "Recent"},
	}
	if strings.TrimSpace(rawQuery) == "" {
		h.renderSearch(w, r, http.StatusOK, pages.SearchData{
			Query:       rawQuery,
			Forum:       rawForum,
			Forums:      forumOptions,
			Author:      rawAuthor,
			Sort:        "relevance",
			SortOptions: sortOptions,
		}, nil)
		return
	}
	if !h.checkRateLimit(w, r, "search", "rate_limit.search_per_minute", defaultSearchPerMinute, time.Minute) {
		return
	}
	var forumID int64
	if rawForum != "" {
		parsed, ok := parsePositiveInt(rawForum)
		if !ok {
			h.renderSearch(w, r, http.StatusBadRequest, pages.SearchData{
				Query:       rawQuery,
				QueryError:  "",
				Forum:       rawForum,
				ForumError:  "Choose a valid forum.",
				Forums:      forumOptions,
				Author:      rawAuthor,
				Sort:        "relevance",
				SortOptions: sortOptions,
			}, nil)
			return
		}
		forumID = parsed
	}
	page, err := h.forums.Search(r.Context(), viewer, forum.SearchInput{
		Query:   rawQuery,
		ForumID: forumID,
		Author:  rawAuthor,
		Sort:    rawSort,
		Page:    pageNumber,
	})
	if err != nil {
		var validation *forum.ValidationError
		if errors.As(err, &validation) {
			data := pages.SearchData{
				Query:       rawQuery,
				Forums:      forumOptions,
				Author:      rawAuthor,
				Sort:        "relevance",
				SortOptions: sortOptions,
			}
			if validation.Field == "forum" {
				data.Forum = rawForum
				data.ForumError = validation.Message
			} else {
				data.Forum = rawForum
				data.QueryError = validation.Message
			}
			h.renderSearch(w, r, http.StatusBadRequest, data, nil)
			return
		}
		switch {
		case errors.Is(err, store.ErrNotFound):
			h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		case errors.Is(err, forum.ErrForbidden):
			h.renderStatus(w, r, http.StatusForbidden, "Permission denied", "You do not have permission to use search.")
		case errors.Is(err, forum.ErrPageOutOfRange):
			h.renderStatus(w, r, http.StatusNotFound, "Page not found", "The page you requested could not be found.")
		default:
			h.renderBoardError(w, r, err)
		}
		return
	}
	formatter, err := h.displayFormatter(r.Context(), viewer)
	if err != nil {
		h.renderBoardError(w, r, err)
		return
	}
	forumValue := ""
	if page.SelectedForum != nil {
		forumValue = strconv.FormatInt(page.SelectedForum.ID, 10)
	}
	values := searchQueryValues(page.Query, forumValue, page.Author, page.Sort)
	pagination := partials.PaginationData{Page: page.Page, TotalPages: page.TotalPages}
	if page.Page > 1 {
		pagination.PrevHref = searchPageHref(values, page.Page-1)
	}
	if page.Page < page.TotalPages {
		pagination.NextHref = searchPageHref(values, page.Page+1)
	}
	items := make([]pages.SearchResultItem, 0, len(page.Results))
	for _, result := range page.Results {
		topicForHref := store.Topic{ID: result.TopicID, Slug: result.TopicSlug}
		boardForHref := store.Forum{ID: result.ForumID, Slug: result.ForumSlug}
		categoryForHref := store.Category{ID: result.CategoryID, Slug: result.CategorySlug}
		item := pages.SearchResultItem{
			TopicTitle:    result.TopicTitle,
			TopicHref:     fmt.Sprintf("%s#post-%d", topicHref(topicForHref), result.PostID),
			ForumTitle:    result.ForumTitle,
			ForumHref:     forumHref(boardForHref),
			CategoryTitle: result.CategoryTitle,
			CategoryHref:  categoryHref(categoryForHref),
			AuthorName:    result.Author.Username,
			PostedAt:      formatter.TimeValue(result.CreatedAt),
			PostNumber:    result.PostNumber,
			ExcerptHTML:   result.ExcerptHTML,
		}
		if item.AuthorName == "" {
			item.AuthorName = "Unknown user"
		} else {
			item.AuthorHref = userHref(result.Author)
		}
		items = append(items, item)
	}
	canonicalValues := cloneSearchValues(values)
	if page.Page > 1 {
		canonicalValues.Set("page", strconv.FormatInt(page.Page, 10))
	}
	canonical := "/search"
	if encoded := canonicalValues.Encode(); encoded != "" {
		canonical = "/search?" + encoded
	}
	h.renderSearch(w, r, http.StatusOK, pages.SearchData{
		Query:       page.Query,
		Forum:       forumValue,
		Forums:      forumOptions,
		Author:      page.Author,
		Sort:        page.Sort,
		SortOptions: sortOptions,
		HasSearched: true,
		Results:     items,
		Total:       page.Total,
		Pagination:  pagination,
	}, &canonical)
}

func (h *handler) renderSearch(w http.ResponseWriter, r *http.Request, status int, data pages.SearchData, canonical *string) {
	canonicalPath := r.URL.Path
	if canonical != nil {
		canonicalPath = *canonical
	}
	w.Header().Set("Cache-Control", accountPageCacheControl)
	breadcrumbs := []partials.Breadcrumb{{Label: "Forums", Href: "/"}, {Label: "Search"}}
	data.Breadcrumbs = breadcrumbs
	h.renderPage(w, r, status, "Search", "Search topic titles and posts.", canonicalPath, func(page layouts.Page) templ.Component {
		data.Page = page
		return pages.Search(data)
	})
}
