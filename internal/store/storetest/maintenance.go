package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runMaintenance(t *testing.T, factory Factory) {
	t.Helper()
	t.Run("maintenance_recount_queries", func(t *testing.T) {
		ctx := context.Background()
		s, userID := factory(t)
		now := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
		profile, err := s.EnsureUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		ids, err := s.ListUserProfileIDs(ctx)
		if err != nil || len(ids) != 1 || ids[0] != userID {
			t.Fatalf("ListUserProfileIDs = %v, %v", ids, err)
		}
		category, err := s.CreateCategory(ctx, store.Category{Title: "Maint", Slug: "maint", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		board, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Maint", Slug: "maint"})
		if err != nil {
			t.Fatal(err)
		}
		createTopicWithPost := func(slug string) (store.Topic, store.Post) {
			t.Helper()
			topic, err := s.CreateTopic(ctx, store.Topic{
				ForumID: board.ID, AuthorUserID: userID, Title: slug, Slug: slug,
				NextPostNumber: 2, CreatedAt: now, UpdatedAt: now,
			})
			if err != nil {
				t.Fatal(err)
			}
			post, err := s.CreatePost(ctx, store.Post{
				TopicID: topic.ID, ForumID: board.ID, AuthorUserID: userID, PostNumber: 1,
				BodyMD: "body", BodyHTML: "<p>body</p>", CreatedAt: now, UpdatedAt: now,
			})
			if err != nil {
				t.Fatal(err)
			}
			return topic, post
		}
		topic1, _ := createTopicWithPost("topic-one")
		topic2, post2 := createTopicWithPost("topic-two")
		topic3, _ := createTopicWithPost("topic-three")
		if _, err := s.MarkTopicMerged(ctx, topic3.ID, topic1.ID, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		counts, err := s.GetUserPostCounts(ctx, userID)
		if err != nil || counts.PostCount != 2 || counts.TopicCount != 2 {
			t.Fatalf("GetUserPostCounts before delete = %+v, %v", counts, err)
		}
		if _, err := s.SoftDeleteTopic(ctx, topic2.ID, userID, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SoftDeletePost(ctx, post2.ID, userID, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		counts, err = s.GetUserPostCounts(ctx, userID)
		if err != nil || counts.PostCount != 1 || counts.TopicCount != 1 {
			t.Fatalf("GetUserPostCounts after delete/merge = %+v, %v", counts, err)
		}
		topics, err := s.ListAllTopics(ctx)
		if err != nil || len(topics) != 3 || topics[0].ID != topic1.ID || topics[1].ID != topic2.ID || topics[2].ID != topic3.ID {
			t.Fatalf("ListAllTopics = %+v, %v", topics, err)
		}
		updatedAt := now.Add(2 * time.Hour)
		updated, err := s.UpdateUserPostCounts(ctx, userID, 7, 3, updatedAt)
		if err != nil {
			t.Fatal(err)
		}
		if updated.PostCount != 7 || updated.TopicCount != 3 || !updated.UpdatedAt.Equal(updatedAt) ||
			updated.CreatedAt != profile.CreatedAt || updated.LastActiveAt != nil {
			t.Fatalf("UpdateUserPostCounts = %+v", updated)
		}
		got, err := s.GetUserProfile(ctx, userID)
		if err != nil || got.PostCount != 7 || got.TopicCount != 3 {
			t.Fatalf("GetUserProfile after update = %+v, %v", got, err)
		}
		if _, err := s.UpdateUserPostCounts(ctx, "00000000-0000-0000-0000-000000000000", 1, 1, updatedAt); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateUserPostCounts missing error = %v, want ErrNotFound", err)
		}
	})
}
