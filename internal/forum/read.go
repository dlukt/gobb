package forum

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

// ViewCountDebounceWindow is how long repeated views of the same topic by the
// same viewer (user or guest session) are coalesced into one view count.
const ViewCountDebounceWindow = 15 * time.Minute

const (
	maxViewSeenEntries = 4096
	viewPruneInterval  = time.Minute
)

type viewCall struct {
	done chan struct{}
}

type viewEntry struct {
	last    time.Time
	hasLast bool
	pending *viewCall
}

// MarkTopicRead records that the viewer has read up to the given post in a
// visible topic. Guests are rejected with ErrForbidden; callers handle guest
// views without read-state tracking.
func (s *Service) MarkTopicRead(ctx context.Context, viewer *auth.Viewer, topicID int64, lastReadPostID, lastReadPostNumber *int64, at time.Time) error {
	if !viewer.IsAuthenticated() {
		return ErrForbidden
	}
	at = normalizeReadTime(at)
	userID := string(viewer.User.ID)
	return s.store.WithTx(ctx, func(tx store.Store) error {
		txService := &Service{store: tx, access: NewAuthorizer(tx)}
		if _, err := txService.GetTopic(ctx, viewer, topicID); err != nil {
			return err
		}
		return tx.UpsertTopicRead(ctx, store.TopicRead{
			UserID:             userID,
			TopicID:            topicID,
			LastReadPostID:     copyInt64(lastReadPostID),
			LastReadPostNumber: copyInt64(lastReadPostNumber),
			LastReadAt:         at,
			UpdatedAt:          at,
		})
	})
}

// MarkForumRead records a forum-level read mark through at for a visible
// forum. The effective topic mark is the later of the topic and forum marks.
func (s *Service) MarkForumRead(ctx context.Context, viewer *auth.Viewer, forumID int64, at time.Time) error {
	if !viewer.IsAuthenticated() {
		return ErrForbidden
	}
	at = normalizeReadTime(at)
	userID := string(viewer.User.ID)
	return s.store.WithTx(ctx, func(tx store.Store) error {
		txService := &Service{store: tx, access: NewAuthorizer(tx)}
		if _, err := txService.GetForum(ctx, viewer, forumID); err != nil {
			return err
		}
		return tx.UpsertForumRead(ctx, store.ForumRead{
			UserID:     userID,
			ForumID:    forumID,
			LastReadAt: at,
			UpdatedAt:  at,
		})
	})
}

// MarkAllRead records forum read marks through at for every forum visible to
// the authenticated viewer, in one transaction.
func (s *Service) MarkAllRead(ctx context.Context, viewer *auth.Viewer, at time.Time) error {
	if !viewer.IsAuthenticated() {
		return ErrForbidden
	}
	at = normalizeReadTime(at)
	userID := string(viewer.User.ID)
	return s.store.WithTx(ctx, func(tx store.Store) error {
		txService := &Service{store: tx, access: NewAuthorizer(tx)}
		forums, err := txService.ListForums(ctx, viewer)
		if err != nil {
			return err
		}
		for _, forum := range forums {
			if err := tx.UpsertForumRead(ctx, store.ForumRead{
				UserID:     userID,
				ForumID:    forum.ID,
				LastReadAt: at,
				UpdatedAt:  at,
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// RecordTopicView atomically increments topicID's view count at most once per
// ViewCountDebounceWindow for viewKey (a user ID or guest session key). It
// returns whether this call incremented the count. Concurrent calls for the
// same key wait for an in-flight increment and retry it if it fails.
func (s *Service) RecordTopicView(ctx context.Context, viewKey string, topicID int64, at time.Time) (bool, error) {
	at = normalizeReadTime(at)
	if viewKey == "" {
		viewKey = "anonymous"
	}
	key := strconv.FormatInt(topicID, 10) + "\x00" + viewKey

	for {
		s.viewMu.Lock()
		if s.viewSeen == nil {
			s.viewSeen = make(map[string]*viewEntry)
		}
		entry := s.viewSeen[key]
		if entry != nil && entry.hasLast && at.Sub(entry.last) < ViewCountDebounceWindow {
			s.viewMu.Unlock()
			return false, nil
		}
		if entry != nil && entry.pending != nil {
			call := entry.pending
			s.viewMu.Unlock()
			select {
			case <-call.done:
				continue
			case <-ctx.Done():
				return false, ctx.Err()
			}
		}
		s.pruneViewSeenLocked(at, key)
		entry = s.viewSeen[key]
		if entry == nil && len(s.viewSeen) >= maxViewSeenEntries {
			if !s.evictViewEntryLocked(key) {
				s.viewMu.Unlock()
				return false, nil
			}
		}
		entry = s.viewSeen[key]
		if entry == nil {
			entry = &viewEntry{}
			s.viewSeen[key] = entry
		}
		call := &viewCall{done: make(chan struct{})}
		entry.pending = call
		s.viewMu.Unlock()

		err := s.store.IncrementTopicViewCount(ctx, topicID)

		s.viewMu.Lock()
		entry.pending = nil
		if err == nil {
			if !entry.hasLast || at.After(entry.last) {
				entry.last = at
				entry.hasLast = true
			}
		} else if !entry.hasLast && s.viewSeen[key] == entry {
			delete(s.viewSeen, key)
		}
		close(call.done)
		s.viewMu.Unlock()
		return err == nil, err
	}
}

func (s *Service) pruneViewSeenLocked(at time.Time, keepKey string) {
	if !s.nextViewPrune.IsZero() && at.Before(s.nextViewPrune) {
		return
	}
	for key, entry := range s.viewSeen {
		if key == keepKey || entry.pending != nil {
			continue
		}
		if !entry.hasLast || at.Sub(entry.last) >= ViewCountDebounceWindow {
			delete(s.viewSeen, key)
		}
	}
	s.nextViewPrune = at.Add(viewPruneInterval)
}

func (s *Service) evictViewEntryLocked(keepKey string) bool {
	for key, entry := range s.viewSeen {
		if key == keepKey || entry.pending != nil {
			continue
		}
		delete(s.viewSeen, key)
		return true
	}
	return false
}

func (s *Service) unreadForumIDs(ctx context.Context, viewer *auth.Viewer) (map[int64]struct{}, error) {
	if !viewer.IsAuthenticated() {
		return nil, nil
	}
	ids, err := s.store.ListUnreadForumIDs(ctx, string(viewer.User.ID))
	if err != nil {
		return nil, err
	}
	unread := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		unread[id] = struct{}{}
	}
	return unread, nil
}

func (s *Service) markForumsUnread(ctx context.Context, viewer *auth.Viewer, listings []ForumListing) error {
	unread, err := s.unreadForumIDs(ctx, viewer)
	if err != nil || len(unread) == 0 {
		return err
	}
	for i := range listings {
		if _, ok := unread[listings[i].Forum.ID]; ok {
			listings[i].Unread = true
		}
	}
	return nil
}

func (s *Service) topicUnreadStates(ctx context.Context, viewer *auth.Viewer, forumID int64, topics []store.Topic) (map[int64]bool, error) {
	if !viewer.IsAuthenticated() || len(topics) == 0 {
		return nil, nil
	}
	userID := string(viewer.User.ID)
	reads, err := s.store.ListTopicReadsByUserForForum(ctx, userID, forumID)
	if err != nil {
		return nil, err
	}
	byTopic := make(map[int64]store.TopicRead, len(reads))
	for _, read := range reads {
		byTopic[read.TopicID] = read
	}
	var forumRead *store.ForumRead
	gotForumRead, err := s.store.GetForumRead(ctx, userID, forumID)
	switch {
	case err == nil:
		forumRead = &gotForumRead
	case errors.Is(err, store.ErrNotFound):
	default:
		return nil, err
	}
	states := make(map[int64]bool, len(topics))
	for _, topic := range topics {
		var topicRead *store.TopicRead
		if read, ok := byTopic[topic.ID]; ok {
			topicRead = &read
		}
		states[topic.ID] = topicUnread(topic, topicRead, forumRead)
	}
	return states, nil
}

func topicUnread(topic store.Topic, topicRead *store.TopicRead, forumRead *store.ForumRead) bool {
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
		return false
	}
	var readAt time.Time
	hasRead := false
	if topicRead != nil {
		readAt = topicRead.LastReadAt
		hasRead = true
	}
	if forumRead != nil && (!hasRead || forumRead.LastReadAt.After(readAt)) {
		readAt = forumRead.LastReadAt
		hasRead = true
	}
	if !hasRead {
		return true
	}
	lastActivity := topic.CreatedAt
	if topic.LastPostAt != nil {
		lastActivity = *topic.LastPostAt
	}
	return lastActivity.After(readAt)
}

func normalizeReadTime(at time.Time) time.Time {
	if at.IsZero() {
		return time.Now().UTC()
	}
	return at.UTC()
}

func copyInt64(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
