package forum_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func notificationsFor(t *testing.T, st store.Store, userID string) []store.Notification {
	t.Helper()
	items, err := st.ListNotificationsByUser(context.Background(), userID)
	if err != nil {
		t.Fatalf("ListNotificationsByUser: %v", err)
	}
	return items
}

func notificationsForPost(t *testing.T, st store.Store, userID string, postID int64) []store.Notification {
	t.Helper()
	var matched []store.Notification
	for _, item := range notificationsFor(t, st, userID) {
		if item.PostID != nil && *item.PostID == postID {
			matched = append(matched, item)
		}
	}
	return matched
}

func updateUserSettingsForTest(t *testing.T, st store.Store, userID string, mutate func(*store.UserSettings)) {
	t.Helper()
	ctx := context.Background()
	settings, err := st.EnsureUserSettings(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	mutate(&settings)
	if _, err := st.UpdateUserSettings(ctx, settings); err != nil {
		t.Fatal(err)
	}
}

func TestMentionLinkingAndNotifications(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Mention Tests", "mention-tests", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Mention topic", "Hello @bob and @missing and `@bob` and user@bob.com")
		if err != nil {
			t.Fatal(err)
		}
		wantLink := `<a href="/u/` + bobID + `-bob">@bob</a>`
		if strings.Count(created.Post.BodyHTML, wantLink) != 1 {
			t.Fatalf("mention link count in %q != 1", created.Post.BodyHTML)
		}
		for _, want := range []string{"@missing", "<code>@bob</code>", "user@bob.com"} {
			if !strings.Contains(created.Post.BodyHTML, want) {
				t.Fatalf("body HTML missing %q: %q", want, created.Post.BodyHTML)
			}
		}
		preview, err := svc.RenderMarkdownPreview(ctx, "Preview @bob")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(preview, wantLink) {
			t.Fatalf("preview did not link mention: %q", preview)
		}

		// The topic author is auto-subscribed by default; the mentioned user
		// receives exactly one mention notification.
		if _, err := fx.Store.GetTopicSubscription(ctx, aliceID, created.Topic.ID); err != nil {
			t.Fatalf("author was not auto-subscribed: %v", err)
		}
		bobNotifications := notificationsForPost(t, fx.Store, bobID, created.Post.ID)
		if len(bobNotifications) != 1 || bobNotifications[0].Kind != store.NotificationKindMention ||
			bobNotifications[0].ActorUserID == nil || *bobNotifications[0].ActorUserID != aliceID ||
			bobNotifications[0].TopicID == nil || *bobNotifications[0].TopicID != created.Topic.ID {
			t.Fatalf("bob mention notifications = %+v", bobNotifications)
		}
		if got := notificationsFor(t, fx.Store, aliceID); len(got) != 0 {
			t.Fatalf("author received self notifications: %+v", got)
		}

		// A reply that quotes and mentions a subscribed user produces one
		// notification, preferring mention over quote/reply.
		replyToFirst := created.Post.ID
		reply, err := svc.CreateReply(ctx, bob, created.Topic.ID, "@alice @ALICE quoted you", &replyToFirst)
		if err != nil {
			t.Fatal(err)
		}
		aliceOnReply := notificationsForPost(t, fx.Store, aliceID, reply.Post.ID)
		if len(aliceOnReply) != 1 || aliceOnReply[0].Kind != store.NotificationKindMention {
			t.Fatalf("deduped mention notifications = %+v", aliceOnReply)
		}
		if got := notificationsForPost(t, fx.Store, bobID, reply.Post.ID); len(got) != 0 {
			t.Fatalf("self reply notifications = %+v", got)
		}
	})
}

func TestSubscriptionSelectionPreferencesAndForumSubscriptions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Notify Selection", "notify-selection", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID
		adminID := fx.Users["admin"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Selection topic", "Body")
		if err != nil {
			t.Fatal(err)
		}
		reply1, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Plain reply", nil)
		if err != nil {
			t.Fatal(err)
		}
		got := notificationsForPost(t, fx.Store, aliceID, reply1.Post.ID)
		if len(got) != 1 || got[0].Kind != store.NotificationKindReply {
			t.Fatalf("reply notifications = %+v", got)
		}

		quoted := created.Post.ID
		reply2, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Quoted reply", &quoted)
		if err != nil {
			t.Fatal(err)
		}
		got = notificationsForPost(t, fx.Store, aliceID, reply2.Post.ID)
		if len(got) != 1 || got[0].Kind != store.NotificationKindQuote {
			t.Fatalf("quote notifications = %+v", got)
		}

		// Preference toggles suppress each selected notification kind.
		updateUserSettingsForTest(t, fx.Store, aliceID, func(settings *store.UserSettings) {
			settings.NotifyReply = false
		})
		reply3, err := svc.CreateReply(ctx, bob, created.Topic.ID, "No reply pref", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := notificationsForPost(t, fx.Store, aliceID, reply3.Post.ID); len(got) != 0 {
			t.Fatalf("notify_reply=false still notified: %+v", got)
		}
		updateUserSettingsForTest(t, fx.Store, aliceID, func(settings *store.UserSettings) {
			settings.NotifyReply = false
			settings.NotifyQuote = false
		})
		reply4, err := svc.CreateReply(ctx, bob, created.Topic.ID, "No quote pref", &quoted)
		if err != nil {
			t.Fatal(err)
		}
		if got := notificationsForPost(t, fx.Store, aliceID, reply4.Post.ID); len(got) != 0 {
			t.Fatalf("notify_quote=false still notified: %+v", got)
		}
		updateUserSettingsForTest(t, fx.Store, aliceID, func(settings *store.UserSettings) {
			settings.NotifyQuote = true
			settings.NotifyMention = false
		})
		reply5, err := svc.CreateReply(ctx, bob, created.Topic.ID, "@alice no mention pref", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := notificationsForPost(t, fx.Store, aliceID, reply5.Post.ID); len(got) != 0 {
			t.Fatalf("notify_mention=false still notified: %+v", got)
		}
		updateUserSettingsForTest(t, fx.Store, aliceID, func(settings *store.UserSettings) {
			settings.NotifyReply = true
			settings.NotifyMention = true
		})

		// Unsubscribing suppresses reply notifications but explicit quotes still notify.
		subscribed, err := svc.ToggleTopicSubscription(ctx, alice, created.Topic.ID)
		if err != nil || subscribed {
			t.Fatalf("unsubscribe = %t, %v", subscribed, err)
		}
		reply6, err := svc.CreateReply(ctx, bob, created.Topic.ID, "After unsubscribe", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := notificationsForPost(t, fx.Store, aliceID, reply6.Post.ID); len(got) != 0 {
			t.Fatalf("unsubscribed reply notified: %+v", got)
		}
		reply7, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Quote after unsubscribe", &quoted)
		if err != nil {
			t.Fatal(err)
		}
		if got := notificationsForPost(t, fx.Store, aliceID, reply7.Post.ID); len(got) != 1 || got[0].Kind != store.NotificationKindQuote {
			t.Fatalf("quote after unsubscribe notifications = %+v", got)
		}

		// auto_subscribe_own=false leaves the author unsubscribed until they opt in.
		updateUserSettingsForTest(t, fx.Store, adminID, func(settings *store.UserSettings) {
			settings.AutoSubscribeOwn = false
		})
		adminTopic, err := svc.CreateTopic(ctx, admin, board.ID, "Admin topic", "Body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.Store.GetTopicSubscription(ctx, adminID, adminTopic.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("auto_subscribe_own=false subscription = %v, want ErrNotFound", err)
		}
		reply8, err := svc.CreateReply(ctx, bob, adminTopic.Topic.ID, "Reply to admin", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := notificationsForPost(t, fx.Store, adminID, reply8.Post.ID); len(got) != 0 {
			t.Fatalf("unsubscribed admin notified: %+v", got)
		}

		// Forum subscriptions notify about new topics in the forum.
		subscribed, err = svc.ToggleForumSubscription(ctx, bob, board.ID)
		if err != nil || !subscribed {
			t.Fatalf("subscribe forum = %t, %v", subscribed, err)
		}
		newTopic, err := svc.CreateTopic(ctx, alice, board.ID, "New topic for forum subscribers", "Body")
		if err != nil {
			t.Fatal(err)
		}
		bobOnNewTopic := notificationsForPost(t, fx.Store, bobID, newTopic.Post.ID)
		if len(bobOnNewTopic) != 1 || bobOnNewTopic[0].Kind != store.NotificationKindReply {
			t.Fatalf("forum subscription notifications = %+v", bobOnNewTopic)
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(bobOnNewTopic[0].Payload), &payload); err != nil || payload["event"] != "new_topic" {
			t.Fatalf("new topic payload = %q, %v", bobOnNewTopic[0].Payload, err)
		}
	})
}

func TestModerationAndPMNotifications(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Moderation Notify", "moderation-notify", false)
		moderator := makeModerator(t, fx, "bob", board)
		alice := fx.Users["alice"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID
		moderatorID := bobID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Moderated topic", "Body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ModerateDeletePost(ctx, moderator, created.Post.ID); err != nil {
			t.Fatal(err)
		}
		listed, err := svc.ListNotifications(ctx, alice, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(listed.Notifications) != 1 || listed.UnreadCount != 1 {
			t.Fatalf("moderation delete notifications = %+v", listed)
		}
		deleted := listed.Notifications[0]
		if deleted.Notification.Kind != store.NotificationKindModerate ||
			deleted.Notification.ActorUserID == nil || *deleted.Notification.ActorUserID != moderatorID ||
			!strings.Contains(deleted.Message, "removed by a moderator") || deleted.TargetHref != "" {
			t.Fatalf("moderation delete listing = %+v", deleted)
		}
		if _, err := svc.ModerateRestorePost(ctx, moderator, created.Post.ID); err != nil {
			t.Fatal(err)
		}
		listed, err = svc.ListNotifications(ctx, alice, 1, 20)
		if err != nil || len(listed.Notifications) != 2 || !strings.Contains(listed.Notifications[0].Message, "restored by a moderator") {
			t.Fatalf("moderation restore notifications = %+v, %v", listed, err)
		}

		// PM notifications honor notify_pm and are visible with a conversation link.
		pmCreated, err := svc.CreatePMConversation(ctx, alice, "PM subject", []string{"bob"}, "Body")
		if err != nil {
			t.Fatal(err)
		}
		pmPage, err := svc.ListNotifications(ctx, fx.Users["bob"].Viewer(), 1, 20)
		if err != nil || len(pmPage.Notifications) != 1 {
			t.Fatalf("PM notifications = %+v, %v", pmPage, err)
		}
		pm := pmPage.Notifications[0]
		if pm.Notification.Kind != store.NotificationKindPM || pm.Notification.ConversationID == nil ||
			*pm.Notification.ConversationID != pmCreated.Conversation.ID ||
			pm.TargetHref != "/messages/"+strconv.FormatInt(pmCreated.Conversation.ID, 10) ||
			!strings.Contains(pm.Message, "PM subject") {
			t.Fatalf("PM listing = %+v", pm)
		}
		if _, err := fx.Store.GetNotificationByID(ctx, pm.Notification.ID); err != nil {
			t.Fatalf("PM notification row = %v", err)
		}
		updateUserSettingsForTest(t, fx.Store, bobID, func(settings *store.UserSettings) {
			settings.NotifyPM = false
		})
		if err := svc.NotifyPrivateMessage(ctx, bobID, aliceID, 43, map[string]any{"message": "Muted message."}); err != nil {
			t.Fatal(err)
		}
		if got := notificationsFor(t, fx.Store, bobID); len(got) != 1 {
			t.Fatalf("notify_pm=false still created notifications: %+v", got)
		}
		if err := svc.NotifyPrivateMessage(ctx, aliceID, aliceID, 44, nil); err != nil {
			t.Fatal(err)
		}
		if got := notificationsForPost(t, fx.Store, aliceID, 0); len(got) != 0 {
			t.Fatalf("unexpected self-post notifications: %+v", got)
		}
		if _, err := svc.ListNotifications(ctx, alice, 1, 20); err != nil {
			t.Fatal(err)
		}
	})
}

func TestNotificationPermissionFilteringAndReadActions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		general := addWriteForum(t, fx, "Filter General", "filter-general", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID

		topic, err := svc.CreateTopic(ctx, alice, general.ID, "Filter topic", "Body")
		if err != nil {
			t.Fatal(err)
		}
		reply, err := svc.CreateReply(ctx, bob, topic.Topic.ID, "@alice hello", nil)
		if err != nil {
			t.Fatal(err)
		}
		mention := notificationsForPost(t, fx.Store, aliceID, reply.Post.ID)
		if len(mention) != 1 || mention[0].Kind != store.NotificationKindMention {
			t.Fatalf("mention notification = %+v", mention)
		}
		// Deleting the referenced post clears the regular notification.
		if _, err := svc.DeletePost(ctx, bob, reply.Post.ID); err != nil {
			t.Fatal(err)
		}
		page, err := svc.ListNotifications(ctx, alice, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Notifications) != 0 || page.UnreadCount != 0 {
			t.Fatalf("deleted post notification still visible: %+v", page)
		}
		if _, err := fx.Store.GetNotificationByID(ctx, mention[0].ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("deleted post notification row was not cleared: %v", err)
		}
		if err := svc.MarkNotificationRead(ctx, alice, mention[0].ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("mark inaccessible notification error = %v, want ErrNotFound", err)
		}

		// Notifications referencing a forum that becomes hidden are filtered
		// from list, count, mark-read, and saved lists.
		admin := fx.Users["admin"].Viewer()
		privateTopic, err := svc.CreateTopic(ctx, admin, fx.Forums["private"].ID, "Private mention", "Hi @bob")
		if err != nil {
			t.Fatal(err)
		}
		privateReply, err := svc.CreateReply(ctx, admin, privateTopic.Topic.ID, "Again @bob", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ToggleBookmark(ctx, bob, privateTopic.Topic.ID); err != nil {
			t.Fatal(err)
		}
		if subscribed, err := svc.ToggleTopicSubscription(ctx, bob, privateTopic.Topic.ID); err != nil || !subscribed {
			t.Fatalf("private subscribe = %t, %v", subscribed, err)
		}
		if subscribed, err := svc.ToggleForumSubscription(ctx, bob, fx.Forums["private"].ID); err != nil || !subscribed {
			t.Fatalf("private forum subscribe = %t, %v", subscribed, err)
		}
		bobPage, err := svc.ListNotifications(ctx, bob, 1, 20)
		if err != nil || len(bobPage.Notifications) != 2 {
			t.Fatalf("visible private notifications = %+v, %v", bobPage, err)
		}
		privateNotificationIDs := make([]int64, 0, len(bobPage.Notifications))
		for _, listing := range bobPage.Notifications {
			privateNotificationIDs = append(privateNotificationIDs, listing.Notification.ID)
		}
		bobBookmarks, err := svc.ListBookmarkTopics(ctx, bob)
		if err != nil || len(bobBookmarks) != 1 {
			t.Fatalf("private bookmarks = %+v, %v", bobBookmarks, err)
		}
		bobSubs, err := svc.ListSubscriptions(ctx, bob)
		if err != nil || len(bobSubs.Topics) != 2 || len(bobSubs.Forums) != 1 {
			t.Fatalf("visible subscriptions = %+v, %v", bobSubs, err)
		}

		if err := fx.Store.DeleteForumPermissionsByGroup(ctx, fx.Groups["registered"].ID); err != nil {
			t.Fatal(err)
		}
		bobPage, err = svc.ListNotifications(ctx, bob, 1, 20)
		if err != nil || len(bobPage.Notifications) != 0 || bobPage.UnreadCount != 0 {
			t.Fatalf("notifications after losing forum access = %+v, %v", bobPage, err)
		}
		count, err := svc.UnreadNotificationCount(ctx, bob)
		if err != nil || count != 0 {
			t.Fatalf("unread count after losing access = %d, %v", count, err)
		}
		bobBookmarks, err = svc.ListBookmarkTopics(ctx, bob)
		if err != nil || len(bobBookmarks) != 0 {
			t.Fatalf("bookmarks after losing access = %+v, %v", bobBookmarks, err)
		}
		bobSubs, err = svc.ListSubscriptions(ctx, bob)
		if err != nil || len(bobSubs.Topics) != 0 || len(bobSubs.Forums) != 0 {
			t.Fatalf("subscriptions after losing access = %+v, %v", bobSubs, err)
		}
		for _, id := range append([]int64{mention[0].ID}, privateNotificationIDs...) {
			if err := svc.MarkNotificationRead(ctx, bob, id); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("mark notification %d error = %v, want ErrNotFound", id, err)
			}
		}
		_ = privateReply
	})
}

func TestNotificationPaginationAndReadActions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Read Actions", "read-actions", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		for i := 0; i < 3; i++ {
			if _, err := svc.CreateTopic(ctx, alice, board.ID, "Read action", "@bob hello"); err != nil {
				t.Fatal(err)
			}
		}
		pageOne, err := svc.ListNotifications(ctx, bob, 1, 2)
		if err != nil || pageOne.Total != 3 || pageOne.TotalPages != 2 || len(pageOne.Notifications) != 2 || pageOne.UnreadCount != 3 {
			t.Fatalf("page one = %+v, %v", pageOne, err)
		}
		pageTwo, err := svc.ListNotifications(ctx, bob, 2, 2)
		if err != nil || len(pageTwo.Notifications) != 1 {
			t.Fatalf("page two = %+v, %v", pageTwo, err)
		}
		if _, err := svc.ListNotifications(ctx, bob, 3, 2); !errors.Is(err, forum.ErrPageOutOfRange) {
			t.Fatalf("page three error = %v, want ErrPageOutOfRange", err)
		}
		target := pageOne.Notifications[0].Notification.ID
		if err := svc.MarkNotificationRead(ctx, alice, target); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("foreign mark read error = %v, want ErrNotFound", err)
		}
		if err := svc.MarkNotificationRead(ctx, bob, target); err != nil {
			t.Fatal(err)
		}
		count, err := svc.UnreadNotificationCount(ctx, bob)
		if err != nil || count != 2 {
			t.Fatalf("unread count after mark one = %d, %v", count, err)
		}
		changed, err := svc.MarkAllNotificationsRead(ctx, bob)
		if err != nil || changed != 2 {
			t.Fatalf("MarkAllNotificationsRead = %d, %v", changed, err)
		}
		count, err = svc.UnreadNotificationCount(ctx, bob)
		if err != nil || count != 0 {
			t.Fatalf("unread count after mark all = %d, %v", count, err)
		}
	})
}

func TestModerationMoveSplitMergeNotificationsAndSubscriptions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		source := addWriteForum(t, fx, "Source Forum", "source-forum", false)
		dest := addWriteForum(t, fx, "Destination Forum", "destination-forum", false)
		moderator := makeModerator(t, fx, "bob", source, dest)
		alice := fx.Users["alice"].Viewer()
		admin := fx.Users["admin"].Viewer()
		aliceID := fx.Users["alice"].ID
		adminID := fx.Users["admin"].ID
		bobID := fx.Users["bob"].ID

		// Move emits a moderation notification to the topic author.
		moved, err := svc.CreateTopic(ctx, alice, source.ID, "Move target", "Body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.MoveTopic(ctx, moderator, moved.Topic.ID, dest.ID); err != nil {
			t.Fatal(err)
		}
		alicePage, err := svc.ListNotifications(ctx, alice, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		foundMoved := false
		for _, listing := range alicePage.Notifications {
			if listing.Notification.Kind == store.NotificationKindModerate &&
				strings.Contains(listing.Message, "moved to Destination Forum") {
				foundMoved = true
			}
		}
		if !foundMoved {
			t.Fatalf("missing move moderation notification: %+v", alicePage.Notifications)
		}

		// Split notifies the moved post author and auto-subscribes the new topic author.
		splitSource, err := svc.CreateTopic(ctx, alice, source.ID, "Split source", "First")
		if err != nil {
			t.Fatal(err)
		}
		reply, err := svc.CreateReply(ctx, admin, splitSource.Topic.ID, "Admin reply to split", nil)
		if err != nil {
			t.Fatal(err)
		}
		split, err := svc.SplitTopic(ctx, moderator, splitSource.Topic.ID, "Split child", dest.ID, []int64{reply.Post.ID})
		if err != nil {
			t.Fatal(err)
		}
		adminPage, err := svc.ListNotifications(ctx, admin, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		foundSplit := false
		for _, listing := range adminPage.Notifications {
			if listing.Notification.Kind == store.NotificationKindModerate &&
				strings.Contains(listing.Message, "moved to a new topic: Split child") &&
				listing.TargetHref == "/p/"+strconv.FormatInt(reply.Post.ID, 10) {
				foundSplit = true
			}
		}
		if !foundSplit {
			t.Fatalf("missing split moderation notification: %+v", adminPage.Notifications)
		}
		if _, err := fx.Store.GetTopicSubscription(ctx, adminID, split.NewTopic.ID); err != nil {
			t.Fatalf("split topic author was not auto-subscribed: %v", err)
		}

		// Merge migrates subscriptions, notifies the source author, and keeps
		// notifications on moved posts accessible.
		mergeSource, err := svc.CreateTopic(ctx, alice, source.ID, "Merge source", "First")
		if err != nil {
			t.Fatal(err)
		}
		if subscribed, err := svc.ToggleTopicSubscription(ctx, moderator, mergeSource.Topic.ID); err != nil || !subscribed {
			t.Fatalf("subscribe merge source = %t, %v", subscribed, err)
		}
		if bookmarked, err := svc.ToggleBookmark(ctx, moderator, mergeSource.Topic.ID); err != nil || !bookmarked {
			t.Fatalf("bookmark merge source = %t, %v", bookmarked, err)
		}
		mergeTarget, err := svc.CreateTopic(ctx, admin, source.ID, "Merge target", "First target")
		if err != nil {
			t.Fatal(err)
		}
		adminReply, err := svc.CreateReply(ctx, admin, mergeSource.Topic.ID, "Reply before merge", nil)
		if err != nil {
			t.Fatal(err)
		}
		replyNotices := notificationsForPost(t, fx.Store, bobID, adminReply.Post.ID)
		if len(replyNotices) != 1 || replyNotices[0].Kind != store.NotificationKindReply {
			t.Fatalf("pre-merge reply notifications = %+v", replyNotices)
		}
		if _, err := svc.MergeTopic(ctx, moderator, mergeSource.Topic.ID, mergeTarget.Topic.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.Store.GetTopicSubscription(ctx, bobID, mergeSource.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("source subscription after merge = %v, want ErrNotFound", err)
		}
		if _, err := fx.Store.GetTopicSubscription(ctx, bobID, mergeTarget.Topic.ID); err != nil {
			t.Fatalf("target subscription after merge: %v", err)
		}
		if _, err := fx.Store.GetBookmark(ctx, bobID, mergeSource.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("source bookmark after merge = %v, want ErrNotFound", err)
		}
		if _, err := fx.Store.GetBookmark(ctx, bobID, mergeTarget.Topic.ID); err != nil {
			t.Fatalf("target bookmark after merge: %v", err)
		}
		bobPage, err := svc.ListNotifications(ctx, moderator, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		stillVisible := false
		for _, listing := range bobPage.Notifications {
			if listing.Notification.ID == replyNotices[0].ID {
				stillVisible = true
				if listing.Topic == nil || listing.Topic.ID != mergeTarget.Topic.ID {
					t.Fatalf("merged notification topic = %+v, want %d", listing.Topic, mergeTarget.Topic.ID)
				}
			}
		}
		if !stillVisible {
			t.Fatalf("merged post notification disappeared: %+v", bobPage.Notifications)
		}
		alicePage, err = svc.ListNotifications(ctx, alice, 1, 20)
		if err != nil {
			t.Fatal(err)
		}
		foundMerge := false
		for _, listing := range alicePage.Notifications {
			if listing.Notification.Kind == store.NotificationKindModerate &&
				strings.Contains(listing.Message, "merged into Merge target") {
				foundMerge = true
			}
		}
		if !foundMerge {
			t.Fatalf("missing merge moderation notification: %+v", alicePage.Notifications)
		}
		_ = aliceID
	})
}
