package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) CreatePMConversation(ctx context.Context, conversation store.PMConversation) (store.PMConversation, error) {
	now := time.Now().UTC()
	createdAt := conversation.CreatedAt
	if createdAt.IsZero() {
		createdAt = now
	}
	updatedAt := conversation.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = createdAt
	}
	lastMessageAt := conversation.LastMessageAt
	if lastMessageAt.IsZero() {
		lastMessageAt = updatedAt
	}
	row, err := s.q.CreatePMConversation(ctx, dbgen.CreatePMConversationParams{
		Subject:         conversation.Subject,
		CreatedByUserID: conversation.CreatedByUserID,
		CreatedAt:       createdAt.UTC(),
		UpdatedAt:       updatedAt.UTC(),
		LastMessageAt:   lastMessageAt.UTC(),
	})
	if err != nil {
		return store.PMConversation{}, err
	}
	return convertPMConversation(row), nil
}

func (s *Store) GetPMConversationForParticipant(ctx context.Context, conversationID int64, userID string) (store.PMConversation, error) {
	row, err := s.q.GetPMConversationForParticipant(ctx, dbgen.GetPMConversationForParticipantParams{
		ID:     conversationID,
		UserID: userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.PMConversation{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMConversation{}, err
	}
	return convertPMConversation(row), nil
}

func (s *Store) ListPMConversationsForParticipant(ctx context.Context, userID string) ([]store.PMConversation, error) {
	rows, err := s.q.ListPMConversationsForParticipant(ctx, userID)
	if err != nil {
		return nil, err
	}
	conversations := make([]store.PMConversation, 0, len(rows))
	for _, row := range rows {
		conversations = append(conversations, convertPMConversation(row))
	}
	return conversations, nil
}

func (s *Store) ListPMSentConversationsForParticipant(ctx context.Context, userID string) ([]store.PMConversation, error) {
	rows, err := s.q.ListPMSentConversationsForParticipant(ctx, userID)
	if err != nil {
		return nil, err
	}
	conversations := make([]store.PMConversation, 0, len(rows))
	for _, row := range rows {
		conversations = append(conversations, convertPMConversation(row))
	}
	return conversations, nil
}

func (s *Store) UpdatePMConversationActivity(ctx context.Context, conversationID int64, at time.Time) (store.PMConversation, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	at = at.UTC()
	row, err := s.q.UpdatePMConversationActivity(ctx, dbgen.UpdatePMConversationActivityParams{
		UpdatedAt:     at,
		LastMessageAt: at,
		ID:            conversationID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.PMConversation{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMConversation{}, err
	}
	return convertPMConversation(row), nil
}

func (s *Store) EnsurePMParticipant(ctx context.Context, participant store.PMParticipant) (store.PMParticipant, error) {
	joinedAt := participant.JoinedAt
	if joinedAt.IsZero() {
		joinedAt = time.Now().UTC()
	}
	if err := s.q.EnsurePMParticipant(ctx, dbgen.EnsurePMParticipantParams{
		ConversationID: participant.ConversationID,
		UserID:         participant.UserID,
		JoinedAt:       joinedAt.UTC(),
		LastReadAt:     nullTime(participant.LastReadAt),
		LeftAt:         nullTime(participant.LeftAt),
	}); err != nil {
		return store.PMParticipant{}, err
	}
	return s.GetPMParticipant(ctx, participant.ConversationID, participant.UserID)
}

func (s *Store) GetPMParticipant(ctx context.Context, conversationID int64, userID string) (store.PMParticipant, error) {
	row, err := s.q.GetPMParticipant(ctx, dbgen.GetPMParticipantParams{
		ConversationID: conversationID,
		UserID:         userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.PMParticipant{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMParticipant{}, err
	}
	return convertPMParticipant(row), nil
}

func (s *Store) ListPMParticipants(ctx context.Context, conversationID int64) ([]store.PMParticipant, error) {
	rows, err := s.q.ListActivePMParticipants(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	participants := make([]store.PMParticipant, 0, len(rows))
	for _, row := range rows {
		participants = append(participants, convertPMParticipant(row))
	}
	return participants, nil
}

func (s *Store) MarkPMParticipantRead(ctx context.Context, conversationID int64, userID string, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	affected, err := s.q.MarkPMParticipantRead(ctx, dbgen.MarkPMParticipantReadParams{
		LastReadAt:     sql.NullTime{Time: at.UTC(), Valid: true},
		ConversationID: conversationID,
		UserID:         userID,
	})
	if err != nil {
		return err
	}
	if affected == 0 {
		participant, err := s.GetPMParticipant(ctx, conversationID, userID)
		if err != nil {
			return err
		}
		if participant.LeftAt != nil {
			return store.ErrNotFound
		}
	}
	return nil
}

func (s *Store) CreatePMMessage(ctx context.Context, message store.PMMessage) (store.PMMessage, error) {
	createdAt := message.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreatePMMessage(ctx, dbgen.CreatePMMessageParams{
		ConversationID: message.ConversationID,
		SenderUserID:   message.SenderUserID,
		BodyMd:         message.BodyMD,
		BodyHtml:       message.BodyHTML,
		DeletedAt:      nullTime(message.DeletedAt),
		CreatedAt:      createdAt.UTC(),
	})
	if err != nil {
		return store.PMMessage{}, err
	}
	return convertPMMessage(row), nil
}

func (s *Store) GetPMMessageForParticipant(ctx context.Context, messageID int64, userID string) (store.PMMessage, error) {
	row, err := s.q.GetPMMessageForParticipant(ctx, dbgen.GetPMMessageForParticipantParams{
		ID:     messageID,
		UserID: userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.PMMessage{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMMessage{}, err
	}
	return convertPMMessage(row), nil
}

func (s *Store) ListPMMessagesForParticipant(ctx context.Context, conversationID int64, userID string) ([]store.PMMessage, error) {
	rows, err := s.q.ListPMMessagesForParticipant(ctx, dbgen.ListPMMessagesForParticipantParams{
		ConversationID: conversationID,
		UserID:         userID,
	})
	if err != nil {
		return nil, err
	}
	messages := make([]store.PMMessage, 0, len(rows))
	for _, row := range rows {
		messages = append(messages, convertPMMessage(row))
	}
	return messages, nil
}

func (s *Store) GetLastPMMessageForParticipant(ctx context.Context, conversationID int64, userID string) (store.PMMessage, error) {
	row, err := s.q.GetLastPMMessageForParticipant(ctx, dbgen.GetLastPMMessageForParticipantParams{
		ConversationID: conversationID,
		UserID:         userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.PMMessage{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMMessage{}, err
	}
	return convertPMMessage(row), nil
}

func (s *Store) SoftDeletePMMessage(ctx context.Context, messageID int64, senderUserID string, at time.Time) (store.PMMessage, error) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.SoftDeletePMMessage(ctx, dbgen.SoftDeletePMMessageParams{
		DeletedAt:    sql.NullTime{Time: at.UTC(), Valid: true},
		ID:           messageID,
		SenderUserID: senderUserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.PMMessage{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMMessage{}, err
	}
	return convertPMMessage(row), nil
}

func (s *Store) CountUnreadPMMessages(ctx context.Context, conversationID int64, userID string) (int64, error) {
	return s.q.CountUnreadPMMessages(ctx, dbgen.CountUnreadPMMessagesParams{
		ConversationID: conversationID,
		UserID:         userID,
	})
}

func convertPMConversation(row dbgen.PmConversation) store.PMConversation {
	return store.PMConversation{
		ID:              row.ID,
		Subject:         row.Subject,
		CreatedByUserID: row.CreatedByUserID,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		LastMessageAt:   row.LastMessageAt,
	}
}

func convertPMParticipant(row dbgen.PmParticipant) store.PMParticipant {
	return store.PMParticipant{
		ConversationID: row.ConversationID,
		UserID:         row.UserID,
		JoinedAt:       row.JoinedAt,
		LastReadAt:     timePtr(row.LastReadAt),
		LeftAt:         timePtr(row.LeftAt),
	}
}

func convertPMMessage(row dbgen.PmMessage) store.PMMessage {
	return store.PMMessage{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		SenderUserID:   row.SenderUserID,
		BodyMD:         row.BodyMd,
		BodyHTML:       row.BodyHtml,
		DeletedAt:      timePtr(row.DeletedAt),
		CreatedAt:      row.CreatedAt,
	}
}
