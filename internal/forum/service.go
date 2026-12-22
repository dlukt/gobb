package forum

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
)

// Service exposes board read queries filtered by the viewer's effective forum
// permissions. Hidden resources are reported as store.ErrNotFound so callers
// do not reveal their existence.
type Service struct {
	store  store.Store
	access *Authorizer

	media          storage.Store
	maxUploadBytes int64

	viewMu        sync.Mutex
	viewSeen      map[string]*viewEntry
	nextViewPrune time.Time
}

// NewService returns a board read service backed by st.
func NewService(st store.Store) *Service {
	return &Service{
		store:    st,
		access:   NewAuthorizer(st),
		viewSeen: make(map[string]*viewEntry),
	}
}

// Authorizer returns the service's central permission resolver.
func (s *Service) Authorizer() *Authorizer {
	return s.access
}

// CategoryVisible reports whether category may be shown to viewer. Hidden
// categories are visible to administrators only.
func CategoryVisible(viewer *auth.Viewer, category store.Category) bool {
	return viewer.IsAdmin() || category.IsVisible
}

// ListCategories returns categories visible to viewer in board order.
func (s *Service) ListCategories(ctx context.Context, viewer *auth.Viewer) ([]store.Category, error) {
	categories, err := s.store.ListCategories(ctx)
	if err != nil {
		return nil, err
	}
	if viewer.IsAdmin() {
		return categories, nil
	}
	visible := make([]store.Category, 0, len(categories))
	for _, category := range categories {
		if CategoryVisible(viewer, category) {
			visible = append(visible, category)
		}
	}
	return visible, nil
}

// GetCategory returns a visible category by ID.
func (s *Service) GetCategory(ctx context.Context, viewer *auth.Viewer, id int64) (store.Category, error) {
	category, err := s.store.GetCategoryByID(ctx, id)
	if err != nil {
		return store.Category{}, err
	}
	if !CategoryVisible(viewer, category) {
		return store.Category{}, store.ErrNotFound
	}
	return category, nil
}

// GetCategoryBySlug returns a visible category by slug.
func (s *Service) GetCategoryBySlug(ctx context.Context, viewer *auth.Viewer, slug string) (store.Category, error) {
	category, err := s.store.GetCategoryBySlug(ctx, slug)
	if err != nil {
		return store.Category{}, err
	}
	if !CategoryVisible(viewer, category) {
		return store.Category{}, store.ErrNotFound
	}
	return category, nil
}

// ListForums returns all forums visible to viewer in board order.
func (s *Service) ListForums(ctx context.Context, viewer *auth.Viewer) ([]store.Forum, error) {
	forums, err := s.store.ListForums(ctx)
	if err != nil {
		return nil, err
	}
	if len(forums) == 0 || viewer.IsAdmin() {
		return forums, nil
	}
	visibility, err := s.access.ViewableForums(ctx, viewer)
	if err != nil {
		return nil, err
	}
	visible := make([]store.Forum, 0, len(forums))
	for _, forum := range forums {
		if visibility.Contains(forum.ID) {
			visible = append(visible, forum)
		}
	}
	return visible, nil
}

// ListForumsByCategory returns the forums in category visible to viewer.
func (s *Service) ListForumsByCategory(ctx context.Context, viewer *auth.Viewer, categoryID int64) ([]store.Forum, error) {
	if _, err := s.GetCategory(ctx, viewer, categoryID); err != nil {
		return nil, err
	}
	forums, err := s.store.ListForumsByCategory(ctx, categoryID)
	if err != nil {
		return nil, err
	}
	if len(forums) == 0 || viewer.IsAdmin() {
		return forums, nil
	}
	visibility, err := s.access.ViewableForums(ctx, viewer)
	if err != nil {
		return nil, err
	}
	visible := make([]store.Forum, 0, len(forums))
	for _, forum := range forums {
		if visibility.Contains(forum.ID) {
			visible = append(visible, forum)
		}
	}
	return visible, nil
}

// GetForum returns a forum visible to viewer by ID.
func (s *Service) GetForum(ctx context.Context, viewer *auth.Viewer, id int64) (store.Forum, error) {
	forum, err := s.store.GetForumByID(ctx, id)
	if err != nil {
		return store.Forum{}, err
	}
	permissions, err := s.permissionsForForum(ctx, viewer, forum)
	if err != nil {
		return store.Forum{}, err
	}
	if !permissions.Has(PermissionView) {
		return store.Forum{}, store.ErrNotFound
	}
	return forum, nil
}

// GetForumByCategoryAndSlug returns a visible forum by category and slug.
func (s *Service) GetForumByCategoryAndSlug(ctx context.Context, viewer *auth.Viewer, categoryID int64, slug string) (store.Forum, error) {
	forum, err := s.store.GetForumByCategoryAndSlug(ctx, categoryID, slug)
	if err != nil {
		return store.Forum{}, err
	}
	permissions, err := s.permissionsForForum(ctx, viewer, forum)
	if err != nil {
		return store.Forum{}, err
	}
	if !permissions.Has(PermissionView) {
		return store.Forum{}, store.ErrNotFound
	}
	return forum, nil
}

// ListTopics returns one page of topics in a visible forum.
func (s *Service) ListTopics(ctx context.Context, viewer *auth.Viewer, forumID, limit, offset int64) ([]store.Topic, error) {
	if _, err := s.GetForum(ctx, viewer, forumID); err != nil {
		return nil, err
	}
	return s.store.ListTopicsByForum(ctx, forumID, limit, offset)
}

// CountTopics returns the visible topic count for a forum.
func (s *Service) CountTopics(ctx context.Context, viewer *auth.Viewer, forumID int64) (int64, error) {
	if _, err := s.GetForum(ctx, viewer, forumID); err != nil {
		return 0, err
	}
	return s.store.CountTopicsByForum(ctx, forumID)
}

// GetTopic returns a topic whose forum is visible to viewer. Deleted topics are
// hidden unless the viewer has moderate permission on the forum.
func (s *Service) GetTopic(ctx context.Context, viewer *auth.Viewer, id int64) (store.Topic, error) {
	topic, err := s.store.GetTopicByID(ctx, id)
	if err != nil {
		return store.Topic{}, err
	}
	permissions, err := s.permissionsForForumID(ctx, viewer, topic.ForumID)
	if err != nil {
		return store.Topic{}, err
	}
	return visibleTopic(topic, permissions)
}

// GetTopicBySlug returns a topic by forum and slug with the same visibility
// rules as GetTopic.
func (s *Service) GetTopicBySlug(ctx context.Context, viewer *auth.Viewer, forumID int64, slug string) (store.Topic, error) {
	permissions, err := s.permissionsForForumID(ctx, viewer, forumID)
	if err != nil {
		return store.Topic{}, err
	}
	if !permissions.Has(PermissionView) {
		return store.Topic{}, store.ErrNotFound
	}
	topic, err := s.store.GetTopicBySlug(ctx, forumID, slug)
	if err != nil {
		return store.Topic{}, err
	}
	return visibleTopic(topic, permissions)
}

func visibleTopic(topic store.Topic, permissions PermissionSet) (store.Topic, error) {
	if !permissions.Has(PermissionView) {
		return store.Topic{}, store.ErrNotFound
	}
	if topic.DeletedAt != nil && !permissions.Has(PermissionModerate) {
		return store.Topic{}, store.ErrNotFound
	}
	return topic, nil
}

// ListPosts returns one page of visible posts in a visible topic, retrying if
// the topic moves to a forum the viewer cannot see while the query runs.
func (s *Service) ListPosts(ctx context.Context, viewer *auth.Viewer, topicID, limit, offset int64) ([]store.Post, error) {
	for attempt := 0; attempt < 5; attempt++ {
		topic, err := s.GetTopic(ctx, viewer, topicID)
		if err != nil {
			return nil, err
		}
		posts, err := s.store.ListPostsByTopic(ctx, topicID, limit, offset)
		if err != nil {
			return nil, err
		}
		placementOK := true
		for _, post := range posts {
			if post.ForumID != topic.ForumID {
				placementOK = false
				break
			}
		}
		if !placementOK {
			continue
		}
		current, err := s.GetTopic(ctx, viewer, topicID)
		if err != nil {
			return nil, err
		}
		if sameReadPlacement(topic, current) {
			return posts, nil
		}
	}
	return nil, store.ErrNotFound
}

// CountPosts returns the visible post count for a visible topic.
func (s *Service) CountPosts(ctx context.Context, viewer *auth.Viewer, topicID int64) (int64, error) {
	if _, err := s.GetTopic(ctx, viewer, topicID); err != nil {
		return 0, err
	}
	return s.store.CountPostsByTopic(ctx, topicID)
}

// GetPost returns a post whose forum and topic are visible to viewer. Deleted
// posts and posts in deleted topics are hidden unless the viewer can moderate.
func (s *Service) GetPost(ctx context.Context, viewer *auth.Viewer, id int64) (store.Post, error) {
	post, err := s.store.GetPostByID(ctx, id)
	if err != nil {
		return store.Post{}, err
	}
	topic, err := s.store.GetTopicByID(ctx, post.TopicID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	if topic.ForumID != post.ForumID {
		return store.Post{}, store.ErrNotFound
	}
	forum, err := s.store.GetForumByID(ctx, topic.ForumID)
	if errors.Is(err, store.ErrNotFound) {
		return store.Post{}, store.ErrNotFound
	}
	if err != nil {
		return store.Post{}, err
	}
	permissions, err := s.access.forumPermissions(ctx, viewer, forum)
	if err != nil {
		return store.Post{}, err
	}
	if !permissions.Has(PermissionView) {
		return store.Post{}, store.ErrNotFound
	}
	if post.DeletedAt != nil && !permissions.Has(PermissionModerate) {
		return store.Post{}, store.ErrNotFound
	}
	if topic.DeletedAt != nil && !permissions.Has(PermissionModerate) {
		return store.Post{}, store.ErrNotFound
	}
	return post, nil
}

func (s *Service) permissionsForForum(ctx context.Context, viewer *auth.Viewer, forum store.Forum) (PermissionSet, error) {
	return s.access.forumPermissions(ctx, viewer, forum)
}

func (s *Service) permissionsForForumID(ctx context.Context, viewer *auth.Viewer, forumID int64) (PermissionSet, error) {
	forum, err := s.store.GetForumByID(ctx, forumID)
	if errors.Is(err, store.ErrNotFound) {
		return PermissionSet{}, nil
	}
	if err != nil {
		return nil, err
	}
	return s.permissionsForForum(ctx, viewer, forum)
}
