package forum

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/markdown"
	appsearch "github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
)

const (
	// DefaultSearchResultsPerPage is the fallback search page size.
	DefaultSearchResultsPerPage int64 = 20
	defaultSearchMinQueryLength int64 = 3
	defaultSearchMaxQueryLength int64 = 200
	defaultSearchExcerptLength  int64 = 200
)

// SearchInput contains one search request and its optional filters.
type SearchInput struct {
	Query   string
	ForumID int64
	Author  string
	Sort    string
	Page    int64
}

// SearchResult is one visible matching post with its display context and safe
// highlighted plain-text excerpt.
type SearchResult struct {
	PostID        int64
	PostNumber    int64
	TopicID       int64
	TopicTitle    string
	TopicSlug     string
	ForumID       int64
	ForumTitle    string
	ForumSlug     string
	CategoryID    int64
	CategoryTitle string
	CategorySlug  string
	Author        UserSummary
	CreatedAt     time.Time
	ExcerptHTML   string
}

// SearchPage is one page of permission-filtered search results.
type SearchPage struct {
	Query         string
	Sort          string
	Author        string
	SelectedForum *store.Forum
	Results       []SearchResult
	Total         int64
	Page          int64
	PerPage       int64
	TotalPages    int64
}

func searchSettingInt(ctx context.Context, st store.Store, key string, fallback int64) (int64, error) {
	raw, err := st.GetSetting(ctx, key)
	switch {
	case err == nil:
		if value, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); parseErr == nil && value > 0 {
			return value, nil
		}
		return fallback, nil
	case errors.Is(err, store.ErrNotFound):
		return fallback, nil
	default:
		return 0, err
	}
}

func normalizeSearchSort(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case appsearch.SortRecent, "recency":
		return appsearch.SortRecent
	default:
		return appsearch.SortRelevance
	}
}

// Search returns one page of full-text post results filtered by the viewer's
// forum visibility, optional forum and author filters, and search settings.
func (s *Service) Search(ctx context.Context, viewer *auth.Viewer, input SearchInput) (SearchPage, error) {
	if err := s.access.RequireGlobal(ctx, viewer, GlobalPermissionSearch); err != nil {
		return SearchPage{}, err
	}
	minLen, err := searchSettingInt(ctx, s.store, "search.min_query_length", defaultSearchMinQueryLength)
	if err != nil {
		return SearchPage{}, err
	}
	maxLen, err := searchSettingInt(ctx, s.store, "search.max_query_length", defaultSearchMaxQueryLength)
	if err != nil {
		return SearchPage{}, err
	}
	perPage, err := searchSettingInt(ctx, s.store, "search.results_per_page", DefaultSearchResultsPerPage)
	if err != nil {
		return SearchPage{}, err
	}
	excerptLen, err := searchSettingInt(ctx, s.store, "search.excerpt_length", defaultSearchExcerptLength)
	if err != nil {
		return SearchPage{}, err
	}
	query, err := appsearch.NormalizeQuery(input.Query, int(minLen), int(maxLen))
	if err != nil {
		return SearchPage{}, &ValidationError{Field: "q", Message: err.Error()}
	}
	if input.ForumID < 0 {
		return SearchPage{}, &ValidationError{Field: "forum", Message: "Choose a valid forum."}
	}
	sortMode := normalizeSearchSort(input.Sort)
	pageNumber := input.Page
	if pageNumber < 1 {
		pageNumber = 1
	}
	page := SearchPage{
		Query:   query,
		Sort:    sortMode,
		Author:  strings.TrimSpace(input.Author),
		Results: make([]SearchResult, 0),
		Page:    pageNumber,
		PerPage: perPage,
	}
	var forumIDs []int64
	if input.ForumID > 0 {
		board, err := s.GetForum(ctx, viewer, input.ForumID)
		if err != nil {
			return SearchPage{}, err
		}
		page.SelectedForum = &board
		forumIDs = []int64{board.ID}
	} else {
		visibility, err := s.access.ViewableForums(ctx, viewer)
		if err != nil {
			return SearchPage{}, err
		}
		if visibility.All {
			forums, err := s.store.ListForums(ctx)
			if err != nil {
				return SearchPage{}, err
			}
			forumIDs = make([]int64, 0, len(forums))
			for _, board := range forums {
				forumIDs = append(forumIDs, board.ID)
			}
		} else {
			forumIDs = make([]int64, 0, len(visibility.IDs))
			for id := range visibility.IDs {
				forumIDs = append(forumIDs, id)
			}
			sort.Slice(forumIDs, func(i, j int) bool { return forumIDs[i] < forumIDs[j] })
		}
	}

	authorID := ""
	authorMissing := false
	if rawAuthor := strings.TrimSpace(input.Author); rawAuthor != "" {
		name := strings.TrimPrefix(rawAuthor, "@")
		if name == "" {
			authorMissing = true
		} else {
			refs, err := s.store.LookupUserRefsByUsernames(ctx, []string{name})
			if err != nil {
				return SearchPage{}, err
			}
			if ref, ok := refs[strings.ToLower(name)]; ok {
				authorID = ref.ID
			} else if _, parseErr := uuid.Parse(name); parseErr == nil {
				account, err := s.store.GetUserAccountByID(ctx, name)
				switch {
				case err == nil:
					authorID = account.ID
				case errors.Is(err, store.ErrNotFound):
					authorMissing = true
				default:
					return SearchPage{}, err
				}
			} else {
				authorMissing = true
			}
		}
	}

	if len(forumIDs) == 0 || authorMissing || len(appsearch.Terms(query)) == 0 {
		if pageNumber > 1 {
			return SearchPage{}, ErrPageOutOfRange
		}
		return page, nil
	}
	if pageNumber-1 > (int64(1<<63-1))/perPage {
		return SearchPage{}, ErrPageOutOfRange
	}
	offset := (pageNumber - 1) * perPage
	rows, total, err := s.store.SearchPosts(ctx, store.PostSearchFilter{
		Query:        query,
		ForumIDs:     forumIDs,
		AuthorUserID: authorID,
		Sort:         sortMode,
		Limit:        perPage,
		Offset:       offset,
	})
	if err != nil {
		return SearchPage{}, err
	}
	var totalPages int64
	if total > 0 {
		totalPages = (total-1)/perPage + 1
	}
	if pageNumber > totalPages && !(pageNumber == 1 && totalPages == 0) {
		return SearchPage{}, ErrPageOutOfRange
	}
	page.Total = total
	page.TotalPages = totalPages

	authorIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.AuthorUserID != "" {
			authorIDs = append(authorIDs, row.AuthorUserID)
		}
	}
	usernames, err := s.store.LookupUsernames(ctx, authorIDs)
	if err != nil {
		return SearchPage{}, err
	}
	markdownConfig, err := s.markdownConfig(ctx)
	if err != nil {
		return SearchPage{}, err
	}
	page.Results = make([]SearchResult, 0, len(rows))
	for _, row := range rows {
		plain := markdown.PlainTextWithConfig(row.BodyMD, markdownConfig)
		page.Results = append(page.Results, SearchResult{
			PostID:        row.PostID,
			PostNumber:    row.PostNumber,
			TopicID:       row.TopicID,
			TopicTitle:    row.TopicTitle,
			TopicSlug:     row.TopicSlug,
			ForumID:       row.ForumID,
			ForumTitle:    row.ForumTitle,
			ForumSlug:     row.ForumSlug,
			CategoryID:    row.CategoryID,
			CategoryTitle: row.CategoryTitle,
			CategorySlug:  row.CategorySlug,
			Author:        UserSummary{ID: row.AuthorUserID, Username: usernames[row.AuthorUserID]},
			CreatedAt:     row.CreatedAt,
			ExcerptHTML:   appsearch.HighlightExcerpt(plain, query, int(excerptLen)),
		})
	}
	return page, nil
}

func syncPostSearch(ctx context.Context, tx store.Store, post store.Post, topicTitle string) error {
	return appsearch.SyncPost(ctx, tx, post, topicTitle)
}

// RebuildSearchIndex replaces the full-text search index from all non-deleted
// posts in one transaction and returns the number of indexed posts.
func (s *Service) RebuildSearchIndex(ctx context.Context) (int64, error) {
	var count int64
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		n, err := appsearch.RebuildIndex(ctx, tx)
		if err != nil {
			return err
		}
		count = n
		return nil
	})
	return count, err
}
