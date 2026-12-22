package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestMaintenanceRebuildSearchIndexSQLite(t *testing.T) {
	testMaintenanceRebuildSearchIndex(t, testdb.NewSQLite(t))
}

func TestMaintenanceRebuildSearchIndexPostgres(t *testing.T) {
	testMaintenanceRebuildSearchIndex(t, testdb.NewPostgres(t))
}

func testMaintenanceRebuildSearchIndex(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	st := openSettingsTestStore(t, h)
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatalf("promote admin: %v", err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	memberViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleUser}}
	svc := admin.NewMaintenanceService(st)

	if _, err := svc.RebuildSearchIndex(ctx, memberViewer); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member rebuild error = %v, want ErrForbidden", err)
	}
	if _, err := admin.NewMaintenanceService(nil).RebuildSearchIndex(ctx, adminViewer); err == nil {
		t.Fatal("nil-store rebuild succeeded")
	}

	now := time.Now().UTC()
	category, err := st.CreateCategory(ctx, store.Category{
		Title: "Maintenance", Slug: "maintenance", IsVisible: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	board, err := st.CreateForum(ctx, store.Forum{
		CategoryID: category.ID, Title: "Maintenance board", Slug: "maintenance-board", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := st.CreateTopic(ctx, store.Topic{
		ForumID: board.ID, AuthorUserID: h.UserID, Title: "Rebuild Topic", Slug: "rebuild-topic",
		NextPostNumber: 2, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreatePost(ctx, store.Post{
		TopicID: topic.ID, ForumID: board.ID, AuthorUserID: h.UserID, PostNumber: 1,
		BodyMD: "maintenancetoken **bold**", BodyHTML: "<p>maintenancetoken <strong>bold</strong></p>",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	count, err := svc.RebuildSearchIndex(ctx, adminViewer)
	if err != nil || count != 1 {
		t.Fatalf("RebuildSearchIndex = %d, %v", count, err)
	}
	results, total, err := st.SearchPosts(ctx, store.PostSearchFilter{
		Query: "maintenancetoken", ForumIDs: []int64{board.ID}, Limit: 10,
	})
	if err != nil || total != 1 || len(results) != 1 || results[0].PostID == 0 || !strings.Contains(results[0].BodyMD, "maintenancetoken") {
		t.Fatalf("rebuilt search = %+v total=%d err=%v", results, total, err)
	}
	entries, total, err := st.ListAuditPage(ctx, store.AuditFilter{
		Action: admin.ActionMaintenanceRebuildSearch, ViewerUserID: h.UserID, Limit: 10,
	})
	if err != nil || total != 1 || len(entries) != 1 || entries[0].ActorUserID != h.UserID {
		t.Fatalf("maintenance audit = %+v total=%d err=%v", entries, total, err)
	}

	if err := st.ClearPostSearch(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatalf("demote admin: %v", err)
	}
	if _, err := svc.RebuildSearchIndex(ctx, adminViewer); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale admin rebuild error = %v, want ErrForbidden", err)
	}
	if results, total, err := st.SearchPosts(ctx, store.PostSearchFilter{Query: "maintenancetoken", ForumIDs: []int64{board.ID}, Limit: 10}); err != nil || total != 0 || len(results) != 0 {
		t.Fatalf("stale admin changed index = %+v total=%d err=%v", results, total, err)
	}
}

func TestMaintenanceRecountCountersSQLite(t *testing.T) {
	testMaintenanceRecountCounters(t, testdb.NewSQLite(t))
}

func TestMaintenanceRecountCountersPostgres(t *testing.T) {
	testMaintenanceRecountCounters(t, testdb.NewPostgres(t))
}

func testMaintenanceRecountCounters(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	st := openSettingsTestStore(t, h)
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatalf("promote admin: %v", err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	memberViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleUser}}
	svc := admin.NewMaintenanceService(st)

	if _, err := svc.RecountCounters(ctx, memberViewer); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member recount error = %v, want ErrForbidden", err)
	}
	if _, err := admin.NewMaintenanceService(nil).RecountCounters(ctx, adminViewer); err == nil {
		t.Fatal("nil-store recount succeeded")
	}

	secondResult, err := h.Auth.Register(ctx, core.RegisterCommand{
		Email: "second-maint@example.com", Username: "secondmaint", Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatal(err)
	}
	secondID := string(secondResult.User.ID)
	if _, err := st.EnsureUserProfile(ctx, h.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.EnsureUserProfile(ctx, secondID); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	category, err := st.CreateCategory(ctx, store.Category{
		Title: "Counters", Slug: "counters", IsVisible: true, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	forum1, err := st.CreateForum(ctx, store.Forum{
		CategoryID: category.ID, Title: "Forum One", Slug: "forum-one", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	forum2, err := st.CreateForum(ctx, store.Forum{
		CategoryID: category.ID, Title: "Forum Two", Slug: "forum-two", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	createTopic := func(forumID int64, author, slug string) store.Topic {
		t.Helper()
		topic, err := st.CreateTopic(ctx, store.Topic{
			ForumID: forumID, AuthorUserID: author, Title: slug, Slug: slug,
			NextPostNumber: 4, CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			t.Fatal(err)
		}
		return topic
	}
	createPost := func(topic store.Topic, author string, number int64, at time.Time) store.Post {
		t.Helper()
		post, err := st.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: topic.ForumID, AuthorUserID: author, PostNumber: number,
			BodyMD: "body", BodyHTML: "<p>body</p>", CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		return post
	}

	topic1 := createTopic(forum1.ID, h.UserID, "topic-one")
	createPost(topic1, h.UserID, 1, now)
	post2 := createPost(topic1, secondID, 2, now.Add(time.Minute))
	deletedReply := createPost(topic1, secondID, 3, now.Add(2*time.Minute))
	if _, err := st.SoftDeletePost(ctx, deletedReply.ID, h.UserID, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	topic2 := createTopic(forum2.ID, secondID, "topic-two")
	deletedFirst := createPost(topic2, secondID, 1, now)
	hiddenReply := createPost(topic2, h.UserID, 2, now.Add(30*time.Second))
	if _, err := st.SoftDeletePost(ctx, deletedFirst.ID, h.UserID, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SoftDeleteTopic(ctx, topic2.ID, h.UserID, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	topic3 := createTopic(forum1.ID, h.UserID, "topic-three")
	mergedPost := createPost(topic3, h.UserID, 1, now)
	if _, err := st.MarkTopicMerged(ctx, topic3.ID, topic1.ID, now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}

	bogusID := int64(987654)
	bogusTime := now.Add(100 * time.Hour)
	bogusPoster := "00000000-0000-0000-0000-000000000000"
	if _, err := st.UpdateForumPostState(ctx, forum1.ID, 99, 88, &bogusID, &bogusID, &bogusTime, &bogusPoster, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateForumPostState(ctx, forum2.ID, 77, 66, &bogusID, &bogusID, &bogusTime, &bogusPoster, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTopicPostState(ctx, topic1.ID, 77, &bogusID, &bogusTime, &bogusPoster, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTopicPostState(ctx, topic2.ID, 66, &bogusID, &bogusTime, &bogusPoster, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateTopicPostState(ctx, topic3.ID, 55, &mergedPost.ID, &bogusTime, &bogusPoster, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateUserPostCounts(ctx, h.UserID, 50, 50, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateUserPostCounts(ctx, secondID, 40, 40, now); err != nil {
		t.Fatal(err)
	}

	result, err := svc.RecountCounters(ctx, adminViewer)
	if err != nil {
		t.Fatalf("RecountCounters: %v", err)
	}
	if result.Forums != 2 || result.Topics != 3 || result.Users != 2 {
		t.Fatalf("RecountCounters result = %+v, want forums=2 topics=3 users=2", result)
	}

	f1, err := st.GetForumByID(ctx, forum1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if f1.TopicCount != 1 || f1.PostCount != 2 || f1.LastTopicID == nil || *f1.LastTopicID != topic1.ID ||
		f1.LastPostID == nil || *f1.LastPostID != post2.ID || f1.LastPostAt == nil || !f1.LastPostAt.Equal(post2.CreatedAt) ||
		f1.LastPosterUserID == nil || *f1.LastPosterUserID != secondID {
		t.Fatalf("recounted forum1 = %+v", f1)
	}
	f2, err := st.GetForumByID(ctx, forum2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if f2.TopicCount != 0 || f2.PostCount != 0 || f2.LastTopicID != nil || f2.LastPostID != nil ||
		f2.LastPostAt != nil || f2.LastPosterUserID != nil {
		t.Fatalf("recounted forum2 = %+v", f2)
	}
	t1, err := st.GetTopicByID(ctx, topic1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if t1.ReplyCount != 1 || t1.LastPostID == nil || *t1.LastPostID != post2.ID ||
		t1.LastPostAt == nil || !t1.LastPostAt.Equal(post2.CreatedAt) ||
		t1.LastPosterUserID == nil || *t1.LastPosterUserID != secondID {
		t.Fatalf("recounted topic1 = %+v", t1)
	}
	t2, err := st.GetTopicByID(ctx, topic2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if t2.ReplyCount != 1 || t2.LastPostID == nil || *t2.LastPostID != hiddenReply.ID ||
		t2.LastPostAt == nil || !t2.LastPostAt.Equal(hiddenReply.CreatedAt) ||
		t2.LastPosterUserID == nil || *t2.LastPosterUserID != h.UserID {
		t.Fatalf("recounted soft-deleted topic2 = %+v", t2)
	}
	t3, err := st.GetTopicByID(ctx, topic3.ID)
	if err != nil {
		t.Fatal(err)
	}
	if t3.ReplyCount != 0 || t3.LastPostID != nil || t3.LastPostAt != nil || t3.LastPosterUserID != nil {
		t.Fatalf("recounted merged topic3 = %+v", t3)
	}
	p1, err := st.GetUserProfile(ctx, h.UserID)
	if err != nil {
		t.Fatal(err)
	}
	if p1.PostCount != 1 || p1.TopicCount != 1 {
		t.Fatalf("recounted user1 profile = %+v", p1)
	}
	p2, err := st.GetUserProfile(ctx, secondID)
	if err != nil {
		t.Fatal(err)
	}
	if p2.PostCount != 1 || p2.TopicCount != 0 {
		t.Fatalf("recounted user2 profile = %+v", p2)
	}

	entries, total, err := st.ListAuditPage(ctx, store.AuditFilter{
		Action: admin.ActionMaintenanceRecountCounters, ViewerUserID: h.UserID, Limit: 10,
	})
	if err != nil || total != 1 || len(entries) != 1 || entries[0].ActorUserID != h.UserID ||
		entries[0].TargetType != "system" {
		t.Fatalf("recount audit = %+v total=%d err=%v", entries, total, err)
	}
	var recountMetadata map[string]any
	if err := json.Unmarshal([]byte(entries[0].Metadata), &recountMetadata); err != nil ||
		recountMetadata["forums"] != float64(2) ||
		recountMetadata["topics"] != float64(3) ||
		recountMetadata["users"] != float64(2) {
		t.Fatalf("recount audit metadata = %q err=%v", entries[0].Metadata, err)
	}

	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatalf("demote admin: %v", err)
	}
	if _, err := svc.RecountCounters(ctx, adminViewer); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale admin recount error = %v, want ErrForbidden", err)
	}
}

type failingDeleteStorage struct {
	storage.Store
}

func (failingDeleteStorage) Delete(context.Context, string, string) error {
	return errors.New("delete failed")
}

func TestMaintenanceCleanupOrphanUploadsSQLite(t *testing.T) {
	testMaintenanceCleanupOrphanUploads(t, testdb.NewSQLite(t))
}

func TestMaintenanceCleanupOrphanUploadsPostgres(t *testing.T) {
	testMaintenanceCleanupOrphanUploads(t, testdb.NewPostgres(t))
}

func testMaintenanceCleanupOrphanUploads(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	st := openSettingsTestStore(t, h)
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatalf("promote admin: %v", err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	memberViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleUser}}
	svc := admin.NewMaintenanceService(st)
	if _, err := svc.CleanupOrphanUploads(ctx, adminViewer); err == nil {
		t.Fatal("cleanup without storage succeeded")
	}
	if _, err := admin.NewMaintenanceService(nil).CleanupOrphanUploads(ctx, adminViewer); err == nil {
		t.Fatal("nil-store cleanup succeeded")
	}
	media, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc.ConfigureMedia(media)
	if _, err := svc.CleanupOrphanUploads(ctx, memberViewer); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member cleanup error = %v, want ErrForbidden", err)
	}

	now := time.Now().UTC()
	category, err := st.CreateCategory(ctx, store.Category{Title: "Uploads", Slug: "uploads", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	board, err := st.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Uploads", Slug: "uploads"})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := st.CreateTopic(ctx, store.Topic{
		ForumID: board.ID, AuthorUserID: h.UserID, Title: "Uploads", Slug: "uploads", NextPostNumber: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	post, err := st.CreatePost(ctx, store.Post{
		TopicID: topic.ID, ForumID: board.ID, AuthorUserID: h.UserID, PostNumber: 1,
		BodyMD: "body", BodyHTML: "<p>body</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	createStoredAttachment := func(key string, createdAt time.Time, postID *int64) store.Attachment {
		t.Helper()
		if err := media.Put(ctx, storage.BucketUploads, key, []byte("content")); err != nil {
			t.Fatal(err)
		}
		att, err := st.CreateAttachment(ctx, store.Attachment{
			UploaderUserID: h.UserID, PostID: postID, OriginalName: "file.txt",
			StorageKey: key, MIMEType: "text/plain", SizeBytes: 7,
			ChecksumSHA256: "checksum", CreatedAt: createdAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		return att
	}
	oldKey := strings.Repeat("a", 32)
	recentKey := strings.Repeat("b", 32)
	boundKey := strings.Repeat("c", 32)
	oldAtt := createStoredAttachment(oldKey, now.Add(-25*time.Hour), nil)
	recentAtt := createStoredAttachment(recentKey, now.Add(-time.Hour), nil)
	boundAtt := createStoredAttachment(boundKey, now.Add(-48*time.Hour), &post.ID)

	removed, err := svc.CleanupOrphanUploads(ctx, adminViewer)
	if err != nil || removed != 1 {
		t.Fatalf("CleanupOrphanUploads = %d, %v; want 1", removed, err)
	}
	if _, err := st.GetAttachmentByID(ctx, oldAtt.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("old pending attachment after cleanup = %v, want ErrNotFound", err)
	}
	if _, err := media.Open(ctx, storage.BucketUploads, oldKey); !errors.Is(err, storage.ErrNotFound) {
		t.Fatalf("old pending file after cleanup = %v, want ErrNotFound", err)
	}
	for _, id := range []int64{recentAtt.ID, boundAtt.ID} {
		if _, err := st.GetAttachmentByID(ctx, id); err != nil {
			t.Fatalf("attachment %d removed by cleanup: %v", id, err)
		}
	}
	for _, key := range []string{recentKey, boundKey} {
		obj, err := media.Open(ctx, storage.BucketUploads, key)
		if err != nil {
			t.Fatalf("file %s removed by cleanup: %v", key, err)
		}
		_ = obj.Reader.Close()
	}
	entries, total, err := st.ListAuditPage(ctx, store.AuditFilter{
		Action: admin.ActionMaintenanceCleanupUploads, ViewerUserID: h.UserID, Limit: 10,
	})
	if err != nil || total != 1 || len(entries) != 1 || entries[0].ActorUserID != h.UserID ||
		entries[0].TargetType != "system" {
		t.Fatalf("cleanup audit = %+v total=%d err=%v", entries, total, err)
	}
	var cleanupMetadata map[string]any
	if err := json.Unmarshal([]byte(entries[0].Metadata), &cleanupMetadata); err != nil ||
		cleanupMetadata["removed_uploads"] != float64(1) {
		t.Fatalf("cleanup audit metadata = %q err=%v", entries[0].Metadata, err)
	}

	// A file deletion failure rolls back the row deletion and audit record so a
	// later retry can complete cleanup.
	retryKey := strings.Repeat("d", 32)
	retryAtt := createStoredAttachment(retryKey, now.Add(-25*time.Hour), nil)
	svc.ConfigureMedia(failingDeleteStorage{Store: media})
	if removed, err := svc.CleanupOrphanUploads(ctx, adminViewer); removed != 0 || err == nil || !strings.Contains(err.Error(), "delete failed") {
		t.Fatalf("failing cleanup = %d, %v; want rollback error", removed, err)
	}
	if _, err := st.GetAttachmentByID(ctx, retryAtt.ID); err != nil {
		t.Fatalf("pending attachment rolled back on file failure: %v", err)
	}
	if _, total, err := st.ListAuditPage(ctx, store.AuditFilter{Action: admin.ActionMaintenanceCleanupUploads, ViewerUserID: h.UserID, Limit: 10}); err != nil || total != 1 {
		t.Fatalf("cleanup audit after rollback total=%d err=%v", total, err)
	}
	svc.ConfigureMedia(media)
	if removed, err := svc.CleanupOrphanUploads(ctx, adminViewer); removed != 1 || err != nil {
		t.Fatalf("retry cleanup = %d, %v; want 1", removed, err)
	}
	if _, err := st.GetAttachmentByID(ctx, retryAtt.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("retry cleanup pending attachment = %v, want ErrNotFound", err)
	}
}

func TestMaintenanceRecountAfterModerationFlowsSQLite(t *testing.T) {
	testMaintenanceRecountAfterModerationFlows(t, testdb.NewSQLite(t))
}

func TestMaintenanceRecountAfterModerationFlowsPostgres(t *testing.T) {
	testMaintenanceRecountAfterModerationFlows(t, testdb.NewPostgres(t))
}

func maintenanceSameInt64Ptr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func maintenanceSameStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func maintenanceSameTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func testMaintenanceRecountAfterModerationFlows(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := testboard.New(t, h)
	for _, user := range fx.Users {
		if _, err := fx.Store.EnsureUserProfile(ctx, user.ID); err != nil {
			t.Fatalf("EnsureUserProfile(%s): %v", user.Username, err)
		}
	}
	adminViewer := fx.Users["admin"].Viewer()
	maintenance := admin.NewMaintenanceService(fx.Store)
	if _, err := maintenance.RecountCounters(ctx, adminViewer); err != nil {
		t.Fatalf("baseline RecountCounters: %v", err)
	}

	svc := forum.NewService(fx.Store)
	alice := fx.Users["alice"].Viewer()
	bob := fx.Users["bob"].Viewer()
	created, err := svc.CreateTopic(ctx, alice, fx.Forums["general"].ID, "Moderation counter topic", "First")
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
	if _, err := svc.MoveTopic(ctx, adminViewer, created.Topic.ID, fx.Forums["empty"].ID); err != nil {
		t.Fatalf("MoveTopic: %v", err)
	}
	split, err := svc.SplitTopic(ctx, adminViewer, created.Topic.ID, "Split counter topic", fx.Forums["general"].ID, []int64{replyBob.Post.ID})
	if err != nil {
		t.Fatalf("SplitTopic: %v", err)
	}
	if _, err := svc.MergeTopic(ctx, adminViewer, split.NewTopic.ID, created.Topic.ID); err != nil {
		t.Fatalf("MergeTopic: %v", err)
	}
	if _, err := svc.ModerateDeletePost(ctx, adminViewer, replyAlice.Post.ID); err != nil {
		t.Fatalf("ModerateDeletePost: %v", err)
	}
	if _, err := svc.ModerateRestorePost(ctx, adminViewer, replyAlice.Post.ID); err != nil {
		t.Fatalf("ModerateRestorePost: %v", err)
	}
	deletedTopic, err := svc.DeleteTopic(ctx, adminViewer, created.Topic.ID)
	if err != nil {
		t.Fatalf("DeleteTopic: %v", err)
	}
	if deletedTopic.Topic.ReplyCount != 2 || deletedTopic.Topic.LastPostID == nil ||
		*deletedTopic.Topic.LastPostID != replyAlice.Post.ID ||
		deletedTopic.Forum.TopicCount != 0 || deletedTopic.Forum.PostCount != 0 {
		t.Fatalf("deleted topic derived state = %+v forum=%+v", deletedTopic.Topic, deletedTopic.Forum)
	}
	if _, err := svc.RestoreTopic(ctx, adminViewer, created.Topic.ID); err != nil {
		t.Fatalf("RestoreTopic: %v", err)
	}

	forumsBefore, err := fx.Store.ListForums(ctx)
	if err != nil {
		t.Fatal(err)
	}
	topicsBefore, err := fx.Store.ListAllTopics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	profileIDs, err := fx.Store.ListUserProfileIDs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	profilesBefore := make(map[string]store.UserProfile, len(profileIDs))
	for _, id := range profileIDs {
		profile, err := fx.Store.GetUserProfile(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		profilesBefore[id] = profile
	}

	result, err := maintenance.RecountCounters(ctx, adminViewer)
	if err != nil {
		t.Fatalf("RecountCounters after moderation: %v", err)
	}
	if result.Forums == 0 || result.Topics == 0 || result.Users == 0 {
		t.Fatalf("RecountCounters after moderation result = %+v", result)
	}

	forumsAfter, err := fx.Store.ListForums(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(forumsAfter) != len(forumsBefore) {
		t.Fatalf("forum count changed: %d -> %d", len(forumsBefore), len(forumsAfter))
	}
	for i := range forumsBefore {
		before, after := forumsBefore[i], forumsAfter[i]
		if before.ID != after.ID || before.TopicCount != after.TopicCount || before.PostCount != after.PostCount ||
			!maintenanceSameInt64Ptr(before.LastTopicID, after.LastTopicID) ||
			!maintenanceSameInt64Ptr(before.LastPostID, after.LastPostID) ||
			!maintenanceSameTimePtr(before.LastPostAt, after.LastPostAt) ||
			!maintenanceSameStringPtr(before.LastPosterUserID, after.LastPosterUserID) {
			t.Fatalf("forum %d moderation counters drifted: before=%+v after=%+v", before.ID, before, after)
		}
	}
	topicsAfter, err := fx.Store.ListAllTopics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(topicsAfter) != len(topicsBefore) {
		t.Fatalf("topic count changed: %d -> %d", len(topicsBefore), len(topicsAfter))
	}
	for i := range topicsBefore {
		before, after := topicsBefore[i], topicsAfter[i]
		if before.ID != after.ID || before.ReplyCount != after.ReplyCount ||
			!maintenanceSameInt64Ptr(before.LastPostID, after.LastPostID) ||
			!maintenanceSameTimePtr(before.LastPostAt, after.LastPostAt) ||
			!maintenanceSameStringPtr(before.LastPosterUserID, after.LastPosterUserID) {
			t.Fatalf("topic %d moderation counters drifted: before=%+v after=%+v", before.ID, before, after)
		}
	}
	for id, before := range profilesBefore {
		after, err := fx.Store.GetUserProfile(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if before.PostCount != after.PostCount || before.TopicCount != after.TopicCount {
			t.Fatalf("profile %s moderation counters drifted: before=%+v after=%+v", id, before, after)
		}
	}
}
