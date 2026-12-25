package postgres

import (
	"context"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) ListMergeTargets(ctx context.Context, sourceTopicID int64, forumIDs []int64, title string, limit, offset int64) ([]store.Topic, int64, error) {
	if limit < 0 || offset < 0 {
		return nil, 0, store.ErrInvalidPagination
	}
	if len(forumIDs) == 0 || limit == 0 {
		return nil, 0, nil
	}
	rows, err := s.q.ListMergeTargets(ctx, dbgen.ListMergeTargetsParams{
		SourceTopicID: sourceTopicID,
		ForumIds:      forumIDs,
		TitleQuery:    title,
		PageLimit:     limit,
		PageOffset:    offset,
	})
	if err != nil {
		return nil, 0, err
	}
	topics := make([]store.Topic, 0, len(rows))
	var total int64
	for _, row := range rows {
		topics = append(topics, convertTopic(row.Topic))
		total = row.TotalMatches
	}
	return topics, total, nil
}
