package seed

import (
	"context"
	"fmt"
	"time"

	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
)

func applyStarterBoard(ctx context.Context, tx store.Store) error {
	categories, err := tx.ListCategories(ctx)
	if err != nil {
		return fmt.Errorf("look up existing categories: %w", err)
	}
	if len(categories) > 0 {
		return nil
	}

	now := time.Now().UTC()
	category, err := tx.CreateCategory(ctx, store.Category{
		Title:     "Community",
		Slug:      "community",
		IsVisible: true,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		return fmt.Errorf("create starter category: %w", err)
	}
	forum, err := tx.CreateForum(ctx, store.Forum{
		CategoryID:  category.ID,
		Title:       "General Discussion",
		Slug:        "general-discussion",
		Description: "Introduce yourself, ask questions, and share what’s on your mind.",
		CreatedAt:   now,
		UpdatedAt:   now,
	})
	if err != nil {
		return fmt.Errorf("create starter forum: %w", err)
	}
	for _, slug := range []string{"guests", "registered"} {
		group, err := tx.GetGroupBySlug(ctx, slug)
		if err != nil {
			return fmt.Errorf("look up starter forum group %q: %w", slug, err)
		}
		for _, permission := range DefaultForumPermissions[slug] {
			if err := tx.EnsureForumPermission(ctx, forum.ID, group.ID, permission); err != nil {
				return fmt.Errorf("grant starter forum permission %q to %q: %w", permission, slug, err)
			}
		}
	}
	return seedWelcomeTopic(ctx, tx, forum.ID, now)
}

func seedWelcomeTopic(ctx context.Context, tx store.Store, forumID int64, now time.Time) error {
	const title = "Welcome to the forum!"
	const body = "Thanks for joining us. Reply here to introduce yourself, or start a topic to ask a question or share something with the community.\n\nPlease treat other members with respect and give new topics a descriptive title."
	// This attribution has an empty email and an invalid password hash. The
	// dotted name also falls outside the set accepted for registration.
	author, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("generate starter author ID: %w", err)
	}
	authorID := author.String()
	if err := tx.CreateStarterAuthor(ctx, authorID, "Board.Team", now); err != nil {
		return fmt.Errorf("create starter topic author: %w", err)
	}
	if _, err := tx.EnsureUserProfile(ctx, authorID); err != nil {
		return fmt.Errorf("create starter author profile: %w", err)
	}
	topic, err := tx.CreateTopic(ctx, store.Topic{
		ForumID:        forumID,
		AuthorUserID:   authorID,
		Title:          title,
		Slug:           "welcome-to-the-forum",
		IsPinned:       true,
		PinnedAt:       &now,
		NextPostNumber: 2,
		CreatedAt:      now,
		UpdatedAt:      now,
	})
	if err != nil {
		return fmt.Errorf("create welcome topic: %w", err)
	}
	post, err := tx.CreatePost(ctx, store.Post{
		TopicID:      topic.ID,
		ForumID:      forumID,
		AuthorUserID: authorID,
		PostNumber:   1,
		BodyMD:       body,
		BodyHTML:     markdown.Render(body),
		CreatedAt:    now,
		UpdatedAt:    now,
	})
	if err != nil {
		return fmt.Errorf("create welcome post: %w", err)
	}
	if _, err := tx.SetTopicFirstPost(ctx, topic.ID, post.ID, now, authorID); err != nil {
		return fmt.Errorf("record first post for welcome topic: %w", err)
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
		return fmt.Errorf("update starter forum counters: %w", err)
	}
	if _, err := tx.IncrementUserPostStats(ctx, authorID, 1, 1, now); err != nil {
		return fmt.Errorf("update starter author counters: %w", err)
	}
	if err := search.SyncPost(ctx, tx, post, title); err != nil {
		return fmt.Errorf("index welcome post: %w", err)
	}
	return nil
}
