package forum

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

// ErrPageOutOfRange indicates a requested board page does not exist.
var ErrPageOutOfRange = errors.New("page out of range")

// UserSummary is the public user identity needed by board listings.
type UserSummary struct {
	ID              string
	Username        string
	AvatarKey       *string
	AvatarUpdatedAt *time.Time
}

// LastPostSummary describes the latest post shown in a forum listing.
type LastPostSummary struct {
	TopicID    int64
	TopicTitle string
	TopicSlug  string
	PostID     *int64
	At         *time.Time
	Author     *UserSummary
}

// ForumListing combines a forum with its visible last-post summary.
type ForumListing struct {
	Forum    store.Forum
	LastPost *LastPostSummary
	Unread   bool
	Depth    int
}

// CategoryGroup is a category together with its visible forums in board order.
type CategoryGroup struct {
	Category store.Category
	Forums   []ForumListing
}

// TopicListing combines a topic with its author and last-poster identities.
type TopicListing struct {
	Topic      store.Topic
	Author     *UserSummary
	LastPoster *UserSummary
	Unread     bool
}

// TopicPage is one page of a forum's topic list.
type TopicPage struct {
	Forum       store.Forum
	Category    store.Category
	ParentForum *store.Forum
	Topics      []TopicListing
	TotalTopics int64
	Page        int64
	PerPage     int64
	TotalPages  int64
	CanModerate bool
}

// ListCategoryGroups returns visible categories with their visible forums in
// board order. Categories with no visible forums are omitted from the index.
func (s *Service) ListCategoryGroups(ctx context.Context, viewer *auth.Viewer) ([]CategoryGroup, error) {
	categories, err := s.ListCategories(ctx, viewer)
	if err != nil {
		return nil, err
	}
	forums, err := s.ListForums(ctx, viewer)
	if err != nil {
		return nil, err
	}
	listings, err := s.enrichForums(ctx, forums)
	if err != nil {
		return nil, err
	}
	listings = orderForumListings(listings)
	if err := s.markForumsUnread(ctx, viewer, listings); err != nil {
		return nil, err
	}
	byCategory := make(map[int64][]ForumListing, len(categories))
	for _, listing := range listings {
		byCategory[listing.Forum.CategoryID] = append(byCategory[listing.Forum.CategoryID], listing)
	}
	groups := make([]CategoryGroup, 0, len(categories))
	for _, category := range categories {
		categoryForums := byCategory[category.ID]
		if len(categoryForums) == 0 {
			continue
		}
		groups = append(groups, CategoryGroup{Category: category, Forums: categoryForums})
	}
	return groups, nil
}

// GetCategoryGroup returns one visible category and its visible forums. A
// category with no visible forums is returned with an empty forum list.
func (s *Service) GetCategoryGroup(ctx context.Context, viewer *auth.Viewer, categoryID int64) (CategoryGroup, error) {
	category, err := s.GetCategory(ctx, viewer, categoryID)
	if err != nil {
		return CategoryGroup{}, err
	}
	forums, err := s.ListForumsByCategory(ctx, viewer, categoryID)
	if err != nil {
		return CategoryGroup{}, err
	}
	listings, err := s.enrichForums(ctx, forums)
	if err != nil {
		return CategoryGroup{}, err
	}
	listings = orderForumListings(listings)
	if err := s.markForumsUnread(ctx, viewer, listings); err != nil {
		return CategoryGroup{}, err
	}
	return CategoryGroup{Category: category, Forums: listings}, nil
}

// GetForumTopicsPage returns one page of topics in a visible forum, ordered by
// pinned state then most recent activity.
func (s *Service) GetForumTopicsPage(ctx context.Context, viewer *auth.Viewer, forumID, page, perPage int64) (TopicPage, error) {
	forum, err := s.GetForum(ctx, viewer, forumID)
	if err != nil {
		return TopicPage{}, err
	}
	category, err := s.store.GetCategoryByID(ctx, forum.CategoryID)
	if errors.Is(err, store.ErrNotFound) {
		return TopicPage{}, store.ErrNotFound
	}
	if err != nil {
		return TopicPage{}, err
	}
	var parent *store.Forum
	if forum.ParentForumID != nil {
		parentForum, err := s.GetForum(ctx, viewer, *forum.ParentForumID)
		switch {
		case err == nil && parentForum.CategoryID == forum.CategoryID:
			parent = &parentForum
		case err == nil, errors.Is(err, store.ErrNotFound):
		default:
			return TopicPage{}, err
		}
	}
	if page < 1 {
		page = 1
	}
	if perPage <= 0 {
		return TopicPage{}, store.ErrInvalidPagination
	}
	permissions, err := s.access.forumPermissions(ctx, viewer, forum)
	if err != nil {
		return TopicPage{}, err
	}
	canModerate := permissions.Has(PermissionModerate)
	var total int64
	if canModerate {
		total, err = s.store.CountTopicsByForumForModeration(ctx, forum.ID)
	} else {
		total, err = s.store.CountTopicsByForum(ctx, forum.ID)
	}
	if err != nil {
		return TopicPage{}, err
	}
	var totalPages int64
	if total > 0 {
		totalPages = (total-1)/perPage + 1
	}
	if page > totalPages && !(page == 1 && totalPages == 0) {
		return TopicPage{}, ErrPageOutOfRange
	}
	offset := (page - 1) * perPage
	var topics []store.Topic
	if canModerate {
		topics, err = s.store.ListTopicsByForumForModeration(ctx, forum.ID, perPage, offset)
	} else {
		topics, err = s.store.ListTopicsByForum(ctx, forum.ID, perPage, offset)
	}
	if err != nil {
		return TopicPage{}, err
	}
	userIDs := make([]string, 0, len(topics)*2)
	for _, topic := range topics {
		if topic.AuthorUserID != "" {
			userIDs = append(userIDs, topic.AuthorUserID)
		}
		if topic.LastPosterUserID != nil && *topic.LastPosterUserID != "" {
			userIDs = append(userIDs, *topic.LastPosterUserID)
		}
	}
	usernames, err := s.store.LookupUsernames(ctx, userIDs)
	if err != nil {
		return TopicPage{}, err
	}
	unreadStates, err := s.topicUnreadStates(ctx, viewer, forum.ID, topics)
	if err != nil {
		return TopicPage{}, err
	}
	listings := make([]TopicListing, 0, len(topics))
	for _, topic := range topics {
		listing := TopicListing{Topic: topic, Unread: unreadStates[topic.ID]}
		if username := usernames[topic.AuthorUserID]; username != "" {
			listing.Author = &UserSummary{ID: topic.AuthorUserID, Username: username}
		}
		if topic.LastPosterUserID != nil {
			if username := usernames[*topic.LastPosterUserID]; username != "" {
				listing.LastPoster = &UserSummary{ID: *topic.LastPosterUserID, Username: username}
			}
		}
		listings = append(listings, listing)
	}
	return TopicPage{
		Forum:       forum,
		Category:    category,
		ParentForum: parent,
		Topics:      listings,
		TotalTopics: total,
		Page:        page,
		PerPage:     perPage,
		TotalPages:  totalPages,
		CanModerate: canModerate,
	}, nil
}

func (s *Service) enrichForums(ctx context.Context, forums []store.Forum) ([]ForumListing, error) {
	listings := make([]ForumListing, len(forums))
	type pendingPoster struct {
		listingIndex int
		posterID     string
	}
	posters := make([]pendingPoster, 0, len(forums))
	userIDs := make([]string, 0, len(forums))
	for i, forum := range forums {
		listings[i].Forum = forum
		if forum.LastTopicID == nil {
			continue
		}
		topic, err := s.store.GetTopicByID(ctx, *forum.LastTopicID)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if topic.ForumID != forum.ID || topic.DeletedAt != nil || topic.MergedIntoTopicID != nil {
			continue
		}
		last := &LastPostSummary{
			TopicID:    topic.ID,
			TopicTitle: topic.Title,
			TopicSlug:  topic.Slug,
			PostID:     copyInt64Ptr(forum.LastPostID),
			At:         copyTimePtr(forum.LastPostAt),
		}
		if last.PostID == nil {
			last.PostID = copyInt64Ptr(topic.LastPostID)
		}
		if last.At == nil {
			last.At = copyTimePtr(topic.LastPostAt)
		}
		if last.At == nil {
			created := topic.CreatedAt
			last.At = &created
		}
		posterID := ""
		switch {
		case forum.LastPosterUserID != nil && *forum.LastPosterUserID != "":
			posterID = *forum.LastPosterUserID
		case topic.LastPosterUserID != nil && *topic.LastPosterUserID != "":
			posterID = *topic.LastPosterUserID
		default:
			posterID = topic.AuthorUserID
		}
		listings[i].LastPost = last
		if posterID != "" {
			posters = append(posters, pendingPoster{listingIndex: i, posterID: posterID})
			userIDs = append(userIDs, posterID)
		}
	}
	if len(userIDs) == 0 {
		return listings, nil
	}
	usernames, err := s.store.LookupUsernames(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	for _, pending := range posters {
		if username := usernames[pending.posterID]; username != "" {
			listings[pending.listingIndex].LastPost.Author = &UserSummary{
				ID:       pending.posterID,
				Username: username,
			}
		}
	}
	return listings, nil
}

func orderForumListings(listings []ForumListing) []ForumListing {
	if len(listings) <= 1 {
		if len(listings) == 1 {
			listings[0].Depth = 0
		}
		return listings
	}
	byParent := make(map[int64][]ForumListing)
	for _, listing := range listings {
		key := int64(0)
		if listing.Forum.ParentForumID != nil {
			key = *listing.Forum.ParentForumID
		}
		byParent[key] = append(byParent[key], listing)
	}
	for key := range byParent {
		siblings := byParent[key]
		sort.Slice(siblings, func(i, j int) bool {
			if siblings[i].Forum.Position != siblings[j].Forum.Position {
				return siblings[i].Forum.Position < siblings[j].Forum.Position
			}
			return siblings[i].Forum.ID < siblings[j].Forum.ID
		})
		byParent[key] = siblings
	}
	ordered := make([]ForumListing, 0, len(listings))
	visited := make(map[int64]bool, len(listings))
	var walk func(parentID int64, depth int)
	walk = func(parentID int64, depth int) {
		for _, listing := range byParent[parentID] {
			if visited[listing.Forum.ID] || depth > 8 {
				continue
			}
			visited[listing.Forum.ID] = true
			listing.Depth = depth
			ordered = append(ordered, listing)
			walk(listing.Forum.ID, depth+1)
		}
	}
	walk(0, 0)
	for _, listing := range listings {
		if visited[listing.Forum.ID] {
			continue
		}
		listing.Depth = 0
		ordered = append(ordered, listing)
	}
	return ordered
}

func copyInt64Ptr(value *int64) *int64 {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func copyTimePtr(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
