package forum

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

// DefaultNotificationsPerPage is the page size used by the notification list.
const DefaultNotificationsPerPage int64 = 20

// TopicTracking is the per-viewer bookmark/subscription state for a topic and
// its forum.
type TopicTracking struct {
	Bookmarked      bool
	Subscribed      bool
	ForumSubscribed bool
}

// SavedTopic is one visible bookmarked topic.
type SavedTopic struct {
	Topic        store.Topic
	Forum        store.Forum
	BookmarkedAt time.Time
}

// TopicSubscriptionListing is one visible subscribed topic.
type TopicSubscriptionListing struct {
	Topic        store.Topic
	Forum        store.Forum
	NotifyMode   string
	SubscribedAt time.Time
}

// ForumSubscriptionListing is one visible subscribed forum.
type ForumSubscriptionListing struct {
	Forum        store.Forum
	Category     store.Category
	SubscribedAt time.Time
}

// SubscriptionPage is the combined topic and forum subscription listing.
type SubscriptionPage struct {
	Topics []TopicSubscriptionListing
	Forums []ForumSubscriptionListing
}

// NotificationListing is one accessible notification with resolved context.
type NotificationListing struct {
	Notification  store.Notification
	Unread        bool
	TargetTopicID int64
	Message       string
	TargetHref    string
}

// NotificationPage is one page of accessible notifications.
type NotificationPage struct {
	Notifications []NotificationListing
	UnreadCount   int64
	Total         int64
	Page          int64
	PerPage       int64
	TotalPages    int64
}

// GetTopicTracking returns the viewer's bookmark and subscription state for a
// visible live topic.
func (s *Service) GetTopicTracking(ctx context.Context, viewer *auth.Viewer, topicID int64) (TopicTracking, error) {
	if !viewer.IsAuthenticated() {
		return TopicTracking{}, ErrForbidden
	}
	topic, err := s.GetTopic(ctx, viewer, topicID)
	if err != nil {
		return TopicTracking{}, err
	}
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
		return TopicTracking{}, store.ErrNotFound
	}
	userID := string(viewer.User.ID)
	var tracking TopicTracking
	if _, err := s.store.GetBookmark(ctx, userID, topicID); err == nil {
		tracking.Bookmarked = true
	} else if !errors.Is(err, store.ErrNotFound) {
		return TopicTracking{}, err
	}
	if _, err := s.store.GetTopicSubscription(ctx, userID, topicID); err == nil {
		tracking.Subscribed = true
	} else if !errors.Is(err, store.ErrNotFound) {
		return TopicTracking{}, err
	}
	if _, err := s.store.GetForumSubscription(ctx, userID, topic.ForumID); err == nil {
		tracking.ForumSubscribed = true
	} else if !errors.Is(err, store.ErrNotFound) {
		return TopicTracking{}, err
	}
	return tracking, nil
}

// ToggleBookmark flips the viewer's bookmark on a visible live topic.
func (s *Service) ToggleBookmark(ctx context.Context, viewer *auth.Viewer, topicID int64) (bool, error) {
	if !viewer.IsAuthenticated() {
		return false, ErrForbidden
	}
	userID := string(viewer.User.ID)
	var bookmarked bool
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		txService := &Service{store: tx, access: NewAuthorizer(tx)}
		topic, err := txService.GetTopic(ctx, viewer, topicID)
		if err != nil {
			return err
		}
		if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		_, err = tx.GetBookmark(ctx, userID, topicID)
		switch {
		case err == nil:
			if err := tx.DeleteBookmark(ctx, userID, topicID); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			bookmarked = false
		case errors.Is(err, store.ErrNotFound):
			if _, err := tx.EnsureBookmark(ctx, store.Bookmark{UserID: userID, TopicID: topicID, CreatedAt: time.Now().UTC()}); err != nil {
				return err
			}
			bookmarked = true
		default:
			return err
		}
		return nil
	})
	return bookmarked, err
}

// ToggleTopicSubscription flips the viewer's subscription to a visible live
// topic.
func (s *Service) ToggleTopicSubscription(ctx context.Context, viewer *auth.Viewer, topicID int64) (bool, error) {
	if !viewer.IsAuthenticated() {
		return false, ErrForbidden
	}
	userID := string(viewer.User.ID)
	var subscribed bool
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		txService := &Service{store: tx, access: NewAuthorizer(tx)}
		topic, err := txService.GetTopic(ctx, viewer, topicID)
		if err != nil {
			return err
		}
		if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		_, err = tx.GetTopicSubscription(ctx, userID, topicID)
		switch {
		case err == nil:
			if err := tx.DeleteTopicSubscription(ctx, userID, topicID); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			subscribed = false
		case errors.Is(err, store.ErrNotFound):
			if _, err := tx.EnsureTopicSubscription(ctx, store.TopicSubscription{
				UserID: userID, TopicID: topicID, NotifyMode: store.NotifyModeInApp, CreatedAt: time.Now().UTC(),
			}); err != nil {
				return err
			}
			subscribed = true
		default:
			return err
		}
		return nil
	})
	return subscribed, err
}

// ToggleForumSubscription flips the viewer's subscription to a visible forum.
func (s *Service) ToggleForumSubscription(ctx context.Context, viewer *auth.Viewer, forumID int64) (bool, error) {
	if !viewer.IsAuthenticated() {
		return false, ErrForbidden
	}
	userID := string(viewer.User.ID)
	var subscribed bool
	err := s.store.WithTx(ctx, func(tx store.Store) error {
		txService := &Service{store: tx, access: NewAuthorizer(tx)}
		board, err := txService.GetForum(ctx, viewer, forumID)
		if err != nil {
			return err
		}
		_, err = tx.GetForumSubscription(ctx, userID, board.ID)
		switch {
		case err == nil:
			if err := tx.DeleteForumSubscription(ctx, userID, board.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			subscribed = false
		case errors.Is(err, store.ErrNotFound):
			if _, err := tx.EnsureForumSubscription(ctx, store.ForumSubscription{
				UserID: userID, ForumID: board.ID, CreatedAt: time.Now().UTC(),
			}); err != nil {
				return err
			}
			subscribed = true
		default:
			return err
		}
		return nil
	})
	return subscribed, err
}

// IsForumSubscribed reports whether the viewer is subscribed to a visible forum.
func (s *Service) IsForumSubscribed(ctx context.Context, viewer *auth.Viewer, forumID int64) (bool, error) {
	if !viewer.IsAuthenticated() {
		return false, ErrForbidden
	}
	board, err := s.GetForum(ctx, viewer, forumID)
	if err != nil {
		return false, err
	}
	_, err = s.store.GetForumSubscription(ctx, string(viewer.User.ID), board.ID)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, store.ErrNotFound):
		return false, nil
	default:
		return false, err
	}
}

// ListBookmarkTopics returns the viewer's visible bookmarked topics, newest
// bookmark first. Bookmark flags are mutually exclusive per user (the PK
// ensures one row).
func (s *Service) ListBookmarkTopics(ctx context.Context, viewer *auth.Viewer) ([]SavedTopic, error) {
	if !viewer.IsAuthenticated() {
		return nil, ErrForbidden
	}
	visibility, err := s.access.ViewableForums(ctx, viewer)
	if err != nil {
		return nil, err
	}
	bookmarks, err := s.store.ListBookmarksByUser(ctx, string(viewer.User.ID))
	if err != nil {
		return nil, err
	}
	items := make([]SavedTopic, 0, len(bookmarks))
	for _, bookmark := range bookmarks {
		topic, err := s.store.GetTopicByID(ctx, bookmark.TopicID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
			continue
		}
		board, err := s.store.GetForumByID(ctx, topic.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !visibility.Contains(board.ID) {
			continue
		}
		items = append(items, SavedTopic{Topic: topic, Forum: board, BookmarkedAt: bookmark.CreatedAt})
	}
	return items, nil
}

// ListSubscriptions returns the viewer's visible topic and forum subscriptions.
func (s *Service) ListSubscriptions(ctx context.Context, viewer *auth.Viewer) (SubscriptionPage, error) {
	if !viewer.IsAuthenticated() {
		return SubscriptionPage{}, ErrForbidden
	}
	userID := string(viewer.User.ID)
	visibility, err := s.access.ViewableForums(ctx, viewer)
	if err != nil {
		return SubscriptionPage{}, err
	}
	topicSubs, err := s.store.ListTopicSubscriptionsByUser(ctx, userID)
	if err != nil {
		return SubscriptionPage{}, err
	}
	page := SubscriptionPage{
		Topics: make([]TopicSubscriptionListing, 0, len(topicSubs)),
		Forums: make([]ForumSubscriptionListing, 0),
	}
	for _, sub := range topicSubs {
		topic, err := s.store.GetTopicByID(ctx, sub.TopicID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return SubscriptionPage{}, err
		}
		if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
			continue
		}
		board, err := s.store.GetForumByID(ctx, topic.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return SubscriptionPage{}, err
		}
		if !visibility.Contains(board.ID) {
			continue
		}
		page.Topics = append(page.Topics, TopicSubscriptionListing{
			Topic: topic, Forum: board, NotifyMode: sub.NotifyMode, SubscribedAt: sub.CreatedAt,
		})
	}
	forumSubs, err := s.store.ListForumSubscriptionsByUser(ctx, userID)
	if err != nil {
		return SubscriptionPage{}, err
	}
	for _, sub := range forumSubs {
		board, err := s.store.GetForumByID(ctx, sub.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return SubscriptionPage{}, err
		}
		if !visibility.Contains(board.ID) {
			continue
		}
		category, err := s.store.GetCategoryByID(ctx, board.CategoryID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return SubscriptionPage{}, err
		}
		page.Forums = append(page.Forums, ForumSubscriptionListing{
			Forum: board, Category: category, SubscribedAt: sub.CreatedAt,
		})
	}
	return page, nil
}

// ListNotifications returns one page of accessible notifications.
func (s *Service) ListNotifications(ctx context.Context, viewer *auth.Viewer, page, perPage int64) (NotificationPage, error) {
	if !viewer.IsAuthenticated() {
		return NotificationPage{}, ErrForbidden
	}
	if perPage <= 0 {
		return NotificationPage{}, store.ErrInvalidPagination
	}
	if page < 1 {
		page = 1
	}
	scope := notificationScope(viewer)
	total, unread, err := s.store.CountVisibleNotifications(ctx, scope)
	if err != nil {
		return NotificationPage{}, err
	}
	var totalPages int64
	if total > 0 {
		totalPages = (total-1)/perPage + 1
	}
	if page > totalPages && !(page == 1 && totalPages == 0) {
		return NotificationPage{}, ErrPageOutOfRange
	}
	listings := make([]NotificationListing, 0)
	if total > 0 {
		rows, err := s.store.ListVisibleNotifications(ctx, scope, perPage, (page-1)*perPage)
		if err != nil {
			return NotificationPage{}, err
		}
		listings = make([]NotificationListing, 0, len(rows))
		for _, row := range rows {
			listings = append(listings, notificationListing(row))
		}
	}
	return NotificationPage{
		Notifications: listings,
		UnreadCount:   unread,
		Total:         total,
		Page:          page,
		PerPage:       perPage,
		TotalPages:    totalPages,
	}, nil
}

// UnreadNotificationCount returns the count of accessible unread notifications
// shown in the navigation badge.
func (s *Service) UnreadNotificationCount(ctx context.Context, viewer *auth.Viewer) (int64, error) {
	if !viewer.IsAuthenticated() {
		return 0, nil
	}
	return s.store.CountVisibleUnreadNotifications(ctx, notificationScope(viewer))
}

// MarkNotificationRead marks one accessible notification owned by viewer read.
func (s *Service) MarkNotificationRead(ctx context.Context, viewer *auth.Viewer, notificationID int64) error {
	if !viewer.IsAuthenticated() {
		return ErrForbidden
	}
	return s.store.MarkVisibleNotificationRead(ctx, notificationScope(viewer), notificationID, time.Now().UTC())
}

// MarkAllNotificationsRead marks every currently accessible unread
// notification for viewer read and returns the number changed.
func (s *Service) MarkAllNotificationsRead(ctx context.Context, viewer *auth.Viewer) (int64, error) {
	if !viewer.IsAuthenticated() {
		return 0, ErrForbidden
	}
	scope := notificationScope(viewer)
	now := time.Now().UTC()
	var changed int64
	if err := s.store.WithTx(ctx, func(tx store.Store) error {
		if err := tx.DeleteStaleNotifications(ctx, scope.UserID); err != nil {
			return err
		}
		var err error
		changed, err = tx.MarkAllVisibleNotificationsRead(ctx, scope, now)
		return err
	}); err != nil {
		return 0, err
	}
	return changed, nil
}

func notificationScope(viewer *auth.Viewer) store.NotificationScope {
	return store.NotificationScope{UserID: string(viewer.User.ID), IsAdmin: viewer.IsAdmin()}
}

func notificationListing(row store.NotificationContext) NotificationListing {
	payload := decodeNotificationPayload(row.Payload)
	listing := NotificationListing{
		Notification:  row.Notification,
		Unread:        row.ReadAt == nil,
		TargetTopicID: row.TargetTopicID,
		Message:       notificationMessage(row.Kind, payload, row.ActorUsername, row.TargetTopicTitle, row.TargetForumTitle),
	}
	if row.Kind == store.NotificationKindPM {
		listing.TargetHref = fmt.Sprintf("/messages/%d", *row.ConversationID)
	} else if !row.TargetTopicDeleted {
		if row.TargetPostID != 0 && !row.TargetPostDeleted {
			listing.TargetHref = fmt.Sprintf("/p/%d", row.TargetPostID)
		} else {
			listing.TargetHref = fmt.Sprintf("/t/%d-%s", row.TargetTopicID, url.PathEscape(row.TargetTopicSlug))
		}
	}
	return listing
}

func decodeNotificationPayload(raw string) map[string]any {
	payload := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return payload
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return map[string]any{}
	}
	return payload
}

func notificationMessage(kind string, payload map[string]any, actorName, topicTitle, forumTitle string) string {
	hasActor := actorName != ""
	if !hasActor {
		actorName = "Someone"
	}
	event, _ := payload["event"].(string)
	if topicTitle == "" {
		topicTitle = "a topic"
	}
	if forumTitle == "" {
		forumTitle = "a forum"
	}
	switch kind {
	case store.NotificationKindReply:
		if event == "new_topic" {
			return fmt.Sprintf("%s started a new topic in %s.", actorName, forumTitle)
		}
		return fmt.Sprintf("%s replied to %s.", actorName, topicTitle)
	case store.NotificationKindQuote:
		return fmt.Sprintf("%s quoted your post in %s.", actorName, topicTitle)
	case store.NotificationKindMention:
		return fmt.Sprintf("%s mentioned you in %s.", actorName, topicTitle)
	case store.NotificationKindPM:
		if message, _ := payload["message"].(string); message != "" {
			return message
		}
		if !hasActor {
			return "You received a private message."
		}
		if subject, _ := payload["subject"].(string); subject != "" {
			if event == "reply" {
				return fmt.Sprintf("%s replied to a private message: %s", actorName, subject)
			}
			return fmt.Sprintf("%s sent you a private message: %s", actorName, subject)
		}
		return fmt.Sprintf("%s sent you a private message.", actorName)
	case store.NotificationKindModerate:
		if message, _ := payload["message"].(string); message != "" {
			return message
		}
		return "A moderator updated your content."
	default:
		return "You received a notification."
	}
}

func notificationPreference(ctx context.Context, st store.Store, userID string, allow func(store.UserSettings) bool) (bool, error) {
	if userID == "" {
		return false, nil
	}
	settings, err := st.GetUserSettings(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return allow(settings), nil
}

func ensureAutoSubscribe(ctx context.Context, st store.Store, userID string, topicID int64, at time.Time) error {
	if userID == "" || topicID <= 0 {
		return nil
	}
	allow, err := notificationPreference(ctx, st, userID, func(settings store.UserSettings) bool {
		return settings.AutoSubscribeOwn
	})
	if err != nil {
		return err
	}
	if !allow {
		return nil
	}
	_, err = st.EnsureTopicSubscription(ctx, store.TopicSubscription{
		UserID:     userID,
		TopicID:    topicID,
		NotifyMode: store.NotifyModeInApp,
		CreatedAt:  at,
	})
	return err
}

type postNotificationCandidate struct {
	kind    string
	payload map[string]any
}

func notificationPriority(kind string) int {
	switch kind {
	case store.NotificationKindMention:
		return 3
	case store.NotificationKindQuote:
		return 2
	default:
		return 1
	}
}

func createPostNotifications(ctx context.Context, st store.Store, topic store.Topic, post store.Post, actorID, quotedAuthorID string, mentions []MentionedUser, newTopic bool, at time.Time) error {
	candidates := make(map[string]postNotificationCandidate)

	add := func(userID, kind, event string, allow func(store.UserSettings) bool) error {
		if userID == "" || userID == actorID {
			return nil
		}
		ok, err := notificationPreference(ctx, st, userID, allow)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if existing, found := candidates[userID]; found && notificationPriority(existing.kind) >= notificationPriority(kind) {
			return nil
		}
		candidates[userID] = postNotificationCandidate{
			kind:    kind,
			payload: map[string]any{"event": event},
		}
		return nil
	}

	for _, mentioned := range mentions {
		if err := add(mentioned.ID, store.NotificationKindMention, "mention", func(settings store.UserSettings) bool {
			return settings.NotifyMention
		}); err != nil {
			return err
		}
	}
	if quotedAuthorID != "" {
		if err := add(quotedAuthorID, store.NotificationKindQuote, "quote", func(settings store.UserSettings) bool {
			return settings.NotifyQuote
		}); err != nil {
			return err
		}
	}
	subscriberIDs, err := st.ListTopicSubscriberIDs(ctx, topic.ID)
	if err != nil {
		return err
	}
	for _, userID := range subscriberIDs {
		if err := add(userID, store.NotificationKindReply, "reply", func(settings store.UserSettings) bool {
			return settings.NotifyReply
		}); err != nil {
			return err
		}
	}
	if newTopic {
		forumSubscriberIDs, err := st.ListForumSubscriberIDs(ctx, topic.ForumID)
		if err != nil {
			return err
		}
		for _, userID := range forumSubscriberIDs {
			if err := add(userID, store.NotificationKindReply, "new_topic", func(settings store.UserSettings) bool {
				return settings.NotifyReply
			}); err != nil {
				return err
			}
		}
	}
	recipients := make([]string, 0, len(candidates))
	for userID := range candidates {
		recipients = append(recipients, userID)
	}
	sort.Strings(recipients)
	for _, recipientID := range recipients {
		candidate := candidates[recipientID]
		if _, err := st.GetNotificationForEvent(ctx, recipientID, post.ID, candidate.kind); err == nil {
			continue
		} else if !errors.Is(err, store.ErrNotFound) {
			return err
		}
		payload, err := json.Marshal(candidate.payload)
		if err != nil {
			return err
		}
		topicID := topic.ID
		postID := post.ID
		actor := actorID
		if _, err := st.CreateNotification(ctx, store.Notification{
			UserID:      recipientID,
			Kind:        candidate.kind,
			ActorUserID: &actor,
			TopicID:     &topicID,
			PostID:      &postID,
			Payload:     string(payload),
			CreatedAt:   at,
		}); err != nil {
			return err
		}
	}
	return nil
}

func createModerationNotification(ctx context.Context, st store.Store, recipientID, actorID string, topicID int64, postID *int64, action, message string, at time.Time) error {
	if recipientID == "" || recipientID == actorID {
		return nil
	}
	payload, err := json.Marshal(map[string]any{"action": action, "message": message})
	if err != nil {
		return err
	}
	actor := actorID
	topic := topicID
	_, err = st.CreateNotification(ctx, store.Notification{
		UserID:      recipientID,
		Kind:        store.NotificationKindModerate,
		ActorUserID: &actor,
		TopicID:     &topic,
		PostID:      postID,
		Payload:     string(payload),
		CreatedAt:   at,
	})
	return err
}

// CreatePrivateMessageNotification inserts a PM notification inside an
// existing transaction, honoring the recipient's notify_pm preference. It is
// called by the private-message service when a message is created.
func CreatePrivateMessageNotification(ctx context.Context, st store.Store, recipientUserID, actorUserID string, conversationID int64, payload map[string]any, at time.Time) error {
	if recipientUserID == "" || recipientUserID == actorUserID {
		return nil
	}
	if conversationID <= 0 {
		return &ValidationError{Field: "conversation_id", Message: "A private message notification requires a conversation."}
	}
	allow, err := notificationPreference(ctx, st, recipientUserID, func(settings store.UserSettings) bool {
		return settings.NotifyPM
	})
	if err != nil {
		return err
	}
	if !allow {
		return nil
	}
	if payload == nil {
		payload = map[string]any{}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	var actor *string
	if actorUserID != "" {
		a := actorUserID
		actor = &a
	}
	conversation := conversationID
	_, err = st.CreateNotification(ctx, store.Notification{
		UserID:         recipientUserID,
		Kind:           store.NotificationKindPM,
		ActorUserID:    actor,
		ConversationID: &conversation,
		Payload:        string(encoded),
		CreatedAt:      at,
	})
	return err
}

// NotifyPrivateMessage creates a PM notification in its own transaction.
func (s *Service) NotifyPrivateMessage(ctx context.Context, recipientUserID, actorUserID string, conversationID int64, payload map[string]any) error {
	now := time.Now().UTC()
	return s.store.WithTx(ctx, func(tx store.Store) error {
		return CreatePrivateMessageNotification(ctx, tx, recipientUserID, actorUserID, conversationID, payload, now)
	})
}
