package forum

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// MaxPMSubjectRunes bounds private-message conversation subjects.
	MaxPMSubjectRunes = 200
	// MaxPMRecipients bounds the number of recipients in a new conversation.
	MaxPMRecipients = 20
	// DefaultPMPageSize is the number of conversations or messages on one page.
	DefaultPMPageSize = 20
	// pmPreviewRunes bounds inbox last-message previews.
	pmPreviewRunes = 140
	pmUnknownUser  = "Unknown user"
)

// PMUser is a participant identity shown on private-message pages.
type PMUser struct {
	ID       string
	Username string
}

// PMMessageView is one message in a conversation as visible to its viewer.
type PMMessageView struct {
	Message    store.PMMessage
	SenderID   string
	SenderName string
	CanDelete  bool
}

// PMConversationView is the detail view for a participant conversation.
type PMConversationView struct {
	Conversation store.PMConversation
	Participants []PMUser
	Messages     []PMMessageView
	CanReply     bool
	Page         int64
	TotalPages   int64
}

// PMConversationListing is one inbox/sent conversation summary.
type PMConversationListing struct {
	Conversation          store.PMConversation
	Participants          []PMUser
	LastMessageSenderID   string
	LastMessageSenderName string
	LastMessagePreview    string
	LastMessageDeleted    bool
	UnreadCount           int64
}

// PMInbox is a participant's conversation list for one mailbox view.
type PMInbox struct {
	Box           string
	Conversations []PMConversationListing
	UnreadCount   int64
	Total         int64
	Page          int64
	TotalPages    int64
}

// PMWriteResult is a newly created conversation or reply.
type PMWriteResult struct {
	Conversation store.PMConversation
	Message      store.PMMessage
}

// ValidatePMSubject trims and validates a private-message subject.
func ValidatePMSubject(raw string) (string, error) {
	subject := strings.TrimSpace(raw)
	if subject == "" {
		return "", &ValidationError{Field: "subject", Message: "Enter a subject."}
	}
	if !validUserText(subject) {
		return "", &ValidationError{Field: "subject", Message: "Subject contains characters that are not allowed."}
	}
	if strings.ContainsAny(subject, "\r\n\t") {
		return "", &ValidationError{Field: "subject", Message: "Subject must be a single line."}
	}
	if utf8.RuneCountInString(subject) > MaxPMSubjectRunes {
		return "", &ValidationError{
			Field:   "subject",
			Message: fmt.Sprintf("Subject must be at most %d characters.", MaxPMSubjectRunes),
		}
	}
	return subject, nil
}

// ValidatePMBody trims and validates a private-message Markdown body.
func ValidatePMBody(raw string) (string, error) {
	return ValidatePostBody(raw)
}

func normalizePMRecipients(values []string) []string {
	seen := make(map[string]struct{})
	recipients := make([]string, 0)
	for _, value := range values {
		parts := strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ';' || unicode.IsSpace(r)
		})
		for _, part := range parts {
			name := strings.TrimSpace(strings.TrimPrefix(part, "@"))
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			recipients = append(recipients, name)
		}
	}
	return recipients
}

func pmNotificationPayload(event, subject string) map[string]any {
	return map[string]any{"event": event, "subject": subject}
}

func userCanUsePM(ctx context.Context, st store.Store, userID string) (bool, error) {
	account, err := st.GetUserAccountByID(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	viewer := &auth.Viewer{User: &core.UserPublic{
		ID:       core.ID(userID),
		Username: account.Username,
		Role:     core.Role(account.Role),
	}}
	return NewAuthorizer(st).CanGlobal(ctx, viewer, GlobalPermissionUsePM)
}

func pmUsernames(ctx context.Context, st store.Store, participants []store.PMParticipant) (map[string]string, error) {
	ids := make([]string, 0, len(participants))
	seen := make(map[string]bool, len(participants))
	for _, participant := range participants {
		if !seen[participant.UserID] {
			seen[participant.UserID] = true
			ids = append(ids, participant.UserID)
		}
	}
	return st.LookupUsernames(ctx, ids)
}

func pmUsername(usernames map[string]string, id string) string {
	if name := usernames[id]; name != "" {
		return name
	}
	return pmUnknownUser
}

func pmUsers(participants []store.PMParticipant, usernames map[string]string) []PMUser {
	users := make([]PMUser, 0, len(participants))
	for _, participant := range participants {
		users = append(users, PMUser{ID: participant.UserID, Username: pmUsername(usernames, participant.UserID)})
	}
	sort.Slice(users, func(i, j int) bool {
		left := strings.ToLower(users[i].Username)
		right := strings.ToLower(users[j].Username)
		if left == right {
			return users[i].ID < users[j].ID
		}
		return left < right
	})
	return users
}

func (s *Service) requirePMViewer(ctx context.Context, viewer *auth.Viewer) (string, error) {
	if viewer == nil || !viewer.IsAuthenticated() {
		return "", ErrForbidden
	}
	if err := s.access.RequireGlobal(ctx, viewer, GlobalPermissionUsePM); err != nil {
		return "", err
	}
	return string(viewer.User.ID), nil
}

func pmPageOffset(page int64) (int64, error) {
	if page-1 > math.MaxInt64/DefaultPMPageSize {
		return 0, ErrPageOutOfRange
	}
	return (page - 1) * DefaultPMPageSize, nil
}

func pmTotalPages(page, total int64) (int64, error) {
	var totalPages int64
	if total > 0 {
		totalPages = (total-1)/DefaultPMPageSize + 1
	}
	if page > max(1, totalPages) {
		return 0, ErrPageOutOfRange
	}
	return totalPages, nil
}

// ListPMInbox returns one page of inbox or sent conversations with unread
// counts and last-message previews.
func (s *Service) ListPMInbox(ctx context.Context, viewer *auth.Viewer, box string, page int64) (PMInbox, error) {
	userID, err := s.requirePMViewer(ctx, viewer)
	if err != nil {
		return PMInbox{}, err
	}
	if box != "sent" {
		box = "inbox"
	}
	page = max(1, page)
	offset, err := pmPageOffset(page)
	if err != nil {
		return PMInbox{}, err
	}
	mailbox, err := s.store.ListPMMailbox(ctx, userID, box == "sent", DefaultPMPageSize, offset)
	if err != nil {
		return PMInbox{}, err
	}
	totalPages, err := pmTotalPages(page, mailbox.Total)
	if err != nil {
		return PMInbox{}, err
	}
	result := PMInbox{
		Box: box, Page: page, TotalPages: totalPages, Total: mailbox.Total, UnreadCount: mailbox.UnreadCount,
		Conversations: make([]PMConversationListing, 0, len(mailbox.Conversations)),
	}
	if len(mailbox.Conversations) == 0 {
		return result, nil
	}

	conversationIDs := make([]int64, 0, len(mailbox.Conversations))
	for _, row := range mailbox.Conversations {
		conversationIDs = append(conversationIDs, row.ID)
	}
	participants, err := s.store.ListPMMailboxParticipants(ctx, userID, conversationIDs)
	if err != nil {
		return PMInbox{}, err
	}
	usernames, err := pmUsernames(ctx, s.store, participants)
	if err != nil {
		return PMInbox{}, err
	}
	byConversation := make(map[int64][]store.PMParticipant, len(conversationIDs))
	for _, participant := range participants {
		byConversation[participant.ConversationID] = append(byConversation[participant.ConversationID], participant)
	}
	markdownConfig, err := s.markdownConfig(ctx)
	if err != nil {
		return PMInbox{}, err
	}
	renderer := markdown.NewWithConfig(markdownConfig)

	for _, row := range mailbox.Conversations {
		listing := PMConversationListing{
			Conversation:        row.PMConversation,
			Participants:        pmUsers(byConversation[row.ID], usernames),
			UnreadCount:         row.UnreadCount,
			LastMessageSenderID: row.LastSenderID,
			LastMessageDeleted:  row.LastDeleted,
		}
		if row.LastSenderID != "" {
			listing.LastMessageSenderName = pmUnknownUser
			for _, participant := range listing.Participants {
				if participant.ID == row.LastSenderID {
					listing.LastMessageSenderName = participant.Username
					break
				}
			}
			if row.LastDeleted {
				listing.LastMessagePreview = "Message deleted."
			} else {
				listing.LastMessagePreview = excerptText(renderer.PlainText(row.LastBodyMD), pmPreviewRunes)
			}
		}
		result.Conversations = append(result.Conversations, listing)
	}
	return result, nil
}

// GetPMConversation returns one page of messages to an active participant,
// marking it read through the last message on that page.
func (s *Service) GetPMConversation(ctx context.Context, viewer *auth.Viewer, conversationID, page int64) (PMConversationView, error) {
	userID, err := s.requirePMViewer(ctx, viewer)
	if err != nil {
		return PMConversationView{}, err
	}
	conversation, err := s.store.GetPMConversationForParticipant(ctx, conversationID, userID)
	if err != nil {
		return PMConversationView{}, err
	}
	page = max(1, page)
	offset, err := pmPageOffset(page)
	if err != nil {
		return PMConversationView{}, err
	}
	messages, total, err := s.store.ListPMMessagesForParticipant(ctx, conversation.ID, userID, DefaultPMPageSize, offset)
	if err != nil {
		return PMConversationView{}, err
	}
	totalPages, err := pmTotalPages(page, total)
	if err != nil {
		return PMConversationView{}, err
	}
	participants, err := s.store.ListPMParticipants(ctx, conversation.ID)
	if err != nil {
		return PMConversationView{}, err
	}
	usernames, err := pmUsernames(ctx, s.store, participants)
	if err != nil {
		return PMConversationView{}, err
	}
	minutes, err := editWindowMinutes(ctx, s.store)
	if err != nil {
		return PMConversationView{}, err
	}
	now := time.Now().UTC()
	views := make([]PMMessageView, 0, len(messages))
	for _, message := range messages {
		canDelete := message.DeletedAt == nil && message.SenderUserID == userID &&
			withinEditWindow(now, message.CreatedAt, minutes)
		if message.DeletedAt != nil {
			message.BodyMD = ""
			message.BodyHTML = ""
		}
		views = append(views, PMMessageView{
			Message:    message,
			SenderID:   message.SenderUserID,
			SenderName: pmUsername(usernames, message.SenderUserID),
			CanDelete:  canDelete,
		})
	}
	if len(messages) > 0 {
		latest := messages[len(messages)-1]
		if err := s.store.MarkPMParticipantRead(ctx, conversation.ID, userID, latest.CreatedAt, &latest.ID); err != nil {
			return PMConversationView{}, err
		}
	}
	return PMConversationView{
		Conversation: conversation,
		Participants: pmUsers(participants, usernames),
		Messages:     views,
		CanReply:     viewer.CanWrite(),
		Page:         page,
		TotalPages:   totalPages,
	}, nil
}

// CreatePMConversation starts a new private-message conversation with one or
// more recipients and inserts its first message.
func (s *Service) CreatePMConversation(ctx context.Context, viewer *auth.Viewer, rawSubject string, rawRecipients []string, rawBody string) (PMWriteResult, error) {
	if viewer == nil || !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return PMWriteResult{}, ErrForbidden
	}
	subject, err := ValidatePMSubject(rawSubject)
	if err != nil {
		return PMWriteResult{}, err
	}
	body, err := ValidatePMBody(rawBody)
	if err != nil {
		return PMWriteResult{}, err
	}
	recipientNames := normalizePMRecipients(rawRecipients)
	if len(recipientNames) == 0 {
		return PMWriteResult{}, &ValidationError{Field: "recipients", Message: "Enter at least one recipient."}
	}
	if len(recipientNames) > MaxPMRecipients {
		return PMWriteResult{}, &ValidationError{
			Field:   "recipients",
			Message: fmt.Sprintf("You can message at most %d recipients at once.", MaxPMRecipients),
		}
	}
	bodyHTML, _, err := s.renderPostMarkdown(ctx, body)
	if err != nil {
		return PMWriteResult{}, err
	}
	senderID := string(viewer.User.ID)

	var result PMWriteResult
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		effective, err := revalidateViewer(ctx, tx, viewer)
		if err != nil {
			return err
		}
		if err := NewAuthorizer(tx).RequireGlobal(ctx, effective, GlobalPermissionUsePM); err != nil {
			return err
		}
		refs, err := tx.LookupUserRefsByUsernames(ctx, recipientNames)
		if err != nil {
			return err
		}
		recipients := make([]store.UserRef, 0, len(recipientNames))
		seenIDs := make(map[string]struct{}, len(recipientNames))
		for _, name := range recipientNames {
			ref, ok := refs[strings.ToLower(name)]
			if !ok {
				return &ValidationError{Field: "recipients", Message: fmt.Sprintf("No member named @%s.", name)}
			}
			if ref.ID == senderID {
				return &ValidationError{Field: "recipients", Message: "You cannot send a private message to yourself."}
			}
			if _, ok := seenIDs[ref.ID]; ok {
				continue
			}
			allowed, err := userCanUsePM(ctx, tx, ref.ID)
			if err != nil {
				return err
			}
			if !allowed {
				return &ValidationError{
					Field:   "recipients",
					Message: fmt.Sprintf("@%s cannot receive private messages.", ref.Username),
				}
			}
			seenIDs[ref.ID] = struct{}{}
			recipients = append(recipients, ref)
		}
		if len(recipients) == 0 {
			return &ValidationError{Field: "recipients", Message: "Enter at least one recipient."}
		}
		now := time.Now().UTC()
		conversation, err := tx.CreatePMConversation(ctx, store.PMConversation{
			Subject:         subject,
			CreatedByUserID: senderID,
			CreatedAt:       now,
			UpdatedAt:       now,
			LastMessageAt:   now,
		})
		if err != nil {
			return err
		}
		message, err := tx.CreatePMMessage(ctx, store.PMMessage{
			ConversationID: conversation.ID,
			SenderUserID:   senderID,
			BodyMD:         body,
			BodyHTML:       bodyHTML,
			CreatedAt:      now,
		})
		if err != nil {
			return err
		}
		if _, err := tx.EnsurePMParticipant(ctx, store.PMParticipant{
			ConversationID:    conversation.ID,
			UserID:            senderID,
			JoinedAt:          now,
			LastReadAt:        &message.CreatedAt,
			LastReadMessageID: &message.ID,
		}); err != nil {
			return err
		}
		for _, recipient := range recipients {
			if _, err := tx.EnsurePMParticipant(ctx, store.PMParticipant{
				ConversationID: conversation.ID,
				UserID:         recipient.ID,
				JoinedAt:       now,
			}); err != nil {
				return err
			}
		}
		payload := pmNotificationPayload("new_conversation", subject)
		for _, recipient := range recipients {
			if err := CreatePrivateMessageNotification(ctx, tx, recipient.ID, senderID, conversation.ID, payload, now); err != nil {
				return err
			}
		}
		result = PMWriteResult{Conversation: conversation, Message: message}
		return nil
	})
	if err != nil {
		return PMWriteResult{}, err
	}
	return result, nil
}

// CreatePMReply appends a message to a participant conversation and notifies
// the other active participants.
func (s *Service) CreatePMReply(ctx context.Context, viewer *auth.Viewer, conversationID int64, rawBody string) (PMWriteResult, error) {
	if viewer == nil || !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return PMWriteResult{}, ErrForbidden
	}
	body, err := ValidatePMBody(rawBody)
	if err != nil {
		return PMWriteResult{}, err
	}
	bodyHTML, _, err := s.renderPostMarkdown(ctx, body)
	if err != nil {
		return PMWriteResult{}, err
	}
	senderID := string(viewer.User.ID)

	var result PMWriteResult
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		effective, err := revalidateViewer(ctx, tx, viewer)
		if err != nil {
			return err
		}
		if err := NewAuthorizer(tx).RequireGlobal(ctx, effective, GlobalPermissionUsePM); err != nil {
			return err
		}
		conversation, err := tx.GetPMConversationForParticipant(ctx, conversationID, senderID)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		message, err := tx.CreatePMMessage(ctx, store.PMMessage{
			ConversationID: conversation.ID,
			SenderUserID:   senderID,
			BodyMD:         body,
			BodyHTML:       bodyHTML,
			CreatedAt:      now,
		})
		if err != nil {
			return err
		}
		conversation, err = tx.UpdatePMConversationActivity(ctx, conversation.ID, now)
		if err != nil {
			return err
		}
		participants, err := tx.ListPMParticipants(ctx, conversation.ID)
		if err != nil {
			return err
		}
		payload := pmNotificationPayload("reply", conversation.Subject)
		for _, participant := range participants {
			if participant.UserID == senderID {
				continue
			}
			if err := CreatePrivateMessageNotification(ctx, tx, participant.UserID, senderID, conversation.ID, payload, now); err != nil {
				return err
			}
		}
		result = PMWriteResult{Conversation: conversation, Message: message}
		return nil
	})
	if err != nil {
		return PMWriteResult{}, err
	}
	return result, nil
}

// DeletePMMessage soft-deletes one of the viewer's own messages while within
// the configured edit/delete window.
func (s *Service) DeletePMMessage(ctx context.Context, viewer *auth.Viewer, conversationID, messageID int64) error {
	if viewer == nil || !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return ErrForbidden
	}
	actorID := string(viewer.User.ID)
	return s.store.WithTx(ctx, func(tx store.Store) error {
		effective, err := revalidateViewer(ctx, tx, viewer)
		if err != nil {
			return err
		}
		if err := NewAuthorizer(tx).RequireGlobal(ctx, effective, GlobalPermissionUsePM); err != nil {
			return err
		}
		conversation, err := tx.GetPMConversationForParticipant(ctx, conversationID, actorID)
		if err != nil {
			return err
		}
		message, err := tx.GetPMMessageForParticipant(ctx, messageID, actorID)
		if err != nil {
			return err
		}
		if message.ConversationID != conversation.ID {
			return store.ErrNotFound
		}
		if message.DeletedAt != nil {
			return store.ErrNotFound
		}
		if message.SenderUserID != actorID {
			return ErrForbidden
		}
		minutes, err := editWindowMinutes(ctx, tx)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		if !withinEditWindow(now, message.CreatedAt, minutes) {
			return ErrEditWindowExpired
		}
		_, err = tx.SoftDeletePMMessage(ctx, message.ID, actorID, now)
		return err
	})
}
