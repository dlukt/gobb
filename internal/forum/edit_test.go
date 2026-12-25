package forum_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestEditPostSnapshotsRevisionsAndEnforcesAccess(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Edit Tests", "edit-tests", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		aliceID := fx.Users["alice"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Editable topic", "Original **body** <script>alert(1)</script>")
		if err != nil {
			t.Fatalf("CreateTopic: %v", err)
		}
		first := created.Post

		updated, err := svc.EditPost(ctx, alice, first.ID, "Edited **body** <script>alert(2)</script>", "fix typo")
		if err != nil {
			t.Fatalf("EditPost first: %v", err)
		}
		if updated.Post.ID != first.ID || updated.Post.BodyMD != "Edited **body** <script>alert(2)</script>" {
			t.Fatalf("edited post = %+v", updated.Post)
		}
		if !strings.Contains(updated.Post.BodyHTML, "<strong>body</strong>") ||
			strings.Contains(updated.Post.BodyHTML, "<script") {
			t.Fatalf("edited HTML = %q", updated.Post.BodyHTML)
		}
		if updated.Post.EditCount != 1 || updated.Post.EditedAt == nil || updated.Post.EditedAt.IsZero() {
			t.Fatalf("edited metadata = %+v", updated.Post)
		}
		if !updated.Post.CreatedAt.Equal(first.CreatedAt) {
			t.Fatalf("edit changed created_at: got %v want %v", updated.Post.CreatedAt, first.CreatedAt)
		}
		revisions, err := fx.Store.ListPostRevisionsByPost(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(revisions) != 1 || revisions[0].BodyMD != first.BodyMD ||
			revisions[0].EditorUserID != aliceID || revisions[0].EditReason != "fix typo" {
			t.Fatalf("revisions after first edit = %+v", revisions)
		}

		second, err := svc.EditPost(ctx, alice, first.ID, "Third body", "")
		if err != nil {
			t.Fatalf("EditPost second: %v", err)
		}
		if second.Post.EditCount != 2 {
			t.Fatalf("edit_count = %d, want 2", second.Post.EditCount)
		}
		revisions, err = fx.Store.ListPostRevisionsByPost(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(revisions) != 2 ||
			revisions[0].BodyMD != first.BodyMD ||
			revisions[1].BodyMD != "Edited **body** <script>alert(2)</script>" {
			t.Fatalf("revisions after second edit = %+v", revisions)
		}

		if _, err := svc.EditPost(ctx, bob, first.ID, "Hijack", ""); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("non-owner EditPost error = %v, want ErrForbidden", err)
		}
		if _, err := svc.EditPost(ctx, nil, first.ID, "Guest", ""); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest EditPost error = %v, want ErrForbidden", err)
		}
		if _, err := svc.EditPost(ctx, alice, first.ID, "   ", ""); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("empty EditPost error = %v, want ErrValidation", err)
		}
		if _, err := svc.EditPost(ctx, alice, first.ID, strings.Repeat("x", forum.MaxPostBodyRunes+1), ""); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("long EditPost error = %v, want ErrValidation", err)
		}
		if _, err := svc.EditPost(ctx, alice, 999999, "Missing", ""); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing EditPost error = %v, want ErrNotFound", err)
		}
		reloaded, err := fx.Store.GetPostByID(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.EditCount != 2 || reloaded.BodyMD != "Third body" {
			t.Fatalf("post changed by rejected edits = %+v", reloaded)
		}

		// Expired own-post edit window blocks authors but not moderators.
		oldCreated := time.Now().UTC().Add(-3 * time.Hour)
		oldTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID:      board.ID,
			AuthorUserID: aliceID,
			Title:        "Old post",
			Slug:         "old-post",
			CreatedAt:    oldCreated,
			UpdatedAt:    oldCreated,
		})
		if err != nil {
			t.Fatal(err)
		}
		oldPost, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID:      oldTopic.ID,
			ForumID:      board.ID,
			AuthorUserID: aliceID,
			PostNumber:   1,
			BodyMD:       "Old body",
			BodyHTML:     "<p>Old body</p>",
			CreatedAt:    oldCreated,
			UpdatedAt:    oldCreated,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := fx.Store.SetSetting(ctx, "posting.edit_window_minutes", "1"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EditPost(ctx, alice, oldPost.ID, "Too late", ""); !errors.Is(err, forum.ErrEditWindowExpired) {
			t.Fatalf("expired EditPost error = %v, want ErrEditWindowExpired", err)
		}
		if _, err := svc.GetEditablePost(ctx, alice, oldPost.ID); !errors.Is(err, forum.ErrEditWindowExpired) {
			t.Fatalf("expired GetEditablePost error = %v, want ErrEditWindowExpired", err)
		}
		moderated, err := svc.EditPost(ctx, admin, oldPost.ID, "Moderator edit", "cleanup")
		if err != nil {
			t.Fatalf("moderator EditPost old post: %v", err)
		}
		if moderated.Post.EditCount != 1 {
			t.Fatalf("moderator edited post = %+v", moderated.Post)
		}
		adminView, err := svc.GetEditablePost(ctx, admin, oldPost.ID)
		if err != nil {
			t.Fatalf("moderator GetEditablePost: %v", err)
		}
		if !adminView.CanModerate || len(adminView.Revisions) != 1 ||
			adminView.Revisions[0].EditorUserID != fx.Users["admin"].ID {
			t.Fatalf("moderator edit view = %+v", adminView)
		}
		if err := fx.Store.SetSetting(ctx, "posting.edit_window_minutes", "0"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EditPost(ctx, alice, oldPost.ID, "Unlimited window edit", ""); err != nil {
			t.Fatalf("unlimited window EditPost: %v", err)
		}

		// Soft-deleted posts cannot be edited or loaded for editing.
		deleteTarget, err := svc.CreateReply(ctx, alice, created.Topic.ID, "To delete", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.DeletePost(ctx, alice, deleteTarget.Post.ID); err != nil {
			t.Fatalf("DeletePost target: %v", err)
		}
		if _, err := svc.EditPost(ctx, alice, deleteTarget.Post.ID, "Nope", ""); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("edit deleted post error = %v, want ErrNotFound", err)
		}
		if _, err := svc.GetEditablePost(ctx, alice, deleteTarget.Post.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("load deleted post error = %v, want ErrNotFound", err)
		}
	})
}

func setProfileLastActive(t *testing.T, fx *testboard.Fixture, userID string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch fx.Harness.Config.DatabaseDriver {
	case "sqlite":
		_, err = fx.Harness.DB.SQLite.ExecContext(ctx,
			`UPDATE user_profiles SET last_active_at = ? WHERE user_id = ?`, at.UTC(), userID)
	case "postgres":
		_, err = fx.Harness.DB.Postgres.Exec(ctx,
			`UPDATE user_profiles SET last_active_at = $1 WHERE user_id = $2`, at.UTC(), userID)
	default:
		t.Fatalf("unexpected driver %q", fx.Harness.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("set profile last_active_at: %v", err)
	}
}

func TestDeletePostRecomputesCountersAndTopicState(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Delete Tests", "delete-tests", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID
		aliceProfile0, err := fx.Store.EnsureUserProfile(ctx, aliceID)
		if err != nil {
			t.Fatal(err)
		}
		bobProfile0, err := fx.Store.EnsureUserProfile(ctx, bobID)
		if err != nil {
			t.Fatal(err)
		}
		alicePosts, aliceTopics := aliceProfile0.PostCount, aliceProfile0.TopicCount
		bobPosts, bobTopics := bobProfile0.PostCount, bobProfile0.TopicCount

		t1, err := svc.CreateTopic(ctx, alice, board.ID, "Topic one", "First post")
		if err != nil {
			t.Fatal(err)
		}
		replyBob, err := svc.CreateReply(ctx, bob, t1.Topic.ID, "Bob middle", nil)
		if err != nil {
			t.Fatal(err)
		}
		replyAlice, err := svc.CreateReply(ctx, alice, t1.Topic.ID, "Alice middle", nil)
		if err != nil {
			t.Fatal(err)
		}
		replyBobLast, err := svc.CreateReply(ctx, bob, t1.Topic.ID, "Bob last", nil)
		if err != nil {
			t.Fatal(err)
		}
		t2, err := svc.CreateTopic(ctx, bob, board.ID, "Topic two", "Second topic first")
		if err != nil {
			t.Fatal(err)
		}
		assertForumStats(t, fx.Store, board.ID, 2, 5, t2.Topic.ID, t2.Post.ID, bobID)
		assertProfileStats(t, fx.Store, aliceID, alicePosts+2, aliceTopics+1)
		assertProfileStats(t, fx.Store, bobID, bobPosts+3, bobTopics+1)

		bobActiveBefore := time.Now().UTC().Add(-30 * time.Minute).Truncate(time.Second)
		setProfileLastActive(t, fx, bobID, bobActiveBefore)
		if _, err := svc.DeletePost(ctx, bob, t1.Post.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("delete other's post error = %v, want ErrForbidden", err)
		}
		if _, err := svc.DeletePost(ctx, nil, t1.Post.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest delete error = %v, want ErrForbidden", err)
		}

		// Deleting a middle reply updates counts but keeps the last pointer.
		deleted, err := svc.DeletePost(ctx, bob, replyBob.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost middle reply: %v", err)
		}
		if deleted.TopicDeleted || deleted.Post.DeletedAt == nil || deleted.Post.DeletedBy == nil ||
			*deleted.Post.DeletedBy != bobID {
			t.Fatalf("deleted middle reply = %+v", deleted)
		}
		if deleted.Topic.ReplyCount != 2 || deleted.Topic.LastPostID == nil ||
			*deleted.Topic.LastPostID != replyBobLast.Post.ID || deleted.Topic.NextPostNumber != 5 {
			t.Fatalf("topic after middle delete = %+v", deleted.Topic)
		}
		assertForumStats(t, fx.Store, board.ID, 2, 4, t2.Topic.ID, t2.Post.ID, bobID)
		assertProfileStats(t, fx.Store, aliceID, alicePosts+2, aliceTopics+1)
		assertProfileStats(t, fx.Store, bobID, bobPosts+2, bobTopics+1)
		bobAfter, err := fx.Store.GetUserProfile(ctx, bobID)
		if err != nil {
			t.Fatal(err)
		}
		if bobAfter.LastActiveAt == nil || !bobAfter.LastActiveAt.Equal(bobActiveBefore) {
			t.Fatalf("delete changed bob last_active_at: got %v want %v", bobAfter.LastActiveAt, bobActiveBefore)
		}
		if _, err := svc.DeletePost(ctx, bob, replyBob.Post.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second delete error = %v, want ErrNotFound", err)
		}

		// Deleting another middle reply leaves the last pointer unchanged.
		deleted, err = svc.DeletePost(ctx, alice, replyAlice.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost alice middle: %v", err)
		}
		if deleted.Topic.ReplyCount != 1 || deleted.Topic.LastPostID == nil ||
			*deleted.Topic.LastPostID != replyBobLast.Post.ID {
			t.Fatalf("topic after second middle delete = %+v", deleted.Topic)
		}
		assertForumStats(t, fx.Store, board.ID, 2, 3, t2.Topic.ID, t2.Post.ID, bobID)
		assertProfileStats(t, fx.Store, aliceID, alicePosts+1, aliceTopics+1)
		assertProfileStats(t, fx.Store, bobID, bobPosts+2, bobTopics+1)

		// Deleting the last reply recomputes topic and forum last-post pointers.
		deleted, err = svc.DeletePost(ctx, bob, replyBobLast.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost last reply: %v", err)
		}
		if deleted.Topic.ReplyCount != 0 || deleted.Topic.LastPostID == nil ||
			*deleted.Topic.LastPostID != t1.Post.ID || deleted.Topic.LastPostAt == nil ||
			!deleted.Topic.LastPostAt.Equal(t1.Post.CreatedAt) ||
			deleted.Topic.LastPosterUserID == nil || *deleted.Topic.LastPosterUserID != aliceID {
			t.Fatalf("topic after last reply delete = %+v", deleted.Topic)
		}
		assertForumStats(t, fx.Store, board.ID, 2, 2, t2.Topic.ID, t2.Post.ID, bobID)
		assertProfileStats(t, fx.Store, bobID, bobPosts+1, bobTopics+1)

		// Deleting another topic's first post soft-deletes it and moves forum
		// pointers to the remaining live topic.
		deleted, err = svc.DeletePost(ctx, bob, t2.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost t2 first: %v", err)
		}
		if !deleted.TopicDeleted || deleted.Topic.DeletedAt == nil || deleted.Topic.DeletedBy == nil ||
			*deleted.Topic.DeletedBy != bobID || deleted.Post.DeletedAt == nil {
			t.Fatalf("deleted t2 first = %+v", deleted)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 1, t1.Topic.ID, t1.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, bobID, bobPosts, bobTopics)
		assertProfileStats(t, fx.Store, aliceID, alicePosts+1, aliceTopics+1)
		if _, err := svc.GetTopic(ctx, alice, t2.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("soft-deleted topic visible to author: %v", err)
		}
		if visible, err := svc.GetTopic(ctx, fx.Users["admin"].Viewer(), t2.Topic.ID); err != nil || visible.DeletedAt == nil {
			t.Fatalf("admin GetTopic soft-deleted = %+v, %v", visible, err)
		}

		// Deleting the remaining topic's first post clears the forum stats.
		deleted, err = svc.DeletePost(ctx, alice, t1.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost t1 first: %v", err)
		}
		if !deleted.TopicDeleted || deleted.Topic.DeletedAt == nil || deleted.Topic.DeletedBy == nil ||
			*deleted.Topic.DeletedBy != aliceID || deleted.Topic.LastPostID != nil {
			t.Fatalf("deleted t1 first = %+v", deleted)
		}
		emptyForum, err := fx.Store.GetForumByID(ctx, board.ID)
		if err != nil {
			t.Fatal(err)
		}
		if emptyForum.TopicCount != 0 || emptyForum.PostCount != 0 ||
			emptyForum.LastTopicID != nil || emptyForum.LastPostID != nil ||
			emptyForum.LastPostAt != nil || emptyForum.LastPosterUserID != nil {
			t.Fatalf("forum after deleting all topics = %+v", emptyForum)
		}
		assertProfileStats(t, fx.Store, aliceID, alicePosts, aliceTopics)
		assertProfileStats(t, fx.Store, bobID, bobPosts, bobTopics)

		// A topic with replies from multiple authors hides all replies from
		// counters when its first post is deleted.
		t3, err := svc.CreateTopic(ctx, alice, board.ID, "Topic three", "First post")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, bob, t3.Topic.ID, "Bob reply", nil); err != nil {
			t.Fatal(err)
		}
		aliceReply, err := svc.CreateReply(ctx, alice, t3.Topic.ID, "Alice reply", nil)
		if err != nil {
			t.Fatal(err)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 3, t3.Topic.ID, aliceReply.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, alicePosts+2, aliceTopics+1)
		assertProfileStats(t, fx.Store, bobID, bobPosts+1, bobTopics)
		if _, err := svc.DeletePost(ctx, alice, t3.Post.ID); !errors.Is(err, forum.ErrTopicHasOtherAuthors) {
			t.Fatalf("author DeletePost t3 first: got %v, want ErrTopicHasOtherAuthors", err)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 3, t3.Topic.ID, aliceReply.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, alicePosts+2, aliceTopics+1)
		assertProfileStats(t, fx.Store, bobID, bobPosts+1, bobTopics)
		deleted, err = svc.DeletePost(ctx, fx.Users["admin"].Viewer(), t3.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost t3 first: %v", err)
		}
		if !deleted.TopicDeleted {
			t.Fatalf("t3 first delete TopicDeleted = false: %+v", deleted)
		}
		if deleted.Topic.ReplyCount != 2 || deleted.Topic.LastPostID == nil ||
			*deleted.Topic.LastPostID != aliceReply.Post.ID || deleted.Topic.LastPosterUserID == nil ||
			*deleted.Topic.LastPosterUserID != aliceID {
			t.Fatalf("deleted topic retained reply state = %+v", deleted.Topic)
		}
		emptyForum, err = fx.Store.GetForumByID(ctx, board.ID)
		if err != nil {
			t.Fatal(err)
		}
		if emptyForum.TopicCount != 0 || emptyForum.PostCount != 0 ||
			emptyForum.LastTopicID != nil || emptyForum.LastPostID != nil ||
			emptyForum.LastPostAt != nil || emptyForum.LastPosterUserID != nil {
			t.Fatalf("forum after deleting t3 = %+v", emptyForum)
		}
		assertProfileStats(t, fx.Store, aliceID, alicePosts, aliceTopics)
		assertProfileStats(t, fx.Store, bobID, bobPosts, bobTopics)

		// Single-topic forum last pointer falls back to its first post when the
		// only reply is deleted.
		t4, err := svc.CreateTopic(ctx, alice, board.ID, "Topic four", "First post")
		if err != nil {
			t.Fatal(err)
		}
		reply, err := svc.CreateReply(ctx, bob, t4.Topic.ID, "Bob reply", nil)
		if err != nil {
			t.Fatal(err)
		}
		deleted, err = svc.DeletePost(ctx, bob, reply.Post.ID)
		if err != nil {
			t.Fatalf("DeletePost t4 reply: %v", err)
		}
		if deleted.TopicDeleted || deleted.Topic.LastPostID == nil ||
			*deleted.Topic.LastPostID != t4.Post.ID {
			t.Fatalf("topic after t4 reply delete = %+v", deleted.Topic)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 1, t4.Topic.ID, t4.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, alicePosts+1, aliceTopics+1)
		assertProfileStats(t, fx.Store, bobID, bobPosts, bobTopics)
	})
}

func TestEditPostConcurrentRevisions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Concurrent Edits", "concurrent-edits", false)
		alice := fx.Users["alice"].Viewer()
		created, err := svc.CreateTopic(ctx, alice, board.ID, "Concurrent edit topic", "Initial body")
		if err != nil {
			t.Fatal(err)
		}
		const edits = 6
		start := make(chan struct{})
		errs := make(chan error, edits)
		var wg sync.WaitGroup
		for i := 0; i < edits; i++ {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				<-start
				_, err := svc.EditPost(ctx, alice, created.Post.ID, fmt.Sprintf("Concurrent body %d", index), fmt.Sprintf("edit %d", index))
				errs <- err
			}(i)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent EditPost: %v", err)
			}
		}
		post, err := fx.Store.GetPostByID(ctx, created.Post.ID)
		if err != nil {
			t.Fatal(err)
		}
		if post.EditCount != edits || post.EditedAt == nil {
			t.Fatalf("post after concurrent edits = %+v", post)
		}
		revisions, err := fx.Store.ListPostRevisionsByPost(ctx, created.Post.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(revisions) != edits {
			t.Fatalf("revisions = %d, want %d", len(revisions), edits)
		}
		initialSeen := 0
		for _, revision := range revisions {
			if revision.BodyMD == "Initial body" {
				initialSeen++
			}
			if revision.EditorUserID != fx.Users["alice"].ID {
				t.Fatalf("revision editor = %q, want alice", revision.EditorUserID)
			}
		}
		if initialSeen != 1 {
			t.Fatalf("initial body appeared in %d revisions, want 1", initialSeen)
		}
	})
}

func TestEditRevalidatesViewerAuthorization(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Revalidate", "revalidate", false)

		// A newly registered, unverified account cannot edit/delete even with a
		// manually constructed viewer that skipped the request-time policy hook.
		result, err := fx.Harness.Auth.Register(ctx, core.RegisterCommand{
			Email: "stale-unverified@example.com", Username: "staleunverified", Password: "TestPassword123!",
		})
		if err != nil {
			t.Fatal(err)
		}
		unverifiedID := string(result.User.ID)
		if err := fx.Store.EnsureUserGroup(ctx, unverifiedID, fx.Groups["registered"].ID); err != nil {
			t.Fatal(err)
		}
		unverifiedViewer := &auth.Viewer{User: &core.UserPublic{
			ID: core.ID(unverifiedID), Email: result.User.Email, Username: result.User.Username, Role: core.RoleUser,
		}}
		if _, err := svc.CreateTopic(ctx, unverifiedViewer, board.ID, "Stale viewer topic", "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unverified CreateTopic error = %v, want ErrForbidden", err)
		}
		topic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID: board.ID, AuthorUserID: unverifiedID, Title: "Stale viewer topic", Slug: "stale-viewer-topic",
		})
		if err != nil {
			t.Fatal(err)
		}
		post, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: board.ID, AuthorUserID: unverifiedID,
			PostNumber: 1, BodyMD: "Body", BodyHTML: "<p>Body</p>",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EditPost(ctx, unverifiedViewer, post.ID, "Edited", ""); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unverified EditPost error = %v, want ErrForbidden", err)
		}
		if _, err := svc.DeletePost(ctx, unverifiedViewer, post.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unverified DeletePost error = %v, want ErrForbidden", err)
		}

		// A stale admin viewer is demoted to its current database role.
		admin := fx.Users["admin"]
		if err := fx.Store.EnsureUserGroup(ctx, admin.ID, fx.Groups["registered"].ID); err != nil {
			t.Fatal(err)
		}
		staleAdmin := admin.Viewer()
		if _, err := fx.Harness.Auth.UpdateRole(ctx, core.ID(admin.ID), core.RoleUser); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EditPost(ctx, staleAdmin, post.ID, "Hijack", ""); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("stale admin EditPost error = %v, want ErrForbidden", err)
		}

		// Once the account is actually verified in auth storage, the same viewer
		// passes the transactional verification check.
		switch fx.Harness.Config.DatabaseDriver {
		case "sqlite":
			if _, err := fx.Harness.DB.SQLite.ExecContext(ctx,
				`UPDATE users SET is_verified = 1 WHERE id = ?`, unverifiedID); err != nil {
				t.Fatal(err)
			}
		case "postgres":
			if _, err := fx.Harness.DB.Postgres.Exec(ctx,
				`UPDATE users SET is_verified = TRUE WHERE id = $1::uuid`, unverifiedID); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := svc.EditPost(ctx, unverifiedViewer, post.ID, "Verified edit", ""); err != nil {
			t.Fatalf("verified EditPost: %v", err)
		}
	})
}

func TestModeratorPostActionsAudit(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Audit Tests", "audit-tests", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		adminID := fx.Users["admin"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Audit topic", "First post")
		if err != nil {
			t.Fatal(err)
		}
		reply, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Bob reply", nil)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.EditPost(ctx, admin, reply.Post.ID, "Moderated edit", "cleanup"); err != nil {
			t.Fatalf("moderator EditPost: %v", err)
		}
		edits := loadAuditRows(t, fx, forum.ActionModerateEditPost)
		if len(edits) != 1 || edits[0].ActorUserID != adminID ||
			edits[0].TargetType != "post" || edits[0].TargetID != fmt.Sprint(reply.Post.ID) ||
			edits[0].ForumID != board.ID || !strings.Contains(edits[0].Metadata, "cleanup") {
			t.Fatalf("edit audit rows = %+v", edits)
		}

		if _, err := svc.DeletePost(ctx, admin, reply.Post.ID); err != nil {
			t.Fatalf("moderator DeletePost: %v", err)
		}
		deletes := loadAuditRows(t, fx, forum.ActionModerateDeletePost)
		if len(deletes) != 1 || deletes[0].ActorUserID != adminID ||
			deletes[0].TargetID != fmt.Sprint(reply.Post.ID) || deletes[0].ForumID != board.ID ||
			!strings.Contains(deletes[0].Metadata, "topic_deleted") ||
			!strings.Contains(deletes[0].Metadata, "false") {
			t.Fatalf("delete audit rows = %+v", deletes)
		}

		// Normal own-post edits/deletes are not moderation audit actions.
		if _, err := svc.EditPost(ctx, alice, created.Post.ID, "Owner edit", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.DeletePost(ctx, alice, created.Post.ID); err != nil {
			t.Fatal(err)
		}
		if got := loadAuditRows(t, fx, forum.ActionModerateEditPost); len(got) != 1 {
			t.Fatalf("own edit added moderation audit rows: %+v", got)
		}
		if got := loadAuditRows(t, fx, forum.ActionModerateDeletePost); len(got) != 1 {
			t.Fatalf("own delete added moderation audit rows: %+v", got)
		}

		// A moderator overriding an expired window on their own post is audited too.
		oldAt := time.Now().UTC().Add(-2 * time.Hour)
		adminTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID: board.ID, AuthorUserID: adminID, Title: "Admin old topic", Slug: "admin-old-topic",
			CreatedAt: oldAt, UpdatedAt: oldAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		adminPost, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID: adminTopic.ID, ForumID: board.ID, AuthorUserID: adminID, PostNumber: 1,
			BodyMD: "Old admin body", BodyHTML: "<p>Old admin body</p>", CreatedAt: oldAt, UpdatedAt: oldAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := fx.Store.SetSetting(ctx, "posting.edit_window_minutes", "1"); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.EditPost(ctx, admin, adminPost.ID, "Admin self override", "self cleanup"); err != nil {
			t.Fatalf("moderator own expired edit: %v", err)
		}
		edits = loadAuditRows(t, fx, forum.ActionModerateEditPost)
		if len(edits) != 2 || edits[1].TargetID != fmt.Sprint(adminPost.ID) ||
			!strings.Contains(edits[1].Metadata, "override_window") ||
			!strings.Contains(edits[1].Metadata, "true") {
			t.Fatalf("moderator override audit rows = %+v", edits)
		}

		// Audit insertion failure rolls back the moderator mutation.
		if fx.Harness.Config.DatabaseDriver == "sqlite" {
			target, err := svc.CreateTopic(ctx, bob, board.ID, "Audit rollback topic", "Original")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fx.Harness.DB.SQLite.ExecContext(ctx, `
				CREATE TRIGGER fail_audit BEFORE INSERT ON audit_log
				BEGIN
					SELECT RAISE(ABORT, 'audit failure injected');
				END;
			`); err != nil {
				t.Fatal(err)
			}
			if _, err := svc.EditPost(ctx, admin, target.Post.ID, "Should rollback", ""); err == nil || !strings.Contains(err.Error(), "audit failure injected") {
				t.Fatalf("moderator edit with failing audit error = %v", err)
			}
			reloaded, err := fx.Store.GetPostByID(ctx, target.Post.ID)
			if err != nil {
				t.Fatal(err)
			}
			if reloaded.BodyMD != "Original" || reloaded.EditCount != 0 {
				t.Fatalf("failed audit edit persisted = %+v", reloaded)
			}
			if revisions, err := fx.Store.ListPostRevisionsByPost(ctx, target.Post.ID); err != nil || len(revisions) != 0 {
				t.Fatalf("failed audit edit created revisions = %+v, %v", revisions, err)
			}
			if _, err := svc.DeletePost(ctx, admin, target.Post.ID); err == nil || !strings.Contains(err.Error(), "audit failure injected") {
				t.Fatalf("moderator delete with failing audit error = %v", err)
			}
			topicAfter, err := fx.Store.GetTopicByID(ctx, target.Topic.ID)
			if err != nil {
				t.Fatal(err)
			}
			if topicAfter.DeletedAt != nil {
				t.Fatalf("failed audit delete persisted topic deletion = %+v", topicAfter)
			}
			postAfter, err := fx.Store.GetPostByID(ctx, target.Post.ID)
			if err != nil {
				t.Fatal(err)
			}
			if postAfter.DeletedAt != nil {
				t.Fatalf("failed audit delete persisted post deletion = %+v", postAfter)
			}
		}
	})
}

type auditRow struct {
	ActorUserID string
	TargetType  string
	TargetID    string
	ForumID     int64
	Metadata    string
}

func loadAuditRows(t *testing.T, fx *testboard.Fixture, action string) []auditRow {
	t.Helper()
	ctx := context.Background()
	var rows []auditRow
	switch fx.Harness.Config.DatabaseDriver {
	case "sqlite":
		result, err := fx.Harness.DB.SQLite.QueryContext(ctx,
			`SELECT actor_user_id, target_type, COALESCE(target_id, ''), COALESCE(forum_id, 0), metadata
			 FROM audit_log WHERE action = ? ORDER BY id`, action)
		if err != nil {
			t.Fatal(err)
		}
		defer result.Close()
		for result.Next() {
			var row auditRow
			if err := result.Scan(&row.ActorUserID, &row.TargetType, &row.TargetID, &row.ForumID, &row.Metadata); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, row)
		}
		if err := result.Err(); err != nil {
			t.Fatal(err)
		}
	case "postgres":
		result, err := fx.Harness.DB.Postgres.Query(ctx,
			`SELECT actor_user_id::text, target_type, COALESCE(target_id, ''), COALESCE(forum_id, 0), metadata::text
			 FROM audit_log WHERE action = $1 ORDER BY id`, action)
		if err != nil {
			t.Fatal(err)
		}
		defer result.Close()
		for result.Next() {
			var row auditRow
			if err := result.Scan(&row.ActorUserID, &row.TargetType, &row.TargetID, &row.ForumID, &row.Metadata); err != nil {
				t.Fatal(err)
			}
			rows = append(rows, row)
		}
		if err := result.Err(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unexpected driver %q", fx.Harness.Config.DatabaseDriver)
	}
	return rows
}

func TestEditAndDeleteTopicRace(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Race Tests", "race-tests", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()

		for i := 0; i < 5; i++ {
			created, err := svc.CreateTopic(ctx, alice, board.ID, fmt.Sprintf("Race topic %d", i), "First")
			if err != nil {
				t.Fatal(err)
			}
			reply, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Reply", nil)
			if err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			var editErr, deleteErr error
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				_, editErr = svc.EditPost(ctx, bob, reply.Post.ID, "Edited during deletion", "")
			}()
			go func() {
				defer wg.Done()
				<-start
				_, deleteErr = svc.DeletePost(ctx, admin, created.Post.ID)
			}()
			close(start)
			wg.Wait()
			if deleteErr != nil {
				t.Fatalf("iteration %d DeletePost: %v", i, deleteErr)
			}
			if editErr != nil && !errors.Is(editErr, store.ErrNotFound) {
				t.Fatalf("iteration %d EditPost: %v", i, editErr)
			}
			revisions, err := fx.Store.ListPostRevisionsByPost(ctx, reply.Post.ID)
			if err != nil {
				t.Fatal(err)
			}
			if editErr == nil && len(revisions) != 1 {
				t.Fatalf("iteration %d successful edit revisions = %d, want 1", i, len(revisions))
			}
			if errors.Is(editErr, store.ErrNotFound) && len(revisions) != 0 {
				t.Fatalf("iteration %d rejected edit still created revisions = %d", i, len(revisions))
			}
			if _, err := svc.GetPost(ctx, bob, reply.Post.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("iteration %d deleted topic reply visible: %v", i, err)
			}
		}
	})
}

func TestAuthorTopicDeleteAndOtherMemberReplyRace(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Reply Race", "reply-race", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()

		for i := 0; i < 5; i++ {
			created, err := svc.CreateTopic(ctx, alice, board.ID, fmt.Sprintf("Reply race %d", i), "First")
			if err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			deleteDone := make(chan error, 1)
			go func() {
				<-start
				_, err := svc.DeletePost(ctx, alice, created.Post.ID)
				deleteDone <- err
			}()
			close(start)
			reply, replyErr := svc.CreateReply(ctx, bob, created.Topic.ID, "Reply", nil)
			deleteErr := <-deleteDone
			if replyErr == nil {
				if !errors.Is(deleteErr, forum.ErrTopicHasOtherAuthors) {
					t.Fatalf("iteration %d: reply succeeded, delete error = %v", i, deleteErr)
				}
				if _, err := svc.GetPost(ctx, bob, reply.Post.ID); err != nil {
					t.Fatalf("iteration %d: reply is no longer visible: %v", i, err)
				}
			} else if !errors.Is(replyErr, store.ErrNotFound) || deleteErr != nil {
				t.Fatalf("iteration %d: reply error = %v, delete error = %v", i, replyErr, deleteErr)
			}
		}
	})
}

func TestConcurrentMultiAuthorTopicDeletes(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		boardA := addWriteForum(t, fx, "Cross A", "cross-a", false)
		boardB := addWriteForum(t, fx, "Cross B", "cross-b", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		admin := fx.Users["admin"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		topicA, err := svc.CreateTopic(ctx, alice, boardA.ID, "Cross topic A", "A first")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, bob, topicA.Topic.ID, "Bob in A", nil); err != nil {
			t.Fatal(err)
		}
		topicB, err := svc.CreateTopic(ctx, bob, boardB.ID, "Cross topic B", "B first")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, alice, topicB.Topic.ID, "Alice in B", nil); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		errs := make(chan error, 2)
		go func() {
			<-start
			_, err := svc.DeletePost(ctx, admin, topicA.Post.ID)
			errs <- err
		}()
		go func() {
			<-start
			_, err := svc.DeletePost(ctx, admin, topicB.Post.ID)
			errs <- err
		}()
		close(start)
		for i := 0; i < 2; i++ {
			if err := <-errs; err != nil {
				t.Fatalf("concurrent topic delete: %v", err)
			}
		}
		for _, board := range []store.Forum{boardA, boardB} {
			updated, err := fx.Store.GetForumByID(ctx, board.ID)
			if err != nil {
				t.Fatal(err)
			}
			if updated.TopicCount != 0 || updated.PostCount != 0 || updated.LastPostID != nil {
				t.Fatalf("forum %d after concurrent deletes = %+v", board.ID, updated)
			}
		}
		assertProfileStats(t, fx.Store, aliceID, 0, 0)
		assertProfileStats(t, fx.Store, bobID, 0, 0)
	})
}

func TestCreateReplyQuoteDeleteRace(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Quote Race", "quote-race", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()

		for i := 0; i < 4; i++ {
			created, err := svc.CreateTopic(ctx, alice, board.ID, fmt.Sprintf("Quote race %d", i), "First")
			if err != nil {
				t.Fatal(err)
			}
			target, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Quoted target", nil)
			if err != nil {
				t.Fatal(err)
			}
			before, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
			if err != nil {
				t.Fatal(err)
			}
			start := make(chan struct{})
			var replyErr, deleteErr error
			var wg sync.WaitGroup
			wg.Add(2)
			go func() {
				defer wg.Done()
				<-start
				_, replyErr = svc.CreateReply(ctx, alice, created.Topic.ID, "Quoting reply", &target.Post.ID)
			}()
			go func() {
				defer wg.Done()
				<-start
				_, deleteErr = svc.DeletePost(ctx, bob, target.Post.ID)
			}()
			close(start)
			wg.Wait()
			if deleteErr != nil {
				t.Fatalf("iteration %d DeletePost target: %v", i, deleteErr)
			}
			reloadedTopic, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
			if err != nil {
				t.Fatal(err)
			}
			visible, err := fx.Store.ListPostsByTopic(ctx, created.Topic.ID, 10, 0)
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case errors.Is(replyErr, forum.ErrInvalidQuote):
				if reloadedTopic.NextPostNumber != before.NextPostNumber {
					t.Fatalf("iteration %d invalid quote changed next_post_number = %d, want %d", i, reloadedTopic.NextPostNumber, before.NextPostNumber)
				}
				if len(visible) != 1 || visible[0].ID != created.Post.ID {
					t.Fatalf("iteration %d invalid quote changed visible posts = %+v", i, visible)
				}
			case replyErr == nil:
				if reloadedTopic.NextPostNumber != before.NextPostNumber+1 {
					t.Fatalf("iteration %d quote reply next_post_number = %d, want %d", i, reloadedTopic.NextPostNumber, before.NextPostNumber+1)
				}
				if len(visible) != 2 || visible[1].ReplyToPostID == nil || *visible[1].ReplyToPostID != target.Post.ID {
					t.Fatalf("iteration %d quoted reply not created correctly: %+v", i, visible)
				}
			default:
				t.Fatalf("iteration %d CreateReply error = %v", i, replyErr)
			}
		}
	})
}
