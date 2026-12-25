package sqlite

import (
	"context"
	"errors"
	"strings"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	appsearch "github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/store"
)

const (
	upsertPostSearchSQL             = `INSERT OR REPLACE INTO post_search(rowid, topic_id, forum_id, title, body) VALUES (?, ?, ?, ?, ?)`
	deletePostSearchSQL             = `DELETE FROM post_search WHERE rowid = ?`
	clearPostSearchSQL              = `DELETE FROM post_search`
	updatePostSearchForumByTopicSQL = `UPDATE post_search SET forum_id = ? WHERE rowid IN (SELECT id FROM posts WHERE topic_id = ?)`
	updatePostSearchTitleByTopicSQL = `UPDATE post_search SET title = ? WHERE rowid IN (SELECT id FROM posts WHERE topic_id = ?)`

	searchPostsSelect = `SELECT p.id, p.topic_id, p.forum_id, p.author_user_id, p.post_number,
       p.created_at, post_search.body,
       t.title, t.slug, f.title, f.slug, c.id, c.title, c.slug,
       -bm25(post_search, 0.0, 0.0, 5.0, 1.0) AS search_rank
FROM post_search
JOIN posts p ON p.id = post_search.rowid
JOIN topics t ON t.id = p.topic_id
JOIN forums f ON f.id = p.forum_id
JOIN categories c ON c.id = f.category_id`

	countPostsSelect = `SELECT COUNT(*)
FROM post_search
JOIN posts p ON p.id = post_search.rowid
JOIN topics t ON t.id = p.topic_id`
)

func (s *Store) UpsertPostSearch(ctx context.Context, doc store.PostSearchDocument) error {
	_, err := s.conn.ExecContext(ctx, upsertPostSearchSQL,
		doc.PostID, doc.TopicID, doc.ForumID, doc.Title, doc.Body)
	return err
}

func (s *Store) DeletePostSearch(ctx context.Context, postID int64) error {
	_, err := s.conn.ExecContext(ctx, deletePostSearchSQL, postID)
	return err
}

func (s *Store) ClearPostSearch(ctx context.Context) error {
	_, err := s.conn.ExecContext(ctx, clearPostSearchSQL)
	return err
}

func (s *Store) LockPostSearchForRebuild(ctx context.Context) error {
	// SQLite's single writer connection serializes transactions; the rebuild
	// transaction's first write provides the lock.
	return nil
}

func (s *Store) UpdatePostSearchForumByTopic(ctx context.Context, topicID, forumID int64) error {
	_, err := s.conn.ExecContext(ctx, updatePostSearchForumByTopicSQL, forumID, topicID)
	return err
}

func (s *Store) UpdatePostSearchTitleByTopic(ctx context.Context, topicID int64, title string) error {
	_, err := s.conn.ExecContext(ctx, updatePostSearchTitleByTopicSQL, title, topicID)
	return err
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

func (s *Store) withReadConn(ctx context.Context, fn func(conn dbgen.DBTX) error) error {
	if s.db == nil {
		if s.conn == nil {
			return errors.New("sqlite store connection is not initialized")
		}
		return fn(s.conn)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SearchPosts(ctx context.Context, filter store.PostSearchFilter) ([]store.PostSearchResult, int64, error) {
	if filter.Limit < 0 || filter.Offset < 0 {
		return nil, 0, store.ErrInvalidPagination
	}
	if filter.Limit == 0 || len(filter.ForumIDs) == 0 {
		return []store.PostSearchResult{}, 0, nil
	}
	match := appsearch.SQLiteMatchQuery(filter.Query)
	if match == "" {
		return []store.PostSearchResult{}, 0, nil
	}
	placeholders := make([]string, len(filter.ForumIDs))
	for i := range placeholders {
		placeholders[i] = "?"
	}
	var where strings.Builder
	where.WriteString(` WHERE post_search MATCH ?
  AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND p.forum_id IN (`)
	where.WriteString(strings.Join(placeholders, ","))
	where.WriteString(")")
	args := make([]any, 0, len(filter.ForumIDs)+5)
	args = append(args, match)
	for _, id := range filter.ForumIDs {
		args = append(args, id)
	}
	if author := strings.TrimSpace(filter.AuthorUserID); author != "" {
		where.WriteString(" AND p.author_user_id = ?")
		args = append(args, author)
	}
	order := " ORDER BY search_rank DESC, p.created_at DESC, p.id DESC"
	if filter.Sort == appsearch.SortRecent {
		order = " ORDER BY p.created_at DESC, p.id DESC"
	}
	results := make([]store.PostSearchResult, 0)
	var total int64
	err := s.withReadConn(ctx, func(conn dbgen.DBTX) error {
		if err := conn.QueryRowContext(ctx, countPostsSelect+where.String(), args...).Scan(&total); err != nil {
			return err
		}
		pageArgs := append(append([]any{}, args...), filter.Limit, filter.Offset)
		rows, err := conn.QueryContext(ctx, searchPostsSelect+where.String()+order+" LIMIT ? OFFSET ?", pageArgs...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var result store.PostSearchResult
			if err := rows.Scan(
				&result.PostID, &result.TopicID, &result.ForumID, &result.AuthorUserID, &result.PostNumber,
				&result.CreatedAt, &result.BodyMD,
				&result.TopicTitle, &result.TopicSlug, &result.ForumTitle, &result.ForumSlug,
				&result.CategoryID, &result.CategoryTitle, &result.CategorySlug,
				&result.Rank,
			); err != nil {
				return err
			}
			results = append(results, result)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, 0, err
	}
	return results, total, nil
}
