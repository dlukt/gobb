package postgres

import (
	"context"
	"errors"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) UpsertTopicRead(ctx context.Context, read store.TopicRead) error {
	uid, err := uuid.Parse(read.UserID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if read.LastReadAt.IsZero() {
		read.LastReadAt = now
	}
	read.LastReadAt = read.LastReadAt.UTC()
	if read.UpdatedAt.IsZero() {
		read.UpdatedAt = read.LastReadAt
	}
	read.UpdatedAt = read.UpdatedAt.UTC()
	return s.q.UpsertTopicRead(ctx, dbgen.UpsertTopicReadParams{
		UserID:             uid,
		TopicID:            read.TopicID,
		LastReadPostID:     pgInt8(read.LastReadPostID),
		LastReadPostNumber: pgInt8(read.LastReadPostNumber),
		LastReadAt:         read.LastReadAt,
		UpdatedAt:          read.UpdatedAt,
	})
}

func (s *Store) GetTopicRead(ctx context.Context, userID string, topicID int64) (store.TopicRead, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.TopicRead{}, err
	}
	row, err := s.q.GetTopicRead(ctx, dbgen.GetTopicReadParams{UserID: uid, TopicID: topicID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.TopicRead{}, store.ErrNotFound
	}
	if err != nil {
		return store.TopicRead{}, err
	}
	return convertTopicRead(row), nil
}

func (s *Store) ListTopicReadsByUserForForum(ctx context.Context, userID string, forumID int64) ([]store.TopicRead, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListTopicReadsByUserForForum(ctx, dbgen.ListTopicReadsByUserForForumParams{
		UserID:  uid,
		ForumID: forumID,
	})
	if err != nil {
		return nil, err
	}
	reads := make([]store.TopicRead, 0, len(rows))
	for _, row := range rows {
		reads = append(reads, convertTopicRead(row))
	}
	return reads, nil
}

func (s *Store) UpsertForumRead(ctx context.Context, read store.ForumRead) error {
	uid, err := uuid.Parse(read.UserID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if read.LastReadAt.IsZero() {
		read.LastReadAt = now
	}
	read.LastReadAt = read.LastReadAt.UTC()
	if read.UpdatedAt.IsZero() {
		read.UpdatedAt = read.LastReadAt
	}
	read.UpdatedAt = read.UpdatedAt.UTC()
	return s.q.UpsertForumRead(ctx, dbgen.UpsertForumReadParams{
		UserID:     uid,
		ForumID:    read.ForumID,
		LastReadAt: read.LastReadAt,
		UpdatedAt:  read.UpdatedAt,
	})
}

func (s *Store) GetForumRead(ctx context.Context, userID string, forumID int64) (store.ForumRead, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.ForumRead{}, err
	}
	row, err := s.q.GetForumRead(ctx, dbgen.GetForumReadParams{UserID: uid, ForumID: forumID})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ForumRead{}, store.ErrNotFound
	}
	if err != nil {
		return store.ForumRead{}, err
	}
	return convertForumRead(row), nil
}

func (s *Store) ListUnreadForumIDs(ctx context.Context, userID string) ([]int64, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	ids, err := s.q.ListUnreadForumIDs(ctx, uid)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []int64{}
	}
	return ids, nil
}

func (s *Store) IncrementTopicViewCount(ctx context.Context, topicID int64) error {
	rows, err := s.q.IncrementTopicViewCount(ctx, topicID)
	if err != nil {
		return err
	}
	if rows == 0 {
		return store.ErrNotFound
	}
	return nil
}

func convertTopicRead(row dbgen.TopicRead) store.TopicRead {
	return store.TopicRead{
		UserID:             row.UserID.String(),
		TopicID:            row.TopicID,
		LastReadPostID:     pgInt8Ptr(row.LastReadPostID),
		LastReadPostNumber: pgInt8Ptr(row.LastReadPostNumber),
		LastReadAt:         row.LastReadAt,
		UpdatedAt:          row.UpdatedAt,
	}
}

func convertForumRead(row dbgen.ForumRead) store.ForumRead {
	return store.ForumRead{
		UserID:     row.UserID.String(),
		ForumID:    row.ForumID,
		LastReadAt: row.LastReadAt,
		UpdatedAt:  row.UpdatedAt,
	}
}
