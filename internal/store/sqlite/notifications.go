package sqlite

import (
	"context"
	"database/sql"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) CountVisibleUnreadNotifications(ctx context.Context, scope store.NotificationScope) (int64, error) {
	return s.q.CountVisibleUnreadNotifications(ctx, dbgen.CountVisibleUnreadNotificationsParams{
		UserID:  scope.UserID,
		IsAdmin: scope.IsAdmin,
	})
}

func (s *Store) CountVisibleNotifications(ctx context.Context, scope store.NotificationScope) (int64, int64, error) {
	row, err := s.q.CountVisibleNotifications(ctx, dbgen.CountVisibleNotificationsParams{
		UserID:  scope.UserID,
		IsAdmin: scope.IsAdmin,
	})
	return row.Total, row.Total - row.ReadCount, err
}

func (s *Store) ListVisibleNotifications(ctx context.Context, scope store.NotificationScope, limit, offset int64) ([]store.NotificationContext, error) {
	if limit < 0 || offset < 0 {
		return nil, store.ErrInvalidPagination
	}
	rows, err := s.q.ListVisibleNotifications(ctx, dbgen.ListVisibleNotificationsParams{
		UserID:     scope.UserID,
		IsAdmin:    scope.IsAdmin,
		PageSize:   limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, err
	}
	result := make([]store.NotificationContext, 0, len(rows))
	for _, row := range rows {
		result = append(result, store.NotificationContext{
			Notification:       convertNotification(row.Notification),
			ActorUsername:      row.ActorUsername.String,
			TargetTopicID:      row.TargetTopicID.Int64,
			TargetTopicTitle:   row.TargetTopicTitle.String,
			TargetTopicSlug:    row.TargetTopicSlug.String,
			TargetTopicDeleted: row.TargetTopicDeletedAt.Valid,
			TargetForumTitle:   row.TargetForumTitle.String,
			TargetPostID:       row.TargetPostID.Int64,
			TargetPostDeleted:  row.TargetPostDeletedAt.Valid,
		})
	}
	return result, nil
}

func (s *Store) MarkVisibleNotificationRead(ctx context.Context, scope store.NotificationScope, id int64, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	affected, err := s.q.MarkVisibleNotificationRead(ctx, dbgen.MarkVisibleNotificationReadParams{
		ReadAt:         sql.NullTime{Time: at.UTC(), Valid: true},
		NotificationID: id,
		UserID:         scope.UserID,
		IsAdmin:        scope.IsAdmin,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) MarkAllVisibleNotificationsRead(ctx context.Context, scope store.NotificationScope, at time.Time) (int64, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return s.q.MarkAllVisibleNotificationsRead(ctx, dbgen.MarkAllVisibleNotificationsReadParams{
		ReadAt:  sql.NullTime{Time: at.UTC(), Valid: true},
		UserID:  scope.UserID,
		IsAdmin: scope.IsAdmin,
	})
}

func (s *Store) DeleteStaleNotifications(ctx context.Context, userID string) error {
	return s.q.DeleteStaleNotifications(ctx, userID)
}
