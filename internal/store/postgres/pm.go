package postgres

import (
	"context"
	"errors"
	"slices"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) CreatePMConversation(ctx context.Context, conversation store.PMConversation) (store.PMConversation, error) {
	creator, err := uuid.Parse(conversation.CreatedByUserID)
	if err != nil {
		return store.PMConversation{}, err
	}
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
		CreatedByUserID: creator,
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
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.PMConversation{}, store.ErrNotFound
	}
	row, err := s.q.GetPMConversationForParticipant(ctx, dbgen.GetPMConversationForParticipantParams{
		ID:     conversationID,
		UserID: uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.PMConversation{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMConversation{}, err
	}
	return convertPMConversation(row), nil
}

func (s *Store) ListPMMailbox(ctx context.Context, userID string, sentOnly bool, limit, offset int64) (store.PMMailboxPage, error) {
	if limit < 0 || offset < 0 {
		return store.PMMailboxPage{}, store.ErrInvalidPagination
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.PMMailboxPage{}, err
	}
	var page store.PMMailboxPage
	err = s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		totals, err := q.CountPMMailbox(ctx, dbgen.CountPMMailboxParams{UserID: uid, SentOnly: sentOnly})
		if err != nil {
			return err
		}
		page.Total = totals.ConversationCount
		page.UnreadCount = totals.UnreadCount
		if limit == 0 || offset >= page.Total {
			return nil
		}
		rows, err := q.ListPMMailbox(ctx, dbgen.ListPMMailboxParams{
			UserID: uid, SentOnly: sentOnly, PageLimit: limit, PageOffset: offset,
		})
		if err != nil {
			return err
		}
		page.Conversations = make([]store.PMMailboxEntry, 0, len(rows))
		for _, row := range rows {
			page.Conversations = append(page.Conversations, store.PMMailboxEntry{
				PMConversation: convertPMConversation(row.PmConversation),
				LastSenderID:   row.LastSenderID,
				LastBodyMD:     row.LastBodyMd,
				LastDeleted:    row.LastDeleted,
				UnreadCount:    row.UnreadCount,
			})
		}
		return nil
	})
	return page, err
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
	if errors.Is(err, pgx.ErrNoRows) {
		return store.PMConversation{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMConversation{}, err
	}
	return convertPMConversation(row), nil
}

func (s *Store) EnsurePMParticipant(ctx context.Context, participant store.PMParticipant) (store.PMParticipant, error) {
	uid, err := uuid.Parse(participant.UserID)
	if err != nil {
		return store.PMParticipant{}, err
	}
	joinedAt := participant.JoinedAt
	if joinedAt.IsZero() {
		joinedAt = time.Now().UTC()
	}
	if err := s.q.EnsurePMParticipant(ctx, dbgen.EnsurePMParticipantParams{
		ConversationID:    participant.ConversationID,
		UserID:            uid,
		JoinedAt:          joinedAt.UTC(),
		LastReadAt:        pgTime(participant.LastReadAt),
		LastReadMessageID: pgInt8(participant.LastReadMessageID),
		LeftAt:            pgTime(participant.LeftAt),
	}); err != nil {
		return store.PMParticipant{}, err
	}
	return s.GetPMParticipant(ctx, participant.ConversationID, participant.UserID)
}

func (s *Store) GetPMParticipant(ctx context.Context, conversationID int64, userID string) (store.PMParticipant, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.PMParticipant{}, store.ErrNotFound
	}
	row, err := s.q.GetPMParticipant(ctx, dbgen.GetPMParticipantParams{
		ConversationID: conversationID,
		UserID:         uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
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

func (s *Store) ListPMMailboxParticipants(ctx context.Context, userID string, conversationIDs []int64) ([]store.PMParticipant, error) {
	if len(conversationIDs) == 0 {
		return nil, nil
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListPMMailboxParticipants(ctx, dbgen.ListPMMailboxParticipantsParams{
		UserID: uid, ConversationIds: conversationIDs,
	})
	if err != nil {
		return nil, err
	}
	participants := make([]store.PMParticipant, 0, len(rows))
	for _, row := range rows {
		participants = append(participants, convertPMParticipant(row))
	}
	return participants, nil
}

func (s *Store) MarkPMParticipantRead(ctx context.Context, conversationID int64, userID string, at time.Time, messageID *int64) error {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.ErrNotFound
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	affected, err := s.q.MarkPMParticipantRead(ctx, dbgen.MarkPMParticipantReadParams{
		LastReadAt:        at.UTC(),
		LastReadMessageID: pgInt8(messageID),
		ConversationID:    conversationID,
		UserID:            uid,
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
	sender, err := uuid.Parse(message.SenderUserID)
	if err != nil {
		return store.PMMessage{}, err
	}
	createdAt := message.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreatePMMessage(ctx, dbgen.CreatePMMessageParams{
		ConversationID: message.ConversationID,
		SenderUserID:   sender,
		BodyMd:         message.BodyMD,
		BodyHtml:       message.BodyHTML,
		DeletedAt:      pgTime(message.DeletedAt),
		CreatedAt:      createdAt.UTC(),
	})
	if err != nil {
		return store.PMMessage{}, err
	}
	return convertPMMessage(row), nil
}

func (s *Store) GetPMMessageForParticipant(ctx context.Context, messageID int64, userID string) (store.PMMessage, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.PMMessage{}, store.ErrNotFound
	}
	row, err := s.q.GetPMMessageForParticipant(ctx, dbgen.GetPMMessageForParticipantParams{
		ID:     messageID,
		UserID: uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.PMMessage{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMMessage{}, err
	}
	return convertPMMessage(row), nil
}

func (s *Store) ListPMMessagesForParticipant(ctx context.Context, conversationID int64, userID string, limit, offset int64) ([]store.PMMessage, int64, error) {
	if limit < 0 || offset < 0 {
		return nil, 0, store.ErrInvalidPagination
	}
	uid, err := uuid.Parse(userID)
	if err != nil {
		return nil, 0, err
	}
	var messages []store.PMMessage
	var total int64
	err = s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		var err error
		total, err = q.CountPMMessagesForParticipant(ctx, dbgen.CountPMMessagesForParticipantParams{
			ConversationID: conversationID, UserID: uid,
		})
		if err != nil || limit == 0 || offset >= total {
			return err
		}
		rows, err := q.ListPMMessagesForParticipant(ctx, dbgen.ListPMMessagesForParticipantParams{
			ConversationID: conversationID, UserID: uid, PageLimit: limit, PageOffset: offset,
		})
		if err != nil {
			return err
		}
		messages = make([]store.PMMessage, 0, len(rows))
		for _, row := range rows {
			messages = append(messages, convertPMMessage(row))
		}
		slices.Reverse(messages)
		return nil
	})
	return messages, total, err
}

func (s *Store) SoftDeletePMMessage(ctx context.Context, messageID int64, senderUserID string, at time.Time) (store.PMMessage, error) {
	sender, err := uuid.Parse(senderUserID)
	if err != nil {
		return store.PMMessage{}, store.ErrNotFound
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	row, err := s.q.SoftDeletePMMessage(ctx, dbgen.SoftDeletePMMessageParams{
		DeletedAt:    pgTime(&at),
		ID:           messageID,
		SenderUserID: sender,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.PMMessage{}, store.ErrNotFound
	}
	if err != nil {
		return store.PMMessage{}, err
	}
	return convertPMMessage(row), nil
}

func (s *Store) CountUnreadPMMessages(ctx context.Context, conversationID int64, userID string) (int64, error) {
	uid, err := uuid.Parse(userID)
	if err != nil {
		return 0, store.ErrNotFound
	}
	return s.q.CountUnreadPMMessages(ctx, dbgen.CountUnreadPMMessagesParams{
		ConversationID: conversationID,
		UserID:         uid,
	})
}

func convertPMConversation(row dbgen.PmConversation) store.PMConversation {
	return store.PMConversation{
		ID:              row.ID,
		Subject:         row.Subject,
		CreatedByUserID: row.CreatedByUserID.String(),
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
		LastMessageAt:   row.LastMessageAt,
	}
}

func convertPMParticipant(row dbgen.PmParticipant) store.PMParticipant {
	return store.PMParticipant{
		ConversationID:    row.ConversationID,
		UserID:            row.UserID.String(),
		JoinedAt:          row.JoinedAt,
		LastReadAt:        pgTimePtr(row.LastReadAt),
		LastReadMessageID: pgInt8Ptr(row.LastReadMessageID),
		LeftAt:            pgTimePtr(row.LeftAt),
	}
}

func convertPMMessage(row dbgen.PmMessage) store.PMMessage {
	return store.PMMessage{
		ID:             row.ID,
		ConversationID: row.ConversationID,
		SenderUserID:   row.SenderUserID.String(),
		BodyMD:         row.BodyMd,
		BodyHTML:       row.BodyHtml,
		DeletedAt:      pgTimePtr(row.DeletedAt),
		CreatedAt:      row.CreatedAt,
	}
}
