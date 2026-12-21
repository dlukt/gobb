package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) LookupUserRefsByUsernames(ctx context.Context, usernames []string) (map[string]store.UserRef, error) {
	refs := make(map[string]store.UserRef)
	for _, raw := range uniqueNonEmptyStrings(usernames) {
		key := strings.ToLower(strings.TrimSpace(raw))
		if key == "" {
			continue
		}
		if _, ok := refs[key]; ok {
			continue
		}
		row, err := s.q.GetUserByUsername(ctx, key)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		refs[key] = store.UserRef{ID: row.ID, Username: row.Username}
	}
	return refs, nil
}

func (s *Store) EnsureTopicSubscription(ctx context.Context, sub store.TopicSubscription) (store.TopicSubscription, error) {
	mode := sub.NotifyMode
	if mode == "" {
		mode = store.NotifyModeInApp
	}
	createdAt := sub.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if err := s.q.EnsureTopicSubscription(ctx, dbgen.EnsureTopicSubscriptionParams{
		UserID:     sub.UserID,
		TopicID:    sub.TopicID,
		NotifyMode: mode,
		CreatedAt:  createdAt.UTC(),
	}); err != nil {
		return store.TopicSubscription{}, err
	}
	return s.GetTopicSubscription(ctx, sub.UserID, sub.TopicID)
}

func (s *Store) GetTopicSubscription(ctx context.Context, userID string, topicID int64) (store.TopicSubscription, error) {
	row, err := s.q.GetTopicSubscription(ctx, dbgen.GetTopicSubscriptionParams{UserID: userID, TopicID: topicID})
	if errors.Is(err, sql.ErrNoRows) {
		return store.TopicSubscription{}, store.ErrNotFound
	}
	if err != nil {
		return store.TopicSubscription{}, err
	}
	return convertTopicSubscription(row), nil
}

func (s *Store) DeleteTopicSubscription(ctx context.Context, userID string, topicID int64) error {
	affected, err := s.q.DeleteTopicSubscription(ctx, dbgen.DeleteTopicSubscriptionParams{UserID: userID, TopicID: topicID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) ListTopicSubscriptionsByUser(ctx context.Context, userID string) ([]store.TopicSubscription, error) {
	rows, err := s.q.ListTopicSubscriptionsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	subs := make([]store.TopicSubscription, 0, len(rows))
	for _, row := range rows {
		subs = append(subs, convertTopicSubscription(row))
	}
	return subs, nil
}

func (s *Store) ListTopicSubscriberIDs(ctx context.Context, topicID int64) ([]string, error) {
	ids, err := s.q.ListTopicSubscriberIDs(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return []string{}, nil
	}
	return ids, nil
}

func (s *Store) EnsureForumSubscription(ctx context.Context, sub store.ForumSubscription) (store.ForumSubscription, error) {
	createdAt := sub.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if err := s.q.EnsureForumSubscription(ctx, dbgen.EnsureForumSubscriptionParams{
		UserID:    sub.UserID,
		ForumID:   sub.ForumID,
		CreatedAt: createdAt.UTC(),
	}); err != nil {
		return store.ForumSubscription{}, err
	}
	return s.GetForumSubscription(ctx, sub.UserID, sub.ForumID)
}

func (s *Store) GetForumSubscription(ctx context.Context, userID string, forumID int64) (store.ForumSubscription, error) {
	row, err := s.q.GetForumSubscription(ctx, dbgen.GetForumSubscriptionParams{UserID: userID, ForumID: forumID})
	if errors.Is(err, sql.ErrNoRows) {
		return store.ForumSubscription{}, store.ErrNotFound
	}
	if err != nil {
		return store.ForumSubscription{}, err
	}
	return convertForumSubscription(row), nil
}

func (s *Store) DeleteForumSubscription(ctx context.Context, userID string, forumID int64) error {
	affected, err := s.q.DeleteForumSubscription(ctx, dbgen.DeleteForumSubscriptionParams{UserID: userID, ForumID: forumID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) ListForumSubscriptionsByUser(ctx context.Context, userID string) ([]store.ForumSubscription, error) {
	rows, err := s.q.ListForumSubscriptionsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	subs := make([]store.ForumSubscription, 0, len(rows))
	for _, row := range rows {
		subs = append(subs, convertForumSubscription(row))
	}
	return subs, nil
}

func (s *Store) ListForumSubscriberIDs(ctx context.Context, forumID int64) ([]string, error) {
	ids, err := s.q.ListForumSubscriberIDs(ctx, forumID)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return []string{}, nil
	}
	return ids, nil
}

func (s *Store) EnsureBookmark(ctx context.Context, bookmark store.Bookmark) (store.Bookmark, error) {
	createdAt := bookmark.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if err := s.q.EnsureBookmark(ctx, dbgen.EnsureBookmarkParams{
		UserID:    bookmark.UserID,
		TopicID:   bookmark.TopicID,
		CreatedAt: createdAt.UTC(),
	}); err != nil {
		return store.Bookmark{}, err
	}
	return s.GetBookmark(ctx, bookmark.UserID, bookmark.TopicID)
}

func (s *Store) GetBookmark(ctx context.Context, userID string, topicID int64) (store.Bookmark, error) {
	row, err := s.q.GetBookmark(ctx, dbgen.GetBookmarkParams{UserID: userID, TopicID: topicID})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Bookmark{}, store.ErrNotFound
	}
	if err != nil {
		return store.Bookmark{}, err
	}
	return store.Bookmark{UserID: row.UserID, TopicID: row.TopicID, CreatedAt: row.CreatedAt}, nil
}

func (s *Store) DeleteBookmark(ctx context.Context, userID string, topicID int64) error {
	affected, err := s.q.DeleteBookmark(ctx, dbgen.DeleteBookmarkParams{UserID: userID, TopicID: topicID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) ListBookmarksByUser(ctx context.Context, userID string) ([]store.Bookmark, error) {
	rows, err := s.q.ListBookmarksByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	bookmarks := make([]store.Bookmark, 0, len(rows))
	for _, row := range rows {
		bookmarks = append(bookmarks, store.Bookmark{
			UserID:    row.UserID,
			TopicID:   row.TopicID,
			CreatedAt: row.CreatedAt,
		})
	}
	return bookmarks, nil
}

func validNotificationKind(kind string) bool {
	switch kind {
	case store.NotificationKindReply, store.NotificationKindQuote, store.NotificationKindMention,
		store.NotificationKindPM, store.NotificationKindModerate:
		return true
	default:
		return false
	}
}

func validateNotification(notification store.Notification) error {
	if notification.UserID == "" {
		return errors.New("notification user is required")
	}
	if !validNotificationKind(notification.Kind) {
		return errors.New("invalid notification kind")
	}
	return nil
}

func (s *Store) CreateNotification(ctx context.Context, notification store.Notification) (store.Notification, error) {
	if err := validateNotification(notification); err != nil {
		return store.Notification{}, err
	}
	payload := notification.Payload
	if strings.TrimSpace(payload) == "" {
		payload = "{}"
	}
	createdAt := notification.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreateNotification(ctx, dbgen.CreateNotificationParams{
		UserID:         notification.UserID,
		Kind:           notification.Kind,
		ActorUserID:    nullString(notification.ActorUserID),
		TopicID:        nullInt64(notification.TopicID),
		PostID:         nullInt64(notification.PostID),
		ConversationID: nullInt64(notification.ConversationID),
		Payload:        payload,
		ReadAt:         nullTime(notification.ReadAt),
		CreatedAt:      createdAt.UTC(),
	})
	if err != nil {
		return store.Notification{}, err
	}
	return convertNotification(row), nil
}

func (s *Store) GetNotificationByID(ctx context.Context, id int64) (store.Notification, error) {
	row, err := s.q.GetNotificationByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Notification{}, store.ErrNotFound
	}
	if err != nil {
		return store.Notification{}, err
	}
	return convertNotification(row), nil
}

func (s *Store) GetNotificationForEvent(ctx context.Context, userID string, postID int64, kind string) (store.Notification, error) {
	row, err := s.q.GetNotificationForEvent(ctx, dbgen.GetNotificationForEventParams{
		UserID: userID,
		PostID: sql.NullInt64{Int64: postID, Valid: true},
		Kind:   kind,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Notification{}, store.ErrNotFound
	}
	if err != nil {
		return store.Notification{}, err
	}
	return convertNotification(row), nil
}

func (s *Store) ListNotificationsByUser(ctx context.Context, userID string) ([]store.Notification, error) {
	rows, err := s.q.ListNotificationsByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	notifications := make([]store.Notification, 0, len(rows))
	for _, row := range rows {
		notifications = append(notifications, convertNotification(row))
	}
	return notifications, nil
}

func (s *Store) MarkNotificationRead(ctx context.Context, id int64, userID string, at time.Time) (store.Notification, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.MarkNotificationRead(ctx, dbgen.MarkNotificationReadParams{
		ReadAt: sql.NullTime{Time: at.UTC(), Valid: true},
		ID:     id,
		UserID: userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Notification{}, store.ErrNotFound
	}
	if err != nil {
		return store.Notification{}, err
	}
	return convertNotification(row), nil
}

func (s *Store) MarkAllNotificationsRead(ctx context.Context, userID string, at time.Time) (int64, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	return s.q.MarkAllNotificationsRead(ctx, dbgen.MarkAllNotificationsReadParams{
		ReadAt: sql.NullTime{Time: at.UTC(), Valid: true},
		UserID: userID,
	})
}

func convertTopicSubscription(row dbgen.TopicSubscription) store.TopicSubscription {
	return store.TopicSubscription{
		UserID:     row.UserID,
		TopicID:    row.TopicID,
		NotifyMode: row.NotifyMode,
		CreatedAt:  row.CreatedAt,
	}
}

func convertForumSubscription(row dbgen.ForumSubscription) store.ForumSubscription {
	return store.ForumSubscription{
		UserID:    row.UserID,
		ForumID:   row.ForumID,
		CreatedAt: row.CreatedAt,
	}
}

func convertNotification(row dbgen.Notification) store.Notification {
	return store.Notification{
		ID:             row.ID,
		UserID:         row.UserID,
		Kind:           row.Kind,
		ActorUserID:    stringPtr(row.ActorUserID),
		TopicID:        int64Ptr(row.TopicID),
		PostID:         int64Ptr(row.PostID),
		ConversationID: int64Ptr(row.ConversationID),
		Payload:        row.Payload,
		ReadAt:         timePtr(row.ReadAt),
		CreatedAt:      row.CreatedAt,
	}
}

func (s *Store) DeleteNotification(ctx context.Context, id int64, userID string) error {
	affected, err := s.q.DeleteNotification(ctx, dbgen.DeleteNotificationParams{ID: id, UserID: userID})
	if err != nil {
		return err
	}
	if affected == 0 {
		return store.ErrNotFound
	}
	return nil
}

func (s *Store) ListBookmarkUserIDs(ctx context.Context, topicID int64) ([]string, error) {
	ids, err := s.q.ListBookmarkUserIDs(ctx, topicID)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		return []string{}, nil
	}
	return ids, nil
}
