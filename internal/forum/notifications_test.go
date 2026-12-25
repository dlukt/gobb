package forum_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestNotificationHistoryQueryBudget(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		alice, bob := fx.Users["alice"], fx.Users["bob"]
		topic := fx.Topics["recent"]
		at := fx.BaseTime

		const postHistory = 480
		const unreadPosts = 25
		postNoticeIDs := make([]int64, 0, postHistory)
		var pmNoticeID int64
		var staleIDs []int64
		var hiddenID int64
		if err := fx.Store.WithTx(ctx, func(tx store.Store) error {
			for i := 0; i < postHistory; i++ {
				post, err := tx.CreatePost(ctx, store.Post{
					TopicID: topic.ID, ForumID: topic.ForumID, AuthorUserID: bob.ID,
					PostNumber: int64(i + 100), BodyMD: "Mention", BodyHTML: "<p>Mention</p>",
					CreatedAt: at, UpdatedAt: at,
				})
				if err != nil {
					return err
				}
				notice := store.Notification{
					UserID: alice.ID, Kind: store.NotificationKindMention,
					ActorUserID: &bob.ID, TopicID: &topic.ID, PostID: &post.ID, CreatedAt: at,
				}
				if i < postHistory-unreadPosts {
					notice.ReadAt = &at
				}
				stored, err := tx.CreateNotification(ctx, notice)
				if err != nil {
					return err
				}
				postNoticeIDs = append(postNoticeIDs, stored.ID)
			}

			for _, left := range []bool{false, true} {
				conversation, err := tx.CreatePMConversation(ctx, store.PMConversation{
					Subject: "Seeded conversation", CreatedByUserID: bob.ID, CreatedAt: at,
				})
				if err != nil {
					return err
				}
				participant := store.PMParticipant{ConversationID: conversation.ID, UserID: alice.ID, JoinedAt: at}
				if left {
					participant.LeftAt = &at
				}
				if _, err := tx.EnsurePMParticipant(ctx, participant); err != nil {
					return err
				}
				notice, err := tx.CreateNotification(ctx, store.Notification{
					UserID: alice.ID, Kind: store.NotificationKindPM, ActorUserID: &bob.ID,
					ConversationID: &conversation.ID, CreatedAt: at.Add(time.Hour),
				})
				if err != nil {
					return err
				}
				if left {
					staleIDs = append(staleIDs, notice.ID)
				} else {
					pmNoticeID = notice.ID
				}
			}

			hiddenTopic := fx.Topics["hidden"]
			if err := tx.EnsureForumPermission(ctx, hiddenTopic.ForumID, fx.Groups["registered"].ID, string(forum.PermissionView)); err != nil {
				return err
			}
			missingConversationID := int64(99999)
			for _, notice := range []store.Notification{
				{Kind: store.NotificationKindMention, TopicID: &hiddenTopic.ID},
				{Kind: store.NotificationKindPM, ConversationID: &missingConversationID},
			} {
				notice.UserID = alice.ID
				notice.CreatedAt = at.Add(2 * time.Hour)
				stored, err := tx.CreateNotification(ctx, notice)
				if err != nil {
					return err
				}
				if notice.Kind == store.NotificationKindPM {
					staleIDs = append(staleIDs, stored.ID)
				} else {
					hiddenID = stored.ID
				}
			}
			return nil
		}); err != nil {
			t.Fatalf("seed notification history: %v", err)
		}

		tracedStore, log := testdb.OpenTracedStore(t, fx.Harness)
		svc := forum.NewService(tracedStore)
		queries := 0
		checkQueries := func(budget int) {
			t.Helper()
			statements := log.Statements()[queries:]
			queries += len(statements)
			if len(statements) == 0 || len(statements) > budget {
				t.Fatalf("ran %d database statements, want 1–%d", len(statements), budget)
			}
			for _, statement := range statements {
				_, sql, _ := strings.Cut(statement, "\n")
				if !strings.HasPrefix(sql, "SELECT ") {
					t.Fatalf("reading notifications issued a non-SELECT statement: %s", statement)
				}
			}
		}

		viewer := alice.Viewer()
		count, err := svc.UnreadNotificationCount(ctx, viewer)
		if err != nil || count != unreadPosts+1 {
			t.Fatalf("unread count = %d, %v, want %d", count, err, unreadPosts+1)
		}
		checkQueries(1)

		const perPage = forum.DefaultNotificationsPerPage
		page, err := svc.ListNotifications(ctx, viewer, 1, perPage)
		if err != nil || page.Total != postHistory+1 || page.UnreadCount != count ||
			page.TotalPages != (postHistory+1+perPage-1)/perPage || len(page.Notifications) != int(perPage) {
			t.Fatalf("first page = %+v, %v", page, err)
		}
		if first := page.Notifications[0]; first.Notification.ID != pmNoticeID || !strings.HasPrefix(first.TargetHref, "/messages/") {
			t.Fatalf("first notification = %+v, want PM %d", first, pmNoticeID)
		}
		if last := page.Notifications[perPage-1]; last.Notification.ID != postNoticeIDs[postHistory-int(perPage)+1] {
			t.Fatalf("last notification on first page = %+v", last)
		}
		checkQueries(2)

		page, err = svc.ListNotifications(ctx, viewer, 2, perPage)
		if err != nil || len(page.Notifications) != int(perPage) {
			t.Fatalf("second page = %+v, %v", page, err)
		}
		first := page.Notifications[0]
		if first.Notification.ID != postNoticeIDs[postHistory-int(perPage)] ||
			!first.Unread || !strings.HasPrefix(first.TargetHref, "/p/") || !strings.Contains(first.Message, "bob mentioned you") {
			t.Fatalf("first notification on second page = %+v", first)
		}
		if page.Notifications[perPage-1].Unread {
			t.Fatal("second page does not include older read history")
		}
		checkQueries(2)

		for _, id := range append(staleIDs, hiddenID) {
			if _, err := fx.Store.GetNotificationByID(ctx, id); err != nil {
				t.Fatalf("reading pages altered hidden notification %d: %v", id, err)
			}
			if err := svc.MarkNotificationRead(ctx, viewer, id); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("mark inaccessible notification %d = %v, want ErrNotFound", id, err)
			}
		}

		registeredID := fx.Groups["registered"].ID
		if err := fx.Store.DeleteGlobalPermissions(ctx, registeredID); err != nil {
			t.Fatal(err)
		}
		if count, err := svc.UnreadNotificationCount(ctx, viewer); err != nil || count != unreadPosts {
			t.Fatalf("unread after PM permission revoked = %d, %v, want %d", count, err, unreadPosts)
		}
		if changed, err := svc.MarkAllNotificationsRead(ctx, viewer); err != nil || changed != unreadPosts {
			t.Fatalf("mark all changed = %d, %v, want %d", changed, err, unreadPosts)
		}
		for _, id := range staleIDs {
			if _, err := fx.Store.GetNotificationByID(ctx, id); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("mark all left stale notification %d: %v", id, err)
			}
		}
		for _, id := range []int64{hiddenID, pmNoticeID} {
			if row, err := fx.Store.GetNotificationByID(ctx, id); err != nil || row.ReadAt != nil {
				t.Fatalf("mark all altered inaccessible notification %d: %+v, %v", id, row, err)
			}
		}
	})
}
