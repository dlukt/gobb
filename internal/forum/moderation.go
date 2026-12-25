package forum

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// Moderation audit action names recorded for moderator actions.
	ActionTopicPin     = "topic.pin"
	ActionTopicUnpin   = "topic.unpin"
	ActionTopicLock    = "topic.lock"
	ActionTopicUnlock  = "topic.unlock"
	ActionTopicMove    = "topic.move"
	ActionTopicDelete  = "topic.delete"
	ActionTopicRestore = "topic.restore"
	ActionTopicSplit   = "topic.split"
	ActionTopicMerge   = "topic.merge"
	ActionPostRestore  = "post.restore"

	maxModerationAttempts = 5
)

// TopicModerationResult is the updated topic and forum state after a topic
// moderation action such as delete or restore.
type TopicModerationResult struct {
	Topic store.Topic
	Forum store.Forum
}

// MoveTopicResult is the relocated topic together with its old and new forums.
type MoveTopicResult struct {
	Topic            store.Topic
	SourceForum      store.Forum
	DestinationForum store.Forum
}

// SplitTopicResult describes a topic split, including the new topic and its
// renumbered posts.
type SplitTopicResult struct {
	SourceTopic      store.Topic
	NewTopic         store.Topic
	SourceForum      store.Forum
	DestinationForum store.Forum
	MovedPosts       []store.Post
}

// MergeTopicResult describes a topic merge and the resulting target topic.
type MergeTopicResult struct {
	SourceTopic store.Topic
	TargetTopic store.Topic
	SourceForum store.Forum
	TargetForum store.Forum
	MovedPosts  int64
	TotalPosts  int64
}

// PostModerationResult is the updated post/topic/forum state after moderating
// a single post. TopicDeleted and TopicRestored expose first-post side effects.
type PostModerationResult struct {
	Post          store.Post
	Topic         store.Topic
	Forum         store.Forum
	TopicDeleted  bool
	TopicRestored bool
}

type topicFlag int

const (
	flagPinned topicFlag = iota
	flagLocked
)

func liveAuthorPostIDs(posts []store.Post) map[string]int64 {
	ids := make(map[string]int64)
	for _, post := range posts {
		if post.DeletedAt != nil || post.AuthorUserID == "" {
			continue
		}
		if _, ok := ids[post.AuthorUserID]; !ok {
			ids[post.AuthorUserID] = post.ID
		}
	}
	return ids
}

func (s *Service) withModerationTx(ctx context.Context, retryUnique bool, fn func(tx store.Store) error) error {
	var lastErr error
	for attempt := 0; attempt < maxModerationAttempts; attempt++ {
		lastErr = s.store.WithTx(ctx, fn)
		if lastErr == nil {
			return nil
		}
		if errors.Is(lastErr, errForumStructureChanged) {
			continue
		}
		if retryUnique && isUniqueViolation(lastErr) {
			continue
		}
		return lastErr
	}
	return lastErr
}

func insertModerationAuditEntry(ctx context.Context, st store.Store, actorID, action, targetType string, targetID, forumID int64, metadata map[string]any) error {
	if metadata == nil {
		metadata = map[string]any{}
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("encode moderation audit metadata: %w", err)
	}
	forum := forumID
	if _, err := st.InsertAudit(ctx, store.AuditEntry{
		ActorUserID: actorID,
		Action:      action,
		TargetType:  targetType,
		TargetID:    strconv.FormatInt(targetID, 10),
		ForumID:     &forum,
		Metadata:    string(encoded),
		CreatedAt:   time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("record moderation audit entry: %w", err)
	}
	return nil
}

func requireModeration(ctx context.Context, st store.Store, viewer *auth.Viewer, forums ...store.Forum) (*auth.Viewer, error) {
	effective, err := revalidateViewer(ctx, st, viewer)
	if err != nil {
		return nil, err
	}
	authorizer := NewAuthorizer(st)
	seen := make(map[int64]bool, len(forums))
	for _, forum := range forums {
		if seen[forum.ID] {
			continue
		}
		seen[forum.ID] = true
		permissions, err := authorizer.forumPermissions(ctx, effective, forum)
		if err != nil {
			return nil, err
		}
		if !permissions.Has(PermissionView) || !permissions.Has(PermissionModerate) {
			return nil, ErrForbidden
		}
	}
	return effective, nil
}

func lockCategoriesShare(ctx context.Context, st store.Store, ids ...int64) (map[int64]store.Category, error) {
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		unique = append(unique, id)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })
	categories := make(map[int64]store.Category, len(unique))
	for _, id := range unique {
		category, err := st.GetCategoryByID(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, store.ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		categories[id] = category
	}
	return categories, nil
}

func lockForumsSorted(ctx context.Context, st store.Store, forums ...store.Forum) (map[int64]store.Forum, error) {
	unique := make([]int64, 0, len(forums))
	seen := make(map[int64]bool, len(forums))
	for _, forum := range forums {
		if forum.ID <= 0 || seen[forum.ID] {
			continue
		}
		seen[forum.ID] = true
		unique = append(unique, forum.ID)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i] < unique[j] })
	locked := make(map[int64]store.Forum, len(unique))
	for _, id := range unique {
		forum, err := st.LockForumByID(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, errForumStructureChanged
		}
		if err != nil {
			return nil, err
		}
		locked[id] = forum
	}
	return locked, nil
}

// lockModerationTopic locks a topic (including soft-deleted ones, excluding
// merged redirects) and its forum using the shared lock order category share
// lock -> topic -> forum.
func lockModerationTopic(ctx context.Context, st store.Store, topicID int64) (store.Topic, store.Forum, error) {
	initialTopic, err := st.GetTopicByID(ctx, topicID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, store.Forum{}, err
	}
	if initialTopic.MergedIntoTopicID != nil {
		return store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	initialForum, err := st.GetForumByID(ctx, initialTopic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, store.Forum{}, err
	}
	category, err := st.GetCategoryByID(ctx, initialForum.CategoryID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, store.Forum{}, err
	}
	topic, err := st.LockTopicByID(ctx, topicID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, store.Forum{}, err
	}
	if topic.MergedIntoTopicID != nil {
		return store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if topic.ForumID != initialForum.ID {
		return store.Topic{}, store.Forum{}, errForumStructureChanged
	}
	forum, err := st.LockForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Topic{}, store.Forum{}, err
	}
	if forum.CategoryID != category.ID {
		return store.Topic{}, store.Forum{}, errForumStructureChanged
	}
	return topic, forum, nil
}

func lockModerationPost(ctx context.Context, st store.Store, postID int64) (store.Post, store.Topic, store.Forum, error) {
	initialPost, err := st.GetPostByID(ctx, postID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, store.Topic{}, store.Forum{}, err
	}
	initialForum, err := st.GetForumByID(ctx, initialPost.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, store.Topic{}, store.Forum{}, err
	}
	category, err := st.GetCategoryByID(ctx, initialForum.CategoryID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, store.Topic{}, store.Forum{}, err
	}
	topic, err := st.LockTopicByID(ctx, initialPost.TopicID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, store.Topic{}, store.Forum{}, err
	}
	if topic.MergedIntoTopicID != nil {
		return store.Post{}, store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if topic.ForumID != initialForum.ID {
		return store.Post{}, store.Topic{}, store.Forum{}, errForumStructureChanged
	}
	forum, err := st.LockForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, store.Topic{}, store.Forum{}, err
	}
	if forum.CategoryID != category.ID {
		return store.Post{}, store.Topic{}, store.Forum{}, errForumStructureChanged
	}
	post, err := st.LockPostByID(ctx, postID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.Topic{}, store.Forum{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, store.Topic{}, store.Forum{}, err
	}
	if post.TopicID != topic.ID || post.ForumID != forum.ID {
		return store.Post{}, store.Topic{}, store.Forum{}, errForumStructureChanged
	}
	return post, topic, forum, nil
}

// SetTopicPinned pins or unpins a live topic and records an audit entry.
func (s *Service) SetTopicPinned(ctx context.Context, viewer *auth.Viewer, topicID int64, pinned bool) (store.Topic, error) {
	return s.setTopicFlag(ctx, viewer, topicID, flagPinned, &pinned)
}

// ToggleTopicPinned flips a live topic's pinned state and records an audit entry.
func (s *Service) ToggleTopicPinned(ctx context.Context, viewer *auth.Viewer, topicID int64) (store.Topic, error) {
	return s.setTopicFlag(ctx, viewer, topicID, flagPinned, nil)
}

// SetTopicLocked locks or unlocks a live topic and records an audit entry.
func (s *Service) SetTopicLocked(ctx context.Context, viewer *auth.Viewer, topicID int64, locked bool) (store.Topic, error) {
	return s.setTopicFlag(ctx, viewer, topicID, flagLocked, &locked)
}

// ToggleTopicLocked flips a live topic's locked state and records an audit entry.
func (s *Service) ToggleTopicLocked(ctx context.Context, viewer *auth.Viewer, topicID int64) (store.Topic, error) {
	return s.setTopicFlag(ctx, viewer, topicID, flagLocked, nil)
}

func (s *Service) setTopicFlag(ctx context.Context, viewer *auth.Viewer, topicID int64, kind topicFlag, desired *bool) (store.Topic, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return store.Topic{}, ErrForbidden
	}
	var result store.Topic
	err := s.withModerationTx(ctx, false, func(tx store.Store) error {
		result = store.Topic{}
		topic, forum, err := lockModerationTopic(ctx, tx, topicID)
		if err != nil {
			return err
		}
		if topic.DeletedAt != nil {
			return store.ErrNotFound
		}
		effective, err := requireModeration(ctx, tx, viewer, forum)
		if err != nil {
			return err
		}
		actorID := string(effective.User.ID)
		current := topic.IsPinned
		if kind == flagLocked {
			current = topic.IsLocked
		}
		target := current
		if desired != nil {
			target = *desired
		} else {
			target = !current
		}
		if target == current {
			result = topic
			return nil
		}
		now := time.Now().UTC()
		var (
			updated store.Topic
			action  string
		)
		if kind == flagPinned {
			var at *time.Time
			if target {
				t := now
				at = &t
				action = ActionTopicPin
			} else {
				action = ActionTopicUnpin
			}
			updated, err = tx.SetTopicPinned(ctx, topic.ID, target, at, now)
		} else {
			var at *time.Time
			if target {
				t := now
				at = &t
				action = ActionTopicLock
			} else {
				action = ActionTopicUnlock
			}
			updated, err = tx.SetTopicLocked(ctx, topic.ID, target, at, now)
		}
		if err != nil {
			return err
		}
		metadata := map[string]any{"pinned": target}
		if kind == flagLocked {
			metadata = map[string]any{"locked": target}
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, action, "topic", topic.ID, forum.ID, metadata); err != nil {
			return err
		}
		result = updated
		return nil
	})
	if err != nil {
		return store.Topic{}, err
	}
	return result, nil
}

// MoveTopic relocates a live topic to another forum, updating every post's
// denormalized forum ID, forum counters/pointers, slug uniqueness, and audit log.
func (s *Service) MoveTopic(ctx context.Context, viewer *auth.Viewer, topicID, destinationForumID int64) (MoveTopicResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return MoveTopicResult{}, ErrForbidden
	}
	if destinationForumID <= 0 {
		return MoveTopicResult{}, &ValidationError{Field: "forum_id", Message: "Choose a destination forum."}
	}
	var result MoveTopicResult
	err := s.withModerationTx(ctx, true, func(tx store.Store) error {
		result = MoveTopicResult{}
		initialTopic, err := tx.GetTopicByID(ctx, topicID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if initialTopic.DeletedAt != nil || initialTopic.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		initialSource, err := tx.GetForumByID(ctx, initialTopic.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		initialDest, err := tx.GetForumByID(ctx, destinationForumID)
		if errors.Is(err, store.ErrNotFound) {
			return &ValidationError{Field: "forum_id", Message: "Choose an existing forum."}
		}
		if err != nil {
			return err
		}
		categories, err := lockCategoriesShare(ctx, tx, initialSource.CategoryID, initialDest.CategoryID)
		if err != nil {
			return err
		}
		topic, err := tx.LockTopicByID(ctx, topicID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		if topic.ForumID != initialSource.ID {
			return errForumStructureChanged
		}
		forums, err := lockForumsSorted(ctx, tx, initialSource, initialDest)
		if err != nil {
			return err
		}
		sourceForum := forums[initialSource.ID]
		destForum := forums[initialDest.ID]
		if sourceForum.CategoryID != categories[initialSource.CategoryID].ID ||
			destForum.CategoryID != categories[initialDest.CategoryID].ID {
			return errForumStructureChanged
		}
		effective, err := requireModeration(ctx, tx, viewer, sourceForum, destForum)
		if err != nil {
			return err
		}
		if destForum.ID == sourceForum.ID {
			return &ValidationError{Field: "forum_id", Message: "Topic is already in that forum."}
		}
		if destForum.IsArchived {
			return ErrForumArchived
		}
		actorID := string(effective.User.ID)
		slug, err := uniqueSlugForForum(ctx, tx, destForum.ID, topic.Slug, 0)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		updated, err := tx.MoveTopic(ctx, topic.ID, destForum.ID, slug, sourceForum.ID, now)
		if err != nil {
			return err
		}
		if err := tx.UpdatePostsForumByTopic(ctx, topic.ID, destForum.ID); err != nil {
			return err
		}
		if err := tx.UpdatePostSearchForumByTopic(ctx, topic.ID, destForum.ID); err != nil {
			return err
		}
		sourceUpdated, err := RecountForum(ctx, tx, sourceForum.ID, now)
		if err != nil {
			return err
		}
		destUpdated, err := RecountForum(ctx, tx, destForum.ID, now)
		if err != nil {
			return err
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, ActionTopicMove, "topic", topic.ID, sourceForum.ID, map[string]any{
			"old_forum_id": sourceForum.ID,
			"new_forum_id": destForum.ID,
			"old_slug":     topic.Slug,
			"new_slug":     slug,
		}); err != nil {
			return err
		}
		if err := createModerationNotification(ctx, tx, topic.AuthorUserID, actorID, topic.ID, nil, "topic_moved", fmt.Sprintf("Your topic was moved to %s.", destForum.Title), now); err != nil {
			return err
		}
		result = MoveTopicResult{
			Topic:            updated,
			SourceForum:      sourceUpdated,
			DestinationForum: destUpdated,
		}
		return nil
	})
	if err != nil {
		return MoveTopicResult{}, err
	}
	return result, nil
}

// DeleteTopic soft-deletes a live topic and its first post while keeping
// non-deleted replies for restore, recomputing counters and recording audit.
func (s *Service) DeleteTopic(ctx context.Context, viewer *auth.Viewer, topicID int64) (TopicModerationResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return TopicModerationResult{}, ErrForbidden
	}
	var result TopicModerationResult
	err := s.withModerationTx(ctx, false, func(tx store.Store) error {
		result = TopicModerationResult{}
		topic, forum, err := lockModerationTopic(ctx, tx, topicID)
		if err != nil {
			return err
		}
		if topic.DeletedAt != nil {
			return store.ErrNotFound
		}
		effective, err := requireModeration(ctx, tx, viewer, forum)
		if err != nil {
			return err
		}
		actorID := string(effective.User.ID)
		now := time.Now().UTC()
		first, err := tx.GetFirstPostByTopic(ctx, topic.ID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.LockPostByID(ctx, first.ID); err != nil {
			return err
		}
		counts, err := tx.ListTopicPostAuthorCounts(ctx, topic.ID)
		if err != nil {
			return err
		}
		allPosts, err := tx.ListAllPostsByTopic(ctx, topic.ID)
		if err != nil {
			return err
		}
		authorPostIDs := liveAuthorPostIDs(allPosts)
		if _, err := tx.SoftDeletePost(ctx, first.ID, actorID, now); err != nil && !errors.Is(err, store.ErrNotFound) {
			return err
		}
		if err := tx.DeletePostSearch(ctx, first.ID); err != nil {
			return err
		}
		if _, err := tx.SoftDeleteTopic(ctx, topic.ID, actorID, now); err != nil {
			return err
		}
		postDeltas := make(map[string]int64)
		topicDeltas := make(map[string]int64)
		for _, count := range counts {
			if count.AuthorUserID != "" && count.PostCount != 0 {
				postDeltas[count.AuthorUserID] -= count.PostCount
			}
		}
		if topic.AuthorUserID != "" {
			topicDeltas[topic.AuthorUserID]--
		}
		if err := applyUserCountDeltas(ctx, tx, postDeltas, topicDeltas, now); err != nil {
			return err
		}
		updatedTopic, err := RecountTopic(ctx, tx, topic.ID, now)
		if err != nil {
			return err
		}
		updatedForum, err := RecountForum(ctx, tx, forum.ID, now)
		if err != nil {
			return err
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, ActionTopicDelete, "topic", topic.ID, forum.ID, map[string]any{
			"title": topic.Title,
			"slug":  topic.Slug,
		}); err != nil {
			return err
		}
		notified := make(map[string]bool)
		for _, count := range counts {
			if count.AuthorUserID == "" || notified[count.AuthorUserID] {
				continue
			}
			notified[count.AuthorUserID] = true
			message := "Your post was removed by a moderator."
			action := "post_deleted"
			if count.AuthorUserID == topic.AuthorUserID {
				message = "Your topic was removed by a moderator."
				action = "topic_deleted"
			}
			postID := first.ID
			if id, ok := authorPostIDs[count.AuthorUserID]; ok {
				postID = id
			}
			id := postID
			if err := createModerationNotification(ctx, tx, count.AuthorUserID, actorID, topic.ID, &id, action, message, now); err != nil {
				return err
			}
		}
		if topic.AuthorUserID != "" && !notified[topic.AuthorUserID] {
			id := first.ID
			if err := createModerationNotification(ctx, tx, topic.AuthorUserID, actorID, topic.ID, &id, "topic_deleted", "Your topic was removed by a moderator.", now); err != nil {
				return err
			}
		}
		result = TopicModerationResult{Topic: updatedTopic, Forum: updatedForum}
		return nil
	})
	if err != nil {
		return TopicModerationResult{}, err
	}
	return result, nil
}

// RestoreTopic restores a soft-deleted topic and its first post, recomputing
// counters and recording an audit entry.
func (s *Service) RestoreTopic(ctx context.Context, viewer *auth.Viewer, topicID int64) (TopicModerationResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return TopicModerationResult{}, ErrForbidden
	}
	var result TopicModerationResult
	err := s.withModerationTx(ctx, false, func(tx store.Store) error {
		result = TopicModerationResult{}
		topic, forum, err := lockModerationTopic(ctx, tx, topicID)
		if err != nil {
			return err
		}
		if topic.DeletedAt == nil {
			return store.ErrNotFound
		}
		effective, err := requireModeration(ctx, tx, viewer, forum)
		if err != nil {
			return err
		}
		actorID := string(effective.User.ID)
		now := time.Now().UTC()
		first, err := tx.GetFirstPostByTopic(ctx, topic.ID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		first, err = tx.LockPostByID(ctx, first.ID)
		if err != nil {
			return err
		}
		restoredFirst := first
		if first.DeletedAt != nil {
			restoredFirst, err = tx.RestorePost(ctx, first.ID, now)
			if err != nil {
				return err
			}
		}
		restored, err := tx.RestoreTopic(ctx, topic.ID, now)
		if err != nil {
			return err
		}
		if err := syncPostSearch(ctx, tx, restoredFirst, restored.Title); err != nil {
			return err
		}
		counts, err := tx.ListTopicPostAuthorCounts(ctx, topic.ID)
		if err != nil {
			return err
		}
		postDeltas := make(map[string]int64)
		topicDeltas := make(map[string]int64)
		for _, count := range counts {
			if count.AuthorUserID != "" && count.PostCount != 0 {
				postDeltas[count.AuthorUserID] += count.PostCount
			}
		}
		if topic.AuthorUserID != "" {
			topicDeltas[topic.AuthorUserID]++
		}
		if err := applyUserCountDeltas(ctx, tx, postDeltas, topicDeltas, now); err != nil {
			return err
		}
		updatedTopic, err := RecountTopic(ctx, tx, topic.ID, now)
		if err != nil {
			return err
		}
		updatedForum, err := RecountForum(ctx, tx, forum.ID, now)
		if err != nil {
			return err
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, ActionTopicRestore, "topic", topic.ID, forum.ID, map[string]any{
			"title": topic.Title,
			"slug":  restored.Slug,
		}); err != nil {
			return err
		}
		allPosts, err := tx.ListAllPostsByTopic(ctx, topic.ID)
		if err != nil {
			return err
		}
		authorPostIDs := liveAuthorPostIDs(allPosts)
		notified := make(map[string]bool)
		for _, count := range counts {
			if count.AuthorUserID == "" || notified[count.AuthorUserID] {
				continue
			}
			notified[count.AuthorUserID] = true
			message := "Your post was restored by a moderator."
			action := "post_restored"
			if count.AuthorUserID == topic.AuthorUserID {
				message = "Your topic was restored by a moderator."
				action = "topic_restored"
			}
			postID := first.ID
			if id, ok := authorPostIDs[count.AuthorUserID]; ok {
				postID = id
			}
			id := postID
			if err := createModerationNotification(ctx, tx, count.AuthorUserID, actorID, topic.ID, &id, action, message, now); err != nil {
				return err
			}
		}
		if topic.AuthorUserID != "" && !notified[topic.AuthorUserID] {
			id := first.ID
			if err := createModerationNotification(ctx, tx, topic.AuthorUserID, actorID, topic.ID, &id, "topic_restored", "Your topic was restored by a moderator.", now); err != nil {
				return err
			}
		}
		result = TopicModerationResult{Topic: updatedTopic, Forum: updatedForum}
		return nil
	})
	if err != nil {
		return TopicModerationResult{}, err
	}
	return result, nil
}

// ModerateDeletePost soft-deletes a live post (or its topic when it is the
// first post) as a moderator, updating counters and recording an audit entry.
func (s *Service) ModerateDeletePost(ctx context.Context, viewer *auth.Viewer, postID int64) (PostModerationResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return PostModerationResult{}, ErrForbidden
	}
	var result PostModerationResult
	err := s.withModerationTx(ctx, false, func(tx store.Store) error {
		result = PostModerationResult{}
		post, topic, forum, err := lockModerationPost(ctx, tx, postID)
		if err != nil {
			return err
		}
		if topic.DeletedAt != nil || post.DeletedAt != nil {
			return store.ErrNotFound
		}
		effective, err := requireModeration(ctx, tx, viewer, forum)
		if err != nil {
			return err
		}
		actorID := string(effective.User.ID)
		now := time.Now().UTC()
		if post.PostNumber == 1 {
			counts, err := tx.ListTopicPostAuthorCounts(ctx, topic.ID)
			if err != nil {
				return err
			}
			allPosts, err := tx.ListAllPostsByTopic(ctx, topic.ID)
			if err != nil {
				return err
			}
			authorPostIDs := liveAuthorPostIDs(allPosts)
			deletedPost, err := tx.SoftDeletePost(ctx, post.ID, actorID, now)
			if err != nil {
				return err
			}
			if err := syncPostSearch(ctx, tx, deletedPost, topic.Title); err != nil {
				return err
			}
			if _, err := tx.SoftDeleteTopic(ctx, topic.ID, actorID, now); err != nil {
				return err
			}
			postDeltas := make(map[string]int64)
			topicDeltas := make(map[string]int64)
			for _, count := range counts {
				if count.AuthorUserID != "" && count.PostCount != 0 {
					postDeltas[count.AuthorUserID] -= count.PostCount
				}
			}
			if topic.AuthorUserID != "" {
				topicDeltas[topic.AuthorUserID]--
			}
			if err := applyUserCountDeltas(ctx, tx, postDeltas, topicDeltas, now); err != nil {
				return err
			}
			updatedTopic, err := RecountTopic(ctx, tx, topic.ID, now)
			if err != nil {
				return err
			}
			updatedForum, err := RecountForum(ctx, tx, forum.ID, now)
			if err != nil {
				return err
			}
			if err := insertModerationAuditEntry(ctx, tx, actorID, ActionModerateDeletePost, "post", post.ID, forum.ID, map[string]any{
				"topic_id":      topic.ID,
				"topic_deleted": true,
			}); err != nil {
				return err
			}
			notified := make(map[string]bool)
			for _, count := range counts {
				if count.AuthorUserID == "" || notified[count.AuthorUserID] {
					continue
				}
				notified[count.AuthorUserID] = true
				message := "Your post was removed by a moderator."
				action := "post_deleted"
				if count.AuthorUserID == topic.AuthorUserID {
					message = "Your topic was removed by a moderator."
					action = "topic_deleted"
				}
				postID := post.ID
				if id, ok := authorPostIDs[count.AuthorUserID]; ok {
					postID = id
				}
				id := postID
				if err := createModerationNotification(ctx, tx, count.AuthorUserID, actorID, topic.ID, &id, action, message, now); err != nil {
					return err
				}
			}
			if topic.AuthorUserID != "" && !notified[topic.AuthorUserID] {
				id := post.ID
				if err := createModerationNotification(ctx, tx, topic.AuthorUserID, actorID, topic.ID, &id, "topic_deleted", "Your topic was removed by a moderator.", now); err != nil {
					return err
				}
			}
			result = PostModerationResult{
				Post:         deletedPost,
				Topic:        updatedTopic,
				Forum:        updatedForum,
				TopicDeleted: true,
			}
			return nil
		}
		deletedPost, err := tx.SoftDeletePost(ctx, post.ID, actorID, now)
		if err != nil {
			return err
		}
		if err := syncPostSearch(ctx, tx, deletedPost, topic.Title); err != nil {
			return err
		}
		if err := applyUserCountDeltas(ctx, tx, map[string]int64{post.AuthorUserID: -1}, nil, now); err != nil {
			return err
		}
		updatedTopic, err := RecountTopic(ctx, tx, topic.ID, now)
		if err != nil {
			return err
		}
		updatedForum, err := RecountForum(ctx, tx, forum.ID, now)
		if err != nil {
			return err
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, ActionModerateDeletePost, "post", post.ID, forum.ID, map[string]any{
			"topic_id":      topic.ID,
			"topic_deleted": false,
		}); err != nil {
			return err
		}
		postID := post.ID
		if err := createModerationNotification(ctx, tx, post.AuthorUserID, actorID, topic.ID, &postID, "post_deleted", "Your post was removed by a moderator.", now); err != nil {
			return err
		}
		result = PostModerationResult{
			Post:  deletedPost,
			Topic: updatedTopic,
			Forum: updatedForum,
		}
		return nil
	})
	if err != nil {
		return PostModerationResult{}, err
	}
	return result, nil
}

// ModerateRestorePost restores a soft-deleted post and updates counters/audit.
// Restoring a deleted topic's first post also restores the topic.
func (s *Service) ModerateRestorePost(ctx context.Context, viewer *auth.Viewer, postID int64) (PostModerationResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return PostModerationResult{}, ErrForbidden
	}
	var result PostModerationResult
	err := s.withModerationTx(ctx, false, func(tx store.Store) error {
		result = PostModerationResult{}
		post, topic, forum, err := lockModerationPost(ctx, tx, postID)
		if err != nil {
			return err
		}
		if post.DeletedAt == nil {
			return store.ErrNotFound
		}
		effective, err := requireModeration(ctx, tx, viewer, forum)
		if err != nil {
			return err
		}
		actorID := string(effective.User.ID)
		now := time.Now().UTC()
		topicDeleted := topic.DeletedAt != nil
		topicRestored := false
		restoredPost, err := tx.RestorePost(ctx, post.ID, now)
		if err != nil {
			return err
		}
		if err := syncPostSearch(ctx, tx, restoredPost, topic.Title); err != nil {
			return err
		}
		if post.PostNumber == 1 && topicDeleted {
			if _, err := tx.RestoreTopic(ctx, topic.ID, now); err != nil {
				return err
			}
			topicRestored = true
			counts, err := tx.ListTopicPostAuthorCounts(ctx, topic.ID)
			if err != nil {
				return err
			}
			postDeltas := make(map[string]int64)
			for _, count := range counts {
				if count.AuthorUserID != "" && count.PostCount != 0 {
					postDeltas[count.AuthorUserID] += count.PostCount
				}
			}
			topicDeltas := map[string]int64{topic.AuthorUserID: 1}
			if err := applyUserCountDeltas(ctx, tx, postDeltas, topicDeltas, now); err != nil {
				return err
			}
		} else if !topicDeleted {
			if err := applyUserCountDeltas(ctx, tx, map[string]int64{restoredPost.AuthorUserID: 1}, nil, now); err != nil {
				return err
			}
		}
		updatedTopic, err := RecountTopic(ctx, tx, topic.ID, now)
		if err != nil {
			return err
		}
		updatedForum, err := RecountForum(ctx, tx, forum.ID, now)
		if err != nil {
			return err
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, ActionPostRestore, "post", post.ID, forum.ID, map[string]any{
			"topic_id":       topic.ID,
			"topic_deleted":  topicDeleted,
			"topic_restored": topicRestored,
		}); err != nil {
			return err
		}
		if topicRestored {
			restoredCounts, err := tx.ListTopicPostAuthorCounts(ctx, topic.ID)
			if err != nil {
				return err
			}
			allPosts, err := tx.ListAllPostsByTopic(ctx, topic.ID)
			if err != nil {
				return err
			}
			authorPostIDs := liveAuthorPostIDs(allPosts)
			notified := make(map[string]bool)
			for _, count := range restoredCounts {
				if count.AuthorUserID == "" || notified[count.AuthorUserID] {
					continue
				}
				notified[count.AuthorUserID] = true
				message := "Your post was restored by a moderator."
				action := "post_restored"
				if count.AuthorUserID == topic.AuthorUserID {
					message = "Your topic was restored by a moderator."
					action = "topic_restored"
				}
				postID := post.ID
				if id, ok := authorPostIDs[count.AuthorUserID]; ok {
					postID = id
				}
				id := postID
				if err := createModerationNotification(ctx, tx, count.AuthorUserID, actorID, topic.ID, &id, action, message, now); err != nil {
					return err
				}
			}
			if topic.AuthorUserID != "" && !notified[topic.AuthorUserID] {
				id := post.ID
				if err := createModerationNotification(ctx, tx, topic.AuthorUserID, actorID, topic.ID, &id, "topic_restored", "Your topic was restored by a moderator.", now); err != nil {
					return err
				}
			}
		} else {
			postID := post.ID
			if err := createModerationNotification(ctx, tx, post.AuthorUserID, actorID, topic.ID, &postID, "post_restored", "Your post was restored by a moderator.", now); err != nil {
				return err
			}
		}
		result = PostModerationResult{
			Post:          restoredPost,
			Topic:         updatedTopic,
			Forum:         updatedForum,
			TopicRestored: topicRestored,
		}
		return nil
	})
	if err != nil {
		return PostModerationResult{}, err
	}
	return result, nil
}

// SplitTopic moves selected live replies from topicID into a new topic in
// destinationForumID. The first selected post becomes post #1 and all moved
// posts are renumbered contiguously; the source topic keeps its numbering gaps.
func (s *Service) SplitTopic(ctx context.Context, viewer *auth.Viewer, topicID int64, rawTitle string, destinationForumID int64, rawPostIDs []int64) (SplitTopicResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return SplitTopicResult{}, ErrForbidden
	}
	if destinationForumID <= 0 {
		return SplitTopicResult{}, &ValidationError{Field: "forum_id", Message: "Choose a destination forum."}
	}
	var result SplitTopicResult
	err := s.withModerationTx(ctx, true, func(tx store.Store) error {
		result = SplitTopicResult{}
		initialTopic, err := tx.GetTopicByID(ctx, topicID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if initialTopic.DeletedAt != nil || initialTopic.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		initialSource, err := tx.GetForumByID(ctx, initialTopic.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		initialDest, err := tx.GetForumByID(ctx, destinationForumID)
		if errors.Is(err, store.ErrNotFound) {
			return &ValidationError{Field: "forum_id", Message: "Choose an existing forum."}
		}
		if err != nil {
			return err
		}
		categories, err := lockCategoriesShare(ctx, tx, initialSource.CategoryID, initialDest.CategoryID)
		if err != nil {
			return err
		}
		topic, err := tx.LockTopicByID(ctx, topicID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		if topic.ForumID != initialSource.ID {
			return errForumStructureChanged
		}
		forums, err := lockForumsSorted(ctx, tx, initialSource, initialDest)
		if err != nil {
			return err
		}
		sourceForum := forums[initialSource.ID]
		destForum := forums[initialDest.ID]
		if sourceForum.CategoryID != categories[initialSource.CategoryID].ID ||
			destForum.CategoryID != categories[initialDest.CategoryID].ID {
			return errForumStructureChanged
		}
		effective, err := requireModeration(ctx, tx, viewer, sourceForum, destForum)
		if err != nil {
			return err
		}
		title, err := ValidateTopicTitle(rawTitle)
		if err != nil {
			return err
		}
		postIDs, err := normalizeSplitPostIDs(rawPostIDs)
		if err != nil {
			return err
		}
		if destForum.IsArchived {
			return ErrForumArchived
		}
		actorID := string(effective.User.ID)
		selected := make([]store.Post, 0, len(postIDs))
		for _, id := range postIDs {
			post, err := tx.LockPostByID(ctx, id)
			if errors.Is(err, store.ErrNotFound) {
				return &ValidationError{Field: "posts", Message: "Select live posts from this topic."}
			}
			if err != nil {
				return err
			}
			if post.TopicID != topic.ID || post.ForumID != sourceForum.ID || post.DeletedAt != nil {
				return &ValidationError{Field: "posts", Message: "Select live posts from this topic."}
			}
			if post.PostNumber == 1 {
				return &ValidationError{Field: "posts", Message: "The first post cannot be split into a new topic."}
			}
			selected = append(selected, post)
		}
		sort.Slice(selected, func(i, j int) bool {
			if selected[i].PostNumber != selected[j].PostNumber {
				return selected[i].PostNumber < selected[j].PostNumber
			}
			return selected[i].ID < selected[j].ID
		})
		slug, err := uniqueTopicSlug(ctx, tx, destForum.ID, title)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		newTopic, err := tx.CreateTopic(ctx, store.Topic{
			ForumID:        destForum.ID,
			AuthorUserID:   selected[0].AuthorUserID,
			Title:          title,
			Slug:           slug,
			NextPostNumber: int64(len(selected)) + 1,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
		if err != nil {
			return err
		}
		moved := make([]store.Post, 0, len(selected))
		for i, post := range selected {
			updated, err := tx.UpdatePostPlacement(ctx, post.ID, newTopic.ID, destForum.ID, int64(i+1))
			if err != nil {
				return err
			}
			if err := syncPostSearch(ctx, tx, updated, newTopic.Title); err != nil {
				return err
			}
			moved = append(moved, updated)
		}
		newTopic, err = RecountTopic(ctx, tx, newTopic.ID, now)
		if err != nil {
			return err
		}
		sourceTopic, err := RecountTopic(ctx, tx, topic.ID, now)
		if err != nil {
			return err
		}
		sourceUpdated, err := RecountForum(ctx, tx, sourceForum.ID, now)
		if err != nil {
			return err
		}
		destUpdated := sourceUpdated
		if destForum.ID != sourceForum.ID {
			destUpdated, err = RecountForum(ctx, tx, destForum.ID, now)
			if err != nil {
				return err
			}
		}
		if err := applyUserCountDeltas(ctx, tx, nil, map[string]int64{selected[0].AuthorUserID: 1}, now); err != nil {
			return err
		}
		movedIDs := make([]int64, 0, len(moved))
		for _, post := range moved {
			movedIDs = append(movedIDs, post.ID)
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, ActionTopicSplit, "topic", topic.ID, sourceForum.ID, map[string]any{
			"new_topic_id":         newTopic.ID,
			"title":                title,
			"slug":                 slug,
			"source_forum_id":      sourceForum.ID,
			"destination_forum_id": destForum.ID,
			"post_ids":             movedIDs,
			"moved_count":          len(moved),
		}); err != nil {
			return err
		}
		if err := ensureAutoSubscribe(ctx, tx, newTopic.AuthorUserID, newTopic.ID, now); err != nil {
			return err
		}
		notified := make(map[string]bool)
		for _, movedPost := range moved {
			if movedPost.AuthorUserID == "" || notified[movedPost.AuthorUserID] {
				continue
			}
			notified[movedPost.AuthorUserID] = true
			postID := movedPost.ID
			if err := createModerationNotification(ctx, tx, movedPost.AuthorUserID, actorID, newTopic.ID, &postID, "post_moved", fmt.Sprintf("Your post was moved to a new topic: %s.", title), now); err != nil {
				return err
			}
		}
		result = SplitTopicResult{
			SourceTopic:      sourceTopic,
			NewTopic:         newTopic,
			SourceForum:      sourceUpdated,
			DestinationForum: destUpdated,
			MovedPosts:       moved,
		}
		return nil
	})
	if err != nil {
		return SplitTopicResult{}, err
	}
	return result, nil
}

func normalizeSplitPostIDs(raw []int64) ([]int64, error) {
	if len(raw) == 0 {
		return nil, &ValidationError{Field: "posts", Message: "Select at least one post to split."}
	}
	seen := make(map[int64]bool, len(raw))
	ids := make([]int64, 0, len(raw))
	for _, id := range raw {
		if id <= 0 {
			return nil, &ValidationError{Field: "posts", Message: "Select live posts from this topic."}
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

// MergeTopic appends all posts of sourceTopicID to targetTopicID, renumbering
// both topics' posts contiguously, keeping the source as a redirect, updating
// counters/pointers, and recording an audit entry.
func (s *Service) MergeTopic(ctx context.Context, viewer *auth.Viewer, sourceTopicID, targetTopicID int64) (MergeTopicResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return MergeTopicResult{}, ErrForbidden
	}
	if sourceTopicID <= 0 || targetTopicID <= 0 {
		return MergeTopicResult{}, &ValidationError{Field: "target_topic_id", Message: "Choose a topic to merge into."}
	}
	var result MergeTopicResult
	err := s.withModerationTx(ctx, false, func(tx store.Store) error {
		result = MergeTopicResult{}
		initialSource, err := tx.GetTopicByID(ctx, sourceTopicID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if initialSource.DeletedAt != nil || initialSource.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		initialTarget, err := tx.GetTopicByID(ctx, targetTopicID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if initialTarget.DeletedAt != nil || initialTarget.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		initialSourceForum, err := tx.GetForumByID(ctx, initialSource.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		initialTargetForum, err := tx.GetForumByID(ctx, initialTarget.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		categories, err := lockCategoriesShare(ctx, tx, initialSourceForum.CategoryID, initialTargetForum.CategoryID)
		if err != nil {
			return err
		}
		firstID, secondID := sourceTopicID, targetTopicID
		if secondID < firstID {
			firstID, secondID = secondID, firstID
		}
		if _, err := tx.LockTopicByID(ctx, firstID); err != nil {
			return err
		}
		if _, err := tx.LockTopicByID(ctx, secondID); err != nil {
			return err
		}
		source, err := tx.GetTopicByID(ctx, sourceTopicID)
		if err != nil {
			return err
		}
		target, err := tx.GetTopicByID(ctx, targetTopicID)
		if err != nil {
			return err
		}
		if source.DeletedAt != nil || source.MergedIntoTopicID != nil ||
			target.DeletedAt != nil || target.MergedIntoTopicID != nil {
			return store.ErrNotFound
		}
		if source.ForumID != initialSourceForum.ID || target.ForumID != initialTargetForum.ID {
			return errForumStructureChanged
		}
		forums, err := lockForumsSorted(ctx, tx, initialSourceForum, initialTargetForum)
		if err != nil {
			return err
		}
		sourceForum := forums[initialSourceForum.ID]
		targetForum := forums[initialTargetForum.ID]
		if sourceForum.CategoryID != categories[initialSourceForum.CategoryID].ID ||
			targetForum.CategoryID != categories[initialTargetForum.CategoryID].ID {
			return errForumStructureChanged
		}
		effective, err := requireModeration(ctx, tx, viewer, sourceForum, targetForum)
		if err != nil {
			return err
		}
		if source.ID == target.ID {
			return &ValidationError{Field: "target_topic_id", Message: "Choose a different topic to merge into."}
		}
		if targetForum.IsArchived {
			return ErrForumArchived
		}
		actorID := string(effective.User.ID)
		sourcePosts, err := tx.ListAllPostsByTopic(ctx, source.ID)
		if err != nil {
			return err
		}
		if len(sourcePosts) == 0 {
			return store.ErrNotFound
		}
		targetPosts, err := tx.ListAllPostsByTopic(ctx, target.ID)
		if err != nil {
			return err
		}
		allPosts := make([]store.Post, 0, len(targetPosts)+len(sourcePosts))
		allPosts = append(allPosts, targetPosts...)
		allPosts = append(allPosts, sourcePosts...)
		// Move every row to a unique negative number in the target topic first,
		// then assign contiguous positive numbers. The disjoint temporary range
		// avoids transient unique (topic_id, post_number) collisions regardless
		// of row update order or which topic was created first.
		for i, post := range allPosts {
			if _, err := tx.UpdatePostPlacement(ctx, post.ID, target.ID, targetForum.ID, -int64(i+1)); err != nil {
				return err
			}
		}
		for i, post := range allPosts {
			if _, err := tx.UpdatePostPlacement(ctx, post.ID, target.ID, targetForum.ID, int64(i+1)); err != nil {
				return err
			}
		}
		for _, post := range sourcePosts {
			moved := post
			moved.TopicID = target.ID
			moved.ForumID = targetForum.ID
			if err := syncPostSearch(ctx, tx, moved, target.Title); err != nil {
				return err
			}
		}
		now := time.Now().UTC()
		mergedSource, err := tx.MarkTopicMerged(ctx, source.ID, target.ID, now)
		if err != nil {
			return err
		}
		targetTopic, err := RecountTopic(ctx, tx, target.ID, now)
		if err != nil {
			return err
		}
		targetTopic, err = tx.UpdateTopicNextPostNumber(ctx, target.ID, int64(len(allPosts))+1, now)
		if err != nil {
			return err
		}
		sourceUpdated, err := RecountForum(ctx, tx, sourceForum.ID, now)
		if err != nil {
			return err
		}
		targetUpdated := sourceUpdated
		if targetForum.ID != sourceForum.ID {
			targetUpdated, err = RecountForum(ctx, tx, targetForum.ID, now)
			if err != nil {
				return err
			}
		}
		if err := applyUserCountDeltas(ctx, tx, nil, map[string]int64{source.AuthorUserID: -1}, now); err != nil {
			return err
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, ActionTopicMerge, "topic", source.ID, sourceForum.ID, map[string]any{
			"target_topic_id": target.ID,
			"source_forum_id": sourceForum.ID,
			"target_forum_id": targetForum.ID,
			"moved_posts":     len(sourcePosts),
			"total_posts":     len(allPosts),
			"source_title":    source.Title,
			"target_title":    target.Title,
		}); err != nil {
			return err
		}
		sourceSubscriberIDs, err := tx.ListTopicSubscriberIDs(ctx, source.ID)
		if err != nil {
			return err
		}
		for _, subscriberID := range sourceSubscriberIDs {
			if _, err := tx.EnsureTopicSubscription(ctx, store.TopicSubscription{
				UserID: subscriberID, TopicID: target.ID, NotifyMode: store.NotifyModeInApp, CreatedAt: now,
			}); err != nil {
				return err
			}
			if err := tx.DeleteTopicSubscription(ctx, subscriberID, source.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		bookmarkUserIDs, err := tx.ListBookmarkUserIDs(ctx, source.ID)
		if err != nil {
			return err
		}
		for _, bookmarkUserID := range bookmarkUserIDs {
			if _, err := tx.EnsureBookmark(ctx, store.Bookmark{UserID: bookmarkUserID, TopicID: target.ID, CreatedAt: now}); err != nil {
				return err
			}
			if err := tx.DeleteBookmark(ctx, bookmarkUserID, source.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		if len(sourcePosts) > 0 {
			postID := sourcePosts[0].ID
			if err := createModerationNotification(ctx, tx, source.AuthorUserID, actorID, target.ID, &postID, "topic_merged", fmt.Sprintf("Your topic was merged into %s.", target.Title), now); err != nil {
				return err
			}
		}
		result = MergeTopicResult{
			SourceTopic: mergedSource,
			TargetTopic: targetTopic,
			SourceForum: sourceUpdated,
			TargetForum: targetUpdated,
			MovedPosts:  int64(len(sourcePosts)),
			TotalPosts:  int64(len(allPosts)),
		}
		return nil
	})
	if err != nil {
		return MergeTopicResult{}, err
	}
	return result, nil
}
