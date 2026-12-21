package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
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
