package forum

import (
	"context"
	"errors"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

// AuthorCard is the author detail shown beside a post.
type AuthorCard struct {
	User          UserSummary
	PostCount     int64
	JoinedAt      time.Time
	SignatureMD   string
	SignatureHTML string
}

// PostListing combines a post with its author card and attachments.
type PostListing struct {
	Post               store.Post
	Author             *AuthorCard
	Attachments        []store.Attachment
	TopicDeleteBlocked bool
}

// TopicViewPage is one page of a topic's chronological posts.
type TopicViewPage struct {
	Topic       store.Topic
	Forum       store.Forum
	Category    store.Category
	ParentForum *store.Forum
	Posts       []PostListing
	TotalPosts  int64
	Page        int64
	PerPage     int64
	TotalPages  int64
}

// PostPermalink identifies the canonical topic location for a post.
type PostPermalink struct {
	Post  store.Post
	Topic store.Topic
	Page  int64
}

// GetTopicPage returns one page of posts in a visible topic, ordered
// chronologically by post number. If the topic moves or changes visibility
// while the page is being assembled, the read is retried against the current
// placement so content cannot leak from a newly restricted forum.
func (s *Service) GetTopicPage(ctx context.Context, viewer *auth.Viewer, topicID, page, perPage int64) (TopicViewPage, error) {
	for attempt := 0; attempt < 5; attempt++ {
		result, err := s.getTopicPageOnce(ctx, viewer, topicID, page, perPage)
		if err != nil {
			return TopicViewPage{}, err
		}
		if !postsMatchForum(result.Posts, result.Forum.ID) {
			continue
		}
		current, err := s.GetTopic(ctx, viewer, result.Topic.ID)
		if err != nil {
			return TopicViewPage{}, err
		}
		if sameReadPlacement(result.Topic, current) {
			return result, nil
		}
	}
	return TopicViewPage{}, store.ErrNotFound
}

func postsMatchForum(posts []PostListing, forumID int64) bool {
	for _, listing := range posts {
		if listing.Post.ForumID != forumID {
			return false
		}
	}
	return true
}

func sameReadPlacement(initial, current store.Topic) bool {
	if initial.ForumID != current.ForumID || initial.Slug != current.Slug ||
		(initial.DeletedAt == nil) != (current.DeletedAt == nil) ||
		(initial.MergedIntoTopicID == nil) != (current.MergedIntoTopicID == nil) {
		return false
	}
	return sameInt64Pointer(initial.MovedFromForumID, current.MovedFromForumID)
}

func sameInt64Pointer(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *Service) getTopicPageOnce(ctx context.Context, viewer *auth.Viewer, topicID, page, perPage int64) (TopicViewPage, error) {
	topic, err := s.GetTopic(ctx, viewer, topicID)
	if err != nil {
		return TopicViewPage{}, err
	}
	board, err := s.store.GetForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return TopicViewPage{}, store.ErrNotFound
	}
	if err != nil {
		return TopicViewPage{}, err
	}
	category, err := s.store.GetCategoryByID(ctx, board.CategoryID)
	if errors.Is(err, store.ErrNotFound) {
		return TopicViewPage{}, store.ErrNotFound
	}
	if err != nil {
		return TopicViewPage{}, err
	}
	var parent *store.Forum
	if board.ParentForumID != nil {
		parentForum, err := s.GetForum(ctx, viewer, *board.ParentForumID)
		switch {
		case err == nil && parentForum.CategoryID == board.CategoryID:
			parent = &parentForum
		case err == nil, errors.Is(err, store.ErrNotFound):
		default:
			return TopicViewPage{}, err
		}
	}
	if page < 1 {
		page = 1
	}
	if perPage <= 0 {
		return TopicViewPage{}, store.ErrInvalidPagination
	}
	permissions, err := s.permissionsForForumID(ctx, viewer, topic.ForumID)
	if err != nil {
		return TopicViewPage{}, err
	}
	canModerate := permissions.Has(PermissionModerate)
	var total int64
	if canModerate {
		total, err = s.store.CountPostsByTopicForModeration(ctx, topic.ID)
	} else {
		total, err = s.store.CountPostsByTopic(ctx, topic.ID)
	}
	if err != nil {
		return TopicViewPage{}, err
	}
	var totalPages int64
	if total > 0 {
		totalPages = (total-1)/perPage + 1
	}
	if page > totalPages && !(page == 1 && totalPages == 0) {
		return TopicViewPage{}, ErrPageOutOfRange
	}
	offset := (page - 1) * perPage
	var posts []store.Post
	if canModerate {
		posts, err = s.store.ListPostsByTopicForModeration(ctx, topic.ID, perPage, offset)
	} else {
		posts, err = s.store.ListPostsByTopic(ctx, topic.ID, perPage, offset)
	}
	if err != nil {
		return TopicViewPage{}, err
	}
	userIDs := make([]string, 0, len(posts))
	for _, post := range posts {
		if post.AuthorUserID != "" {
			userIDs = append(userIDs, post.AuthorUserID)
		}
	}
	summaries, err := s.store.LookupUserSummaries(ctx, userIDs)
	if err != nil {
		return TopicViewPage{}, err
	}
	listings := make([]PostListing, 0, len(posts))
	for _, post := range posts {
		listing := PostListing{Post: post}
		if post.PostNumber == 1 && total > 1 && !canModerate &&
			viewer.IsAuthenticated() && viewer.CanWrite() && post.AuthorUserID == string(viewer.User.ID) {
			counts, err := s.store.ListTopicPostAuthorCounts(ctx, topic.ID)
			if err != nil {
				return TopicViewPage{}, err
			}
			listing.TopicDeleteBlocked = topicHasOtherAuthors(counts, post.AuthorUserID)
		}
		if summary, ok := summaries[post.AuthorUserID]; ok {
			listing.Author = &AuthorCard{
				User: UserSummary{
					ID:              summary.ID,
					Username:        summary.Username,
					AvatarKey:       summary.AvatarKey,
					AvatarUpdatedAt: summary.AvatarUpdatedAt,
				},
				JoinedAt:      summary.JoinedAt,
				PostCount:     summary.PostCount,
				SignatureMD:   summary.SignatureMD,
				SignatureHTML: summary.SignatureHTML,
			}
		}
		attachments, err := s.store.ListAttachmentsByPost(ctx, post.ID)
		if err != nil {
			return TopicViewPage{}, err
		}
		listing.Attachments = attachments
		listings = append(listings, listing)
	}
	return TopicViewPage{
		Topic:       topic,
		Forum:       board,
		Category:    category,
		ParentForum: parent,
		Posts:       listings,
		TotalPosts:  total,
		Page:        page,
		PerPage:     perPage,
		TotalPages:  totalPages,
	}, nil
}

// GetPostPermalink resolves a visible post to its canonical topic page.
func (s *Service) GetPostPermalink(ctx context.Context, viewer *auth.Viewer, postID, perPage int64) (PostPermalink, error) {
	post, err := s.GetPost(ctx, viewer, postID)
	if err != nil {
		return PostPermalink{}, err
	}
	if perPage <= 0 {
		return PostPermalink{}, store.ErrInvalidPagination
	}
	topic, err := s.store.GetTopicByID(ctx, post.TopicID)
	if errors.Is(err, store.ErrNotFound) {
		return PostPermalink{}, store.ErrNotFound
	}
	if err != nil {
		return PostPermalink{}, err
	}
	permissions, err := s.permissionsForForumID(ctx, viewer, topic.ForumID)
	if err != nil {
		return PostPermalink{}, err
	}
	canModerate := permissions.Has(PermissionModerate)
	var before int64
	if canModerate {
		before, err = s.store.CountAllPostsBefore(ctx, topic.ID, post.PostNumber, post.ID)
	} else {
		before, err = s.store.CountVisiblePostsBefore(ctx, topic.ID, post.PostNumber, post.ID)
	}
	if err != nil {
		return PostPermalink{}, err
	}
	page := before/perPage + 1
	if canModerate {
		total, err := s.store.CountPostsByTopicForModeration(ctx, topic.ID)
		if err != nil {
			return PostPermalink{}, err
		}
		if total == 0 {
			page = 1
		} else if totalPages := (total-1)/perPage + 1; page > totalPages {
			page = totalPages
		}
	}
	return PostPermalink{
		Post:  post,
		Topic: topic,
		Page:  page,
	}, nil
}
