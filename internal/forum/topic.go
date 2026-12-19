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

// PostListing combines a post with its author card.
type PostListing struct {
	Post   store.Post
	Author *AuthorCard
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
// chronologically by post number.
func (s *Service) GetTopicPage(ctx context.Context, viewer *auth.Viewer, topicID, page, perPage int64) (TopicViewPage, error) {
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
	total, err := s.store.CountPostsByTopic(ctx, topic.ID)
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
	posts, err := s.store.ListPostsByTopic(ctx, topic.ID, perPage, offset)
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
		if summary, ok := summaries[post.AuthorUserID]; ok {
			listing.Author = &AuthorCard{
				User:          UserSummary{ID: summary.ID, Username: summary.Username},
				JoinedAt:      summary.JoinedAt,
				PostCount:     summary.PostCount,
				SignatureMD:   summary.SignatureMD,
				SignatureHTML: summary.SignatureHTML,
			}
		}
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
	before, err := s.store.CountVisiblePostsBefore(ctx, topic.ID, post.PostNumber, post.ID)
	if err != nil {
		return PostPermalink{}, err
	}
	page := before/perPage + 1
	if post.DeletedAt != nil {
		// Deleted posts are only visible to moderators; their anchor is not
		// rendered yet, so keep the redirect on a page that actually exists.
		total, err := s.store.CountPostsByTopic(ctx, topic.ID)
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
