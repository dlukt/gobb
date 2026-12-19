package forum_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func addPermissionlessForum(t *testing.T, fx *testboard.Fixture, title, slug string) store.Forum {
	t.Helper()
	board, err := fx.Store.CreateForum(context.Background(), store.Forum{
		CategoryID: fx.Categories["general"].ID,
		Title:      title,
		Slug:       slug,
	})
	if err != nil {
		t.Fatalf("CreateForum(%q): %v", slug, err)
	}
	return board
}

func makeModerator(t *testing.T, fx *testboard.Fixture, userKey string, forums ...store.Forum) *auth.Viewer {
	t.Helper()
	ctx := context.Background()
	user, ok := fx.Users[userKey]
	if !ok {
		t.Fatalf("unknown fixture user %q", userKey)
	}
	moderators := fx.Groups["moderators"]
	if err := fx.Store.EnsureUserGroup(ctx, user.ID, moderators.ID); err != nil {
		t.Fatalf("add %s to moderators: %v", userKey, err)
	}
	for _, board := range forums {
		for _, permission := range []forum.Permission{forum.PermissionView, forum.PermissionModerate} {
			if err := fx.Store.EnsureForumPermission(ctx, board.ID, moderators.ID, string(permission)); err != nil {
				t.Fatalf("grant %s on forum %d: %v", permission, board.ID, err)
			}
		}
	}
	return user.Viewer()
}

func metadataHas(t *testing.T, raw, key, want string) bool {
	t.Helper()
	var values map[string]any
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		t.Fatalf("invalid audit metadata JSON %q: %v", raw, err)
	}
	value, ok := values[key]
	if !ok {
		return false
	}
	switch typed := value.(type) {
	case string:
		return typed == want
	case bool:
		return fmt.Sprint(typed) == want
	case float64:
		return fmt.Sprintf("%d", int64(typed)) == want
	default:
		return fmt.Sprint(typed) == want
	}
}

func assertForumCounts(t *testing.T, st store.Store, forumID, topics, posts int64) store.Forum {
	t.Helper()
	board, err := st.GetForumByID(context.Background(), forumID)
	if err != nil {
		t.Fatalf("GetForumByID(%d): %v", forumID, err)
	}
	if board.TopicCount != topics || board.PostCount != posts {
		t.Fatalf("forum %d counts = topics %d posts %d, want %d/%d", forumID, board.TopicCount, board.PostCount, topics, posts)
	}
	return board
}

func assertForumEmpty(t *testing.T, st store.Store, forumID int64) {
	t.Helper()
	board := assertForumCounts(t, st, forumID, 0, 0)
	if board.LastTopicID != nil || board.LastPostID != nil || board.LastPostAt != nil || board.LastPosterUserID != nil {
		t.Fatalf("empty forum %d pointers = %+v", forumID, board)
	}
}

func assertTopicPostsForum(t *testing.T, st store.Store, topicID, forumID int64) {
	t.Helper()
	posts, err := st.ListAllPostsByTopic(context.Background(), topicID)
	if err != nil {
		t.Fatalf("ListAllPostsByTopic: %v", err)
	}
	for _, post := range posts {
		if post.ForumID != forumID {
			t.Fatalf("post %d forum_id = %d, want %d", post.ID, post.ForumID, forumID)
		}
	}
}

func postNumberMap(posts []store.Post) map[int64]int64 {
	numbers := make(map[int64]int64, len(posts))
	for _, post := range posts {
		numbers[post.ID] = post.PostNumber
	}
	return numbers
}

func TestModerationPinLockPermissionsAndAudit(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Moderation", "moderation", false)
		alice := fx.Users["alice"].Viewer()
		admin := fx.Users["admin"].Viewer()
		moderator := makeModerator(t, fx, "bob", board)
		bobID := fx.Users["bob"].ID
		adminID := fx.Users["admin"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Pin target", "Body")
		if err != nil {
			t.Fatal(err)
		}
		topicID := created.Topic.ID

		for name, viewer := range map[string]*auth.Viewer{
			"guest":      nil,
			"registered": alice,
		} {
			if _, err := svc.SetTopicPinned(ctx, viewer, topicID, true); !errors.Is(err, forum.ErrForbidden) {
				t.Fatalf("%s SetTopicPinned error = %v, want ErrForbidden", name, err)
			}
			if _, err := svc.SetTopicLocked(ctx, viewer, topicID, true); !errors.Is(err, forum.ErrForbidden) {
				t.Fatalf("%s SetTopicLocked error = %v, want ErrForbidden", name, err)
			}
		}

		pinned, err := svc.SetTopicPinned(ctx, moderator, topicID, true)
		if err != nil {
			t.Fatalf("moderator SetTopicPinned: %v", err)
		}
		if !pinned.IsPinned || pinned.PinnedAt == nil {
			t.Fatalf("pinned topic = %+v", pinned)
		}
		pinRows := loadAuditRows(t, fx, forum.ActionTopicPin)
		if len(pinRows) != 1 || pinRows[0].ActorUserID != bobID ||
			pinRows[0].TargetType != "topic" || pinRows[0].TargetID != fmt.Sprint(topicID) ||
			pinRows[0].ForumID != board.ID || !metadataHas(t, pinRows[0].Metadata, "pinned", "true") {
			t.Fatalf("pin audit rows = %+v", pinRows)
		}
		if _, err := svc.SetTopicPinned(ctx, moderator, topicID, true); err != nil {
			t.Fatalf("idempotent SetTopicPinned: %v", err)
		}
		if rows := loadAuditRows(t, fx, forum.ActionTopicPin); len(rows) != 1 {
			t.Fatalf("idempotent pin audit rows = %+v", rows)
		}
		unpinned, err := svc.ToggleTopicPinned(ctx, moderator, topicID)
		if err != nil {
			t.Fatalf("ToggleTopicPinned: %v", err)
		}
		if unpinned.IsPinned || unpinned.PinnedAt != nil {
			t.Fatalf("unpinned topic = %+v", unpinned)
		}
		if rows := loadAuditRows(t, fx, forum.ActionTopicUnpin); len(rows) != 1 {
			t.Fatalf("unpin audit rows = %+v", rows)
		}

		locked, err := svc.SetTopicLocked(ctx, admin, topicID, true)
		if err != nil {
			t.Fatalf("SetTopicLocked: %v", err)
		}
		if !locked.IsLocked || locked.LockedAt == nil {
			t.Fatalf("locked topic = %+v", locked)
		}
		unlocked, err := svc.ToggleTopicLocked(ctx, admin, topicID)
		if err != nil {
			t.Fatalf("ToggleTopicLocked: %v", err)
		}
		if unlocked.IsLocked || unlocked.LockedAt != nil {
			t.Fatalf("unlocked topic = %+v", unlocked)
		}
		lockRows := loadAuditRows(t, fx, forum.ActionTopicLock)
		unlockRows := loadAuditRows(t, fx, forum.ActionTopicUnlock)
		if len(lockRows) != 1 || lockRows[0].ActorUserID != adminID || len(unlockRows) != 1 {
			t.Fatalf("lock/unlock audit rows = %+v / %+v", lockRows, unlockRows)
		}

		if _, err := svc.SetTopicPinned(ctx, moderator, 999999, true); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing SetTopicPinned error = %v, want ErrNotFound", err)
		}

		// A forum permission matrix can grant moderate without view; moderation
		// still requires visibility.
		moderateOnly := addPermissionlessForum(t, fx, "Moderate Only", "moderate-only")
		for _, permission := range []forum.Permission{forum.PermissionModerate} {
			if err := fx.Store.EnsureForumPermission(ctx, moderateOnly.ID, fx.Groups["moderators"].ID, string(permission)); err != nil {
				t.Fatal(err)
			}
		}
		moderateOnlyTopic, err := svc.CreateTopic(ctx, admin, moderateOnly.ID, "Moderate only topic", "Body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SetTopicPinned(ctx, moderator, moderateOnlyTopic.Topic.ID, true); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("moderate-without-view SetTopicPinned error = %v, want ErrForbidden", err)
		}
		if _, err := svc.DeleteTopic(ctx, moderator, moderateOnlyTopic.Topic.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("moderate-without-view DeleteTopic error = %v, want ErrForbidden", err)
		}

		bobUser := fx.Users["bob"].ID
		if _, err := fx.Store.CreateBan(ctx, store.Ban{UserID: &bobUser, CreatedBy: adminID}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SetTopicPinned(ctx, moderator, topicID, true); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("banned moderator SetTopicPinned error = %v, want ErrForbidden", err)
		}
	})

	t.Run("audit_rollback_sqlite", func(t *testing.T) {
		fx := testboard.New(t, testdb.NewSQLite(t))
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Rollback", "rollback", false)
		moderator := makeModerator(t, fx, "bob", board)
		created, err := svc.CreateTopic(ctx, fx.Users["alice"].Viewer(), board.ID, "Audit rollback", "Body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.Harness.DB.SQLite.ExecContext(ctx, `
			CREATE TRIGGER fail_mod_audit BEFORE INSERT ON audit_log
			BEGIN
				SELECT RAISE(ABORT, 'audit failure injected');
			END;
		`); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SetTopicPinned(ctx, moderator, created.Topic.ID, true); err == nil || !strings.Contains(err.Error(), "audit failure injected") {
			t.Fatalf("pin with failing audit error = %v", err)
		}
		reloaded, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.IsPinned || reloaded.PinnedAt != nil {
			t.Fatalf("failed audit pin persisted = %+v", reloaded)
		}
	})
}

func TestModerationMoveCountersSlugAndPermissions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		source := addWriteForum(t, fx, "Source Forum", "source-forum", false)
		dest := addWriteForum(t, fx, "Dest Forum", "dest-forum", false)
		other := addWriteForum(t, fx, "Other Forum", "other-forum", false)
		archived := addWriteForum(t, fx, "Archived Forum", "archived-forum", true)
		moderator := makeModerator(t, fx, "bob", source, dest, archived)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		if _, err := svc.CreateTopic(ctx, alice, dest.ID, "Move Me", "Existing"); err != nil {
			t.Fatal(err)
		}
		created, err := svc.CreateTopic(ctx, alice, source.ID, "Move Me", "First")
		if err != nil {
			t.Fatal(err)
		}
		reply, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Reply", nil)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.MoveTopic(ctx, alice, created.Topic.ID, dest.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("non-mod MoveTopic error = %v, want ErrForbidden", err)
		}
		if _, err := svc.MoveTopic(ctx, moderator, created.Topic.ID, source.ID); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("same-forum MoveTopic error = %v, want ErrValidation", err)
		}
		if _, err := svc.MoveTopic(ctx, moderator, created.Topic.ID, other.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unmoderated dest MoveTopic error = %v, want ErrForbidden", err)
		}
		if _, err := svc.MoveTopic(ctx, moderator, created.Topic.ID, archived.ID); !errors.Is(err, forum.ErrForumArchived) {
			t.Fatalf("archived dest MoveTopic error = %v, want ErrForumArchived", err)
		}
		if _, err := svc.MoveTopic(ctx, moderator, created.Topic.ID, 999999); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("missing dest MoveTopic error = %v, want ErrValidation", err)
		}

		aliceBefore, err := fx.Store.GetUserProfile(ctx, aliceID)
		if err != nil {
			t.Fatal(err)
		}
		bobBefore, err := fx.Store.GetUserProfile(ctx, bobID)
		if err != nil {
			t.Fatal(err)
		}
		destBefore := assertForumCounts(t, fx.Store, dest.ID, 1, 1)
		if destBefore.LastTopicID == nil || destBefore.LastPostID == nil {
			t.Fatalf("dest before move missing pointers: %+v", destBefore)
		}

		moved, err := svc.MoveTopic(ctx, moderator, created.Topic.ID, dest.ID)
		if err != nil {
			t.Fatalf("MoveTopic: %v", err)
		}
		if moved.Topic.ForumID != dest.ID || moved.Topic.Slug != "move-me-2" ||
			moved.Topic.MovedFromForumID == nil || *moved.Topic.MovedFromForumID != source.ID {
			t.Fatalf("moved topic = %+v", moved.Topic)
		}
		assertForumEmpty(t, fx.Store, source.ID)
		destAfter := assertForumCounts(t, fx.Store, dest.ID, 2, 3)
		if destAfter.LastTopicID == nil || *destAfter.LastTopicID != created.Topic.ID ||
			destAfter.LastPostID == nil || *destAfter.LastPostID != reply.Post.ID ||
			destAfter.LastPosterUserID == nil || *destAfter.LastPosterUserID != bobID {
			t.Fatalf("dest forum after move = %+v", destAfter)
		}
		assertTopicPostsForum(t, fx.Store, created.Topic.ID, dest.ID)
		aliceAfter, err := fx.Store.GetUserProfile(ctx, aliceID)
		if err != nil {
			t.Fatal(err)
		}
		bobAfter, err := fx.Store.GetUserProfile(ctx, bobID)
		if err != nil {
			t.Fatal(err)
		}
		if aliceAfter.PostCount != aliceBefore.PostCount || aliceAfter.TopicCount != aliceBefore.TopicCount ||
			bobAfter.PostCount != bobBefore.PostCount || bobAfter.TopicCount != bobBefore.TopicCount {
			t.Fatalf("move changed user stats: alice %+v -> %+v, bob %+v -> %+v", aliceBefore, aliceAfter, bobBefore, bobAfter)
		}
		rows := loadAuditRows(t, fx, forum.ActionTopicMove)
		if len(rows) != 1 || rows[0].ActorUserID != bobID || rows[0].TargetID != fmt.Sprint(created.Topic.ID) ||
			rows[0].ForumID != source.ID || !metadataHas(t, rows[0].Metadata, "new_forum_id", fmt.Sprint(dest.ID)) ||
			!metadataHas(t, rows[0].Metadata, "new_slug", "move-me-2") {
			t.Fatalf("move audit rows = %+v", rows)
		}

		reply2, err := svc.CreateReply(ctx, alice, created.Topic.ID, "After move", nil)
		if err != nil {
			t.Fatalf("reply after move: %v", err)
		}
		if reply2.Post.PostNumber != 3 || reply2.Post.ForumID != dest.ID {
			t.Fatalf("reply after move = %+v", reply2.Post)
		}
		if _, err := fx.Store.GetTopicBySlug(ctx, source.ID, "move-me"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("old slug lookup error = %v, want ErrNotFound", err)
		}
	})
}

func TestModerationDeleteRestoreTopicAndPost(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Delete Moderation", "delete-moderation", false)
		moderator := makeModerator(t, fx, "bob", board)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Moderate delete", "First")
		if err != nil {
			t.Fatal(err)
		}
		replyBob, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Bob reply", nil)
		if err != nil {
			t.Fatal(err)
		}
		replyAlice, err := svc.CreateReply(ctx, alice, created.Topic.ID, "Alice reply", nil)
		if err != nil {
			t.Fatal(err)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 3, created.Topic.ID, replyAlice.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, 2, 1)
		assertProfileStats(t, fx.Store, bobID, 1, 0)

		if _, err := svc.ModerateDeletePost(ctx, alice, replyBob.Post.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("non-mod ModerateDeletePost error = %v, want ErrForbidden", err)
		}
		deleted, err := svc.ModerateDeletePost(ctx, moderator, replyBob.Post.ID)
		if err != nil {
			t.Fatalf("ModerateDeletePost reply: %v", err)
		}
		if deleted.TopicDeleted || deleted.Post.DeletedAt == nil || deleted.Post.DeletedBy == nil || *deleted.Post.DeletedBy != bobID {
			t.Fatalf("moderated deleted reply = %+v", deleted)
		}
		if deleted.Topic.ReplyCount != 1 || deleted.Topic.LastPostID == nil || *deleted.Topic.LastPostID != replyAlice.Post.ID {
			t.Fatalf("topic after reply delete = %+v", deleted.Topic)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 2, created.Topic.ID, replyAlice.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, bobID, 0, 0)
		assertProfileStats(t, fx.Store, aliceID, 2, 1)
		if rows := loadAuditRows(t, fx, forum.ActionModerateDeletePost); len(rows) != 1 ||
			rows[0].TargetID != fmt.Sprint(replyBob.Post.ID) || !metadataHas(t, rows[0].Metadata, "topic_deleted", "false") {
			t.Fatalf("post delete audit rows = %+v", rows)
		}

		restoredPost, err := svc.ModerateRestorePost(ctx, moderator, replyBob.Post.ID)
		if err != nil {
			t.Fatalf("ModerateRestorePost reply: %v", err)
		}
		if restoredPost.Post.DeletedAt != nil || restoredPost.TopicDeleted || restoredPost.TopicRestored ||
			restoredPost.Topic.ReplyCount != 2 {
			t.Fatalf("restored reply = %+v", restoredPost)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 3, created.Topic.ID, replyAlice.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, bobID, 1, 0)
		if rows := loadAuditRows(t, fx, forum.ActionPostRestore); len(rows) != 1 ||
			rows[0].TargetID != fmt.Sprint(replyBob.Post.ID) || !metadataHas(t, rows[0].Metadata, "topic_restored", "false") {
			t.Fatalf("post restore audit rows = %+v", rows)
		}
		if _, err := svc.ModerateRestorePost(ctx, moderator, replyBob.Post.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("restore live post error = %v, want ErrNotFound", err)
		}

		deletedTopic, err := svc.ModerateDeletePost(ctx, moderator, created.Post.ID)
		if err != nil {
			t.Fatalf("ModerateDeletePost first: %v", err)
		}
		if !deletedTopic.TopicDeleted || deletedTopic.Topic.DeletedAt == nil || deletedTopic.Post.DeletedAt == nil {
			t.Fatalf("moderated deleted first post = %+v", deletedTopic)
		}
		reloadedReply, err := fx.Store.GetPostByID(ctx, replyAlice.Post.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloadedReply.DeletedAt != nil {
			t.Fatalf("topic deletion soft-deleted surviving reply = %+v", reloadedReply)
		}
		reloadedTopic, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloadedTopic.ReplyCount != 2 || reloadedTopic.LastPostID == nil || *reloadedTopic.LastPostID != replyAlice.Post.ID {
			t.Fatalf("deleted topic derived state = %+v", reloadedTopic)
		}
		assertForumEmpty(t, fx.Store, board.ID)
		assertProfileStats(t, fx.Store, aliceID, 0, 0)
		assertProfileStats(t, fx.Store, bobID, 0, 0)
		deleteRows := loadAuditRows(t, fx, forum.ActionModerateDeletePost)
		if len(deleteRows) != 2 || deleteRows[1].TargetID != fmt.Sprint(created.Post.ID) ||
			!metadataHas(t, deleteRows[1].Metadata, "topic_deleted", "true") {
			t.Fatalf("first-post delete audit rows = %+v", deleteRows)
		}

		regularPage, err := svc.GetForumTopicsPage(ctx, alice, board.ID, 1, 30)
		if err != nil {
			t.Fatalf("regular GetForumTopicsPage: %v", err)
		}
		if regularPage.TotalTopics != 0 || len(regularPage.Topics) != 0 || regularPage.CanModerate {
			t.Fatalf("regular forum page with deleted topic = %+v", regularPage)
		}
		modPage, err := svc.GetForumTopicsPage(ctx, moderator, board.ID, 1, 30)
		if err != nil {
			t.Fatalf("moderator GetForumTopicsPage: %v", err)
		}
		if modPage.TotalTopics != 1 || len(modPage.Topics) != 1 || !modPage.CanModerate ||
			modPage.Topics[0].Topic.DeletedAt == nil {
			t.Fatalf("moderator forum page = %+v", modPage)
		}
		if _, err := svc.GetTopic(ctx, alice, created.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("regular GetTopic(deleted topic) error = %v, want ErrNotFound", err)
		}
		modTopicPage, err := svc.GetTopicPage(ctx, moderator, created.Topic.ID, 1, 10)
		if err != nil {
			t.Fatalf("moderator GetTopicPage(deleted topic): %v", err)
		}
		if modTopicPage.TotalPosts != 3 || len(modTopicPage.Posts) != 3 || modTopicPage.Posts[0].Post.DeletedAt == nil {
			t.Fatalf("moderator deleted topic page = %+v", modTopicPage)
		}
		regularTopicPage, err := svc.GetTopicPage(ctx, alice, created.Topic.ID, 1, 10)
		if !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("regular GetTopicPage(deleted topic) = %+v, %v", regularTopicPage, err)
		}

		restoredTopic, err := svc.RestoreTopic(ctx, moderator, created.Topic.ID)
		if err != nil {
			t.Fatalf("RestoreTopic: %v", err)
		}
		if restoredTopic.Topic.DeletedAt != nil || restoredTopic.Topic.DeletedBy != nil {
			t.Fatalf("restored topic = %+v", restoredTopic.Topic)
		}
		firstAfterRestore, err := fx.Store.GetPostByID(ctx, created.Post.ID)
		if err != nil {
			t.Fatal(err)
		}
		if firstAfterRestore.DeletedAt != nil || firstAfterRestore.DeletedBy != nil {
			t.Fatalf("restored first post = %+v", firstAfterRestore)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 3, created.Topic.ID, replyAlice.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, 2, 1)
		assertProfileStats(t, fx.Store, bobID, 1, 0)
		if rows := loadAuditRows(t, fx, forum.ActionTopicRestore); len(rows) != 1 || rows[0].TargetID != fmt.Sprint(created.Topic.ID) {
			t.Fatalf("topic restore audit rows = %+v", rows)
		}
		if _, err := svc.RestoreTopic(ctx, moderator, created.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("restore live topic error = %v, want ErrNotFound", err)
		}

		// Explicit topic delete and first-post restore are equivalent paths.
		if _, err := svc.DeleteTopic(ctx, alice, created.Topic.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("non-mod DeleteTopic error = %v, want ErrForbidden", err)
		}
		byTopic, err := svc.DeleteTopic(ctx, moderator, created.Topic.ID)
		if err != nil {
			t.Fatalf("DeleteTopic: %v", err)
		}
		if byTopic.Topic.DeletedAt == nil || byTopic.Forum.PostCount != 0 || byTopic.Forum.TopicCount != 0 {
			t.Fatalf("DeleteTopic result = %+v", byTopic)
		}
		if rows := loadAuditRows(t, fx, forum.ActionTopicDelete); len(rows) != 1 || rows[0].TargetID != fmt.Sprint(created.Topic.ID) {
			t.Fatalf("topic delete audit rows = %+v", rows)
		}
		firstRestore, err := svc.ModerateRestorePost(ctx, moderator, created.Post.ID)
		if err != nil {
			t.Fatalf("ModerateRestorePost first post: %v", err)
		}
		if !firstRestore.TopicRestored || firstRestore.Post.DeletedAt != nil || firstRestore.Topic.DeletedAt != nil {
			t.Fatalf("first-post restore result = %+v", firstRestore)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 3, created.Topic.ID, replyAlice.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, 2, 1)
		restoreRows := loadAuditRows(t, fx, forum.ActionPostRestore)
		if len(restoreRows) != 2 || !metadataHas(t, restoreRows[1].Metadata, "topic_restored", "true") {
			t.Fatalf("first-post restore audit rows = %+v", restoreRows)
		}
	})
}

func TestSplitTopicRenumbersCountersAndPermissions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		source := addWriteForum(t, fx, "Split Source", "split-source", false)
		dest := addWriteForum(t, fx, "Split Dest", "split-dest", false)
		other := addWriteForum(t, fx, "Split Other", "split-other", false)
		archived := addWriteForum(t, fx, "Split Archived", "split-archived", true)
		moderator := makeModerator(t, fx, "bob", source, dest, archived)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		created, err := svc.CreateTopic(ctx, alice, source.ID, "Split source", "First")
		if err != nil {
			t.Fatal(err)
		}
		p2, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Bob two", nil)
		if err != nil {
			t.Fatal(err)
		}
		p3, err := svc.CreateReply(ctx, alice, created.Topic.ID, "Alice three", nil)
		if err != nil {
			t.Fatal(err)
		}
		p4, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Bob four", nil)
		if err != nil {
			t.Fatal(err)
		}
		p5, err := svc.CreateReply(ctx, alice, created.Topic.ID, "Alice five", nil)
		if err != nil {
			t.Fatal(err)
		}
		otherTopic, err := svc.CreateTopic(ctx, alice, source.ID, "Other split topic", "Other")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateTopic(ctx, alice, other.ID, "Other forum topic", "Body"); err != nil {
			t.Fatal(err)
		}
		assertForumStats(t, fx.Store, source.ID, 2, 6, otherTopic.Topic.ID, otherTopic.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, 5, 3)
		assertProfileStats(t, fx.Store, bobID, 2, 0)

		if _, err := svc.SplitTopic(ctx, alice, created.Topic.ID, "Nope", dest.ID, []int64{p2.Post.ID}); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("non-mod SplitTopic error = %v, want ErrForbidden", err)
		}
		if _, err := svc.SplitTopic(ctx, moderator, created.Topic.ID, "Nope", other.ID, []int64{p2.Post.ID}); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unmoderated dest SplitTopic error = %v, want ErrForbidden", err)
		}
		if _, err := svc.SplitTopic(ctx, moderator, created.Topic.ID, "Nope", archived.ID, []int64{p2.Post.ID}); !errors.Is(err, forum.ErrForumArchived) {
			t.Fatalf("archived dest SplitTopic error = %v, want ErrForumArchived", err)
		}
		for name, ids := range map[string][]int64{
			"empty":       nil,
			"first_post":  {created.Post.ID},
			"other_topic": {otherTopic.Post.ID},
			"cross_topic": {p2.Post.ID, otherTopic.Post.ID},
			"nonpositive": {0},
			"missing":     {999999},
		} {
			if _, err := svc.SplitTopic(ctx, moderator, created.Topic.ID, "Nope", dest.ID, ids); !errors.Is(err, forum.ErrValidation) {
				t.Fatalf("%s SplitTopic error = %v, want ErrValidation", name, err)
			}
		}
		assertForumStats(t, fx.Store, source.ID, 2, 6, otherTopic.Topic.ID, otherTopic.Post.ID, aliceID)
		assertForumEmpty(t, fx.Store, dest.ID)

		result, err := svc.SplitTopic(ctx, moderator, created.Topic.ID, "Split Target", dest.ID, []int64{p4.Post.ID, p2.Post.ID})
		if err != nil {
			t.Fatalf("SplitTopic: %v", err)
		}
		if result.NewTopic.ForumID != dest.ID || result.NewTopic.Title != "Split Target" ||
			result.NewTopic.Slug != "split-target" || result.NewTopic.AuthorUserID != bobID ||
			result.NewTopic.NextPostNumber != 3 || result.NewTopic.ReplyCount != 1 ||
			result.NewTopic.LastPostID == nil || *result.NewTopic.LastPostID != p4.Post.ID ||
			result.NewTopic.LastPosterUserID == nil || *result.NewTopic.LastPosterUserID != bobID {
			t.Fatalf("new split topic = %+v", result.NewTopic)
		}
		if len(result.MovedPosts) != 2 ||
			result.MovedPosts[0].ID != p2.Post.ID || result.MovedPosts[0].PostNumber != 1 ||
			result.MovedPosts[1].ID != p4.Post.ID || result.MovedPosts[1].PostNumber != 2 ||
			result.MovedPosts[0].TopicID != result.NewTopic.ID || result.MovedPosts[0].ForumID != dest.ID ||
			result.MovedPosts[0].AuthorUserID != bobID || result.MovedPosts[1].AuthorUserID != bobID {
			t.Fatalf("moved posts = %+v", result.MovedPosts)
		}
		if result.SourceTopic.ID != created.Topic.ID || result.SourceTopic.ReplyCount != 2 ||
			result.SourceTopic.NextPostNumber != 6 ||
			result.SourceTopic.LastPostID == nil || *result.SourceTopic.LastPostID != p5.Post.ID {
			t.Fatalf("source topic after split = %+v", result.SourceTopic)
		}
		sourcePosts, err := fx.Store.ListAllPostsByTopic(ctx, created.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := postNumberMap(sourcePosts); got[created.Post.ID] != 1 || got[p3.Post.ID] != 3 || got[p5.Post.ID] != 5 || len(got) != 3 {
			t.Fatalf("source post numbers after split = %+v", got)
		}
		newPosts, err := fx.Store.ListAllPostsByTopic(ctx, result.NewTopic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := postNumberMap(newPosts); got[p2.Post.ID] != 1 || got[p4.Post.ID] != 2 || len(got) != 2 {
			t.Fatalf("new topic post numbers = %+v", got)
		}
		sourceForum := assertForumCounts(t, fx.Store, source.ID, 2, 4)
		if sourceForum.LastTopicID == nil || *sourceForum.LastTopicID != otherTopic.Topic.ID ||
			sourceForum.LastPostID == nil || *sourceForum.LastPostID != otherTopic.Post.ID {
			t.Fatalf("source forum pointers after split = %+v", sourceForum)
		}
		destForum := assertForumCounts(t, fx.Store, dest.ID, 1, 2)
		if destForum.LastTopicID == nil || *destForum.LastTopicID != result.NewTopic.ID ||
			destForum.LastPostID == nil || *destForum.LastPostID != p4.Post.ID ||
			destForum.LastPosterUserID == nil || *destForum.LastPosterUserID != bobID {
			t.Fatalf("dest forum after split = %+v", destForum)
		}
		assertProfileStats(t, fx.Store, aliceID, 5, 3)
		assertProfileStats(t, fx.Store, bobID, 2, 1)
		rows := loadAuditRows(t, fx, forum.ActionTopicSplit)
		if len(rows) != 1 || rows[0].ActorUserID != bobID || rows[0].TargetID != fmt.Sprint(created.Topic.ID) ||
			rows[0].ForumID != source.ID || !metadataHas(t, rows[0].Metadata, "new_topic_id", fmt.Sprint(result.NewTopic.ID)) ||
			!metadataHas(t, rows[0].Metadata, "destination_forum_id", fmt.Sprint(dest.ID)) {
			t.Fatalf("split audit rows = %+v", rows)
		}

		// Source numbering keeps its gaps on future replies.
		replySix, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Sixth", nil)
		if err != nil {
			t.Fatalf("reply after split: %v", err)
		}
		if replySix.Post.PostNumber != 6 {
			t.Fatalf("post-split reply number = %d, want 6", replySix.Post.PostNumber)
		}

		// Splitting within the same forum changes topic count but not post count.
		sameForum, err := svc.SplitTopic(ctx, moderator, created.Topic.ID, "Same Forum Split", source.ID, []int64{p5.Post.ID})
		if err != nil {
			t.Fatalf("same-forum SplitTopic: %v", err)
		}
		if sameForum.DestinationForum.ID != source.ID || sameForum.NewTopic.ForumID != source.ID ||
			sameForum.NewTopic.AuthorUserID != aliceID || sameForum.NewTopic.NextPostNumber != 2 {
			t.Fatalf("same-forum split result = %+v", sameForum)
		}
		assertForumCounts(t, fx.Store, source.ID, 3, 5)
		assertProfileStats(t, fx.Store, aliceID, 5, 4)
		assertProfileStats(t, fx.Store, bobID, 3, 1)
	})
}

func TestMergeTopicRenumbersRedirectsCountersAndPermissions(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		sourceBoard := addWriteForum(t, fx, "Merge Source", "merge-source", false)
		targetBoard := addWriteForum(t, fx, "Merge Target", "merge-target", false)
		other := addWriteForum(t, fx, "Merge Other", "merge-other", false)
		archivedBoard := addWriteForum(t, fx, "Merge Archived", "merge-archived", true)
		moderator := makeModerator(t, fx, "bob", sourceBoard, targetBoard, archivedBoard)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		target, err := svc.CreateTopic(ctx, bob, targetBoard.ID, "Merge target", "Target first")
		if err != nil {
			t.Fatal(err)
		}
		targetReply2, err := svc.CreateReply(ctx, alice, target.Topic.ID, "Target two", nil)
		if err != nil {
			t.Fatal(err)
		}
		targetReply3, err := svc.CreateReply(ctx, bob, target.Topic.ID, "Target three", nil)
		if err != nil {
			t.Fatal(err)
		}
		// Leave a gap and a deleted placeholder row in the target before merging.
		if _, err := svc.DeletePost(ctx, alice, targetReply2.Post.ID); err != nil {
			t.Fatal(err)
		}
		source, err := svc.CreateTopic(ctx, alice, sourceBoard.ID, "Merge source", "Source first")
		if err != nil {
			t.Fatal(err)
		}
		sourceReply2, err := svc.CreateReply(ctx, bob, source.Topic.ID, "Source two", nil)
		if err != nil {
			t.Fatal(err)
		}
		sourceReply3, err := svc.CreateReply(ctx, alice, source.Topic.ID, "Source three", nil)
		if err != nil {
			t.Fatal(err)
		}
		assertForumStats(t, fx.Store, sourceBoard.ID, 1, 3, source.Topic.ID, sourceReply3.Post.ID, aliceID)
		targetForumBefore := assertForumCounts(t, fx.Store, targetBoard.ID, 1, 2)
		if targetForumBefore.LastTopicID == nil || *targetForumBefore.LastTopicID != target.Topic.ID {
			t.Fatalf("target forum before merge = %+v", targetForumBefore)
		}
		otherTarget, err := svc.CreateTopic(ctx, alice, other.ID, "Other target", "Other")
		if err != nil {
			t.Fatal(err)
		}
		aliceBefore, err := fx.Store.GetUserProfile(ctx, aliceID)
		if err != nil {
			t.Fatal(err)
		}
		bobBefore, err := fx.Store.GetUserProfile(ctx, bobID)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := svc.MergeTopic(ctx, alice, source.Topic.ID, target.Topic.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("non-mod MergeTopic error = %v, want ErrForbidden", err)
		}
		if _, err := svc.MergeTopic(ctx, moderator, source.Topic.ID, source.Topic.ID); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("self MergeTopic error = %v, want ErrValidation", err)
		}
		archivedTarget, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID: archivedBoard.ID, AuthorUserID: aliceID, Title: "Archived target", Slug: "archived-target",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID: archivedTarget.ID, ForumID: archivedBoard.ID, AuthorUserID: aliceID,
			PostNumber: 1, BodyMD: "Archived", BodyHTML: "<p>Archived</p>",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.MergeTopic(ctx, moderator, source.Topic.ID, archivedTarget.ID); !errors.Is(err, forum.ErrForumArchived) {
			t.Fatalf("archived target MergeTopic error = %v, want ErrForumArchived", err)
		}
		if _, err := svc.MergeTopic(ctx, moderator, source.Topic.ID, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing target MergeTopic error = %v, want ErrNotFound", err)
		}
		if _, err := svc.MergeTopic(ctx, moderator, source.Topic.ID, otherTarget.Topic.ID); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("unmoderated target MergeTopic error = %v, want ErrForbidden", err)
		}

		result, err := svc.MergeTopic(ctx, moderator, source.Topic.ID, target.Topic.ID)
		if err != nil {
			t.Fatalf("MergeTopic: %v", err)
		}
		if result.MovedPosts != 3 || result.TotalPosts != 6 ||
			result.SourceTopic.DeletedAt != nil || result.SourceTopic.MergedIntoTopicID == nil ||
			*result.SourceTopic.MergedIntoTopicID != target.Topic.ID ||
			result.SourceTopic.ReplyCount != 0 || result.SourceTopic.LastPostID != nil ||
			result.SourceTopic.NextPostNumber != 2 {
			t.Fatalf("merged source topic = %+v", result.SourceTopic)
		}
		if result.TargetTopic.NextPostNumber != 7 || result.TargetTopic.ReplyCount != 4 ||
			result.TargetTopic.LastPostID == nil || *result.TargetTopic.LastPostID != sourceReply3.Post.ID ||
			result.TargetTopic.LastPosterUserID == nil || *result.TargetTopic.LastPosterUserID != aliceID {
			t.Fatalf("merged target topic = %+v", result.TargetTopic)
		}
		sourcePosts, err := fx.Store.ListAllPostsByTopic(ctx, source.Topic.ID)
		if err != nil || len(sourcePosts) != 0 {
			t.Fatalf("source topic posts after merge = %+v, %v", sourcePosts, err)
		}
		targetPosts, err := fx.Store.ListAllPostsByTopic(ctx, target.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		numbers := postNumberMap(targetPosts)
		wantNumbers := map[int64]int64{
			target.Post.ID:       1,
			targetReply2.Post.ID: 2,
			targetReply3.Post.ID: 3,
			source.Post.ID:       4,
			sourceReply2.Post.ID: 5,
			sourceReply3.Post.ID: 6,
		}
		if len(numbers) != len(wantNumbers) {
			t.Fatalf("merged post count = %d, want %d (%v)", len(numbers), len(wantNumbers), numbers)
		}
		for id, want := range wantNumbers {
			if numbers[id] != want {
				t.Fatalf("post %d number = %d, want %d (all %v)", id, numbers[id], want, numbers)
			}
		}
		for _, post := range targetPosts {
			if post.TopicID != target.Topic.ID || post.ForumID != targetBoard.ID {
				t.Fatalf("merged post placement = %+v", post)
			}
		}
		deletedPlaceholder, err := fx.Store.GetPostByID(ctx, targetReply2.Post.ID)
		if err != nil || deletedPlaceholder.DeletedAt == nil {
			t.Fatalf("deleted placeholder after merge = %+v, %v", deletedPlaceholder, err)
		}
		assertForumEmpty(t, fx.Store, sourceBoard.ID)
		targetForumAfter := assertForumCounts(t, fx.Store, targetBoard.ID, 1, 5)
		if targetForumAfter.LastTopicID == nil || *targetForumAfter.LastTopicID != target.Topic.ID ||
			targetForumAfter.LastPostID == nil || *targetForumAfter.LastPostID != sourceReply3.Post.ID {
			t.Fatalf("target forum after merge = %+v", targetForumAfter)
		}
		aliceAfter, err := fx.Store.GetUserProfile(ctx, aliceID)
		if err != nil {
			t.Fatal(err)
		}
		bobAfter, err := fx.Store.GetUserProfile(ctx, bobID)
		if err != nil {
			t.Fatal(err)
		}
		if aliceAfter.PostCount != aliceBefore.PostCount || aliceAfter.TopicCount != aliceBefore.TopicCount-1 {
			t.Fatalf("alice stats after merge = %+v, before %+v", aliceAfter, aliceBefore)
		}
		if bobAfter.PostCount != bobBefore.PostCount || bobAfter.TopicCount != bobBefore.TopicCount {
			t.Fatalf("bob stats after merge = %+v, before %+v", bobAfter, bobBefore)
		}
		rows := loadAuditRows(t, fx, forum.ActionTopicMerge)
		if len(rows) != 1 || rows[0].ActorUserID != bobID || rows[0].TargetID != fmt.Sprint(source.Topic.ID) ||
			rows[0].ForumID != sourceBoard.ID || !metadataHas(t, rows[0].Metadata, "target_topic_id", fmt.Sprint(target.Topic.ID)) ||
			!metadataHas(t, rows[0].Metadata, "moved_posts", "3") {
			t.Fatalf("merge audit rows = %+v", rows)
		}

		replyAfter, err := svc.CreateReply(ctx, alice, target.Topic.ID, "After merge", nil)
		if err != nil {
			t.Fatalf("reply after merge: %v", err)
		}
		if replyAfter.Post.PostNumber != 7 || replyAfter.Post.ForumID != targetBoard.ID {
			t.Fatalf("reply after merge = %+v", replyAfter.Post)
		}
		permalink, err := svc.GetPostPermalink(ctx, alice, sourceReply2.Post.ID, 20)
		if err != nil || permalink.Topic.ID != target.Topic.ID {
			t.Fatalf("moved post permalink = %+v, %v", permalink, err)
		}
		if _, err := svc.MergeTopic(ctx, moderator, source.Topic.ID, target.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("merge already merged source error = %v, want ErrNotFound", err)
		}
		if _, err := svc.MergeTopic(ctx, moderator, target.Topic.ID, source.Topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("merge into merged target error = %v, want ErrNotFound", err)
		}

		// Merging within one forum reduces topic count but preserves post count.
		sameBoard := addWriteForum(t, fx, "Merge Same", "merge-same", false)
		sameModerator := makeModerator(t, fx, "bob", sameBoard)
		sameTarget, err := svc.CreateTopic(ctx, bob, sameBoard.ID, "Same target", "Target")
		if err != nil {
			t.Fatal(err)
		}
		sameSource, err := svc.CreateTopic(ctx, alice, sameBoard.ID, "Same source", "Source")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, alice, sameSource.Topic.ID, "Source reply", nil); err != nil {
			t.Fatal(err)
		}
		assertForumCounts(t, fx.Store, sameBoard.ID, 2, 3)
		sameResult, err := svc.MergeTopic(ctx, sameModerator, sameSource.Topic.ID, sameTarget.Topic.ID)
		if err != nil {
			t.Fatalf("same-forum MergeTopic: %v", err)
		}
		if sameResult.TargetTopic.ReplyCount != 2 || sameResult.TargetTopic.NextPostNumber != 4 {
			t.Fatalf("same-forum merge target = %+v", sameResult.TargetTopic)
		}
		assertForumCounts(t, fx.Store, sameBoard.ID, 1, 3)
	})
}

func TestMergeTopicReverseCreationOrderGapsAndActivity(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		sourceBoard := addWriteForum(t, fx, "Reverse Source", "reverse-source", false)
		targetBoard := addWriteForum(t, fx, "Reverse Target", "reverse-target", false)
		moderator := makeModerator(t, fx, "bob", sourceBoard, targetBoard)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()

		// Source is created first with lower row IDs, then a split creates real
		// numbering gaps (leaving source posts #1 and #4 out of 4).
		source, err := svc.CreateTopic(ctx, alice, sourceBoard.ID, "Older source", "Source one")
		if err != nil {
			t.Fatal(err)
		}
		sourceTwo, err := svc.CreateReply(ctx, bob, source.Topic.ID, "Source two", nil)
		if err != nil {
			t.Fatal(err)
		}
		sourceThree, err := svc.CreateReply(ctx, alice, source.Topic.ID, "Source three", nil)
		if err != nil {
			t.Fatal(err)
		}
		sourceFour, err := svc.CreateReply(ctx, bob, source.Topic.ID, "Source four", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SplitTopic(ctx, moderator, source.Topic.ID, "Source gap split", sourceBoard.ID, []int64{sourceTwo.Post.ID, sourceThree.Post.ID}); err != nil {
			t.Fatalf("source gap split: %v", err)
		}
		sourcePostsBefore, err := fx.Store.ListAllPostsByTopic(ctx, source.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if sourceMap := postNumberMap(sourcePostsBefore); len(sourceMap) != 2 ||
			sourceMap[source.Post.ID] != 1 || sourceMap[sourceFour.Post.ID] != 4 {
			t.Fatalf("source gap numbers = %v, want 1 and 4", sourceMap)
		}

		// Target is newer and a split leaves target posts #1, #3, #4.
		target, err := svc.CreateTopic(ctx, bob, targetBoard.ID, "Newer target", "Target one")
		if err != nil {
			t.Fatal(err)
		}
		targetTwo, err := svc.CreateReply(ctx, alice, target.Topic.ID, "Target two", nil)
		if err != nil {
			t.Fatal(err)
		}
		targetThree, err := svc.CreateReply(ctx, bob, target.Topic.ID, "Target three", nil)
		if err != nil {
			t.Fatal(err)
		}
		targetFour, err := svc.CreateReply(ctx, alice, target.Topic.ID, "Target four", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SplitTopic(ctx, moderator, target.Topic.ID, "Target gap split", targetBoard.ID, []int64{targetTwo.Post.ID}); err != nil {
			t.Fatalf("target gap split: %v", err)
		}
		targetPostsBefore, err := fx.Store.ListAllPostsByTopic(ctx, target.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if targetMap := postNumberMap(targetPostsBefore); len(targetMap) != 3 ||
			targetMap[target.Post.ID] != 1 || targetMap[targetThree.Post.ID] != 3 || targetMap[targetFour.Post.ID] != 4 {
			t.Fatalf("target gap numbers = %v, want 1, 3, 4", targetMap)
		}

		result, err := svc.MergeTopic(ctx, moderator, source.Topic.ID, target.Topic.ID)
		if err != nil {
			t.Fatalf("reverse-order MergeTopic: %v", err)
		}
		if result.TotalPosts != 5 || result.MovedPosts != 2 {
			t.Fatalf("reverse merge counts = %+v", result)
		}
		posts, err := fx.Store.ListAllPostsByTopic(ctx, target.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		numbers := postNumberMap(posts)
		want := map[int64]int64{
			target.Post.ID:      1,
			targetThree.Post.ID: 2,
			targetFour.Post.ID:  3,
			source.Post.ID:      4,
			sourceFour.Post.ID:  5,
		}
		if len(numbers) != len(want) {
			t.Fatalf("reverse merge post count = %d, want %d (%v)", len(numbers), len(want), numbers)
		}
		for id, wantNumber := range want {
			if numbers[id] != wantNumber {
				t.Fatalf("reverse merge post %d number = %d, want %d (all %v)", id, numbers[id], wantNumber, numbers)
			}
		}
		// Appending older source posts must not regress topic/forum activity
		// pointers to the older timestamps.
		if result.TargetTopic.LastPostID == nil || *result.TargetTopic.LastPostID != targetFour.Post.ID ||
			result.TargetTopic.LastPostAt == nil || !result.TargetTopic.LastPostAt.Equal(targetFour.Post.CreatedAt) ||
			result.TargetTopic.LastPosterUserID == nil || *result.TargetTopic.LastPosterUserID != fx.Users["alice"].ID {
			t.Fatalf("target topic activity after reverse merge = %+v", result.TargetTopic)
		}
		forumAfter, err := fx.Store.GetForumByID(ctx, targetBoard.ID)
		if err != nil {
			t.Fatal(err)
		}
		if forumAfter.LastPostID == nil || *forumAfter.LastPostID != targetFour.Post.ID ||
			forumAfter.LastPostAt == nil || !forumAfter.LastPostAt.Equal(targetFour.Post.CreatedAt) {
			t.Fatalf("target forum activity after reverse merge = %+v", forumAfter)
		}
	})
}

type moveOnCountStore struct {
	store.Store
	once    sync.Once
	move    func() error
	moveErr error
}

func (s *moveOnCountStore) CountPostsByTopic(ctx context.Context, topicID int64) (int64, error) {
	s.once.Do(func() { s.moveErr = s.move() })
	if s.moveErr != nil {
		return 0, s.moveErr
	}
	return s.Store.CountPostsByTopic(ctx, topicID)
}

type moveOnListStore struct {
	store.Store
	once    sync.Once
	move    func() error
	moveErr error
}

func (s *moveOnListStore) ListPostsByTopic(ctx context.Context, topicID, limit, offset int64) ([]store.Post, error) {
	s.once.Do(func() { s.moveErr = s.move() })
	if s.moveErr != nil {
		return nil, s.moveErr
	}
	return s.Store.ListPostsByTopic(ctx, topicID, limit, offset)
}

func TestTopicPageRetriesConcurrentMoveToRestrictedForum(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		board := addWriteForum(t, fx, "Public Read", "public-read", false)
		svc := forum.NewService(fx.Store)
		created, err := svc.CreateTopic(ctx, fx.Users["alice"].Viewer(), board.ID, "Race read topic", "First")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, fx.Users["bob"].Viewer(), created.Topic.ID, "Reply", nil); err != nil {
			t.Fatal(err)
		}
		hookStore := &moveOnCountStore{
			Store: fx.Store,
			move: func() error {
				_, err := forum.NewService(fx.Store).MoveTopic(ctx, fx.Users["admin"].Viewer(), created.Topic.ID, fx.Forums["hidden"].ID)
				return err
			},
		}
		page, err := forum.NewService(hookStore).GetTopicPage(ctx, fx.Users["alice"].Viewer(), created.Topic.ID, 1, 20)
		if hookStore.moveErr != nil {
			t.Fatalf("concurrent move failed: %v", hookStore.moveErr)
		}
		if !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetTopicPage after concurrent move to hidden forum = %+v, %v; want ErrNotFound", page, err)
		}
		if len(page.Posts) != 0 {
			t.Fatalf("leaked posts after concurrent move: %+v", page.Posts)
		}

		// ListPosts applies the same placement revalidation.
		second, err := svc.CreateTopic(ctx, fx.Users["alice"].Viewer(), board.ID, "Race list topic", "First")
		if err != nil {
			t.Fatal(err)
		}
		listHook := &moveOnListStore{
			Store: fx.Store,
			move: func() error {
				_, err := forum.NewService(fx.Store).MoveTopic(ctx, fx.Users["admin"].Viewer(), second.Topic.ID, fx.Forums["hidden"].ID)
				return err
			},
		}
		posts, err := forum.NewService(listHook).ListPosts(ctx, fx.Users["alice"].Viewer(), second.Topic.ID, 20, 0)
		if listHook.moveErr != nil {
			t.Fatalf("concurrent list move failed: %v", listHook.moveErr)
		}
		if !errors.Is(err, store.ErrNotFound) || len(posts) != 0 {
			t.Fatalf("ListPosts after concurrent move = %+v, %v; want ErrNotFound", posts, err)
		}
	})
}

var _ = time.Now
