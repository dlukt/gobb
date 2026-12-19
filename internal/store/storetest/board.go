package storetest

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runBoard(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("user_profiles_and_settings", func(t *testing.T) {
		s, userID := factory(t)
		if _, err := s.GetUserProfile(ctx, userID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("initial GetUserProfile error = %v, want ErrNotFound", err)
		}
		profile, err := s.EnsureUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if profile.UserID != userID || profile.AvatarKey != nil || profile.AvatarUpdatedAt != nil ||
			profile.Bio != "" || profile.Location != "" || profile.Website != "" ||
			profile.SignatureMD != "" || profile.SignatureHTML != "" || profile.LastActiveAt != nil ||
			profile.PostCount != 0 || profile.TopicCount != 0 ||
			profile.CreatedAt.IsZero() || profile.UpdatedAt.IsZero() {
			t.Fatalf("EnsureUserProfile = %+v", profile)
		}
		initialized, err := s.UserDefaultsInitialized(ctx, userID)
		if err != nil || initialized {
			t.Fatalf("UserDefaultsInitialized after EnsureUserProfile = %t, %v", initialized, err)
		}
		if _, err := s.UserDefaultsInitialized(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UserDefaultsInitialized missing error = %v, want ErrNotFound", err)
		}
		if err := s.MarkUserDefaultsInitialized(ctx, userID); err != nil {
			t.Fatal(err)
		}
		initialized, err = s.UserDefaultsInitialized(ctx, userID)
		if err != nil || !initialized {
			t.Fatalf("UserDefaultsInitialized after mark = %t, %v", initialized, err)
		}
		if err := s.MarkUserDefaultsInitialized(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("MarkUserDefaultsInitialized missing error = %v, want ErrNotFound", err)
		}
		again, err := s.EnsureUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if !again.CreatedAt.Equal(profile.CreatedAt) || !again.UpdatedAt.Equal(profile.UpdatedAt) {
			t.Fatalf("EnsureUserProfile changed existing row: %+v vs %+v", again, profile)
		}
		profileUpdatedAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
		updatedProfile, err := s.UpdateUserProfile(ctx, store.UserProfile{
			UserID:        userID,
			Bio:           "Bio text",
			Location:      "Earth",
			Website:       "https://example.com",
			SignatureMD:   "**sig**",
			SignatureHTML: "<p><strong>sig</strong></p>",
			UpdatedAt:     profileUpdatedAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		if updatedProfile.UserID != userID || updatedProfile.Bio != "Bio text" ||
			updatedProfile.Location != "Earth" || updatedProfile.Website != "https://example.com" ||
			updatedProfile.SignatureMD != "**sig**" ||
			updatedProfile.SignatureHTML != "<p><strong>sig</strong></p>" ||
			!updatedProfile.CreatedAt.Equal(profile.CreatedAt) ||
			!updatedProfile.UpdatedAt.Equal(profileUpdatedAt) ||
			updatedProfile.PostCount != 0 || updatedProfile.TopicCount != 0 {
			t.Fatalf("UpdateUserProfile = %+v", updatedProfile)
		}
		gotProfile, err := s.GetUserProfile(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if gotProfile != updatedProfile {
			t.Fatalf("GetUserProfile after update = %+v, want %+v", gotProfile, updatedProfile)
		}
		if initialized, err := s.UserDefaultsInitialized(ctx, userID); err != nil || !initialized {
			t.Fatalf("UserDefaultsInitialized after profile update = %t, %v", initialized, err)
		}
		summaries, err := s.LookupUserSummaries(ctx, []string{userID})
		if err != nil {
			t.Fatal(err)
		}
		summary, ok := summaries[userID]
		if !ok || summary.SignatureMD != "**sig**" ||
			summary.SignatureHTML != "<p><strong>sig</strong></p>" {
			t.Fatalf("LookupUserSummaries signature = %+v, ok=%t", summary, ok)
		}
		if _, err := s.UpdateUserProfile(ctx, store.UserProfile{
			UserID: "00000000-0000-0000-0000-000000000000",
		}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateUserProfile missing error = %v, want ErrNotFound", err)
		}

		if _, err := s.GetUserSettings(ctx, userID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("initial GetUserSettings error = %v, want ErrNotFound", err)
		}
		settings, err := s.EnsureUserSettings(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if settings.UserID != userID || settings.Timezone != "UTC" || settings.Theme != "system" ||
			settings.PostsPerPage != nil || !settings.AutoSubscribeOwn ||
			!settings.NotifyReply || !settings.NotifyQuote || !settings.NotifyMention ||
			!settings.NotifyPM || settings.UpdatedAt.IsZero() {
			t.Fatalf("EnsureUserSettings = %+v", settings)
		}
		settingsAgain, err := s.EnsureUserSettings(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if !settingsAgain.UpdatedAt.Equal(settings.UpdatedAt) {
			t.Fatalf("EnsureUserSettings changed existing row: %+v vs %+v", settingsAgain, settings)
		}
		settingsUpdatedAt := time.Date(2026, 2, 3, 5, 6, 7, 0, time.UTC)
		settings.PostsPerPage = int64Ptr(25)
		settings.Timezone = "Europe/Berlin"
		settings.Theme = "dark"
		settings.AutoSubscribeOwn = false
		settings.NotifyReply = false
		settings.NotifyQuote = false
		settings.NotifyMention = false
		settings.NotifyPM = false
		settings.UpdatedAt = settingsUpdatedAt
		updatedSettings, err := s.UpdateUserSettings(ctx, settings)
		if err != nil {
			t.Fatal(err)
		}
		if updatedSettings.UserID != userID || updatedSettings.Timezone != "Europe/Berlin" ||
			updatedSettings.Theme != "dark" || updatedSettings.PostsPerPage == nil ||
			*updatedSettings.PostsPerPage != 25 || updatedSettings.AutoSubscribeOwn ||
			updatedSettings.NotifyReply || updatedSettings.NotifyQuote ||
			updatedSettings.NotifyMention || updatedSettings.NotifyPM ||
			!updatedSettings.UpdatedAt.Equal(settingsUpdatedAt) {
			t.Fatalf("UpdateUserSettings = %+v", updatedSettings)
		}
		gotSettings, err := s.GetUserSettings(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if gotSettings.Theme != "dark" || gotSettings.PostsPerPage == nil || *gotSettings.PostsPerPage != 25 {
			t.Fatalf("GetUserSettings after update = %+v", gotSettings)
		}
		updatedSettings.PostsPerPage = nil
		clearedSettings, err := s.UpdateUserSettings(ctx, updatedSettings)
		if err != nil {
			t.Fatal(err)
		}
		if clearedSettings.PostsPerPage != nil {
			t.Fatalf("UpdateUserSettings cleared PostsPerPage = %+v", clearedSettings.PostsPerPage)
		}
		if _, err := s.UpdateUserSettings(ctx, store.UserSettings{
			UserID: "00000000-0000-0000-0000-000000000000",
		}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateUserSettings missing error = %v, want ErrNotFound", err)
		}
	})

	t.Run("recent_profile_content", func(t *testing.T) {
		s, userID := factory(t)
		base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		category, err := s.CreateCategory(ctx, store.Category{Title: "Cat", Slug: "cat", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		forum1, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Forum One", Slug: "forum-one"})
		if err != nil {
			t.Fatal(err)
		}
		forum2, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Forum Two", Slug: "forum-two"})
		if err != nil {
			t.Fatal(err)
		}
		forum3, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Forum Three", Slug: "forum-three"})
		if err != nil {
			t.Fatal(err)
		}

		oldTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forum1.ID, AuthorUserID: userID, Title: "Old topic", Slug: "old-topic",
			CreatedAt: base, UpdatedAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		newTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forum2.ID, AuthorUserID: userID, Title: "New topic", Slug: "new-topic",
			CreatedAt: base.Add(2 * time.Hour), UpdatedAt: base.Add(2 * time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		privateTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forum3.ID, AuthorUserID: userID, Title: "Private topic", Slug: "private-topic",
			CreatedAt: base.Add(time.Hour), UpdatedAt: base.Add(time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		deletedAt := base.Add(3 * time.Hour)
		deletedTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forum1.ID, AuthorUserID: userID, Title: "Deleted topic", Slug: "deleted-topic",
			DeletedAt: &deletedAt, CreatedAt: base.Add(3 * time.Hour), UpdatedAt: base.Add(3 * time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		mergedTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forum1.ID, AuthorUserID: userID, Title: "Merged topic", Slug: "merged-topic",
			MergedIntoTopicID: &oldTopic.ID, CreatedAt: base.Add(4 * time.Hour), UpdatedAt: base.Add(4 * time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		if mergedTopic.MergedIntoTopicID == nil {
			t.Fatal("merged topic pointer not persisted")
		}

		visibleForums := []int64{forum1.ID, forum2.ID}
		topics, err := s.ListRecentTopicsByAuthor(ctx, userID, visibleForums, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(topics) != 2 || topics[0].Topic.ID != newTopic.ID || topics[1].Topic.ID != oldTopic.ID {
			t.Fatalf("ListRecentTopicsByAuthor = %+v", topics)
		}
		if topics[0].ForumTitle != "Forum Two" || topics[0].ForumSlug != "forum-two" ||
			topics[1].ForumTitle != "Forum One" || topics[1].ForumSlug != "forum-one" {
			t.Fatalf("ListRecentTopicsByAuthor forum fields = %+v", topics)
		}
		if topics[0].Topic.CreatedAt.IsZero() || topics[0].Topic.NextPostNumber != 2 {
			t.Fatalf("ListRecentTopicsByAuthor topic fields = %+v", topics[0].Topic)
		}
		limitedTopics, err := s.ListRecentTopicsByAuthor(ctx, userID, visibleForums, 1)
		if err != nil || len(limitedTopics) != 1 || limitedTopics[0].Topic.ID != newTopic.ID {
			t.Fatalf("ListRecentTopicsByAuthor limit = %+v, %v", limitedTopics, err)
		}
		emptyTopics, err := s.ListRecentTopicsByAuthor(ctx, userID, nil, 10)
		if err != nil || len(emptyTopics) != 0 {
			t.Fatalf("ListRecentTopicsByAuthor empty forums = %+v, %v", emptyTopics, err)
		}
		if _, err := s.ListRecentTopicsByAuthor(ctx, userID, visibleForums, -1); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("ListRecentTopicsByAuthor negative limit = %v, want ErrInvalidPagination", err)
		}

		post1, err := s.CreatePost(ctx, store.Post{
			TopicID: oldTopic.ID, ForumID: forum1.ID, AuthorUserID: userID, PostNumber: 1,
			BodyMD: "First **post**", BodyHTML: "<p>First <strong>post</strong></p>",
			CreatedAt: base.Add(10 * time.Minute), UpdatedAt: base.Add(10 * time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		post2, err := s.CreatePost(ctx, store.Post{
			TopicID: newTopic.ID, ForumID: forum2.ID, AuthorUserID: userID, PostNumber: 1,
			BodyMD: "Second post", BodyHTML: "<p>Second post</p>",
			CreatedAt: base.Add(2*time.Hour + 5*time.Minute), UpdatedAt: base.Add(2*time.Hour + 5*time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreatePost(ctx, store.Post{
			TopicID: privateTopic.ID, ForumID: forum3.ID, AuthorUserID: userID, PostNumber: 1,
			BodyMD: "Private post", BodyHTML: "<p>Private post</p>",
			CreatedAt: base.Add(time.Hour + 5*time.Minute), UpdatedAt: base.Add(time.Hour + 5*time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
		deletedPostAt := base.Add(2*time.Hour + 10*time.Minute)
		if _, err := s.CreatePost(ctx, store.Post{
			TopicID: newTopic.ID, ForumID: forum2.ID, AuthorUserID: userID, PostNumber: 2,
			BodyMD: "Deleted post", BodyHTML: "<p>Deleted post</p>",
			DeletedAt: &deletedPostAt, CreatedAt: deletedPostAt, UpdatedAt: deletedPostAt,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreatePost(ctx, store.Post{
			TopicID: deletedTopic.ID, ForumID: forum1.ID, AuthorUserID: userID, PostNumber: 1,
			BodyMD: "Post in deleted topic", BodyHTML: "<p>Post in deleted topic</p>",
			CreatedAt: base.Add(3*time.Hour + 5*time.Minute), UpdatedAt: base.Add(3*time.Hour + 5*time.Minute),
		}); err != nil {
			t.Fatal(err)
		}

		posts, err := s.ListRecentPostsByAuthor(ctx, userID, visibleForums, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(posts) != 2 || posts[0].Post.ID != post2.ID || posts[1].Post.ID != post1.ID {
			t.Fatalf("ListRecentPostsByAuthor = %+v", posts)
		}
		if posts[0].TopicTitle != "New topic" || posts[0].TopicSlug != "new-topic" ||
			posts[0].ForumTitle != "Forum Two" || posts[0].ForumSlug != "forum-two" ||
			posts[0].Post.BodyMD != "Second post" || posts[0].Post.CreatedAt.IsZero() {
			t.Fatalf("ListRecentPostsByAuthor row fields = %+v", posts[0])
		}
		if posts[1].TopicTitle != "Old topic" || posts[1].ForumTitle != "Forum One" {
			t.Fatalf("ListRecentPostsByAuthor second row = %+v", posts[1])
		}
		limitedPosts, err := s.ListRecentPostsByAuthor(ctx, userID, visibleForums, 1)
		if err != nil || len(limitedPosts) != 1 || limitedPosts[0].Post.ID != post2.ID {
			t.Fatalf("ListRecentPostsByAuthor limit = %+v, %v", limitedPosts, err)
		}
		emptyPosts, err := s.ListRecentPostsByAuthor(ctx, userID, nil, 10)
		if err != nil || len(emptyPosts) != 0 {
			t.Fatalf("ListRecentPostsByAuthor empty forums = %+v, %v", emptyPosts, err)
		}
		if _, err := s.ListRecentPostsByAuthor(ctx, userID, visibleForums, -1); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("ListRecentPostsByAuthor negative limit = %v, want ErrInvalidPagination", err)
		}
	})

	t.Run("categories_and_forums", func(t *testing.T) {
		s, userID := factory(t)
		base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

		catLate, err := s.CreateCategory(ctx, store.Category{
			Title:       "Late",
			Slug:        "late",
			Description: "Third shown",
			Position:    2,
			IsVisible:   true,
		})
		if err != nil {
			t.Fatal(err)
		}
		catFirst, err := s.CreateCategory(ctx, store.Category{
			Title:     "General",
			Slug:      "general",
			Position:  0,
			IsVisible: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		catMid, err := s.CreateCategory(ctx, store.Category{
			Title:     "Hidden",
			Slug:      "hidden",
			Position:  1,
			IsVisible: false,
		})
		if err != nil {
			t.Fatal(err)
		}
		if catLate.ID == 0 || catFirst.ID == 0 || catMid.ID == 0 {
			t.Fatalf("category IDs not assigned: %+v %+v %+v", catLate, catFirst, catMid)
		}
		if _, err := s.CreateCategory(ctx, store.Category{Title: "Dup", Slug: "general", IsVisible: true}); err == nil {
			t.Fatal("CreateCategory duplicate slug succeeded unexpectedly")
		}
		if _, err := s.GetCategoryByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetCategoryByID missing error = %v, want ErrNotFound", err)
		}
		if _, err := s.GetCategoryBySlug(ctx, "missing"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetCategoryBySlug missing error = %v, want ErrNotFound", err)
		}
		bySlug, err := s.GetCategoryBySlug(ctx, "general")
		if err != nil {
			t.Fatal(err)
		}
		if bySlug != catFirst {
			t.Fatalf("GetCategoryBySlug = %+v, want %+v", bySlug, catFirst)
		}
		byID, err := s.GetCategoryByID(ctx, catMid.ID)
		if err != nil {
			t.Fatal(err)
		}
		if byID.Title != "Hidden" || byID.IsVisible {
			t.Fatalf("GetCategoryByID = %+v", byID)
		}
		categories, err := s.ListCategories(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(categories) != 3 || categories[0].Slug != "general" ||
			categories[1].Slug != "hidden" || categories[2].Slug != "late" {
			t.Fatalf("ListCategories order = %+v", categories)
		}

		root, err := s.CreateForum(ctx, store.Forum{
			CategoryID:       catFirst.ID,
			Title:            "Root",
			Slug:             "root",
			Description:      "Main forum",
			Position:         1,
			TopicCount:       4,
			PostCount:        9,
			LastTopicID:      int64Ptr(11),
			LastPostID:       int64Ptr(22),
			LastPostAt:       &base,
			LastPosterUserID: &userID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if root.ID == 0 || root.CategoryID != catFirst.ID || root.ParentForumID != nil ||
			root.Title != "Root" || root.Slug != "root" || root.Description != "Main forum" ||
			root.Position != 1 || root.IsArchived || root.TopicCount != 4 || root.PostCount != 9 ||
			root.LastTopicID == nil || *root.LastTopicID != 11 ||
			root.LastPostID == nil || *root.LastPostID != 22 ||
			root.LastPostAt == nil || !root.LastPostAt.Equal(base) ||
			root.LastPosterUserID == nil || *root.LastPosterUserID != userID ||
			root.CreatedAt.IsZero() || root.UpdatedAt.IsZero() {
			t.Fatalf("CreateForum = %+v", root)
		}
		sub, err := s.CreateForum(ctx, store.Forum{
			CategoryID:    catFirst.ID,
			ParentForumID: &root.ID,
			Title:         "Subforum",
			Slug:          "sub",
			Position:      0,
			IsArchived:    true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if sub.ParentForumID == nil || *sub.ParentForumID != root.ID || !sub.IsArchived {
			t.Fatalf("CreateForum sub = %+v", sub)
		}
		if _, err := s.CreateForum(ctx, store.Forum{
			CategoryID: catFirst.ID, Title: "Dup", Slug: "root",
		}); err == nil {
			t.Fatal("CreateForum duplicate per-category slug succeeded unexpectedly")
		}
		other, err := s.CreateForum(ctx, store.Forum{
			CategoryID: catLate.ID,
			Title:      "Other",
			Slug:       "other",
		})
		if err != nil {
			t.Fatal(err)
		}

		gotRoot, err := s.GetForumByID(ctx, root.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !sameForum(gotRoot, root) {
			t.Fatalf("GetForumByID = %+v, want %+v", gotRoot, root)
		}
		if _, err := s.GetForumByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetForumByID missing error = %v, want ErrNotFound", err)
		}
		byCategorySlug, err := s.GetForumByCategoryAndSlug(ctx, catFirst.ID, "sub")
		if err != nil {
			t.Fatal(err)
		}
		if !sameForum(byCategorySlug, sub) {
			t.Fatalf("GetForumByCategoryAndSlug = %+v, want %+v", byCategorySlug, sub)
		}
		if _, err := s.GetForumByCategoryAndSlug(ctx, catLate.ID, "sub"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetForumByCategoryAndSlug wrong category error = %v, want ErrNotFound", err)
		}
		catForums, err := s.ListForumsByCategory(ctx, catFirst.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(catForums) != 2 || catForums[0].ID != sub.ID || catForums[1].ID != root.ID {
			t.Fatalf("ListForumsByCategory order = %+v", catForums)
		}
		allForums, err := s.ListForums(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(allForums) != 3 || allForums[0].ID != sub.ID || allForums[1].ID != root.ID ||
			allForums[2].ID != other.ID {
			t.Fatalf("ListForums order = %+v", allForums)
		}

		lockedCat, err := s.LockCategoryByID(ctx, catFirst.ID)
		if err != nil || lockedCat != catFirst {
			t.Fatalf("LockCategoryByID = %+v, %v", lockedCat, err)
		}
		if _, err := s.LockCategoryByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("LockCategoryByID missing error = %v, want ErrNotFound", err)
		}
		catLateUpdatedAt := base.Add(time.Hour)
		catLate.Title = "Late updated"
		catLate.Slug = "late-updated"
		catLate.Description = "Updated description"
		catLate.IsVisible = true
		catLate.UpdatedAt = catLateUpdatedAt
		updatedCat, err := s.UpdateCategory(ctx, catLate)
		if err != nil {
			t.Fatal(err)
		}
		if updatedCat.ID != catLate.ID || updatedCat.Title != "Late updated" ||
			updatedCat.Slug != "late-updated" || updatedCat.Description != "Updated description" ||
			!updatedCat.IsVisible || !updatedCat.UpdatedAt.Equal(catLateUpdatedAt) {
			t.Fatalf("UpdateCategory = %+v", updatedCat)
		}
		if _, err := s.UpdateCategory(ctx, store.Category{ID: 999999, Title: "Missing", Slug: "missing", IsVisible: true}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateCategory missing error = %v, want ErrNotFound", err)
		}

		rootUpdatedAt := base.Add(2 * time.Hour)
		root.Title = "Root updated"
		root.Slug = "root-updated"
		root.Description = "Updated forum"
		root.Position = 3
		root.IsArchived = true
		root.UpdatedAt = rootUpdatedAt
		updatedRoot, err := s.UpdateForum(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		if updatedRoot.ID != root.ID || updatedRoot.Title != "Root updated" ||
			updatedRoot.Slug != "root-updated" || updatedRoot.Description != "Updated forum" ||
			updatedRoot.Position != 3 || !updatedRoot.IsArchived ||
			updatedRoot.TopicCount != root.TopicCount || updatedRoot.PostCount != root.PostCount ||
			!updatedRoot.UpdatedAt.Equal(rootUpdatedAt) {
			t.Fatalf("UpdateForum = %+v", updatedRoot)
		}
		if _, err := s.UpdateForum(ctx, store.Forum{ID: 999999, CategoryID: catFirst.ID, Title: "Missing", Slug: "missing"}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateForum missing error = %v, want ErrNotFound", err)
		}

		forumCount, err := s.CountForumsByCategory(ctx, catFirst.ID)
		if err != nil || forumCount != 2 {
			t.Fatalf("CountForumsByCategory = %d, %v, want 2", forumCount, err)
		}
		childCount, err := s.CountChildForums(ctx, root.ID)
		if err != nil || childCount != 1 {
			t.Fatalf("CountChildForums = %d, %v, want 1", childCount, err)
		}
		topic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: root.ID, AuthorUserID: userID, Title: "Stored topic", Slug: "stored-topic",
			CreatedAt: base, UpdatedAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		allTopicCount, err := s.CountAllTopicsByForum(ctx, root.ID)
		if err != nil || allTopicCount != 1 {
			t.Fatalf("CountAllTopicsByForum = %d, %v, want 1", allTopicCount, err)
		}
		deletedAt := base.Add(3 * time.Hour)
		if _, err := s.SoftDeleteTopic(ctx, topic.ID, userID, deletedAt); err != nil {
			t.Fatal(err)
		}
		allTopicCount, err = s.CountAllTopicsByForum(ctx, root.ID)
		if err != nil || allTopicCount != 1 {
			t.Fatalf("CountAllTopicsByForum deleted topic = %d, %v, want 1", allTopicCount, err)
		}
		visibleTopicCount, err := s.CountTopicsByForum(ctx, root.ID)
		if err != nil || visibleTopicCount != 0 {
			t.Fatalf("CountTopicsByForum deleted topic = %d, %v, want 0", visibleTopicCount, err)
		}

		if err := s.DeleteForum(ctx, other.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteForum(ctx, other.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("DeleteForum missing error = %v, want ErrNotFound", err)
		}
		if err := s.DeleteCategory(ctx, catLate.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.DeleteCategory(ctx, catLate.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("DeleteCategory missing error = %v, want ErrNotFound", err)
		}
	})

	t.Run("forum_permissions", func(t *testing.T) {
		s, _ := factory(t)
		category, err := s.CreateCategory(ctx, store.Category{Title: "Cat", Slug: "cat", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		publicForum, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Public", Slug: "public"})
		if err != nil {
			t.Fatal(err)
		}
		privateForum, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Private", Slug: "private"})
		if err != nil {
			t.Fatal(err)
		}
		guests, err := s.EnsureGroup(ctx, store.GroupSeed{Name: "Guests", Slug: "guests", IsSystem: true})
		if err != nil {
			t.Fatal(err)
		}
		registered, err := s.EnsureGroup(ctx, store.GroupSeed{Name: "Registered", Slug: "registered", IsSystem: true})
		if err != nil {
			t.Fatal(err)
		}

		if err := s.EnsureForumPermission(ctx, publicForum.ID, guests.ID, "view"); err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureForumPermission(ctx, publicForum.ID, guests.ID, "view"); err != nil {
			t.Fatalf("duplicate EnsureForumPermission: %v", err)
		}
		for _, permission := range []string{"view", "post_topic", "reply", "attach"} {
			if err := s.EnsureForumPermission(ctx, publicForum.ID, registered.ID, permission); err != nil {
				t.Fatal(err)
			}
		}

		has, err := s.HasForumPermission(ctx, publicForum.ID, guests.ID, "view")
		if err != nil {
			t.Fatal(err)
		}
		if !has {
			t.Fatal("HasForumPermission guests view = false, want true")
		}
		has, err = s.HasForumPermission(ctx, publicForum.ID, guests.ID, "reply")
		if err != nil {
			t.Fatal(err)
		}
		if has {
			t.Fatal("HasForumPermission guests reply = true, want false")
		}
		has, err = s.HasForumPermission(ctx, privateForum.ID, guests.ID, "view")
		if err != nil {
			t.Fatal(err)
		}
		if has {
			t.Fatal("HasForumPermission private guards view = true, want false")
		}

		permissions, err := s.ListForumPermissions(ctx, publicForum.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(permissions) != 5 {
			t.Fatalf("ListForumPermissions len = %d, want 5: %+v", len(permissions), permissions)
		}
		wantSorted := []store.ForumPermission{
			{ForumID: publicForum.ID, GroupID: guests.ID, Permission: "view"},
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "attach"},
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "post_topic"},
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "reply"},
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "view"},
		}
		for i, want := range wantSorted {
			if permissions[i] != want {
				t.Fatalf("ListForumPermissions[%d] = %+v, want %+v (all %+v)", i, permissions[i], want, permissions)
			}
		}
		seen := make(map[string]bool, len(permissions))
		for _, permission := range permissions {
			if permission.ForumID != publicForum.ID {
				t.Fatalf("permission forum ID = %d, want %d", permission.ForumID, publicForum.ID)
			}
			key := permission.Permission + ":" + groupSlug(permission.GroupID, guests.ID, registered.ID)
			seen[key] = true
		}
		for _, key := range []string{
			"view:guests", "view:registered", "post_topic:registered",
			"reply:registered", "attach:registered",
		} {
			if !seen[key] {
				t.Fatalf("ListForumPermissions missing %q: %+v", key, permissions)
			}
		}
		privatePermissions, err := s.ListForumPermissions(ctx, privateForum.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(privatePermissions) != 0 {
			t.Fatalf("private forum permissions = %+v, want empty", privatePermissions)
		}

		guestPermissions, err := s.ListForumPermissionsByGroup(ctx, guests.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(guestPermissions) != 1 || guestPermissions[0] != (store.ForumPermission{
			ForumID: publicForum.ID, GroupID: guests.ID, Permission: "view",
		}) {
			t.Fatalf("ListForumPermissionsByGroup guests = %+v", guestPermissions)
		}
		registeredPermissions, err := s.ListForumPermissionsByGroup(ctx, registered.ID)
		if err != nil {
			t.Fatal(err)
		}
		wantRegistered := []store.ForumPermission{
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "attach"},
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "post_topic"},
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "reply"},
			{ForumID: publicForum.ID, GroupID: registered.ID, Permission: "view"},
		}
		if len(registeredPermissions) != len(wantRegistered) {
			t.Fatalf("ListForumPermissionsByGroup registered = %+v, want %+v", registeredPermissions, wantRegistered)
		}
		for i, want := range wantRegistered {
			if registeredPermissions[i] != want {
				t.Fatalf("ListForumPermissionsByGroup registered[%d] = %+v, want %+v", i, registeredPermissions[i], want)
			}
		}
		emptyPermissions, err := s.ListForumPermissionsByGroup(ctx, 999999)
		if err != nil || len(emptyPermissions) != 0 {
			t.Fatalf("ListForumPermissionsByGroup unknown group = %+v, %v", emptyPermissions, err)
		}
	})

	t.Run("topics_and_posts", func(t *testing.T) {
		s, userID := factory(t)
		category, err := s.CreateCategory(ctx, store.Category{Title: "Cat", Slug: "cat", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		forum, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Forum", Slug: "forum"})
		if err != nil {
			t.Fatal(err)
		}
		otherForum, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Other", Slug: "other"})
		if err != nil {
			t.Fatal(err)
		}
		base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		pinnedAt := base.Add(-time.Hour)
		lockedAt := base.Add(-30 * time.Minute)
		later := base.Add(4 * time.Hour)

		oldTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID:      forum.ID,
			AuthorUserID: userID,
			Title:        "Old",
			Slug:         "old",
			CreatedAt:    base,
			UpdatedAt:    base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if oldTopic.NextPostNumber != 2 {
			t.Fatalf("default NextPostNumber = %d, want 2", oldTopic.NextPostNumber)
		}
		pinnedTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID:          forum.ID,
			AuthorUserID:     userID,
			Title:            "Pinned",
			Slug:             "pinned",
			IsPinned:         true,
			PinnedAt:         &pinnedAt,
			IsLocked:         true,
			LockedAt:         &lockedAt,
			MovedFromForumID: &otherForum.ID,
			LastPostAt:       &base,
			CreatedAt:        base,
			UpdatedAt:        base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !pinnedTopic.IsPinned || pinnedTopic.PinnedAt == nil || !pinnedTopic.PinnedAt.Equal(pinnedAt) ||
			!pinnedTopic.IsLocked || pinnedTopic.LockedAt == nil || !pinnedTopic.LockedAt.Equal(lockedAt) ||
			pinnedTopic.MovedFromForumID == nil || *pinnedTopic.MovedFromForumID != otherForum.ID {
			t.Fatalf("CreateTopic pinned roundtrip = %+v", pinnedTopic)
		}
		recentTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID:          forum.ID,
			AuthorUserID:     userID,
			Title:            "Recent",
			Slug:             "recent",
			LastPostAt:       &later,
			LastPosterUserID: &userID,
			CreatedAt:        base,
			UpdatedAt:        base,
		})
		if err != nil {
			t.Fatal(err)
		}
		middleTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID:      forum.ID,
			AuthorUserID: userID,
			Title:        "Middle",
			Slug:         "middle",
			LastPostAt:   ptrTime(base.Add(2 * time.Hour)),
			CreatedAt:    base,
			UpdatedAt:    base,
		})
		if err != nil {
			t.Fatal(err)
		}
		deletedAt := base.Add(3 * time.Hour)
		deletedTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID:      forum.ID,
			AuthorUserID: userID,
			Title:        "Deleted",
			Slug:         "deleted",
			LastPostAt:   &deletedAt,
			DeletedAt:    &deletedAt,
			DeletedBy:    &userID,
			CreatedAt:    base,
			UpdatedAt:    base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if deletedTopic.DeletedAt == nil || deletedTopic.DeletedBy == nil || *deletedTopic.DeletedBy != userID {
			t.Fatalf("CreateTopic deleted roundtrip = %+v", deletedTopic)
		}
		mergedTopic, err := s.CreateTopic(ctx, store.Topic{
			ForumID:           forum.ID,
			AuthorUserID:      userID,
			Title:             "Merged",
			Slug:              "merged",
			MergedIntoTopicID: &recentTopic.ID,
			LastPostAt:        ptrTime(base.Add(5 * time.Hour)),
			CreatedAt:         base,
			UpdatedAt:         base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if mergedTopic.MergedIntoTopicID == nil || *mergedTopic.MergedIntoTopicID != recentTopic.ID {
			t.Fatalf("CreateTopic merged roundtrip = %+v", mergedTopic)
		}

		if _, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forum.ID, AuthorUserID: userID, Title: "Dup", Slug: "recent",
		}); err == nil {
			t.Fatal("CreateTopic duplicate forum slug succeeded unexpectedly")
		}
		if _, err := s.GetTopicByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetTopicByID missing error = %v, want ErrNotFound", err)
		}
		if _, err := s.GetTopicBySlug(ctx, forum.ID, "missing"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetTopicBySlug missing error = %v, want ErrNotFound", err)
		}
		gotPinned, err := s.GetTopicByID(ctx, pinnedTopic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotPinned.Title != "Pinned" || !gotPinned.IsPinned || !sameTopic(gotPinned, pinnedTopic) {
			t.Fatalf("GetTopicByID = %+v, want %+v", gotPinned, pinnedTopic)
		}
		bySlug, err := s.GetTopicBySlug(ctx, forum.ID, "recent")
		if err != nil {
			t.Fatal(err)
		}
		if !sameTopic(bySlug, recentTopic) {
			t.Fatalf("GetTopicBySlug = %+v, want %+v", bySlug, recentTopic)
		}
		if _, err := s.GetTopicBySlug(ctx, otherForum.ID, "recent"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetTopicBySlug wrong forum error = %v, want ErrNotFound", err)
		}

		topics, err := s.ListTopicsByForum(ctx, forum.ID, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		wantOrder := []int64{pinnedTopic.ID, recentTopic.ID, middleTopic.ID, oldTopic.ID}
		if len(topics) != len(wantOrder) {
			t.Fatalf("ListTopicsByForum len = %d, want %d: %+v", len(topics), len(wantOrder), topics)
		}
		for i, wantID := range wantOrder {
			if topics[i].ID != wantID {
				t.Fatalf("ListTopicsByForum[%d].ID = %d, want %d (order %+v)", i, topics[i].ID, wantID, topics)
			}
		}
		page, err := s.ListTopicsByForum(ctx, forum.ID, 2, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) != 2 || page[0].ID != middleTopic.ID || page[1].ID != oldTopic.ID {
			t.Fatalf("ListTopicsByForum page = %+v", page)
		}
		count, err := s.CountTopicsByForum(ctx, forum.ID)
		if err != nil {
			t.Fatal(err)
		}
		if count != 4 {
			t.Fatalf("CountTopicsByForum = %d, want 4", count)
		}
		emptyCount, err := s.CountTopicsByForum(ctx, otherForum.ID)
		if err != nil || emptyCount != 0 {
			t.Fatalf("CountTopicsByForum empty = %d, %v", emptyCount, err)
		}
		if _, err := s.ListTopicsByForum(ctx, forum.ID, -1, 0); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("ListTopicsByForum negative limit error = %v, want ErrInvalidPagination", err)
		}
		if _, err := s.ListTopicsByForum(ctx, forum.ID, 10, -1); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("ListTopicsByForum negative offset error = %v, want ErrInvalidPagination", err)
		}
		hugeTopics, err := s.ListTopicsByForum(ctx, forum.ID, math.MaxInt32+1, 0)
		if err != nil || len(hugeTopics) != 4 {
			t.Fatalf("ListTopicsByForum large limit = %d topics, %v", len(hugeTopics), err)
		}

		post1, err := s.CreatePost(ctx, store.Post{
			TopicID:      recentTopic.ID,
			ForumID:      forum.ID,
			AuthorUserID: userID,
			PostNumber:   1,
			BodyMD:       "Hello",
			BodyHTML:     "<p>Hello</p>",
			CreatedAt:    base,
			UpdatedAt:    base,
		})
		if err != nil {
			t.Fatal(err)
		}
		post2, err := s.CreatePost(ctx, store.Post{
			TopicID:       recentTopic.ID,
			ForumID:       forum.ID,
			AuthorUserID:  userID,
			PostNumber:    2,
			BodyMD:        "Reply",
			BodyHTML:      "<p>Reply</p>",
			ReplyToPostID: &post1.ID,
			EditedAt:      &pinnedAt,
			EditCount:     1,
			CreatedAt:     base.Add(time.Minute),
			UpdatedAt:     base.Add(time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		if post2.ReplyToPostID == nil || *post2.ReplyToPostID != post1.ID ||
			post2.EditedAt == nil || !post2.EditedAt.Equal(pinnedAt) || post2.EditCount != 1 {
			t.Fatalf("CreatePost reply/edit roundtrip = %+v", post2)
		}
		deletedPostAt := base.Add(2 * time.Minute)
		deletedPost, err := s.CreatePost(ctx, store.Post{
			TopicID:      recentTopic.ID,
			ForumID:      forum.ID,
			AuthorUserID: userID,
			PostNumber:   3,
			BodyMD:       "Deleted",
			BodyHTML:     "<p>Deleted</p>",
			DeletedAt:    &deletedPostAt,
			DeletedBy:    &userID,
			CreatedAt:    deletedPostAt,
			UpdatedAt:    deletedPostAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		post4, err := s.CreatePost(ctx, store.Post{
			TopicID:      recentTopic.ID,
			ForumID:      forum.ID,
			AuthorUserID: userID,
			PostNumber:   4,
			BodyMD:       "Last",
			BodyHTML:     "<p>Last</p>",
			CreatedAt:    base.Add(3 * time.Minute),
			UpdatedAt:    base.Add(3 * time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreatePost(ctx, store.Post{
			TopicID: recentTopic.ID, ForumID: forum.ID, AuthorUserID: userID,
			PostNumber: 2, BodyMD: "Dup", BodyHTML: "Dup",
		}); err == nil {
			t.Fatal("CreatePost duplicate post number succeeded unexpectedly")
		}
		if _, err := s.GetPostByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetPostByID missing error = %v, want ErrNotFound", err)
		}
		gotDeleted, err := s.GetPostByID(ctx, deletedPost.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotDeleted.DeletedAt == nil || !gotDeleted.DeletedAt.Equal(deletedPostAt) ||
			gotDeleted.DeletedBy == nil || *gotDeleted.DeletedBy != userID {
			t.Fatalf("GetPostByID deleted = %+v", gotDeleted)
		}
		posts, err := s.ListPostsByTopic(ctx, recentTopic.ID, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(posts) != 3 || posts[0].ID != post1.ID || posts[1].ID != post2.ID || posts[2].ID != post4.ID {
			t.Fatalf("ListPostsByTopic = %+v", posts)
		}
		postPage, err := s.ListPostsByTopic(ctx, recentTopic.ID, 2, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(postPage) != 2 || postPage[0].ID != post2.ID || postPage[1].ID != post4.ID {
			t.Fatalf("ListPostsByTopic page = %+v", postPage)
		}
		postCount, err := s.CountPostsByTopic(ctx, recentTopic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if postCount != 3 {
			t.Fatalf("CountPostsByTopic = %d, want 3", postCount)
		}
		beforeCases := []struct {
			name       string
			topicID    int64
			postNumber int64
			postID     int64
			want       int64
		}{
			{"first", recentTopic.ID, post1.PostNumber, post1.ID, 0},
			{"second", recentTopic.ID, post2.PostNumber, post2.ID, 1},
			{"after_deleted", recentTopic.ID, post4.PostNumber, post4.ID, 2},
			{"deleted_post_position", recentTopic.ID, deletedPost.PostNumber, deletedPost.ID, 2},
			{"missing_topic", 999999, 1, 1, 0},
		}
		for _, tc := range beforeCases {
			before, err := s.CountVisiblePostsBefore(ctx, tc.topicID, tc.postNumber, tc.postID)
			if err != nil {
				t.Fatalf("CountVisiblePostsBefore(%s): %v", tc.name, err)
			}
			if before != tc.want {
				t.Fatalf("CountVisiblePostsBefore(%s) = %d, want %d", tc.name, before, tc.want)
			}
		}
		if _, err := s.ListPostsByTopic(ctx, recentTopic.ID, -1, 0); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("ListPostsByTopic negative limit error = %v, want ErrInvalidPagination", err)
		}
		if _, err := s.ListPostsByTopic(ctx, recentTopic.ID, 10, -1); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("ListPostsByTopic negative offset error = %v, want ErrInvalidPagination", err)
		}
		hugePosts, err := s.ListPostsByTopic(ctx, recentTopic.ID, math.MaxInt32+1, 0)
		if err != nil || len(hugePosts) != 3 {
			t.Fatalf("ListPostsByTopic large limit = %d posts, %v", len(hugePosts), err)
		}

		revision, err := s.InsertPostRevision(ctx, store.PostRevision{
			PostID:       post2.ID,
			EditorUserID: userID,
			BodyMD:       "Reply before edit",
			EditReason:   "typo",
			CreatedAt:    base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if revision.ID == 0 || revision.PostID != post2.ID || revision.EditorUserID != userID ||
			revision.BodyMD != "Reply before edit" || revision.Title != nil ||
			revision.EditReason != "typo" || !revision.CreatedAt.Equal(base) {
			t.Fatalf("InsertPostRevision = %+v", revision)
		}
		title := "Old title"
		revisionWithTitle, err := s.InsertPostRevision(ctx, store.PostRevision{
			PostID:       post2.ID,
			EditorUserID: userID,
			BodyMD:       "Body",
			Title:        &title,
			EditReason:   "retitle",
		})
		if err != nil {
			t.Fatal(err)
		}
		if revisionWithTitle.Title == nil || *revisionWithTitle.Title != title || revisionWithTitle.CreatedAt.IsZero() {
			t.Fatalf("InsertPostRevision title = %+v", revisionWithTitle)
		}
		recentRevisions, err := s.ListRecentPostRevisionsByPost(ctx, post2.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(recentRevisions) != 1 || recentRevisions[0].ID != revisionWithTitle.ID {
			t.Fatalf("ListRecentPostRevisionsByPost limit 1 = %+v", recentRevisions)
		}
		allRecent, err := s.ListRecentPostRevisionsByPost(ctx, post2.ID, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(allRecent) != 2 || allRecent[0].ID != revision.ID || allRecent[1].ID != revisionWithTitle.ID {
			t.Fatalf("ListRecentPostRevisionsByPost all = %+v", allRecent)
		}
		if empty, err := s.ListRecentPostRevisionsByPost(ctx, post2.ID, 0); err != nil || len(empty) != 0 {
			t.Fatalf("ListRecentPostRevisionsByPost zero = %+v, %v", empty, err)
		}
		if _, err := s.ListRecentPostRevisionsByPost(ctx, post2.ID, -1); !errors.Is(err, store.ErrInvalidPagination) {
			t.Fatalf("ListRecentPostRevisionsByPost negative error = %v, want ErrInvalidPagination", err)
		}
	})

	t.Run("topic_write_counters_and_numbering", func(t *testing.T) {
		s, userID := factory(t)
		base := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
		category, err := s.CreateCategory(ctx, store.Category{Title: "Writes", Slug: "writes", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		board, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Writes", Slug: "writes"})
		if err != nil {
			t.Fatal(err)
		}
		topic, err := s.CreateTopic(ctx, store.Topic{
			ForumID: board.ID, AuthorUserID: userID, Title: "Topic", Slug: "topic", NextPostNumber: 2,
			CreatedAt: base, UpdatedAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if topic.NextPostNumber != 2 {
			t.Fatalf("initial NextPostNumber = %d, want 2", topic.NextPostNumber)
		}
		post1, err := s.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: board.ID, AuthorUserID: userID, PostNumber: 1,
			BodyMD: "First", BodyHTML: "<p>First</p>", CreatedAt: base, UpdatedAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		firstTopic, err := s.SetTopicFirstPost(ctx, topic.ID, post1.ID, base, userID)
		if err != nil {
			t.Fatal(err)
		}
		if firstTopic.LastPostID == nil || *firstTopic.LastPostID != post1.ID ||
			firstTopic.LastPostAt == nil || !firstTopic.LastPostAt.Equal(base) ||
			firstTopic.LastPosterUserID == nil || *firstTopic.LastPosterUserID != userID ||
			!firstTopic.UpdatedAt.Equal(base) {
			t.Fatalf("SetTopicFirstPost = %+v", firstTopic)
		}
		n2, err := s.AllocateTopicPostNumber(ctx, topic.ID, board.ID)
		if err != nil || n2 != 2 {
			t.Fatalf("AllocateTopicPostNumber first = %d, %v; want 2", n2, err)
		}
		n3, err := s.AllocateTopicPostNumber(ctx, topic.ID, board.ID)
		if err != nil || n3 != 3 {
			t.Fatalf("AllocateTopicPostNumber second = %d, %v; want 3", n3, err)
		}
		if _, err := s.AllocateTopicPostNumber(ctx, 999999, board.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("AllocateTopicPostNumber missing error = %v, want ErrNotFound", err)
		}
		post2At := base.Add(time.Minute)
		post2, err := s.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: board.ID, AuthorUserID: userID, PostNumber: 2,
			BodyMD: "Reply", BodyHTML: "<p>Reply</p>", CreatedAt: post2At, UpdatedAt: post2At,
		})
		if err != nil {
			t.Fatal(err)
		}
		repliedTopic, err := s.RecordTopicReply(ctx, topic.ID, post2.ID, post2At, userID)
		if err != nil {
			t.Fatal(err)
		}
		if repliedTopic.ReplyCount != 1 || repliedTopic.NextPostNumber != 4 ||
			repliedTopic.LastPostID == nil || *repliedTopic.LastPostID != post2.ID ||
			repliedTopic.LastPostAt == nil || !repliedTopic.LastPostAt.Equal(post2At) {
			t.Fatalf("RecordTopicReply = %+v", repliedTopic)
		}
		forumTopic, err := s.RecordForumPost(ctx, store.ForumPostRecord{
			ForumID: board.ID, TopicID: topic.ID, PostID: post1.ID, PostAt: base,
			PosterUserID: userID, NewTopic: true, UpdatedAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if forumTopic.TopicCount != 1 || forumTopic.PostCount != 1 ||
			forumTopic.LastTopicID == nil || *forumTopic.LastTopicID != topic.ID ||
			forumTopic.LastPostID == nil || *forumTopic.LastPostID != post1.ID ||
			forumTopic.LastPostAt == nil || !forumTopic.LastPostAt.Equal(base) ||
			forumTopic.LastPosterUserID == nil || *forumTopic.LastPosterUserID != userID {
			t.Fatalf("RecordForumPost new topic = %+v", forumTopic)
		}
		forumReply, err := s.RecordForumPost(ctx, store.ForumPostRecord{
			ForumID: board.ID, TopicID: topic.ID, PostID: post2.ID, PostAt: post2At,
			PosterUserID: userID, NewTopic: false, UpdatedAt: post2At,
		})
		if err != nil {
			t.Fatal(err)
		}
		if forumReply.TopicCount != 1 || forumReply.PostCount != 2 ||
			forumReply.LastPostID == nil || *forumReply.LastPostID != post2.ID ||
			forumReply.LastPostAt == nil || !forumReply.LastPostAt.Equal(post2At) {
			t.Fatalf("RecordForumPost reply = %+v", forumReply)
		}
		// An older post ID must not move last-post pointers backwards.
		older, err := s.RecordForumPost(ctx, store.ForumPostRecord{
			ForumID: board.ID, TopicID: topic.ID, PostID: post1.ID, PostAt: base,
			PosterUserID: userID, NewTopic: false, UpdatedAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		if older.LastPostID == nil || *older.LastPostID != post2.ID || older.PostCount != 3 {
			t.Fatalf("RecordForumPost out-of-order = %+v", older)
		}
		// A newer activity timestamp advances the pointer even with a lower post
		// ID; ordering consistently uses (post_at, post_id).
		newerAt := post2At.Add(time.Hour)
		newer := func() store.Forum {
			f, err := s.RecordForumPost(ctx, store.ForumPostRecord{
				ForumID: board.ID, TopicID: topic.ID, PostID: post1.ID, PostAt: newerAt,
				PosterUserID: userID, NewTopic: false, UpdatedAt: newerAt,
			})
			if err != nil {
				t.Fatal(err)
			}
			return f
		}()
		if newer.LastPostID == nil || *newer.LastPostID != post1.ID ||
			newer.LastPostAt == nil || !newer.LastPostAt.Equal(newerAt) || newer.PostCount != 4 {
			t.Fatalf("RecordForumPost newer timestamp = %+v", newer)
		}
		if _, err := s.EnsureUserProfile(ctx, userID); err != nil {
			t.Fatal(err)
		}
		stats, err := s.IncrementUserPostStats(ctx, userID, 1, 1, post2At)
		if err != nil {
			t.Fatal(err)
		}
		if stats.PostCount != 1 || stats.TopicCount != 1 || stats.LastActiveAt == nil ||
			!stats.LastActiveAt.Equal(post2At) || !stats.UpdatedAt.Equal(post2At) {
			t.Fatalf("IncrementUserPostStats = %+v", stats)
		}
		stats, err = s.IncrementUserPostStats(ctx, userID, 1, 0, post2At.Add(time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		if stats.PostCount != 2 || stats.TopicCount != 1 {
			t.Fatalf("IncrementUserPostStats second = %+v", stats)
		}
		if _, err := s.IncrementUserPostStats(ctx, "00000000-0000-0000-0000-000000000000", 1, 0, base); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("IncrementUserPostStats missing error = %v, want ErrNotFound", err)
		}
	})
}

func sameForum(a, b store.Forum) bool {
	return a.ID == b.ID && a.CategoryID == b.CategoryID &&
		sameInt64Ptr(a.ParentForumID, b.ParentForumID) &&
		a.Title == b.Title && a.Slug == b.Slug && a.Description == b.Description &&
		a.Position == b.Position && a.IsArchived == b.IsArchived &&
		a.TopicCount == b.TopicCount && a.PostCount == b.PostCount &&
		sameInt64Ptr(a.LastTopicID, b.LastTopicID) &&
		sameInt64Ptr(a.LastPostID, b.LastPostID) &&
		sameTimePtr(a.LastPostAt, b.LastPostAt) &&
		sameStringPtr(a.LastPosterUserID, b.LastPosterUserID) &&
		a.CreatedAt.Equal(b.CreatedAt) && a.UpdatedAt.Equal(b.UpdatedAt)
}

func sameTopic(a, b store.Topic) bool {
	return a.ID == b.ID && a.ForumID == b.ForumID && a.AuthorUserID == b.AuthorUserID &&
		a.Title == b.Title && a.Slug == b.Slug &&
		a.IsPinned == b.IsPinned && sameTimePtr(a.PinnedAt, b.PinnedAt) &&
		a.IsLocked == b.IsLocked && sameTimePtr(a.LockedAt, b.LockedAt) &&
		sameInt64Ptr(a.MergedIntoTopicID, b.MergedIntoTopicID) &&
		sameInt64Ptr(a.MovedFromForumID, b.MovedFromForumID) &&
		a.ReplyCount == b.ReplyCount && a.ViewCount == b.ViewCount &&
		a.NextPostNumber == b.NextPostNumber &&
		sameInt64Ptr(a.LastPostID, b.LastPostID) &&
		sameTimePtr(a.LastPostAt, b.LastPostAt) &&
		sameStringPtr(a.LastPosterUserID, b.LastPosterUserID) &&
		sameTimePtr(a.DeletedAt, b.DeletedAt) &&
		sameStringPtr(a.DeletedBy, b.DeletedBy) &&
		a.CreatedAt.Equal(b.CreatedAt) && a.UpdatedAt.Equal(b.UpdatedAt)
}

func groupSlug(groupID, guestsID, registeredID int64) string {
	switch groupID {
	case guestsID:
		return "guests"
	case registeredID:
		return "registered"
	default:
		return "other"
	}
}

func int64Ptr(v int64) *int64 { return &v }

func ptrTime(v time.Time) *time.Time { return &v }

func sameInt64Ptr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}
