package http

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	adminpkg "github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func maintenanceSameInt64(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func maintenanceSameString(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func maintenanceSameTime(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func TestAdminMaintenanceActionsHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		guest := newAccountClient(fx)
		adminID := wf.board.Users["admin"].ID
		adminViewer := wf.board.Users["admin"].Viewer()

		for _, user := range wf.board.Users {
			if _, err := fx.store.EnsureUserProfile(ctx, user.ID); err != nil {
				t.Fatalf("EnsureUserProfile(%s): %v", user.Username, err)
			}
		}
		if _, err := adminpkg.NewMaintenanceService(fx.store).RecountCounters(ctx, adminViewer); err != nil {
			t.Fatalf("baseline RecountCounters: %v", err)
		}

		general := wf.board.Forums["general"]
		generalID := strconv.FormatInt(general.ID, 10)
		createRec := wf.alice.postForm("/f/"+generalID+"/topics", url.Values{
			"title": {"Maintenance HTTP topic"},
			"body":  {"Body for counter maintenance"},
		})
		if createRec.Code != http.StatusSeeOther {
			t.Fatalf("create topic status = %d, body = %s", createRec.Code, createRec.Body.String())
		}
		topicID := topicIDFromLocation(t, createRec.Header().Get("Location"))
		posts, err := fx.store.ListPostsByTopic(ctx, topicID, 10, 0)
		if err != nil || len(posts) != 1 {
			t.Fatalf("topic posts = %+v, err = %v", posts, err)
		}
		expectedForum, err := fx.store.GetForumByID(ctx, general.ID)
		if err != nil {
			t.Fatal(err)
		}
		expectedTopic, err := fx.store.GetTopicByID(ctx, topicID)
		if err != nil {
			t.Fatal(err)
		}
		expectedProfile, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}

		// Deliberately corrupt forum/topic/user counters and pointers.
		bogusID := int64(999999)
		bogusTime := time.Now().UTC().Add(48 * time.Hour)
		bogusPoster := wf.bobID
		if _, err := fx.store.UpdateForumPostState(ctx, general.ID,
			expectedForum.TopicCount+5, expectedForum.PostCount+5,
			&bogusID, &bogusID, &bogusTime, &bogusPoster, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.store.UpdateTopicPostState(ctx, topicID,
			expectedTopic.ReplyCount+5, &bogusID, &bogusTime, &bogusPoster, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.store.UpdateUserPostCounts(ctx, wf.aliceID,
			expectedProfile.PostCount+5, expectedProfile.TopicCount+5, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}

		actionPaths := []string{
			"/admin/maintenance/counters/recount",
			"/admin/maintenance/uploads/cleanup",
		}
		for name, client := range map[string]*accountClient{"guest": guest, "member": wf.alice} {
			if rec := client.get("/admin/maintenance"); rec.Code != http.StatusForbidden {
				t.Fatalf("%s GET /admin/maintenance status = %d, want 403", name, rec.Code)
			}
			for _, path := range actionPaths {
				if rec := client.postForm(path, nil); rec.Code != http.StatusForbidden {
					t.Fatalf("%s POST %s status = %d, want 403", name, path, rec.Code)
				}
			}
		}

		maintenance := admin.get("/admin/maintenance")
		if maintenance.Code != http.StatusOK {
			t.Fatalf("GET /admin/maintenance status = %d, body = %s", maintenance.Code, maintenance.Body.String())
		}
		if got := maintenance.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("maintenance Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, maintenance)
		mustContainAll(t, maintenance.Body.String(),
			"Maintenance",
			"Counters",
			"Recount counters",
			`id="maintenance-recount-counters-form"`,
			`action="/admin/maintenance/counters/recount"`,
			"Search index",
			"Rebuild search index",
			`id="maintenance-rebuild-search-form"`,
			`action="/admin/maintenance/search/rebuild"`,
			"Orphaned uploads",
			"Clean up orphan uploads",
			`id="maintenance-cleanup-uploads-form"`,
			`action="/admin/maintenance/uploads/cleanup"`,
			`name="csrf_token"`,
		)

		for _, path := range actionPaths {
			rec := admin.postFormWithoutToken(path, nil)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "invalid csrf token") {
				t.Fatalf("POST %s without CSRF status = %d, body = %q", path, rec.Code, rec.Body.String())
			}
		}

		auditCount := func(action string) int64 {
			t.Helper()
			_, total, err := fx.store.ListAuditPage(ctx, store.AuditFilter{
				Action: action, ViewerUserID: adminID, Limit: 10,
			})
			if err != nil {
				t.Fatalf("ListAuditPage(%s): %v", action, err)
			}
			return total
		}
		// The baseline recount above wrote one audit entry; CSRF rejections wrote none.
		recountBaseline := auditCount(adminpkg.ActionMaintenanceRecountCounters)
		if recountBaseline != 1 {
			t.Fatalf("recount audit count before action = %d, want 1", recountBaseline)
		}
		if got := auditCount(adminpkg.ActionMaintenanceCleanupUploads); got != 0 {
			t.Fatalf("cleanup audit count before action = %d, want 0", got)
		}

		recount := admin.postForm("/admin/maintenance/counters/recount", nil)
		if recount.Code != http.StatusSeeOther || recount.Header().Get("Location") != "/admin/maintenance" {
			t.Fatalf("recount response = %d %q, body = %s", recount.Code, recount.Header().Get("Location"), recount.Body.String())
		}
		recountPage := admin.get("/admin/maintenance")
		mustContainAll(t, recountPage.Body.String(), "Counters recounted for")

		forumAfter, err := fx.store.GetForumByID(ctx, general.ID)
		if err != nil {
			t.Fatal(err)
		}
		if forumAfter.TopicCount != expectedForum.TopicCount || forumAfter.PostCount != expectedForum.PostCount ||
			!maintenanceSameInt64(forumAfter.LastTopicID, expectedForum.LastTopicID) ||
			!maintenanceSameInt64(forumAfter.LastPostID, expectedForum.LastPostID) ||
			!maintenanceSameTime(forumAfter.LastPostAt, expectedForum.LastPostAt) ||
			!maintenanceSameString(forumAfter.LastPosterUserID, expectedForum.LastPosterUserID) {
			t.Fatalf("forum after recount = %+v, want counters/pointers from %+v", forumAfter, expectedForum)
		}
		topicAfter, err := fx.store.GetTopicByID(ctx, topicID)
		if err != nil {
			t.Fatal(err)
		}
		if topicAfter.ReplyCount != expectedTopic.ReplyCount ||
			!maintenanceSameInt64(topicAfter.LastPostID, expectedTopic.LastPostID) ||
			!maintenanceSameTime(topicAfter.LastPostAt, expectedTopic.LastPostAt) ||
			!maintenanceSameString(topicAfter.LastPosterUserID, expectedTopic.LastPosterUserID) {
			t.Fatalf("topic after recount = %+v, want counters/pointers from %+v", topicAfter, expectedTopic)
		}
		profileAfter, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		if profileAfter.PostCount != expectedProfile.PostCount || profileAfter.TopicCount != expectedProfile.TopicCount {
			t.Fatalf("profile after recount = %+v, want counts from %+v", profileAfter, expectedProfile)
		}
		if got := auditCount(adminpkg.ActionMaintenanceRecountCounters); got != recountBaseline+1 {
			t.Fatalf("recount audit count = %d, want %d", got, recountBaseline+1)
		}

		media, err := storage.NewLocal(fx.harness.Config.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		putAttachment := func(key string, createdAt time.Time) store.Attachment {
			t.Helper()
			if err := media.Put(ctx, storage.BucketUploads, key, []byte("upload")); err != nil {
				t.Fatal(err)
			}
			att, err := fx.store.CreateAttachment(ctx, store.Attachment{
				UploaderUserID: wf.aliceID, OriginalName: "orphan.txt", StorageKey: key,
				MIMEType: "text/plain", SizeBytes: 6, ChecksumSHA256: "checksum", CreatedAt: createdAt,
			})
			if err != nil {
				t.Fatal(err)
			}
			return att
		}
		oldKey := strings.Repeat("d", 32)
		recentKey := strings.Repeat("e", 32)
		oldAtt := putAttachment(oldKey, now.Add(-25*time.Hour))
		recentAtt := putAttachment(recentKey, now.Add(-time.Hour))

		cleanup := admin.postForm("/admin/maintenance/uploads/cleanup", nil)
		if cleanup.Code != http.StatusSeeOther || cleanup.Header().Get("Location") != "/admin/maintenance" {
			t.Fatalf("cleanup response = %d %q, body = %s", cleanup.Code, cleanup.Header().Get("Location"), cleanup.Body.String())
		}
		cleanupPage := admin.get("/admin/maintenance")
		mustContainAll(t, cleanupPage.Body.String(), "Cleaned up 1 orphan upload.")
		if _, err := fx.store.GetAttachmentByID(ctx, oldAtt.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("old pending attachment after cleanup = %v, want ErrNotFound", err)
		}
		if _, err := media.Open(ctx, storage.BucketUploads, oldKey); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("old pending file after cleanup = %v, want ErrNotFound", err)
		}
		if _, err := fx.store.GetAttachmentByID(ctx, recentAtt.ID); err != nil {
			t.Fatalf("recent pending attachment removed: %v", err)
		}
		obj, err := media.Open(ctx, storage.BucketUploads, recentKey)
		if err != nil {
			t.Fatalf("recent pending file removed: %v", err)
		}
		_ = obj.Reader.Close()
		if got := auditCount(adminpkg.ActionMaintenanceCleanupUploads); got != 1 {
			t.Fatalf("cleanup audit count = %d, want 1", got)
		}
	})
}
