package forum

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// maxEditReasonRunes bounds the optional edit summary.
	maxEditReasonRunes = 500
	// defaultEditWindowMinutes matches the documented posting setting default.
	defaultEditWindowMinutes int64 = 60

	// maxEditRevisions bounds revision history loaded into the edit form.
	maxEditRevisions int64 = 50

	// ActionModerateEditPost and ActionModerateDeletePost are audit actions
	// recorded when a moderator edits or deletes another user's post.
	ActionModerateEditPost   = "post.edit"
	ActionModerateDeletePost = "post.delete"
)

var (
	// ErrEditWindowExpired indicates an author attempted to edit a post after
	// the configured own-post edit window elapsed.
	ErrEditWindowExpired = errors.New("edit window expired")

	// ErrTopicHasOtherAuthors indicates only a moderator can delete the topic.
	ErrTopicHasOtherAuthors = fmt.Errorf("%w: topic has visible replies from other members", ErrForbidden)
)

// PostEditView is the data needed to render the post edit form.
type PostEditView struct {
	Post              store.Post
	Topic             store.Topic
	Forum             store.Forum
	Attachments       []store.Attachment
	Revisions         []store.PostRevision
	CanModerate       bool
	CanRenameTopic    bool
	EditWindowMinutes int64
}

// PostEditInput describes a post edit and optional changes to its topic and attachments.
type PostEditInput struct {
	Body                 string
	Reason               string
	TopicTitle           *string
	AttachmentIDs        []int64
	RemovedAttachmentIDs []int64
}

// PostEditResult is the updated post and its topic/forum context.
type PostEditResult struct {
	Post  store.Post
	Topic store.Topic
	Forum store.Forum

	// AttachmentCleanupError reports a failure after the edit committed.
	// Removed attachments are inaccessible and their cleanup can be retried.
	AttachmentCleanupError error
}

// PostDeleteResult is the soft-deleted post plus its updated topic/forum
// counters and pointers. TopicDeleted is true when deleting the first post
// also soft-deleted the topic.
type PostDeleteResult struct {
	Post         store.Post
	Topic        store.Topic
	Forum        store.Forum
	TopicDeleted bool
}

// revalidateViewer refreshes the auth-owned role and verification state from
// the store transaction so a change committed while the request waited for
// locks cannot be bypassed with stale viewer claims.
func revalidateViewer(ctx context.Context, st store.Store, viewer *auth.Viewer) (*auth.Viewer, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return nil, ErrForbidden
	}
	state, err := st.GetUserAuthState(ctx, string(viewer.User.ID))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, err
	}
	banned, err := st.HasActiveBan(ctx, store.BanCheck{
		UserID: string(viewer.User.ID),
		Email:  state.Email,
		IP:     viewer.ClientIP,
	}, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if banned {
		return nil, ErrForbidden
	}
	requiresVerification := true
	raw, err := st.GetSetting(ctx, "verification.require_email")
	switch {
	case err == nil:
		parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw))
		if parseErr != nil {
			return nil, fmt.Errorf("invalid verification.require_email setting: %w", parseErr)
		}
		requiresVerification = parsed
	case errors.Is(err, store.ErrNotFound):
	default:
		return nil, err
	}
	if requiresVerification && !state.IsVerified {
		return nil, ErrForbidden
	}
	copiedUser := *viewer.User
	copiedUser.Role = core.Role(state.Role)
	copiedUser.IsVerified = state.IsVerified
	copiedUser.Email = state.Email
	copied := *viewer
	copied.User = &copiedUser
	return &copied, nil
}

// ValidateEditReason trims and validates an optional edit reason.
func ValidateEditReason(raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if reason == "" {
		return "", nil
	}
	if !validUserText(reason) {
		return "", &ValidationError{Field: "edit_reason", Message: "Edit reason contains characters that are not allowed."}
	}
	if strings.ContainsAny(reason, "\r\n") {
		return "", &ValidationError{Field: "edit_reason", Message: "Edit reason must be a single line."}
	}
	if utf8.RuneCountInString(reason) > maxEditReasonRunes {
		return "", &ValidationError{
			Field:   "edit_reason",
			Message: fmt.Sprintf("Edit reason must be at most %d characters.", maxEditReasonRunes),
		}
	}
	return reason, nil
}

// EditWindowMinutes returns the configured own-post edit window in minutes.
// Zero means unlimited.
func (s *Service) EditWindowMinutes(ctx context.Context) (int64, error) {
	return editWindowMinutes(ctx, s.store)
}

// CanEditPost reports whether the viewer may edit the given visible post.
func (s *Service) CanEditPost(ctx context.Context, viewer *auth.Viewer, postID int64) (bool, error) {
	effective, err := revalidateViewer(ctx, s.store, viewer)
	if errors.Is(err, ErrForbidden) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	viewer = effective
	now := time.Now().UTC()
	post, err := s.store.GetPostByID(ctx, postID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if post.DeletedAt != nil {
		return false, nil
	}
	topic, err := s.store.GetTopicByID(ctx, post.TopicID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil || topic.ForumID != post.ForumID {
		return false, nil
	}
	board, err := s.store.GetForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	permissions, err := s.access.forumPermissions(ctx, viewer, board)
	if err != nil {
		return false, err
	}
	if !permissions.Has(PermissionView) {
		return false, nil
	}
	if permissions.Has(PermissionModerate) {
		return true, nil
	}
	if string(viewer.User.ID) != post.AuthorUserID {
		return false, nil
	}
	minutes, err := editWindowMinutes(ctx, s.store)
	if err != nil {
		return false, err
	}
	return withinEditWindow(now, post.CreatedAt, minutes), nil
}

// GetEditablePost returns the post edit form context, or an error when the
// viewer cannot edit the post. Revision history is included only for viewers
// with forum moderation permission.
func (s *Service) GetEditablePost(ctx context.Context, viewer *auth.Viewer, postID int64) (PostEditView, error) {
	effective, err := revalidateViewer(ctx, s.store, viewer)
	if err != nil {
		return PostEditView{}, err
	}
	return loadEditablePost(ctx, s.store, effective, postID, time.Now().UTC(), true)
}

// GetEditablePostForSubmission validates edit access without loading revision
// history, which is only needed when rendering the edit form.
func (s *Service) GetEditablePostForSubmission(ctx context.Context, viewer *auth.Viewer, postID int64) (PostEditView, error) {
	effective, err := revalidateViewer(ctx, s.store, viewer)
	if err != nil {
		return PostEditView{}, err
	}
	return loadEditablePost(ctx, s.store, effective, postID, time.Now().UTC(), false)
}

func loadEditablePost(ctx context.Context, st store.Store, viewer *auth.Viewer, postID int64, now time.Time, includeRevisions bool) (PostEditView, error) {
	post, err := st.GetPostByID(ctx, postID)
	if errors.Is(err, store.ErrNotFound) {
		return PostEditView{}, store.ErrNotFound
	}
	if err != nil {
		return PostEditView{}, err
	}
	if post.DeletedAt != nil {
		return PostEditView{}, store.ErrNotFound
	}
	topic, err := st.GetTopicByID(ctx, post.TopicID)
	if errors.Is(err, store.ErrNotFound) {
		return PostEditView{}, store.ErrNotFound
	}
	if err != nil {
		return PostEditView{}, err
	}
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil ||
		topic.ForumID != post.ForumID || topic.ID != post.TopicID {
		return PostEditView{}, store.ErrNotFound
	}
	board, err := st.GetForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return PostEditView{}, store.ErrNotFound
	}
	if err != nil {
		return PostEditView{}, err
	}
	permissions, err := NewAuthorizer(st).forumPermissions(ctx, viewer, board)
	if err != nil {
		return PostEditView{}, err
	}
	if !permissions.Has(PermissionView) {
		return PostEditView{}, store.ErrNotFound
	}
	isModerator := permissions.Has(PermissionModerate)
	isOwner := viewer.IsAuthenticated() && string(viewer.User.ID) == post.AuthorUserID
	if !isOwner && !isModerator {
		return PostEditView{}, ErrForbidden
	}
	minutes, err := editWindowMinutes(ctx, st)
	if err != nil {
		return PostEditView{}, err
	}
	if !isModerator && !withinEditWindow(now, post.CreatedAt, minutes) {
		return PostEditView{}, ErrEditWindowExpired
	}
	attachments, err := st.ListAttachmentsByPost(ctx, postID)
	if err != nil {
		return PostEditView{}, err
	}
	view := PostEditView{
		Post:              post,
		Topic:             topic,
		Forum:             board,
		Attachments:       attachments,
		CanModerate:       isModerator,
		CanRenameTopic:    canRenameTopic(topic, post, string(viewer.User.ID), isModerator),
		EditWindowMinutes: minutes,
	}
	if isModerator && includeRevisions {
		revisions, err := st.ListRecentPostRevisionsByPost(ctx, postID, maxEditRevisions)
		if err != nil {
			return PostEditView{}, err
		}
		view.Revisions = revisions
	}
	return view, nil
}

func canRenameTopic(topic store.Topic, post store.Post, userID string, isModerator bool) bool {
	return post.PostNumber == 1 && (isModerator || topic.AuthorUserID == userID)
}

// EditPost validates and saves an edit to the viewer's own post (or any post
// for a moderator), snapshotting the previous body as a revision first.
func (s *Service) EditPost(ctx context.Context, viewer *auth.Viewer, postID int64, rawBody, rawReason string, attachmentIDs ...int64) (PostEditResult, error) {
	return s.EditPostWithAttachments(ctx, viewer, postID, rawBody, rawReason, attachmentIDs, nil)
}

// EditPostWithAttachments saves the edit, binding pending uploads and removing
// published attachments in the same transaction.
func (s *Service) EditPostWithAttachments(ctx context.Context, viewer *auth.Viewer, postID int64, rawBody, rawReason string, attachmentIDs, removedIDs []int64) (PostEditResult, error) {
	return s.EditPostWithInput(ctx, viewer, postID, PostEditInput{
		Body: rawBody, Reason: rawReason, AttachmentIDs: attachmentIDs, RemovedAttachmentIDs: removedIDs,
	})
}

// EditPostWithInput saves a post edit and any opening-post title change together.
func (s *Service) EditPostWithInput(ctx context.Context, viewer *auth.Viewer, postID int64, input PostEditInput) (PostEditResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return PostEditResult{}, ErrForbidden
	}
	body, err := ValidatePostBody(input.Body)
	if err != nil {
		return PostEditResult{}, err
	}
	reason, err := ValidateEditReason(input.Reason)
	if err != nil {
		return PostEditResult{}, err
	}
	var title string
	if input.TopicTitle != nil {
		title, err = ValidateTopicTitle(*input.TopicTitle)
		if err != nil {
			return PostEditResult{}, err
		}
	}
	// Mentions added by editing are linked in the rendered body but do not
	// emit new notifications; mention notifications are only created when a
	// post is first published.
	bodyHTML, _, err := s.renderPostMarkdown(ctx, body)
	if err != nil {
		return PostEditResult{}, err
	}
	editorID := string(viewer.User.ID)

	var result PostEditResult
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		result = PostEditResult{}
		var removed []store.Attachment
		lastErr = s.store.WithTx(ctx, func(tx store.Store) error {
			// Lock order: category -> topic -> forum -> post. Holding the
			// category share lock serializes with admin archive/move/hide
			// operations; locking the topic before revalidating ensures a
			// concurrent first-post deletion cannot hide the topic while this edit
			// is still in flight.
			initial, err := tx.GetPostByID(ctx, postID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if initial.DeletedAt != nil {
				return store.ErrNotFound
			}
			probeForum, err := tx.GetForumByID(ctx, initial.ForumID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			category, err := tx.GetCategoryByID(ctx, probeForum.CategoryID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			topic, err := tx.LockTopicByID(ctx, initial.TopicID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if topic.ForumID != initial.ForumID {
				return store.ErrNotFound
			}
			board, err := tx.LockForumByID(ctx, topic.ForumID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if board.CategoryID != category.ID {
				return errForumStructureChanged
			}
			post, err := tx.LockPostByID(ctx, postID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if post.DeletedAt != nil || post.TopicID != topic.ID || post.ForumID != board.ID {
				return store.ErrNotFound
			}
			if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
				return store.ErrNotFound
			}
			effective, err := revalidateViewer(ctx, tx, viewer)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			permissions, err := NewAuthorizer(tx).forumPermissions(ctx, effective, board)
			if err != nil {
				return err
			}
			if !permissions.Has(PermissionView) {
				return store.ErrNotFound
			}
			isModerator := permissions.Has(PermissionModerate)
			isOwner := string(effective.User.ID) == post.AuthorUserID
			if !isOwner && !isModerator {
				return ErrForbidden
			}
			if len(input.AttachmentIDs) > 0 && !permissions.Has(PermissionAttach) {
				return ErrForbidden
			}
			minutes, err := editWindowMinutes(ctx, tx)
			if err != nil {
				return err
			}
			windowOpen := withinEditWindow(now, post.CreatedAt, minutes)
			if !isModerator && !windowOpen {
				return ErrEditWindowExpired
			}
			if input.TopicTitle != nil && !canRenameTopic(topic, post, editorID, isModerator) {
				return ErrForbidden
			}
			renaming := input.TopicTitle != nil && title != topic.Title
			if isModerator && (!isOwner || !windowOpen) {
				metadata := map[string]any{
					"edit_reason":     reason,
					"override_window": !windowOpen,
				}
				if renaming {
					metadata["old_topic_title"] = topic.Title
					metadata["new_topic_title"] = title
				}
				if err := insertModerationAudit(ctx, tx, editorID, ActionModerateEditPost, post.ID, board.ID, metadata); err != nil {
					return err
				}
			}
			if renaming {
				slug := topic.Slug
				if base := slugifyTopicTitle(title); base != slugifyTopicTitle(topic.Title) {
					slug, err = uniqueSlugForForum(ctx, tx, topic.ForumID, base, topic.ID)
					if err != nil {
						return err
					}
				}
				topic, err = tx.RenameTopic(ctx, topic.ID, title, slug, now)
				if err != nil {
					return err
				}
				if err := tx.UpdatePostSearchTitleByTopic(ctx, topic.ID, topic.Title); err != nil {
					return err
				}
			}
			if _, err := tx.InsertPostRevision(ctx, store.PostRevision{
				PostID:       post.ID,
				EditorUserID: editorID,
				BodyMD:       post.BodyMD,
				EditReason:   reason,
				CreatedAt:    now,
			}); err != nil {
				return err
			}
			updated, err := tx.UpdatePostEdit(ctx, post.ID, body, bodyHTML, now, now)
			if err != nil {
				return err
			}
			if err := syncPostSearch(ctx, tx, updated, topic.Title); err != nil {
				return err
			}
			if len(input.RemovedAttachmentIDs) > 0 {
				removed, err = markPublishedAttachmentsRemoved(ctx, tx, post.ID, input.RemovedAttachmentIDs, now)
				if err != nil {
					return err
				}
			}
			if len(input.AttachmentIDs) > 0 {
				maxAttachments, err := positiveSetting(ctx, tx, settingMaxAttachmentsPerPost, defaultAttachmentsPerPost)
				if err != nil {
					return err
				}
				if err := bindAttachmentsToPost(ctx, tx, editorID, post.ID, input.AttachmentIDs, maxAttachments); err != nil {
					return err
				}
			}
			if isModerator && !isOwner {
				postID := post.ID
				if err := createModerationNotification(ctx, tx, post.AuthorUserID, editorID, topic.ID, &postID, "post_edited", "A moderator edited your post.", now); err != nil {
					return err
				}
			}
			result = PostEditResult{Post: updated, Topic: topic, Forum: board}
			return nil
		})
		if lastErr == nil {
			for _, attachment := range removed {
				_, err := cleanupRemovedAttachment(ctx, s.store, s.media, attachment)
				result.AttachmentCleanupError = errors.Join(result.AttachmentCleanupError, err)
			}
			return result, nil
		}
		if !errors.Is(lastErr, errForumStructureChanged) {
			return PostEditResult{}, lastErr
		}
	}
	return PostEditResult{}, lastErr
}

// DeletePost soft-deletes the viewer's own post (or any post for a moderator).
// Only moderators may delete the first post if another author's reply is live.
// Deleting a topic's first post also soft-deletes the topic, excludes all of
// its hidden posts from forum/user counts, and recomputes topic/forum counters
// and last-post pointers in the same transaction. Surviving replies are kept
// (non-deleted) for a future moderator restore; the hidden topic retains their
// derived reply count and last-post pointer while command/feed queries exclude
// the topic.
func (s *Service) DeletePost(ctx context.Context, viewer *auth.Viewer, postID int64) (PostDeleteResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return PostDeleteResult{}, ErrForbidden
	}
	actorID := string(viewer.User.ID)

	var result PostDeleteResult
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		result = PostDeleteResult{}
		lastErr = s.store.WithTx(ctx, func(tx store.Store) error {
			// Lock order: category -> topic -> forum -> post, matching replies
			// and edits and serializing with admin forum mutations.
			initial, err := tx.GetPostByID(ctx, postID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if initial.DeletedAt != nil {
				return store.ErrNotFound
			}
			probeForum, err := tx.GetForumByID(ctx, initial.ForumID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			category, err := tx.GetCategoryByID(ctx, probeForum.CategoryID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			topic, err := tx.LockTopicByID(ctx, initial.TopicID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if topic.ForumID != initial.ForumID {
				return store.ErrNotFound
			}
			board, err := tx.LockForumByID(ctx, topic.ForumID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if board.CategoryID != category.ID {
				return errForumStructureChanged
			}
			post, err := tx.LockPostByID(ctx, postID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if post.DeletedAt != nil || post.TopicID != topic.ID || post.ForumID != board.ID {
				return store.ErrNotFound
			}
			if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
				return store.ErrNotFound
			}
			effective, err := revalidateViewer(ctx, tx, viewer)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			permissions, err := NewAuthorizer(tx).forumPermissions(ctx, effective, board)
			if err != nil {
				return err
			}
			if !permissions.Has(PermissionView) {
				return store.ErrNotFound
			}
			isModerator := permissions.Has(PermissionModerate)
			isOwner := post.AuthorUserID == actorID
			if !isOwner && !isModerator {
				return ErrForbidden
			}
			if isModerator && !isOwner {
				if err := insertModerationAudit(ctx, tx, actorID, ActionModerateDeletePost, post.ID, board.ID, map[string]any{
					"topic_id":      topic.ID,
					"topic_deleted": post.PostNumber == 1,
				}); err != nil {
					return err
				}
			}

			if post.PostNumber == 1 {
				authorCounts, err := tx.ListTopicPostAuthorCounts(ctx, topic.ID)
				if err != nil {
					return err
				}
				if !isModerator && topicHasOtherAuthors(authorCounts, actorID) {
					return ErrTopicHasOtherAuthors
				}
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
				for _, count := range authorCounts {
					if count.AuthorUserID == "" || count.PostCount == 0 {
						continue
					}
					postDeltas[count.AuthorUserID] -= count.PostCount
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
				updatedForum, err := RecountForum(ctx, tx, board.ID, now)
				if err != nil {
					return err
				}
				result = PostDeleteResult{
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
			updatedForum, err := RecountForum(ctx, tx, board.ID, now)
			if err != nil {
				return err
			}
			result = PostDeleteResult{
				Post:  deletedPost,
				Topic: updatedTopic,
				Forum: updatedForum,
			}
			return nil
		})
		if lastErr == nil {
			return result, nil
		}
		if !errors.Is(lastErr, errForumStructureChanged) {
			return PostDeleteResult{}, lastErr
		}
	}
	return PostDeleteResult{}, lastErr
}

func topicHasOtherAuthors(counts []store.TopicAuthorPostCount, authorID string) bool {
	for _, count := range counts {
		if count.AuthorUserID != authorID {
			return true
		}
	}
	return false
}

func editWindowMinutes(ctx context.Context, st store.Store) (int64, error) {
	raw, err := st.GetSetting(ctx, "posting.edit_window_minutes")
	if errors.Is(err, store.ErrNotFound) {
		return defaultEditWindowMinutes, nil
	}
	if err != nil {
		return 0, err
	}
	minutes, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid posting.edit_window_minutes setting: %w", err)
	}
	if minutes < 0 {
		return 0, errors.New("invalid posting.edit_window_minutes setting: must not be negative")
	}
	return minutes, nil
}

// CanEditAt reports whether a post created at createdAt is still inside the
// own-post edit window at now. Zero minutes means unlimited.
func CanEditAt(createdAt, now time.Time, minutes int64) bool {
	return withinEditWindow(now, createdAt, minutes)
}

func withinEditWindow(now, createdAt time.Time, minutes int64) bool {
	if minutes == 0 {
		return true
	}
	if createdAt.IsZero() {
		return true
	}
	deadline := createdAt.Add(time.Duration(minutes) * time.Minute)
	return !now.After(deadline)
}

func insertModerationAudit(ctx context.Context, st store.Store, actorID, action string, postID, forumID int64, metadata map[string]any) error {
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
		TargetType:  "post",
		TargetID:    strconv.FormatInt(postID, 10),
		ForumID:     &forum,
		Metadata:    string(encoded),
	}); err != nil {
		return fmt.Errorf("record moderation audit entry: %w", err)
	}
	return nil
}

func applyUserCountDeltas(ctx context.Context, st store.Store, postDeltas, topicDeltas map[string]int64, at time.Time) error {
	ids := make(map[string]struct{}, len(postDeltas)+len(topicDeltas))
	for id, delta := range postDeltas {
		if id != "" && delta != 0 {
			ids[id] = struct{}{}
		}
	}
	for id, delta := range topicDeltas {
		if id != "" && delta != 0 {
			ids[id] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	for _, id := range ordered {
		if _, err := st.EnsureUserProfile(ctx, id); err != nil {
			return err
		}
		if _, err := st.AdjustUserPostStats(ctx, id, postDeltas[id], topicDeltas[id], at); err != nil {
			return err
		}
	}
	return nil
}

// RecountTopic recomputes and stores a topic's derived reply count and
// last-post pointer from its current posts. Merged redirect topics keep those
// derived fields cleared.
func RecountTopic(ctx context.Context, st store.Store, topicID int64, updatedAt time.Time) (store.Topic, error) {
	topic, err := st.GetTopicByID(ctx, topicID)
	if err != nil {
		return store.Topic{}, err
	}
	if topic.MergedIntoTopicID != nil {
		return st.UpdateTopicPostState(ctx, topicID, 0, nil, nil, nil, updatedAt)
	}
	replyCount, err := st.CountTopicReplies(ctx, topicID)
	if err != nil {
		return store.Topic{}, err
	}
	var (
		lastID     *int64
		lastAt     *time.Time
		lastPoster *string
	)
	last, err := st.GetLastVisiblePostByTopic(ctx, topicID)
	switch {
	case err == nil:
		id := last.ID
		at := last.CreatedAt.UTC()
		poster := last.AuthorUserID
		lastID = &id
		lastAt = &at
		lastPoster = &poster
	case errors.Is(err, store.ErrNotFound):
	default:
		return store.Topic{}, err
	}
	return st.UpdateTopicPostState(ctx, topicID, replyCount, lastID, lastAt, lastPoster, updatedAt)
}

// RecountForum recomputes and stores a forum's derived topic/post counters and
// last-post pointer from its current visible content.
func RecountForum(ctx context.Context, st store.Store, forumID int64, updatedAt time.Time) (store.Forum, error) {
	topicCount, err := st.CountTopicsByForum(ctx, forumID)
	if err != nil {
		return store.Forum{}, err
	}
	postCount, err := st.CountVisiblePostsByForum(ctx, forumID)
	if err != nil {
		return store.Forum{}, err
	}
	var (
		lastTopicID *int64
		lastPostID  *int64
		lastAt      *time.Time
		lastPoster  *string
	)
	last, err := st.GetLastVisiblePostByForum(ctx, forumID)
	switch {
	case err == nil:
		topicID := last.TopicID
		postID := last.ID
		at := last.CreatedAt.UTC()
		poster := last.AuthorUserID
		lastTopicID = &topicID
		lastPostID = &postID
		lastAt = &at
		lastPoster = &poster
	case errors.Is(err, store.ErrNotFound):
	default:
		return store.Forum{}, err
	}
	return st.UpdateForumPostState(ctx, forumID, topicCount, postCount, lastTopicID, lastPostID, lastAt, lastPoster, updatedAt)
}

// RecountUserPostCounts recomputes and stores a user's derived post and topic
// counters from live content.
func RecountUserPostCounts(ctx context.Context, st store.Store, userID string, updatedAt time.Time) (store.UserProfile, error) {
	counts, err := st.GetUserPostCounts(ctx, userID)
	if err != nil {
		return store.UserProfile{}, err
	}
	return st.UpdateUserPostCounts(ctx, userID, counts.PostCount, counts.TopicCount, updatedAt)
}
