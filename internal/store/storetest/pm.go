package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

// PMFactory creates a fresh migrated store and returns two distinct user IDs.
type PMFactory func(t *testing.T) (store.Store, string, string)

const missingUserID = "00000000-0000-0000-0000-000000000000"

// RunPrivateMessages executes the shared private-message store suite.
func RunPrivateMessages(t *testing.T, factory PMFactory) {
	t.Helper()
	ctx := context.Background()

	t.Run("conversations_and_participants", func(t *testing.T) {
		s, user1, user2 := factory(t)
		base := time.Date(2026, 9, 10, 11, 12, 13, 0, time.UTC)

		conversation, err := s.CreatePMConversation(ctx, store.PMConversation{
			Subject:         "Hello there",
			CreatedByUserID: user1,
			CreatedAt:       base,
			UpdatedAt:       base,
			LastMessageAt:   base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if conversation.ID == 0 || conversation.Subject != "Hello there" ||
			conversation.CreatedByUserID != user1 || !conversation.CreatedAt.Equal(base) ||
			!conversation.LastMessageAt.Equal(base) {
			t.Fatalf("CreatePMConversation = %+v", conversation)
		}
		if _, err := s.GetPMConversationForParticipant(ctx, conversation.ID, user1); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("conversation before participant = %v, want ErrNotFound", err)
		}

		readAt := base.Add(time.Minute)
		participant, err := s.EnsurePMParticipant(ctx, store.PMParticipant{
			ConversationID: conversation.ID,
			UserID:         user1,
			JoinedAt:       base,
			LastReadAt:     &readAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		if participant.ConversationID != conversation.ID || participant.UserID != user1 ||
			!participant.JoinedAt.Equal(base) || participant.LastReadAt == nil ||
			!participant.LastReadAt.Equal(readAt) || participant.LeftAt != nil {
			t.Fatalf("EnsurePMParticipant = %+v", participant)
		}
		again, err := s.EnsurePMParticipant(ctx, store.PMParticipant{
			ConversationID: conversation.ID,
			UserID:         user1,
			JoinedAt:       base.Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !again.JoinedAt.Equal(base) || again.LastReadAt == nil || !again.LastReadAt.Equal(readAt) {
			t.Fatalf("EnsurePMParticipant existing changed row: %+v", again)
		}
		if _, err := s.EnsurePMParticipant(ctx, store.PMParticipant{
			ConversationID: conversation.ID,
			UserID:         user2,
			JoinedAt:       base.Add(time.Second),
		}); err != nil {
			t.Fatal(err)
		}

		for _, userID := range []string{user1, user2} {
			got, err := s.GetPMConversationForParticipant(ctx, conversation.ID, userID)
			if err != nil || got.ID != conversation.ID {
				t.Fatalf("GetPMConversationForParticipant(%s) = %+v, %v", userID, got, err)
			}
			conversations, err := s.ListPMConversationsForParticipant(ctx, userID)
			if err != nil || len(conversations) != 1 || conversations[0].ID != conversation.ID {
				t.Fatalf("ListPMConversationsForParticipant(%s) = %+v, %v", userID, conversations, err)
			}
			participants, err := s.ListPMParticipants(ctx, conversation.ID)
			if err != nil || len(participants) != 2 {
				t.Fatalf("ListPMParticipants = %+v, %v", participants, err)
			}
			_ = participants
		}
		if _, err := s.GetPMConversationForParticipant(ctx, conversation.ID, missingUserID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("nonparticipant conversation = %v, want ErrNotFound", err)
		}
		if got, err := s.ListPMConversationsForParticipant(ctx, missingUserID); err != nil || len(got) != 0 {
			t.Fatalf("nonparticipant conversations = %+v, %v", got, err)
		}
		if got, err := s.ListPMParticipants(ctx, 999999); err != nil || len(got) != 0 {
			t.Fatalf("ListPMParticipants missing conversation = %+v, %v", got, err)
		}

		newReadAt := base.Add(5 * time.Minute)
		if err := s.MarkPMParticipantRead(ctx, conversation.ID, user2, newReadAt); err != nil {
			t.Fatal(err)
		}
		marked, err := s.GetPMParticipant(ctx, conversation.ID, user2)
		if err != nil || marked.LastReadAt == nil || !marked.LastReadAt.Equal(newReadAt) {
			t.Fatalf("MarkPMParticipantRead = %+v, %v", marked, err)
		}
		// A stale/older read mark must not move last_read_at backwards.
		if err := s.MarkPMParticipantRead(ctx, conversation.ID, user2, base.Add(2*time.Minute)); err != nil {
			t.Fatal(err)
		}
		marked, err = s.GetPMParticipant(ctx, conversation.ID, user2)
		if err != nil || marked.LastReadAt == nil || !marked.LastReadAt.Equal(newReadAt) {
			t.Fatalf("older MarkPMParticipantRead moved read mark backwards: %+v, %v", marked, err)
		}
		if err := s.MarkPMParticipantRead(ctx, conversation.ID, missingUserID, newReadAt); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("nonparticipant MarkPMParticipantRead = %v, want ErrNotFound", err)
		}
		if _, err := s.GetPMParticipant(ctx, conversation.ID, missingUserID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("nonparticipant GetPMParticipant = %v, want ErrNotFound", err)
		}
	})

	t.Run("messages_unread_and_soft_delete", func(t *testing.T) {
		s, user1, user2 := factory(t)
		base := time.Date(2026, 9, 10, 11, 12, 13, 0, time.UTC)
		conversation, err := s.CreatePMConversation(ctx, store.PMConversation{
			Subject:         "Unread test",
			CreatedByUserID: user1,
			CreatedAt:       base,
			UpdatedAt:       base,
			LastMessageAt:   base,
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, userID := range []string{user1, user2} {
			if _, err := s.EnsurePMParticipant(ctx, store.PMParticipant{
				ConversationID: conversation.ID,
				UserID:         userID,
				JoinedAt:       base,
			}); err != nil {
				t.Fatal(err)
			}
		}

		first, err := s.CreatePMMessage(ctx, store.PMMessage{
			ConversationID: conversation.ID,
			SenderUserID:   user1,
			BodyMD:         "First **message**",
			BodyHTML:       "<p>First <strong>message</strong></p>",
			CreatedAt:      base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if first.ID == 0 || first.ConversationID != conversation.ID || first.SenderUserID != user1 ||
			first.BodyMD != "First **message**" || first.BodyHTML != "<p>First <strong>message</strong></p>" ||
			first.DeletedAt != nil || !first.CreatedAt.Equal(base) {
			t.Fatalf("CreatePMMessage = %+v", first)
		}
		messages, err := s.ListPMMessagesForParticipant(ctx, conversation.ID, user2)
		if err != nil || len(messages) != 1 || messages[0].ID != first.ID {
			t.Fatalf("ListPMMessagesForParticipant = %+v, %v", messages, err)
		}
		if got, err := s.ListPMMessagesForParticipant(ctx, conversation.ID, missingUserID); err != nil || len(got) != 0 {
			t.Fatalf("nonparticipant messages = %+v, %v", got, err)
		}
		if got, err := s.GetPMMessageForParticipant(ctx, first.ID, user2); err != nil || got.ID != first.ID {
			t.Fatalf("GetPMMessageForParticipant = %+v, %v", got, err)
		}
		if _, err := s.GetPMMessageForParticipant(ctx, first.ID, missingUserID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("nonparticipant GetPMMessageForParticipant = %v, want ErrNotFound", err)
		}
		if got, err := s.GetLastPMMessageForParticipant(ctx, conversation.ID, user2); err != nil || got.ID != first.ID {
			t.Fatalf("GetLastPMMessageForParticipant = %+v, %v", got, err)
		}
		if _, err := s.GetLastPMMessageForParticipant(ctx, conversation.ID, missingUserID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("nonparticipant GetLastPMMessageForParticipant = %v, want ErrNotFound", err)
		}

		unread, err := s.CountUnreadPMMessages(ctx, conversation.ID, user2)
		if err != nil || unread != 1 {
			t.Fatalf("user2 unread before read = %d, %v, want 1", unread, err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, user1)
		if err != nil || unread != 0 {
			t.Fatalf("user1 unread own message = %d, %v, want 0", unread, err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, missingUserID)
		if err != nil || unread != 0 {
			t.Fatalf("nonparticipant unread = %d, %v, want 0", unread, err)
		}

		if err := s.MarkPMParticipantRead(ctx, conversation.ID, user2, base.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, user2)
		if err != nil || unread != 0 {
			t.Fatalf("user2 unread after read = %d, %v, want 0", unread, err)
		}

		second, err := s.CreatePMMessage(ctx, store.PMMessage{
			ConversationID: conversation.ID,
			SenderUserID:   user1,
			BodyMD:         "Second",
			BodyHTML:       "<p>Second</p>",
			CreatedAt:      base.Add(2 * time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, user2)
		if err != nil || unread != 1 {
			t.Fatalf("user2 unread after reply = %d, %v, want 1", unread, err)
		}
		third, err := s.CreatePMMessage(ctx, store.PMMessage{
			ConversationID: conversation.ID,
			SenderUserID:   user2,
			BodyMD:         "Reply",
			BodyHTML:       "<p>Reply</p>",
			CreatedAt:      base.Add(3 * time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, user1)
		if err != nil || unread != 1 {
			t.Fatalf("user1 unread after user2 reply = %d, %v, want 1", unread, err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, user2)
		if err != nil || unread != 1 {
			t.Fatalf("user2 unread after own reply = %d, %v, want 1", unread, err)
		}

		sent1, err := s.ListPMSentConversationsForParticipant(ctx, user1)
		if err != nil || len(sent1) != 1 || sent1[0].ID != conversation.ID {
			t.Fatalf("user1 sent conversations = %+v, %v", sent1, err)
		}
		sent2, err := s.ListPMSentConversationsForParticipant(ctx, user2)
		if err != nil || len(sent2) != 1 || sent2[0].ID != conversation.ID {
			t.Fatalf("user2 sent conversations = %+v, %v", sent2, err)
		}
		sentMissing, err := s.ListPMSentConversationsForParticipant(ctx, missingUserID)
		if err != nil || len(sentMissing) != 0 {
			t.Fatalf("nonparticipant sent conversations = %+v, %v", sentMissing, err)
		}

		if _, err := s.SoftDeletePMMessage(ctx, second.ID, user2, base.Add(4*time.Minute)); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("wrong sender SoftDeletePMMessage = %v, want ErrNotFound", err)
		}
		deletedAt := base.Add(4 * time.Minute)
		deleted, err := s.SoftDeletePMMessage(ctx, second.ID, user1, deletedAt)
		if err != nil || deleted.DeletedAt == nil || !deleted.DeletedAt.Equal(deletedAt) {
			t.Fatalf("SoftDeletePMMessage = %+v, %v", deleted, err)
		}
		if _, err := s.SoftDeletePMMessage(ctx, second.ID, user1, base.Add(5*time.Minute)); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second SoftDeletePMMessage = %v, want ErrNotFound", err)
		}
		got, err := s.GetPMMessageForParticipant(ctx, second.ID, user2)
		if err != nil || got.DeletedAt == nil {
			t.Fatalf("GetPMMessageForParticipant after delete = %+v, %v", got, err)
		}

		if err := s.MarkPMParticipantRead(ctx, conversation.ID, user2, base.Add(4*time.Minute+30*time.Second)); err != nil {
			t.Fatal(err)
		}
		fourth, err := s.CreatePMMessage(ctx, store.PMMessage{
			ConversationID: conversation.ID,
			SenderUserID:   user1,
			BodyMD:         "Deleted unread",
			BodyHTML:       "<p>Deleted unread</p>",
			CreatedAt:      base.Add(5 * time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, user2)
		if err != nil || unread != 1 {
			t.Fatalf("unread before deleting fourth message = %d, %v, want 1", unread, err)
		}
		if _, err := s.SoftDeletePMMessage(ctx, fourth.ID, user1, base.Add(6*time.Minute)); err != nil {
			t.Fatal(err)
		}
		unread, err = s.CountUnreadPMMessages(ctx, conversation.ID, user2)
		if err != nil || unread != 0 {
			t.Fatalf("deleted message counted unread = %d, %v, want 0", unread, err)
		}

		activityAt := base.Add(10 * time.Minute)
		updated, err := s.UpdatePMConversationActivity(ctx, conversation.ID, activityAt)
		if err != nil || !updated.LastMessageAt.Equal(activityAt) || !updated.UpdatedAt.Equal(activityAt) {
			t.Fatalf("UpdatePMConversationActivity = %+v, %v", updated, err)
		}
		staleActivity, err := s.UpdatePMConversationActivity(ctx, conversation.ID, base.Add(5*time.Minute))
		if err != nil || !staleActivity.LastMessageAt.Equal(activityAt) || !staleActivity.UpdatedAt.Equal(activityAt) {
			t.Fatalf("older UpdatePMConversationActivity regressed timestamps: %+v, %v", staleActivity, err)
		}
		if _, err := s.UpdatePMConversationActivity(ctx, 999999, activityAt); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdatePMConversationActivity missing = %v, want ErrNotFound", err)
		}
		_ = third
	})
}
