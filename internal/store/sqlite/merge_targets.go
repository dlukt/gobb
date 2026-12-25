package sqlite

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"strings"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
	modernsqlite "modernc.org/sqlite"
)

func init() {
	// SQLite's built-in lower handles ASCII only.
	modernsqlite.MustRegisterDeterministicScalarFunction("gobb_unicode_lower", 1, func(_ *modernsqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		text, ok := args[0].(string)
		if !ok {
			return nil, nil
		}
		return strings.ToLower(text), nil
	})
}

func (s *Store) ListMergeTargets(ctx context.Context, sourceTopicID int64, forumIDs []int64, title string, limit, offset int64) ([]store.Topic, int64, error) {
	if limit < 0 || offset < 0 {
		return nil, 0, store.ErrInvalidPagination
	}
	if len(forumIDs) == 0 || limit == 0 {
		return nil, 0, nil
	}
	// A single JSON argument keeps the query within SQLite's parameter limit.
	// Marshaling a slice of integers cannot fail.
	encodedForumIDs, _ := json.Marshal(forumIDs)
	rows, err := s.q.ListMergeTargets(ctx, dbgen.ListMergeTargetsParams{
		SourceTopicID: sourceTopicID,
		ForumIds:      string(encodedForumIDs),
		TitleQuery:    strings.ToLower(title),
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
