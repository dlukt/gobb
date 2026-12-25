package postgres

import (
	"context"
	"strings"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	appsearch "github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) UpsertPostSearch(ctx context.Context, doc store.PostSearchDocument) error {
	return s.q.UpsertPostSearch(ctx, dbgen.UpsertPostSearchParams{
		PostID:  doc.PostID,
		TopicID: doc.TopicID,
		ForumID: doc.ForumID,
		Title:   doc.Title,
		Body:    doc.Body,
	})
}

func (s *Store) DeletePostSearch(ctx context.Context, postID int64) error {
	return s.q.DeletePostSearch(ctx, postID)
}

func (s *Store) ClearPostSearch(ctx context.Context) error {
	return s.q.ClearPostSearch(ctx)
}

func (s *Store) LockPostSearchForRebuild(ctx context.Context) error {
	return s.q.LockPostSearchForRebuild(ctx)
}

func (s *Store) UpdatePostSearchForumByTopic(ctx context.Context, topicID, forumID int64) error {
	return s.q.UpdatePostSearchForumByTopic(ctx, dbgen.UpdatePostSearchForumByTopicParams{
		TopicID: topicID,
		ForumID: forumID,
	})
}

func (s *Store) UpdatePostSearchTitleByTopic(ctx context.Context, topicID int64, title string) error {
	return s.q.UpdatePostSearchTitleByTopic(ctx, dbgen.UpdatePostSearchTitleByTopicParams{
		TopicID: topicID,
		Title:   title,
	})
}

func (s *Store) ListPostSearchSources(ctx context.Context) ([]store.PostSearchSource, error) {
	rows, err := s.q.ListPostSearchSources(ctx)
	if err != nil {
		return nil, err
	}
	sources := make([]store.PostSearchSource, 0, len(rows))
	for _, row := range rows {
		sources = append(sources, store.PostSearchSource{
			PostID:  row.PostID,
			TopicID: row.TopicID,
			ForumID: row.ForumID,
			Title:   row.Title,
			BodyMD:  row.BodyMd,
		})
	}
	return sources, nil
}

func (s *Store) SearchPosts(ctx context.Context, filter store.PostSearchFilter) ([]store.PostSearchResult, int64, error) {
	if filter.Limit < 0 || filter.Offset < 0 {
		return nil, 0, store.ErrInvalidPagination
	}
	if filter.Limit == 0 || len(filter.ForumIDs) == 0 {
		return []store.PostSearchResult{}, 0, nil
	}
	match := appsearch.PostgresMatchQuery(filter.Query)
	if match == "" {
		return []store.PostSearchResult{}, 0, nil
	}
	var author pgtype.UUID
	if raw := strings.TrimSpace(filter.AuthorUserID); raw != "" {
		uid, err := uuid.Parse(raw)
		if err != nil {
			return nil, 0, err
		}
		author = pgtype.UUID{Bytes: uid, Valid: true}
	}
	results := make([]store.PostSearchResult, 0)
	var total int64
	err := s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		count, err := q.CountSearchPosts(ctx, dbgen.CountSearchPostsParams{
			Query:        match,
			ForumIds:     filter.ForumIDs,
			AuthorUserID: author,
		})
		if err != nil {
			return err
		}
		total = count
		if filter.Sort == appsearch.SortRecent {
			rows, err := q.SearchPostsRecent(ctx, dbgen.SearchPostsRecentParams{
				Query:        match,
				ForumIds:     filter.ForumIDs,
				AuthorUserID: author,
				PageOffset:   filter.Offset,
				PageLimit:    filter.Limit,
			})
			if err != nil {
				return err
			}
			results = make([]store.PostSearchResult, 0, len(rows))
			for _, row := range rows {
				results = append(results, store.PostSearchResult{
					PostID:        row.PostID,
					TopicID:       row.TopicID,
					ForumID:       row.ForumID,
					AuthorUserID:  row.AuthorUserID.String(),
					PostNumber:    row.PostNumber,
					CreatedAt:     row.CreatedAt,
					BodyMD:        row.BodyMd,
					TopicTitle:    row.TopicTitle,
					TopicSlug:     row.TopicSlug,
					ForumTitle:    row.ForumTitle,
					ForumSlug:     row.ForumSlug,
					CategoryID:    row.CategoryID,
					CategoryTitle: row.CategoryTitle,
					CategorySlug:  row.CategorySlug,
					Rank:          float64(row.SearchRank),
				})
			}
			return nil
		}
		rows, err := q.SearchPostsRelevance(ctx, dbgen.SearchPostsRelevanceParams{
			Query:        match,
			ForumIds:     filter.ForumIDs,
			AuthorUserID: author,
			PageOffset:   filter.Offset,
			PageLimit:    filter.Limit,
		})
		if err != nil {
			return err
		}
		results = make([]store.PostSearchResult, 0, len(rows))
		for _, row := range rows {
			results = append(results, store.PostSearchResult{
				PostID:        row.PostID,
				TopicID:       row.TopicID,
				ForumID:       row.ForumID,
				AuthorUserID:  row.AuthorUserID.String(),
				PostNumber:    row.PostNumber,
				CreatedAt:     row.CreatedAt,
				BodyMD:        row.BodyMd,
				TopicTitle:    row.TopicTitle,
				TopicSlug:     row.TopicSlug,
				ForumTitle:    row.ForumTitle,
				ForumSlug:     row.ForumSlug,
				CategoryID:    row.CategoryID,
				CategoryTitle: row.CategoryTitle,
				CategorySlug:  row.CategorySlug,
				Rank:          float64(row.SearchRank),
			})
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return results, total, nil
}
