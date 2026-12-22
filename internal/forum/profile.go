package forum

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
)

const (
	profileRecentLimit   int64 = 5
	profileExcerptLength       = 160
)

// Profile is the public identity and biography shown on a member profile.
type Profile struct {
	UserID          string
	Username        string
	AvatarKey       *string
	AvatarUpdatedAt *time.Time
	JoinedAt        time.Time
	Bio             string
	Location        string
	Website         string
	SignatureMD     string
	SignatureHTML   string
	PostCount       int64
	TopicCount      int64
}

// ProfileTopic is a topic authored by the profile owner.
type ProfileTopic struct {
	Topic      store.Topic
	ForumTitle string
	ForumSlug  string
}

// ProfilePost is a post authored by the profile owner with display context.
type ProfilePost struct {
	Post       store.Post
	TopicTitle string
	TopicSlug  string
	ForumTitle string
	ForumSlug  string
	Excerpt    string
}

// PublicProfile is the profile page view model returned by the service.
type PublicProfile struct {
	Profile      Profile
	RecentTopics []ProfileTopic
	RecentPosts  []ProfilePost
}

// GetPublicProfile returns a user's public profile and recent content limited
// to forums visible to viewer.
func (s *Service) GetPublicProfile(ctx context.Context, viewer *auth.Viewer, userID string) (PublicProfile, error) {
	summaries, err := s.store.LookupUserSummaries(ctx, []string{userID})
	if err != nil {
		return PublicProfile{}, err
	}
	summary, ok := summaries[userID]
	if !ok {
		return PublicProfile{}, store.ErrNotFound
	}
	userProfile, err := s.store.GetUserProfile(ctx, userID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return PublicProfile{}, err
	}
	if errors.Is(err, store.ErrNotFound) {
		userProfile = store.UserProfile{UserID: userID, PostCount: summary.PostCount}
	}

	visibility, err := s.access.ViewableForums(ctx, viewer)
	if err != nil {
		return PublicProfile{}, err
	}
	var forumIDs []int64
	if visibility.All {
		forums, err := s.store.ListForums(ctx)
		if err != nil {
			return PublicProfile{}, err
		}
		forumIDs = make([]int64, 0, len(forums))
		for _, forum := range forums {
			forumIDs = append(forumIDs, forum.ID)
		}
	} else {
		forumIDs = make([]int64, 0, len(visibility.IDs))
		for id := range visibility.IDs {
			forumIDs = append(forumIDs, id)
		}
	}
	sort.Slice(forumIDs, func(i, j int) bool { return forumIDs[i] < forumIDs[j] })

	markdownConfig, err := s.markdownConfig(ctx)
	if err != nil {
		return PublicProfile{}, err
	}
	renderer := markdown.NewWithConfig(markdownConfig)
	result := PublicProfile{
		Profile: Profile{
			UserID:          userID,
			Username:        summary.Username,
			AvatarKey:       userProfile.AvatarKey,
			AvatarUpdatedAt: userProfile.AvatarUpdatedAt,
			JoinedAt:        summary.JoinedAt,
			Bio:             userProfile.Bio,
			Location:        userProfile.Location,
			Website:         userProfile.Website,
			SignatureMD:     userProfile.SignatureMD,
			SignatureHTML:   userProfile.SignatureHTML,
			PostCount:       userProfile.PostCount,
			TopicCount:      userProfile.TopicCount,
		},
		RecentTopics: []ProfileTopic{},
		RecentPosts:  []ProfilePost{},
	}
	if len(forumIDs) == 0 {
		return result, nil
	}
	recentTopics, err := s.store.ListRecentTopicsByAuthor(ctx, userID, forumIDs, profileRecentLimit)
	if err != nil {
		return PublicProfile{}, err
	}
	for _, recent := range recentTopics {
		result.RecentTopics = append(result.RecentTopics, ProfileTopic{
			Topic:      recent.Topic,
			ForumTitle: recent.ForumTitle,
			ForumSlug:  recent.ForumSlug,
		})
	}
	recentPosts, err := s.store.ListRecentPostsByAuthor(ctx, userID, forumIDs, profileRecentLimit)
	if err != nil {
		return PublicProfile{}, err
	}
	for _, recent := range recentPosts {
		result.RecentPosts = append(result.RecentPosts, ProfilePost{
			Post:       recent.Post,
			TopicTitle: recent.TopicTitle,
			TopicSlug:  recent.TopicSlug,
			ForumTitle: recent.ForumTitle,
			ForumSlug:  recent.ForumSlug,
			Excerpt:    excerptText(renderer.PlainText(recent.Post.BodyMD), profileExcerptLength),
		})
	}
	return result, nil
}

func excerptText(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
