package forum

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// MaxTopicTitleRunes bounds topic titles in characters.
	MaxTopicTitleRunes = 200
	// MaxPostBodyRunes bounds Markdown post bodies in characters.
	MaxPostBodyRunes = 50000

	maxTopicSlugLength = 80
)

var (
	// ErrTopicLocked indicates a reply was attempted on a locked topic.
	ErrTopicLocked = errors.New("topic is locked")
	// ErrForumArchived indicates posting was attempted in an archived forum.
	ErrForumArchived = errors.New("forum is archived")
	// ErrInvalidQuote indicates a reply referenced an invalid quote target.
	ErrInvalidQuote = errors.New("invalid quote target")
	// ErrValidation wraps input validation failures.
	ErrValidation = errors.New("validation failed")

	errForumStructureChanged = errors.New("forum structure changed")
)

// ValidationError describes a user-facing input error for one form field.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }
func (e *ValidationError) Unwrap() error { return ErrValidation }

// TopicWriteResult is the topic and first post created by CreateTopic.
type TopicWriteResult struct {
	Topic store.Topic
	Post  store.Post
}

// ReplyWriteResult is the topic and reply post created by CreateReply.
type ReplyWriteResult struct {
	Topic store.Topic
	Post  store.Post
}

// ValidateTopicTitle trims and validates a topic title.
func ValidateTopicTitle(raw string) (string, error) {
	title := strings.TrimSpace(raw)
	if title == "" {
		return "", &ValidationError{Field: "title", Message: "Enter a topic title."}
	}
	if !validUserText(title) {
		return "", &ValidationError{Field: "title", Message: "Topic title contains characters that are not allowed."}
	}
	if strings.ContainsAny(title, "\r\n\t") {
		return "", &ValidationError{Field: "title", Message: "Topic title must be a single line."}
	}
	if utf8.RuneCountInString(title) > MaxTopicTitleRunes {
		return "", &ValidationError{
			Field:   "title",
			Message: fmt.Sprintf("Topic title must be at most %d characters.", MaxTopicTitleRunes),
		}
	}
	return title, nil
}

// ValidatePostBody trims and validates a Markdown post body.
func ValidatePostBody(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", &ValidationError{Field: "body", Message: "Enter a message."}
	}
	if !validUserText(raw) {
		return "", &ValidationError{Field: "body", Message: "Message contains characters that are not allowed."}
	}
	if utf8.RuneCountInString(raw) > MaxPostBodyRunes {
		return "", &ValidationError{
			Field:   "body",
			Message: fmt.Sprintf("Message must be at most %d characters.", MaxPostBodyRunes),
		}
	}
	return raw, nil
}

func validUserText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, r := range value {
		if r == 0 || r == 0x7f || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') {
			return false
		}
	}
	return true
}

// FormatQuoteMarkdown builds a Markdown blockquote with attribution for a
// quoted post body.
func FormatQuoteMarkdown(username, body string) string {
	username = strings.TrimSpace(username)
	if username == "" {
		username = "Unknown author"
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	body = strings.TrimSpace(body)
	var out strings.Builder
	fmt.Fprintf(&out, "> **%s wrote:**\n>\n", username)
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			out.WriteString(">\n")
			continue
		}
		out.WriteString("> ")
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return strings.TrimRight(out.String(), "\n") + "\n\n"
}

// CreateTopic creates a topic and its first post in one transaction, updating
// forum, topic, and author counters and last-post pointers.
func (s *Service) CreateTopic(ctx context.Context, viewer *auth.Viewer, forumID int64, title, body string, attachmentIDs ...int64) (TopicWriteResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return TopicWriteResult{}, ErrForbidden
	}
	if err := s.access.Require(ctx, viewer, forumID, PermissionPostTopic); err != nil {
		return TopicWriteResult{}, err
	}
	forum, err := s.store.GetForumByID(ctx, forumID)
	if errors.Is(err, store.ErrNotFound) {
		return TopicWriteResult{}, store.ErrNotFound
	}
	if err != nil {
		return TopicWriteResult{}, err
	}
	if forum.IsArchived {
		return TopicWriteResult{}, ErrForumArchived
	}
	title, err = ValidateTopicTitle(title)
	if err != nil {
		return TopicWriteResult{}, err
	}
	body, err = ValidatePostBody(body)
	if err != nil {
		return TopicWriteResult{}, err
	}
	bodyHTML, mentions, err := s.renderPostMarkdown(ctx, body)
	if err != nil {
		return TopicWriteResult{}, err
	}
	authorID := string(viewer.User.ID)

	var result TopicWriteResult
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		lastErr = s.store.WithTx(ctx, func(tx store.Store) error {
			// Lock order: category -> forum. Acquire the category share lock
			// first so concurrent admin archive/move/hide operations serialize
			// with the write, then revalidate forum state under the locks.
			probeForum, err := tx.GetForumByID(ctx, forumID)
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
			currentForum, err := tx.LockForumByID(ctx, forumID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if currentForum.CategoryID != category.ID {
				return errForumStructureChanged
			}
			effectiveViewer, err := revalidateViewer(ctx, tx, viewer)
			if errors.Is(err, ErrForbidden) {
				return ErrForbidden
			}
			if err != nil {
				return err
			}
			permissions, err := NewAuthorizer(tx).forumPermissions(ctx, effectiveViewer, currentForum)
			if err != nil {
				return err
			}
			if !permissions.Has(PermissionView) || !permissions.Has(PermissionPostTopic) {
				return ErrForbidden
			}
			if len(attachmentIDs) > 0 && !permissions.Has(PermissionAttach) {
				return ErrForbidden
			}
			if currentForum.IsArchived {
				return ErrForumArchived
			}
			if _, err := tx.EnsureUserProfile(ctx, authorID); err != nil {
				return err
			}
			slug, err := uniqueTopicSlug(ctx, tx, forumID, title)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			topic, err := tx.CreateTopic(ctx, store.Topic{
				ForumID:        forumID,
				AuthorUserID:   authorID,
				Title:          title,
				Slug:           slug,
				NextPostNumber: 2,
				CreatedAt:      now,
				UpdatedAt:      now,
			})
			if err != nil {
				return err
			}
			post, err := tx.CreatePost(ctx, store.Post{
				TopicID:      topic.ID,
				ForumID:      forumID,
				AuthorUserID: authorID,
				PostNumber:   1,
				BodyMD:       body,
				BodyHTML:     bodyHTML,
				CreatedAt:    now,
				UpdatedAt:    now,
			})
			if err != nil {
				return err
			}
			if err := syncPostSearch(ctx, tx, post, topic.Title); err != nil {
				return err
			}
			if len(attachmentIDs) > 0 {
				maxAttachments, err := positiveSetting(ctx, tx, settingMaxAttachmentsPerPost, defaultAttachmentsPerPost)
				if err != nil {
					return err
				}
				if err := bindAttachmentsToPost(ctx, tx, authorID, post.ID, attachmentIDs, maxAttachments); err != nil {
					return err
				}
			}
			updatedTopic, err := tx.SetTopicFirstPost(ctx, topic.ID, post.ID, now, authorID)
			if err != nil {
				return err
			}
			if _, err := tx.RecordForumPost(ctx, store.ForumPostRecord{
				ForumID:      forumID,
				TopicID:      topic.ID,
				PostID:       post.ID,
				PostAt:       now,
				PosterUserID: authorID,
				NewTopic:     true,
				UpdatedAt:    now,
			}); err != nil {
				return err
			}
			if _, err := tx.IncrementUserPostStats(ctx, authorID, 1, 1, now); err != nil {
				return err
			}
			if err := ensureAutoSubscribe(ctx, tx, authorID, updatedTopic.ID, now); err != nil {
				return err
			}
			if err := createPostNotifications(ctx, tx, updatedTopic, post, authorID, "", mentions, true, now); err != nil {
				return err
			}
			result = TopicWriteResult{Topic: updatedTopic, Post: post}
			return nil
		})
		if lastErr == nil {
			return result, nil
		}
		if !isUniqueViolation(lastErr) && !errors.Is(lastErr, errForumStructureChanged) {
			break
		}
	}
	return TopicWriteResult{}, lastErr
}

// CreateReply creates a reply in one transaction, allocating the post number
// atomically and updating topic, forum, and author counters/pointers.
func (s *Service) CreateReply(ctx context.Context, viewer *auth.Viewer, topicID int64, body string, replyToPostID *int64, attachmentIDs ...int64) (ReplyWriteResult, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return ReplyWriteResult{}, ErrForbidden
	}
	topic, err := s.GetTopic(ctx, viewer, topicID)
	if err != nil {
		return ReplyWriteResult{}, err
	}
	if err := s.access.Require(ctx, viewer, topic.ForumID, PermissionReply); err != nil {
		return ReplyWriteResult{}, err
	}
	if topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
		return ReplyWriteResult{}, store.ErrNotFound
	}
	forum, err := s.store.GetForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return ReplyWriteResult{}, store.ErrNotFound
	}
	if err != nil {
		return ReplyWriteResult{}, err
	}
	if forum.IsArchived {
		return ReplyWriteResult{}, ErrForumArchived
	}
	if topic.IsLocked {
		return ReplyWriteResult{}, ErrTopicLocked
	}
	body, err = ValidatePostBody(body)
	if err != nil {
		return ReplyWriteResult{}, err
	}
	if replyToPostID != nil && *replyToPostID <= 0 {
		return ReplyWriteResult{}, ErrInvalidQuote
	}
	bodyHTML, mentions, err := s.renderPostMarkdown(ctx, body)
	if err != nil {
		return ReplyWriteResult{}, err
	}
	authorID := string(viewer.User.ID)

	var result ReplyWriteResult
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		result = ReplyWriteResult{}
		lastErr = s.store.WithTx(ctx, func(tx store.Store) error {
			quotedAuthorID := ""
			// Lock order: category -> topic -> forum, matching edit/delete and
			// serializing with admin archive/move/hide operations.
			initialTopic, err := tx.GetTopicByID(ctx, topic.ID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			probeForum, err := tx.GetForumByID(ctx, initialTopic.ForumID)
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
			currentTopic, err := tx.LockTopicByID(ctx, topic.ID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if currentTopic.DeletedAt != nil || currentTopic.MergedIntoTopicID != nil {
				return store.ErrNotFound
			}
			if currentTopic.ForumID != initialTopic.ForumID || currentTopic.ForumID != probeForum.ID {
				return errForumStructureChanged
			}
			currentForum, err := tx.LockForumByID(ctx, currentTopic.ForumID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
			}
			if currentForum.CategoryID != category.ID {
				return errForumStructureChanged
			}
			effectiveViewer, err := revalidateViewer(ctx, tx, viewer)
			if errors.Is(err, ErrForbidden) {
				return ErrForbidden
			}
			if err != nil {
				return err
			}
			permissions, err := NewAuthorizer(tx).forumPermissions(ctx, effectiveViewer, currentForum)
			if err != nil {
				return err
			}
			if !permissions.Has(PermissionView) || !permissions.Has(PermissionReply) {
				return ErrForbidden
			}
			if len(attachmentIDs) > 0 && !permissions.Has(PermissionAttach) {
				return ErrForbidden
			}
			if currentForum.IsArchived {
				return ErrForumArchived
			}
			if currentTopic.IsLocked {
				return ErrTopicLocked
			}
			if _, err := tx.EnsureUserProfile(ctx, authorID); err != nil {
				return err
			}
			// AllocateTopicPostNumber updates the already locked topic row; validate
			// the quote after the topic lock so a concurrent delete cannot commit in
			// between validation and reply creation.
			postNumber, err := tx.AllocateTopicPostNumber(ctx, currentTopic.ID, currentTopic.ForumID)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					current, getErr := tx.GetTopicByID(ctx, currentTopic.ID)
					if getErr == nil && current.IsLocked {
						return ErrTopicLocked
					}
					if getErr == nil && (current.DeletedAt != nil || current.MergedIntoTopicID != nil) {
						return store.ErrNotFound
					}
				}
				return err
			}
			if replyToPostID != nil {
				quoted, err := tx.GetPostByID(ctx, *replyToPostID)
				if errors.Is(err, store.ErrNotFound) {
					return ErrInvalidQuote
				}
				if err != nil {
					return err
				}
				if quoted.TopicID != currentTopic.ID || quoted.ForumID != currentTopic.ForumID || quoted.DeletedAt != nil {
					return ErrInvalidQuote
				}
				quotedAuthorID = quoted.AuthorUserID
			}
			now := time.Now().UTC()
			post, err := tx.CreatePost(ctx, store.Post{
				TopicID:       currentTopic.ID,
				ForumID:       currentTopic.ForumID,
				AuthorUserID:  authorID,
				PostNumber:    postNumber,
				BodyMD:        body,
				BodyHTML:      bodyHTML,
				ReplyToPostID: replyToPostID,
				CreatedAt:     now,
				UpdatedAt:     now,
			})
			if err != nil {
				return err
			}
			if err := syncPostSearch(ctx, tx, post, currentTopic.Title); err != nil {
				return err
			}
			if len(attachmentIDs) > 0 {
				maxAttachments, err := positiveSetting(ctx, tx, settingMaxAttachmentsPerPost, defaultAttachmentsPerPost)
				if err != nil {
					return err
				}
				if err := bindAttachmentsToPost(ctx, tx, authorID, post.ID, attachmentIDs, maxAttachments); err != nil {
					return err
				}
			}
			updatedTopic, err := tx.RecordTopicReply(ctx, currentTopic.ID, post.ID, now, authorID)
			if err != nil {
				return err
			}
			if _, err := tx.RecordForumPost(ctx, store.ForumPostRecord{
				ForumID:      currentTopic.ForumID,
				TopicID:      currentTopic.ID,
				PostID:       post.ID,
				PostAt:       now,
				PosterUserID: authorID,
				NewTopic:     false,
				UpdatedAt:    now,
			}); err != nil {
				return err
			}
			if _, err := tx.IncrementUserPostStats(ctx, authorID, 1, 0, now); err != nil {
				return err
			}
			if err := ensureAutoSubscribe(ctx, tx, authorID, updatedTopic.ID, now); err != nil {
				return err
			}
			if err := createPostNotifications(ctx, tx, updatedTopic, post, authorID, quotedAuthorID, mentions, false, now); err != nil {
				return err
			}
			result = ReplyWriteResult{Topic: updatedTopic, Post: post}
			return nil
		})
		if lastErr == nil {
			return result, nil
		}
		if !errors.Is(lastErr, errForumStructureChanged) {
			return ReplyWriteResult{}, lastErr
		}
	}
	return ReplyWriteResult{}, lastErr
}

func uniqueTopicSlug(ctx context.Context, tx store.Store, forumID int64, title string) (string, error) {
	return uniqueSlugForForum(ctx, tx, forumID, slugifyTopicTitle(title), 0)
}

func uniqueSlugForForum(ctx context.Context, tx store.Store, forumID int64, base string, exceptTopicID int64) (string, error) {
	if base == "" {
		base = "topic"
	}
	candidate := base
	for suffix := 2; suffix <= 1000; suffix++ {
		topic, err := tx.GetTopicBySlug(ctx, forumID, candidate)
		if errors.Is(err, store.ErrNotFound) || (err == nil && topic.ID == exceptTopicID) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		suffixText := "-" + strconv.Itoa(suffix)
		prefix := base
		if len(prefix)+len(suffixText) > maxTopicSlugLength {
			prefix = strings.TrimRight(prefix[:maxTopicSlugLength-len(suffixText)], "-")
		}
		candidate = prefix + suffixText
	}
	// Extremely common fallback slugs (for example non-ASCII titles) can exhaust
	// numeric suffixes; fall back to a time-based unique suffix.
	for attempt := 0; attempt < 10; attempt++ {
		suffixText := "-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		prefix := base
		if len(prefix)+len(suffixText) > maxTopicSlugLength {
			prefix = strings.TrimRight(prefix[:maxTopicSlugLength-len(suffixText)], "-")
		}
		candidate = prefix + suffixText
		topic, err := tx.GetTopicBySlug(ctx, forumID, candidate)
		if errors.Is(err, store.ErrNotFound) || (err == nil && topic.ID == exceptTopicID) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("could not allocate a unique topic slug")
}

func slugifyTopicTitle(title string) string {
	title = strings.ToLower(title)
	var out strings.Builder
	lastDash := false
	for _, r := range title {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && out.Len() > 0 {
			out.WriteByte('-')
			lastDash = true
		}
	}
	slug := strings.Trim(out.String(), "-")
	if len(slug) > maxTopicSlugLength {
		slug = strings.TrimRight(slug[:maxTopicSlugLength], "-")
	}
	if slug == "" {
		slug = "topic"
	}
	return slug
}

func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "unique constraint failed") ||
		strings.Contains(text, "duplicate key value") ||
		strings.Contains(text, "sqlstate 23505")
}
