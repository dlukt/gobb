package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runCommunity(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("subscriptions_and_bookmarks", func(t *testing.T) {
		s, userID := factory(t)
		now := time.Date(2026, 8, 9, 10, 11, 12, 0, time.UTC)
		category, err := s.CreateCategory(ctx, store.Category{Title: "Community", Slug: "community", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		board, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Community forum", Slug: "community-forum"})
		if err != nil {
			t.Fatal(err)
		}
		topic, err := s.CreateTopic(ctx, store.Topic{ForumID: board.ID, AuthorUserID: userID, Title: "Topic", Slug: "topic"})
		if err != nil {
			t.Fatal(err)
		}

		if _, err := s.GetTopicSubscription(ctx, userID, topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("initial GetTopicSubscription = %v, want ErrNotFound", err)
		}
		sub, err := s.EnsureTopicSubscription(ctx, store.TopicSubscription{UserID: userID, TopicID: topic.ID, CreatedAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if sub.NotifyMode != store.NotifyModeInApp || !sub.CreatedAt.Equal(now) {
			t.Fatalf("EnsureTopicSubscription = %+v", sub)
		}
		later := now.Add(time.Hour)
		again, err := s.EnsureTopicSubscription(ctx, store.TopicSubscription{UserID: userID, TopicID: topic.ID, CreatedAt: later})
		if err != nil {
			t.Fatal(err)
		}
		if !again.CreatedAt.Equal(now) {
			t.Fatalf("EnsureTopicSubscription existing changed created_at: %+v", again)
		}
		ids, err := s.ListTopicSubscriberIDs(ctx, topic.ID)
		if err != nil || len(ids) != 1 || ids[0] != userID {
			t.Fatalf("ListTopicSubscriberIDs = %v, %v", ids, err)
		}
		subs, err := s.ListTopicSubscriptionsByUser(ctx, userID)
		if err != nil || len(subs) != 1 || subs[0].TopicID != topic.ID {
			t.Fatalf("ListTopicSubscriptionsByUser = %+v, %v", subs, err)
		}
		if err := s.DeleteTopicSubscription(ctx, userID, topic.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteTopicSubscription(ctx, userID, topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeleteTopicSubscription = %v, want ErrNotFound", err)
		}

		forumSub, err := s.EnsureForumSubscription(ctx, store.ForumSubscription{UserID: userID, ForumID: board.ID, CreatedAt: now})
		if err != nil || forumSub.ForumID != board.ID || !forumSub.CreatedAt.Equal(now) {
			t.Fatalf("EnsureForumSubscription = %+v, %v", forumSub, err)
		}
		forumIDs, err := s.ListForumSubscriberIDs(ctx, board.ID)
		if err != nil || len(forumIDs) != 1 || forumIDs[0] != userID {
			t.Fatalf("ListForumSubscriberIDs = %v, %v", forumIDs, err)
		}
		forumSubs, err := s.ListForumSubscriptionsByUser(ctx, userID)
		if err != nil || len(forumSubs) != 1 || forumSubs[0].ForumID != board.ID {
			t.Fatalf("ListForumSubscriptionsByUser = %+v, %v", forumSubs, err)
		}
		if err := s.DeleteForumSubscription(ctx, userID, board.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteForumSubscription(ctx, userID, board.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeleteForumSubscription = %v, want ErrNotFound", err)
		}

		if _, err := s.GetBookmark(ctx, userID, topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("initial GetBookmark = %v, want ErrNotFound", err)
		}
		bookmark, err := s.EnsureBookmark(ctx, store.Bookmark{UserID: userID, TopicID: topic.ID, CreatedAt: now})
		if err != nil || bookmark.TopicID != topic.ID || !bookmark.CreatedAt.Equal(now) {
			t.Fatalf("EnsureBookmark = %+v, %v", bookmark, err)
		}
		if _, err := s.EnsureBookmark(ctx, store.Bookmark{UserID: userID, TopicID: topic.ID, CreatedAt: later}); err != nil {
			t.Fatal(err)
		}
		bookmarkUserIDs, err := s.ListBookmarkUserIDs(ctx, topic.ID)
		if err != nil || len(bookmarkUserIDs) != 1 || bookmarkUserIDs[0] != userID {
			t.Fatalf("ListBookmarkUserIDs = %v, %v", bookmarkUserIDs, err)
		}
		bookmarks, err := s.ListBookmarksByUser(ctx, userID)
		if err != nil || len(bookmarks) != 1 || bookmarks[0].TopicID != topic.ID {
			t.Fatalf("ListBookmarksByUser = %+v, %v", bookmarks, err)
		}
		if err := s.DeleteBookmark(ctx, userID, topic.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteBookmark(ctx, userID, topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeleteBookmark = %v, want ErrNotFound", err)
		}
	})

	t.Run("notifications_and_user_lookup", func(t *testing.T) {
		s, userID := factory(t)
		now := time.Date(2026, 8, 9, 10, 11, 12, 0, time.UTC)
		account, err := s.GetAdminUserByID(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		refs, err := s.LookupUserRefsByUsernames(ctx, []string{strings.ToUpper(account.Username), account.Username, "missing-user", ""})
		if err != nil {
			t.Fatal(err)
		}
		if len(refs) != 1 || refs[strings.ToLower(account.Username)].ID != userID ||
			refs[strings.ToLower(account.Username)].Username != account.Username {
			t.Fatalf("LookupUserRefsByUsernames = %+v", refs)
		}
		empty, err := s.LookupUserRefsByUsernames(ctx, nil)
		if err != nil || len(empty) != 0 {
			t.Fatalf("LookupUserRefsByUsernames(nil) = %+v, %v", empty, err)
		}

		category, err := s.CreateCategory(ctx, store.Category{Title: "Notify", Slug: "notify", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		board, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Notify forum", Slug: "notify-forum"})
		if err != nil {
			t.Fatal(err)
		}
		topic, err := s.CreateTopic(ctx, store.Topic{ForumID: board.ID, AuthorUserID: userID, Title: "Notify topic", Slug: "notify-topic"})
		if err != nil {
			t.Fatal(err)
		}
		post, err := s.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: board.ID, AuthorUserID: userID, PostNumber: 1,
			BodyMD: "Body", BodyHTML: "<p>Body</p>", CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		actor := userID
		notification, err := s.CreateNotification(ctx, store.Notification{
			UserID:      userID,
			Kind:        store.NotificationKindReply,
			ActorUserID: &actor,
			TopicID:     &topic.ID,
			PostID:      &post.ID,
			Payload:     `{"event":"reply"}`,
			CreatedAt:   now,
		})
		if err != nil {
			t.Fatal(err)
		}
		var notificationPayload map[string]any
		if err := json.Unmarshal([]byte(notification.Payload), &notificationPayload); err != nil {
			t.Fatalf("CreateNotification payload %q: %v", notification.Payload, err)
		}
		if notification.ID == 0 || notification.UserID != userID || notification.Kind != store.NotificationKindReply ||
			notification.ActorUserID == nil || *notification.ActorUserID != actor ||
			notification.TopicID == nil || *notification.TopicID != topic.ID ||
			notification.PostID == nil || *notification.PostID != post.ID ||
			notificationPayload["event"] != "reply" || notification.ReadAt != nil ||
			!notification.CreatedAt.Equal(now) {
			t.Fatalf("CreateNotification = %+v", notification)
		}
		if _, err := s.CreateNotification(ctx, store.Notification{
			UserID: userID, Kind: "bogus", CreatedAt: now,
		}); err == nil {
			t.Fatal("CreateNotification accepted an invalid kind")
		}
		if _, err := s.CreateNotification(ctx, store.Notification{
			UserID: userID, Kind: store.NotificationKindPM, ConversationID: int64Ptr(7), Payload: "", CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}

		found, err := s.GetNotificationForEvent(ctx, userID, post.ID, store.NotificationKindReply)
		if err != nil || found.ID != notification.ID {
			t.Fatalf("GetNotificationForEvent = %+v, %v", found, err)
		}
		if _, err := s.GetNotificationForEvent(ctx, userID, post.ID, store.NotificationKindQuote); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetNotificationForEvent missing = %v, want ErrNotFound", err)
		}

		got, err := s.GetNotificationByID(ctx, notification.ID)
		if err != nil || got.ID != notification.ID || got.Payload != notification.Payload {
			t.Fatalf("GetNotificationByID = %+v, %v", got, err)
		}
		if _, err := s.GetNotificationByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetNotificationByID missing = %v, want ErrNotFound", err)
		}
		if _, err := s.MarkNotificationRead(ctx, notification.ID, "00000000-0000-0000-0000-000000000000", now); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("MarkNotificationRead wrong user = %v, want ErrNotFound", err)
		}

		all, err := s.ListNotificationsByUser(ctx, userID)
		if err != nil || len(all) != 2 {
			t.Fatalf("ListNotificationsByUser = %+v, %v", all, err)
		}
		readAt := now.Add(time.Minute)
		marked, err := s.MarkNotificationRead(ctx, notification.ID, userID, readAt)
		if err != nil || marked.ReadAt == nil || !marked.ReadAt.Equal(readAt) {
			t.Fatalf("MarkNotificationRead = %+v, %v", marked, err)
		}
		laterRead := now.Add(time.Hour)
		markedAgain, err := s.MarkNotificationRead(ctx, notification.ID, userID, laterRead)
		if err != nil || markedAgain.ReadAt == nil || !markedAgain.ReadAt.Equal(readAt) {
			t.Fatalf("second MarkNotificationRead changed read_at: %+v, %v", markedAgain, err)
		}
		count, err := s.MarkAllNotificationsRead(ctx, userID, laterRead)
		if err != nil || count != 1 {
			t.Fatalf("MarkAllNotificationsRead = %d, %v, want 1", count, err)
		}
		count, err = s.MarkAllNotificationsRead(ctx, userID, laterRead)
		if err != nil || count != 0 {
			t.Fatalf("second MarkAllNotificationsRead = %d, %v, want 0", count, err)
		}
		if err := s.DeleteNotification(ctx, notification.ID, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("DeleteNotification wrong user = %v, want ErrNotFound", err)
		}
		if err := s.DeleteNotification(ctx, notification.ID, userID); err != nil {
			t.Fatal(err)
		}
		if _, err := s.GetNotificationByID(ctx, notification.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetNotificationByID after delete = %v, want ErrNotFound", err)
		}
		if err := s.DeleteNotification(ctx, notification.ID, userID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeleteNotification = %v, want ErrNotFound", err)
		}
	})
}
