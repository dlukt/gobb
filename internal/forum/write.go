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
	"github.com/dlukt/gobb/internal/markdown"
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
func (s *Service) CreateTopic(ctx context.Context, viewer *auth.Viewer, forumID int64, title, body string) (TopicWriteResult, error) {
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
	bodyHTML := markdown.Render(body)
	authorID := string(viewer.User.ID)

	var result TopicWriteResult
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		lastErr = s.store.WithTx(ctx, func(tx store.Store) error {
			currentForum, err := tx.GetForumByID(ctx, forumID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ErrNotFound
			}
			if err != nil {
				return err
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
			result = TopicWriteResult{Topic: updatedTopic, Post: post}
			return nil
		})
		if lastErr == nil {
			return result, nil
		}
		if !isUniqueViolation(lastErr) {
			break
		}
	}
	return TopicWriteResult{}, lastErr
}

// CreateReply creates a reply in one transaction, allocating the post number
// atomically and updating topic, forum, and author counters/pointers.
func (s *Service) CreateReply(ctx context.Context, viewer *auth.Viewer, topicID int64, body string, replyToPostID *int64) (ReplyWriteResult, error) {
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
	if replyToPostID != nil {
		if *replyToPostID <= 0 {
			return ReplyWriteResult{}, ErrInvalidQuote
		}
		quoted, err := s.store.GetPostByID(ctx, *replyToPostID)
		if errors.Is(err, store.ErrNotFound) {
			return ReplyWriteResult{}, ErrInvalidQuote
		}
		if err != nil {
			return ReplyWriteResult{}, err
		}
		if quoted.TopicID != topic.ID || quoted.ForumID != topic.ForumID || quoted.DeletedAt != nil {
			return ReplyWriteResult{}, ErrInvalidQuote
		}
	}
	bodyHTML := markdown.Render(body)
	authorID := string(viewer.User.ID)

	var result ReplyWriteResult
	err = s.store.WithTx(ctx, func(tx store.Store) error {
		currentForum, err := tx.GetForumByID(ctx, topic.ForumID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if currentForum.IsArchived {
			return ErrForumArchived
		}
		if replyToPostID != nil {
			quoted, err := tx.GetPostByID(ctx, *replyToPostID)
			if errors.Is(err, store.ErrNotFound) {
				return ErrInvalidQuote
			}
			if err != nil {
				return err
			}
			if quoted.TopicID != topic.ID || quoted.ForumID != topic.ForumID || quoted.DeletedAt != nil {
				return ErrInvalidQuote
			}
		}
		if _, err := tx.EnsureUserProfile(ctx, authorID); err != nil {
			return err
		}
		postNumber, err := tx.AllocateTopicPostNumber(ctx, topic.ID, topic.ForumID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				current, getErr := tx.GetTopicByID(ctx, topic.ID)
				if getErr == nil && current.IsLocked {
					return ErrTopicLocked
				}
				if getErr == nil && (current.DeletedAt != nil || current.MergedIntoTopicID != nil) {
					return store.ErrNotFound
				}
			}
			return err
		}
		now := time.Now().UTC()
		post, err := tx.CreatePost(ctx, store.Post{
			TopicID:       topic.ID,
			ForumID:       topic.ForumID,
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
		updatedTopic, err := tx.RecordTopicReply(ctx, topic.ID, post.ID, now, authorID)
		if err != nil {
			return err
		}
		if _, err := tx.RecordForumPost(ctx, store.ForumPostRecord{
			ForumID:      topic.ForumID,
			TopicID:      topic.ID,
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
		result = ReplyWriteResult{Topic: updatedTopic, Post: post}
		return nil
	})
	if err != nil {
		return ReplyWriteResult{}, err
	}
	return result, nil
}

func uniqueTopicSlug(ctx context.Context, tx store.Store, forumID int64, title string) (string, error) {
	base := slugifyTopicTitle(title)
	candidate := base
	for suffix := 2; suffix <= 1000; suffix++ {
		_, err := tx.GetTopicBySlug(ctx, forumID, candidate)
		if errors.Is(err, store.ErrNotFound) {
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
		_, err := tx.GetTopicBySlug(ctx, forumID, candidate)
		if errors.Is(err, store.ErrNotFound) {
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
