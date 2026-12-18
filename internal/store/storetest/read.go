package storetest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runReadState(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("read_state", func(t *testing.T) {
		s, userID := factory(t)
		base := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

		category, err := s.CreateCategory(ctx, store.Category{Title: "Reads", Slug: "reads", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		forumA, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "A", Slug: "a"})
		if err != nil {
			t.Fatal(err)
		}
		forumB, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "B", Slug: "b"})
		if err != nil {
			t.Fatal(err)
		}

		a1At := base
		a2At := base.Add(2 * time.Hour)
		b1At := base.Add(time.Hour)
		topicA1, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forumA.ID, AuthorUserID: userID, Title: "A1", Slug: "a1",
			LastPostAt: &a1At, CreatedAt: a1At, UpdatedAt: a1At,
		})
		if err != nil {
			t.Fatal(err)
		}
		topicA2, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forumA.ID, AuthorUserID: userID, Title: "A2", Slug: "a2",
			LastPostAt: &a2At, CreatedAt: base, UpdatedAt: a2At,
		})
		if err != nil {
			t.Fatal(err)
		}
		topicB1, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forumB.ID, AuthorUserID: userID, Title: "B1", Slug: "b1",
			LastPostAt: &b1At, CreatedAt: base, UpdatedAt: b1At,
		})
		if err != nil {
			t.Fatal(err)
		}
		post, err := s.CreatePost(ctx, store.Post{
			TopicID: topicA2.ID, ForumID: forumA.ID, AuthorUserID: userID, PostNumber: 1,
			BodyMD: "Body", BodyHTML: "<p>Body</p>", CreatedAt: base, UpdatedAt: base,
		})
		if err != nil {
			t.Fatal(err)
		}
		deletedAt := base.Add(5 * time.Hour)
		if _, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forumA.ID, AuthorUserID: userID, Title: "Deleted", Slug: "deleted",
			LastPostAt: &deletedAt, DeletedAt: &deletedAt, CreatedAt: base, UpdatedAt: deletedAt,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forumA.ID, AuthorUserID: userID, Title: "Merged", Slug: "merged",
			LastPostAt: &deletedAt, MergedIntoTopicID: &topicA1.ID, CreatedAt: base, UpdatedAt: deletedAt,
		}); err != nil {
			t.Fatal(err)
		}

		// View counts only change for live, non-merged topics and preserve
		// updated_at.
		if err := s.IncrementTopicViewCount(ctx, topicA1.ID); err != nil {
			t.Fatalf("IncrementTopicViewCount: %v", err)
		}
		reloaded, err := s.GetTopicByID(ctx, topicA1.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.ViewCount != 1 || !reloaded.UpdatedAt.Equal(a1At) {
			t.Fatalf("topic after view increment = %+v", reloaded)
		}
		if err := s.IncrementTopicViewCount(ctx, topicA1.ID); err != nil {
			t.Fatal(err)
		}
		if reloaded, err = s.GetTopicByID(ctx, topicA1.ID); err != nil || reloaded.ViewCount != 2 {
			t.Fatalf("topic after second view = %+v, %v", reloaded, err)
		}
		if err := s.IncrementTopicViewCount(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("IncrementTopicViewCount missing = %v, want ErrNotFound", err)
		}
		deletedTopic, err := s.GetTopicBySlug(ctx, forumA.ID, "deleted")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.IncrementTopicViewCount(ctx, deletedTopic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("IncrementTopicViewCount deleted = %v, want ErrNotFound", err)
		}
		mergedTopic, err := s.GetTopicBySlug(ctx, forumA.ID, "merged")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.IncrementTopicViewCount(ctx, mergedTopic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("IncrementTopicViewCount merged = %v, want ErrNotFound", err)
		}

		// A fresh user sees each forum with live topics as unread; deleted and
		// merged topics are excluded.
		unreadBefore, err := s.ListUnreadForumIDs(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(unreadBefore, []int64{forumA.ID, forumB.ID}) {
			t.Fatalf("fresh ListUnreadForumIDs = %v, want [%d %d]", unreadBefore, forumA.ID, forumB.ID)
		}

		// Topic read marks move forward monotonically.
		if _, err := s.GetTopicRead(ctx, userID, topicA1.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("initial GetTopicRead = %v, want ErrNotFound", err)
		}
		readAt := base.Add(3 * time.Hour)
		postID := post.ID
		postNumber := post.PostNumber
		if err := s.UpsertTopicRead(ctx, store.TopicRead{
			UserID: userID, TopicID: topicA2.ID,
			LastReadPostID: &postID, LastReadPostNumber: &postNumber,
			LastReadAt: readAt, UpdatedAt: readAt,
		}); err != nil {
			t.Fatal(err)
		}
		gotRead, err := s.GetTopicRead(ctx, userID, topicA2.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotRead.UserID != userID || gotRead.TopicID != topicA2.ID ||
			!sameInt64Ptr(gotRead.LastReadPostID, &postID) ||
			!sameInt64Ptr(gotRead.LastReadPostNumber, &postNumber) ||
			!gotRead.LastReadAt.Equal(readAt) || !gotRead.UpdatedAt.Equal(readAt) {
			t.Fatalf("GetTopicRead = %+v", gotRead)
		}
		olderAt := base.Add(time.Hour)
		olderPostID := int64(999999)
		if err := s.UpsertTopicRead(ctx, store.TopicRead{
			UserID: userID, TopicID: topicA2.ID,
			LastReadPostID: &olderPostID, LastReadPostNumber: &olderPostID,
			LastReadAt: olderAt, UpdatedAt: olderAt,
		}); err != nil {
			t.Fatal(err)
		}
		gotRead, err = s.GetTopicRead(ctx, userID, topicA2.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !gotRead.LastReadAt.Equal(readAt) || !sameInt64Ptr(gotRead.LastReadPostID, &postID) {
			t.Fatalf("older UpsertTopicRead regressed mark: %+v", gotRead)
		}
		lowerNumber := int64(0)
		if err := s.UpsertTopicRead(ctx, store.TopicRead{
			UserID: userID, TopicID: topicA2.ID,
			LastReadPostID: &olderPostID, LastReadPostNumber: &lowerNumber,
			LastReadAt: readAt, UpdatedAt: readAt,
		}); err != nil {
			t.Fatal(err)
		}
		gotRead, err = s.GetTopicRead(ctx, userID, topicA2.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !sameInt64Ptr(gotRead.LastReadPostID, &postID) || !sameInt64Ptr(gotRead.LastReadPostNumber, &postNumber) {
			t.Fatalf("equal-timestamp lower UpsertTopicRead regressed position: %+v", gotRead)
		}
		newerAt := base.Add(4 * time.Hour)
		if err := s.UpsertTopicRead(ctx, store.TopicRead{
			UserID: userID, TopicID: topicA2.ID,
			LastReadPostID: nil, LastReadPostNumber: nil,
			LastReadAt: newerAt, UpdatedAt: newerAt,
		}); err != nil {
			t.Fatal(err)
		}
		gotRead, err = s.GetTopicRead(ctx, userID, topicA2.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !gotRead.LastReadAt.Equal(newerAt) || gotRead.LastReadPostID != nil ||
			gotRead.LastReadPostNumber != nil {
			t.Fatalf("newer UpsertTopicRead = %+v", gotRead)
		}

		if err := s.UpsertTopicRead(ctx, store.TopicRead{
			UserID: userID, TopicID: topicA1.ID, LastReadAt: base.Add(6 * time.Hour), UpdatedAt: base.Add(6 * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		reads, err := s.ListTopicReadsByUserForForum(ctx, userID, forumA.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(reads) != 2 || reads[0].TopicID != topicA1.ID || reads[1].TopicID != topicA2.ID {
			t.Fatalf("ListTopicReadsByUserForForum = %+v", reads)
		}
		otherForumReads, err := s.ListTopicReadsByUserForForum(ctx, userID, forumB.ID)
		if err != nil || len(otherForumReads) != 0 {
			t.Fatalf("ListTopicReadsByUserForForum other forum = %+v, %v", otherForumReads, err)
		}

		// Forum read marks also move forward monotonically.
		if _, err := s.GetForumRead(ctx, userID, forumB.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("initial GetForumRead = %v, want ErrNotFound", err)
		}
		forumReadAt := base.Add(5 * time.Hour)
		if err := s.UpsertForumRead(ctx, store.ForumRead{
			UserID: userID, ForumID: forumB.ID, LastReadAt: forumReadAt, UpdatedAt: forumReadAt,
		}); err != nil {
			t.Fatal(err)
		}
		gotForumRead, err := s.GetForumRead(ctx, userID, forumB.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotForumRead.UserID != userID || gotForumRead.ForumID != forumB.ID ||
			!gotForumRead.LastReadAt.Equal(forumReadAt) || !gotForumRead.UpdatedAt.Equal(forumReadAt) {
			t.Fatalf("GetForumRead = %+v", gotForumRead)
		}
		if err := s.UpsertForumRead(ctx, store.ForumRead{
			UserID: userID, ForumID: forumB.ID, LastReadAt: base.Add(2 * time.Hour), UpdatedAt: base.Add(2 * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		gotForumRead, err = s.GetForumRead(ctx, userID, forumB.ID)
		if err != nil || !gotForumRead.LastReadAt.Equal(forumReadAt) {
			t.Fatalf("older UpsertForumRead regressed mark: %+v, %v", gotForumRead, err)
		}

		// A fresh user sees each forum with live topics as unread. Reading the
		// topics individually clears them; a new activity after a forum mark
		// makes the forum unread again.
		unread, err := s.ListUnreadForumIDs(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		// forumA has A1 read at +6h and A2 at +4h, both newer than activity;
		// forumB was marked read at +5h, newer than B1's activity (+1h).
		if len(unread) != 0 {
			t.Fatalf("ListUnreadForumIDs after reads = %v, want empty", unread)
		}

		newerBAt := base.Add(7 * time.Hour)
		topicB2, err := s.CreateTopic(ctx, store.Topic{
			ForumID: forumB.ID, AuthorUserID: userID, Title: "B2", Slug: "b2",
			LastPostAt: &newerBAt, CreatedAt: newerBAt, UpdatedAt: newerBAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		unread, err = s.ListUnreadForumIDs(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(unread, []int64{forumB.ID}) {
			t.Fatalf("ListUnreadForumIDs after new topic = %v, want [%d]", unread, forumB.ID)
		}
		if err := s.UpsertTopicRead(ctx, store.TopicRead{
			UserID: userID, TopicID: topicB2.ID, LastReadAt: base.Add(8 * time.Hour), UpdatedAt: base.Add(8 * time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		unread, err = s.ListUnreadForumIDs(ctx, userID)
		if err != nil || len(unread) != 0 {
			t.Fatalf("ListUnreadForumIDs after topic read = %v, %v", unread, err)
		}
		// A newer forum mark clears unread topics even if their topic read mark
		// is older; the forum mark is the effective maximum.
		lateBAt := base.Add(9 * time.Hour)
		if _, err := s.UpdateTopicPostState(ctx, topicB1.ID, 0, nil, &lateBAt, nil, lateBAt); err != nil {
			t.Fatal(err)
		}
		unread, err = s.ListUnreadForumIDs(ctx, userID)
		if err != nil || !slices.Equal(unread, []int64{forumB.ID}) {
			t.Fatalf("ListUnreadForumIDs after activity = %v, %v", unread, err)
		}
		markAllAt := base.Add(10 * time.Hour)
		if err := s.UpsertForumRead(ctx, store.ForumRead{
			UserID: userID, ForumID: forumB.ID, LastReadAt: markAllAt, UpdatedAt: markAllAt,
		}); err != nil {
			t.Fatal(err)
		}
		unread, err = s.ListUnreadForumIDs(ctx, userID)
		if err != nil || len(unread) != 0 {
			t.Fatalf("ListUnreadForumIDs after forum mark = %v, %v", unread, err)
		}
		if _, err := s.UpdateTopicPostState(ctx, topicB2.ID, 0, nil, ptrTime(base.Add(11*time.Hour)), nil, base.Add(11*time.Hour)); err != nil {
			t.Fatal(err)
		}
		unread, err = s.ListUnreadForumIDs(ctx, userID)
		if err != nil || !slices.Equal(unread, []int64{forumB.ID}) {
			t.Fatalf("ListUnreadForumIDs after forum mark activity = %v, %v", unread, err)
		}
	})
}
