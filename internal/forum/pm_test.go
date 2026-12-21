package forum_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestPrivateMessageLifecyclePermissionsAndNotifications(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID
		adminID := fx.Users["admin"].ID

		created, err := svc.CreatePMConversation(ctx, alice, "Secret plans",
			[]string{"@bob"}, "Hello **bob** and @bob <script>alert(1)</script>")
		if err != nil {
			t.Fatalf("CreatePMConversation: %v", err)
		}
		if created.Conversation.ID == 0 || created.Conversation.Subject != "Secret plans" ||
			created.Conversation.CreatedByUserID != aliceID || created.Message.ID == 0 ||
			created.Message.SenderUserID != aliceID {
			t.Fatalf("created conversation = %+v", created)
		}
		if !strings.Contains(created.Message.BodyHTML, "<strong>bob</strong>") ||
			strings.Contains(created.Message.BodyHTML, "<script") {
			t.Fatalf("message HTML was not sanitized: %q", created.Message.BodyHTML)
		}
		if !strings.Contains(created.Message.BodyHTML, `<a href="/u/`+bobID+`-bob">@bob</a>`) {
			t.Fatalf("message mentions were not linked: %q", created.Message.BodyHTML)
		}

		bobNotifications := notificationsFor(t, fx.Store, bobID)
		if len(bobNotifications) != 1 || bobNotifications[0].Kind != store.NotificationKindPM ||
			bobNotifications[0].ConversationID == nil ||
			*bobNotifications[0].ConversationID != created.Conversation.ID ||
			bobNotifications[0].ActorUserID == nil || *bobNotifications[0].ActorUserID != aliceID {
			t.Fatalf("bob PM notifications = %+v", bobNotifications)
		}
		if got := notificationsFor(t, fx.Store, aliceID); len(got) != 0 {
			t.Fatalf("sender received PM notification: %+v", got)
		}
		bobList, err := svc.ListNotifications(ctx, bob, 1, 20)
		if err != nil || len(bobList.Notifications) != 1 {
			t.Fatalf("bob notification list = %+v, %v", bobList, err)
		}
		if bobList.Notifications[0].TargetHref != "/messages/"+strconv.FormatInt(created.Conversation.ID, 10) ||
			!strings.Contains(bobList.Notifications[0].Message, "Secret plans") {
			t.Fatalf("bob PM notification listing = %+v", bobList.Notifications[0])
		}

		aliceInbox, err := svc.ListPMInbox(ctx, alice, "inbox")
		if err != nil || len(aliceInbox.Conversations) != 1 || aliceInbox.UnreadCount != 0 {
			t.Fatalf("alice inbox = %+v, %v", aliceInbox, err)
		}
		aliceSent, err := svc.ListPMInbox(ctx, alice, "sent")
		if err != nil || len(aliceSent.Conversations) != 1 {
			t.Fatalf("alice sent = %+v, %v", aliceSent, err)
		}
		bobInbox, err := svc.ListPMInbox(ctx, bob, "inbox")
		if err != nil || len(bobInbox.Conversations) != 1 || bobInbox.UnreadCount != 1 ||
			bobInbox.Conversations[0].UnreadCount != 1 ||
			!strings.Contains(bobInbox.Conversations[0].LastMessagePreview, "Hello bob") ||
			strings.Contains(bobInbox.Conversations[0].LastMessagePreview, "<script") {
			t.Fatalf("bob inbox = %+v, %v", bobInbox, err)
		}
		if bobSent, err := svc.ListPMInbox(ctx, bob, "sent"); err != nil || len(bobSent.Conversations) != 0 {
			t.Fatalf("bob sent before reply = %+v, %v", bobSent, err)
		}
		if adminInbox, err := svc.ListPMInbox(ctx, admin, "inbox"); err != nil || len(adminInbox.Conversations) != 0 {
			t.Fatalf("admin inbox leaked conversation = %+v, %v", adminInbox, err)
		}
		// Notifications pointing at a conversation the viewer does not belong to
		// are filtered and cleared instead of leaking a link or badge.
		conversationID := created.Conversation.ID
		foreignNotification, err := fx.Store.CreateNotification(ctx, store.Notification{
			UserID: adminID, Kind: store.NotificationKindPM, ConversationID: &conversationID,
			Payload: `{"event":"new_conversation","subject":"Secret plans"}`, CreatedAt: time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		if adminNotifications, err := svc.ListNotifications(ctx, admin, 1, 20); err != nil || len(adminNotifications.Notifications) != 0 {
			t.Fatalf("nonparticipant PM notifications = %+v, %v", adminNotifications, err)
		}
		if _, err := fx.Store.GetNotificationByID(ctx, foreignNotification.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("nonparticipant PM notification row was not cleared: %v", err)
		}

		// Non-participants cannot read, reply, or delete even as administrators.
		if _, err := svc.GetPMConversation(ctx, admin, created.Conversation.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("admin GetPMConversation = %v, want ErrNotFound", err)
		}
		if _, err := svc.CreatePMReply(ctx, admin, created.Conversation.ID, "Sneaky"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("admin CreatePMReply = %v, want ErrNotFound", err)
		}
		if err := svc.DeletePMMessage(ctx, admin, created.Conversation.ID, created.Message.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("admin DeletePMMessage = %v, want ErrNotFound", err)
		}
		if _, err := svc.GetPMConversation(ctx, admin, created.Conversation.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("admin read changed conversation state: %v", err)
		}

		view, err := svc.GetPMConversation(ctx, bob, created.Conversation.ID)
		if err != nil {
			t.Fatalf("bob GetPMConversation: %v", err)
		}
		if len(view.Messages) != 1 || view.Messages[0].SenderName != "alice" ||
			view.Messages[0].CanDelete || !view.CanReply ||
			strings.Contains(view.Messages[0].Message.BodyHTML, "<script") {
			t.Fatalf("bob conversation view = %+v", view)
		}
		unread, err := fx.Store.CountUnreadPMMessages(ctx, created.Conversation.ID, bobID)
		if err != nil || unread != 0 {
			t.Fatalf("bob unread after view = %d, %v, want 0", unread, err)
		}

		if err := svc.DeletePMMessage(ctx, bob, created.Conversation.ID, created.Message.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("recipient delete other sender message = %v, want ErrForbidden", err)
		}

		reply, err := svc.CreatePMReply(ctx, bob, created.Conversation.ID, "Reply <img src=x onerror=alert(1)>")
		if err != nil {
			t.Fatalf("bob CreatePMReply: %v", err)
		}
		if reply.Conversation.ID != created.Conversation.ID || reply.Message.SenderUserID != bobID ||
			strings.Contains(strings.ToLower(reply.Message.BodyHTML), "onerror") ||
			strings.Contains(reply.Message.BodyHTML, "<img") {
			t.Fatalf("reply = %+v", reply)
		}
		aliceNotifications := notificationsFor(t, fx.Store, aliceID)
		if len(aliceNotifications) != 1 || aliceNotifications[0].Kind != store.NotificationKindPM ||
			aliceNotifications[0].ConversationID == nil ||
			*aliceNotifications[0].ConversationID != created.Conversation.ID {
			t.Fatalf("alice PM reply notifications = %+v", aliceNotifications)
		}
		aliceInbox, err = svc.ListPMInbox(ctx, alice, "inbox")
		if err != nil || aliceInbox.UnreadCount != 1 || aliceInbox.Conversations[0].UnreadCount != 1 {
			t.Fatalf("alice inbox after reply = %+v, %v", aliceInbox, err)
		}
		if bobInbox, err = svc.ListPMInbox(ctx, bob, "sent"); err != nil || len(bobInbox.Conversations) != 1 {
			t.Fatalf("bob sent after reply = %+v, %v", bobInbox, err)
		}

		if _, err := svc.GetPMConversation(ctx, alice, created.Conversation.ID); err != nil {
			t.Fatal(err)
		}
		aliceInbox, err = svc.ListPMInbox(ctx, alice, "inbox")
		if err != nil || aliceInbox.UnreadCount != 0 {
			t.Fatalf("alice unread after view = %+v, %v", aliceInbox, err)
		}

		// Sender can soft-delete own message; content is removed from views.
		reloaded, err := svc.GetPMConversation(ctx, bob, created.Conversation.ID)
		if err != nil || len(reloaded.Messages) != 2 || !reloaded.Messages[1].CanDelete {
			t.Fatalf("bob view before delete = %+v, %v", reloaded, err)
		}
		if err := svc.DeletePMMessage(ctx, bob, created.Conversation.ID, reply.Message.ID); err != nil {
			t.Fatalf("bob DeletePMMessage own reply: %v", err)
		}
		reloaded, err = svc.GetPMConversation(ctx, bob, created.Conversation.ID)
		if err != nil || len(reloaded.Messages) != 2 || reloaded.Messages[1].Message.DeletedAt == nil ||
			reloaded.Messages[1].Message.BodyHTML != "" || reloaded.Messages[1].Message.BodyMD != "" ||
			reloaded.Messages[1].CanDelete {
			t.Fatalf("bob view after delete = %+v, %v", reloaded, err)
		}
		if err := svc.DeletePMMessage(ctx, bob, created.Conversation.ID, reply.Message.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second DeletePMMessage = %v, want ErrNotFound", err)
		}
		bobInbox, err = svc.ListPMInbox(ctx, bob, "inbox")
		if err != nil || len(bobInbox.Conversations) != 1 ||
			!bobInbox.Conversations[0].LastMessageDeleted ||
			bobInbox.Conversations[0].LastMessagePreview != "Message deleted." {
			t.Fatalf("inbox deleted preview = %+v, %v", bobInbox, err)
		}

		// The edit/delete window expires unless configured to zero (unlimited).
		old := time.Now().UTC().Add(-2 * time.Hour)
		oldConversation, err := fx.Store.CreatePMConversation(ctx, store.PMConversation{
			Subject: "Old conversation", CreatedByUserID: aliceID,
			CreatedAt: old, UpdatedAt: old, LastMessageAt: old,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, userID := range []string{aliceID, bobID} {
			if _, err := fx.Store.EnsurePMParticipant(ctx, store.PMParticipant{
				ConversationID: oldConversation.ID, UserID: userID, JoinedAt: old,
			}); err != nil {
				t.Fatal(err)
			}
		}
		oldMessage, err := fx.Store.CreatePMMessage(ctx, store.PMMessage{
			ConversationID: oldConversation.ID, SenderUserID: aliceID,
			BodyMD: "Old message", BodyHTML: "<p>Old message</p>", CreatedAt: old,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.DeletePMMessage(ctx, alice, oldConversation.ID, oldMessage.ID); !errors.Is(err, forum.ErrEditWindowExpired) {
			t.Fatalf("expired DeletePMMessage = %v, want ErrEditWindowExpired", err)
		}
		if err := fx.Store.SetSetting(ctx, "posting.edit_window_minutes", "0"); err != nil {
			t.Fatal(err)
		}
		if err := svc.DeletePMMessage(ctx, alice, oldConversation.ID, oldMessage.ID); err != nil {
			t.Fatalf("unlimited window DeletePMMessage: %v", err)
		}

		// Replying directly to a conversation with unseen messages must not mark
		// those messages read; only viewing the conversation does that.
		unseen, err := svc.CreatePMConversation(ctx, alice, "Unseen messages", []string{"bob"}, "First unseen")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreatePMReply(ctx, bob, unseen.Conversation.ID, "Blind reply"); err != nil {
			t.Fatal(err)
		}
		if unread, err := fx.Store.CountUnreadPMMessages(ctx, unseen.Conversation.ID, bobID); err != nil || unread != 1 {
			t.Fatalf("bob unread after blind reply = %d, %v, want 1", unread, err)
		}
		if unread, err := fx.Store.CountUnreadPMMessages(ctx, unseen.Conversation.ID, aliceID); err != nil || unread != 1 {
			t.Fatalf("alice unread after reply = %d, %v, want 1", unread, err)
		}
	})
}

func TestPrivateMessagePermissionsValidationAndPreferences(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		alice := fx.Users["alice"].Viewer()
		admin := fx.Users["admin"].Viewer()
		bobID := fx.Users["bob"].ID

		for _, tc := range []struct {
			name       string
			recipients []string
			field      string
		}{
			{name: "empty", recipients: nil, field: "recipients"},
			{name: "unknown", recipients: []string{"nobody"}, field: "recipients"},
			{name: "self", recipients: []string{"alice"}, field: "recipients"},
		} {
			_, err := svc.CreatePMConversation(ctx, alice, "Subject", tc.recipients, "Body")
			if !errors.Is(err, forum.ErrValidation) || pmValidationField(err) != tc.field {
				t.Fatalf("%s recipients error = %v (field %q), want %s validation", tc.name, err, pmValidationField(err), tc.field)
			}
		}
		if _, err := svc.CreatePMConversation(ctx, alice, " ", []string{"bob"}, "Body"); !errors.Is(err, forum.ErrValidation) || pmValidationField(err) != "subject" {
			t.Fatalf("empty subject error = %v", err)
		}
		if _, err := svc.CreatePMConversation(ctx, alice, "Subject", []string{"bob"}, " "); !errors.Is(err, forum.ErrValidation) || pmValidationField(err) != "body" {
			t.Fatalf("empty body error = %v", err)
		}

		// Removing the global permission blocks list, compose, and replies.
		registered := fx.Groups["registered"]
		if err := fx.Store.DeleteGlobalPermissions(ctx, registered.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ListPMInbox(ctx, alice, "inbox"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("ListPMInbox without use_pm = %v, want ErrForbidden", err)
		}
		if _, err := svc.CreatePMConversation(ctx, alice, "Subject", []string{"bob"}, "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("CreatePMConversation without use_pm = %v, want ErrForbidden", err)
		}
		// Administrators bypass use_pm for themselves, but recipients still need it.
		if _, err := svc.CreatePMConversation(ctx, admin, "Subject", []string{"bob"}, "Body"); !errors.Is(err, forum.ErrValidation) ||
			!strings.Contains(err.Error(), "cannot receive private messages") {
			t.Fatalf("message to member without use_pm = %v", err)
		}
		if err := fx.Store.EnsureGlobalPermission(ctx, registered.ID, string(forum.GlobalPermissionUsePM)); err != nil {
			t.Fatal(err)
		}

		// notify_pm=false suppresses the PM notification.
		updateUserSettingsForTest(t, fx.Store, bobID, func(settings *store.UserSettings) {
			settings.NotifyPM = false
		})
		if _, err := svc.CreatePMConversation(ctx, alice, "Muted", []string{"bob"}, "Body"); err != nil {
			t.Fatal(err)
		}
		if got := notificationsFor(t, fx.Store, bobID); len(got) != 0 {
			t.Fatalf("notify_pm=false still created notification: %+v", got)
		}
		updateUserSettingsForTest(t, fx.Store, bobID, func(settings *store.UserSettings) {
			settings.NotifyPM = true
		})
		if _, err := svc.CreatePMConversation(ctx, alice, "Audible", []string{"bob"}, "Body"); err != nil {
			t.Fatal(err)
		}
		if got := notificationsFor(t, fx.Store, bobID); len(got) != 1 || got[0].Kind != store.NotificationKindPM {
			t.Fatalf("notify_pm=true notifications = %+v", got)
		}

		// Unverified accounts are rejected by the service write gate even with
		// the use_pm group permission.
		result, err := fx.Harness.Auth.Register(ctx, core.RegisterCommand{
			Email: "unverified-pm@example.com", Username: "unverifiedpm", Password: testboard.TestPassword,
		})
		if err != nil {
			t.Fatal(err)
		}
		unverifiedID := string(result.User.ID)
		if err := fx.Store.EnsureUserGroup(ctx, unverifiedID, registered.ID); err != nil {
			t.Fatal(err)
		}
		unverified := &appauth.Viewer{User: &core.UserPublic{
			ID:         core.ID(unverifiedID),
			Username:   "unverifiedpm",
			Email:      "unverified-pm@example.com",
			Role:       core.RoleUser,
			IsVerified: false,
		}}
		if _, err := svc.CreatePMConversation(ctx, unverified, "Blocked", []string{"bob"}, "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unverified CreatePMConversation = %v, want ErrForbidden", err)
		}
	})
}

func pmValidationField(err error) string {
	var validation *forum.ValidationError
	if errors.As(err, &validation) {
		return validation.Field
	}
	return ""
}
