package admin_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestRecordAdminAuditSQLite(t *testing.T) {
	testRecordAdminAudit(t, testdb.NewSQLite(t))
}

func TestRecordAdminAuditPostgres(t *testing.T) {
	testRecordAdminAudit(t, testdb.NewPostgres(t))
}

func testRecordAdminAudit(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	var st store.Store
	switch h.Config.DatabaseDriver {
	case "sqlite":
		st = sqlitestore.New(h.DB.SQLite)
	case "postgres":
		st = postgresstore.New(h.DB.Postgres)
	default:
		t.Fatalf("unexpected driver %q", h.Config.DatabaseDriver)
	}

	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleAdmin); err != nil {
		t.Fatalf("promote audit actor: %v", err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{
		ID:       core.ID(h.UserID),
		Username: "auditadmin",
		Role:     core.RoleAdmin,
	}}
	memberViewer := &auth.Viewer{User: &core.UserPublic{
		ID:       core.ID(h.UserID),
		Username: "auditmember",
		Role:     core.RoleUser,
	}}
	guestViewer := &auth.Viewer{}

	for name, viewer := range map[string]*auth.Viewer{
		"guest":  guestViewer,
		"member": memberViewer,
		"nil":    nil,
	} {
		if _, err := admin.RecordAudit(ctx, st, viewer, admin.AuditAction{
			Action: "admin.probe", TargetType: "system",
		}); !errors.Is(err, admin.ErrForbidden) {
			t.Fatalf("%s audit error = %v, want ErrForbidden", name, err)
		}
	}
	if _, err := admin.RecordAudit(ctx, st, adminViewer, admin.AuditAction{
		Action: "", TargetType: "system",
	}); err == nil {
		t.Fatal("empty audit action was accepted")
	}
	if _, err := admin.RecordAudit(ctx, st, adminViewer, admin.AuditAction{
		Action: "admin.probe", TargetType: "",
	}); err == nil {
		t.Fatal("empty audit target type was accepted")
	}
	if _, err := admin.RecordAudit(ctx, st, adminViewer, admin.AuditAction{
		Action: "admin.probe", TargetType: "system",
		Metadata: map[string]any{"bad": make(chan int)},
	}); err == nil {
		t.Fatal("unmarshalable audit metadata was accepted")
	}
	if _, err := admin.RecordAudit(ctx, nil, adminViewer, admin.AuditAction{
		Action: "admin.probe", TargetType: "system",
	}); err == nil {
		t.Fatal("nil store was accepted")
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, "admin.probe")

	forumID := int64(7)
	entry, err := admin.RecordAudit(ctx, st, adminViewer, admin.AuditAction{
		Action:     "admin.probe",
		TargetType: "settings",
		TargetID:   "  site.name  ",
		ForumID:    &forumID,
		Metadata:   map[string]any{"key": "site.name", "changed": true},
	})
	if err != nil {
		t.Fatalf("RecordAudit: %v", err)
	}
	if entry.ID <= 0 || entry.ActorUserID != h.UserID || entry.Action != "admin.probe" ||
		entry.TargetType != "settings" || entry.TargetID != "site.name" ||
		entry.ForumID == nil || *entry.ForumID != forumID || entry.CreatedAt.IsZero() {
		t.Fatalf("audit entry = %+v", entry)
	}
	var metadata map[string]any
	if err := json.Unmarshal([]byte(entry.Metadata), &metadata); err != nil {
		t.Fatalf("metadata %q: %v", entry.Metadata, err)
	}
	if metadata["key"] != "site.name" || metadata["changed"] != true {
		t.Fatalf("metadata = %#v", metadata)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 1, "admin.probe")

	// A minimal action records an empty JSON object and no nullable targets.
	minimal, err := admin.RecordAudit(ctx, st, adminViewer, admin.AuditAction{
		Action: "admin.minimal", TargetType: "system",
	})
	if err != nil {
		t.Fatalf("RecordAudit minimal: %v", err)
	}
	if minimal.TargetID != "" || minimal.ForumID != nil || minimal.Metadata != "{}" {
		t.Fatalf("minimal audit entry = %+v", minimal)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 1, "admin.minimal")

	// The helper participates in the caller's transaction, so a rollback leaves
	// no audit row behind.
	rollbackErr := errors.New("abort admin action")
	err = st.WithTx(ctx, func(tx store.Store) error {
		if _, err := admin.RecordAudit(ctx, tx, adminViewer, admin.AuditAction{
			Action: "admin.rollback", TargetType: "system",
		}); err != nil {
			return err
		}
		return rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("transaction error = %v, want rollback error", err)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, "admin.rollback")

	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatalf("demote audit actor: %v", err)
	}
	if _, err := admin.RecordAudit(ctx, st, adminViewer, admin.AuditAction{
		Action: "admin.stale", TargetType: "system",
	}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale admin audit error = %v, want ErrForbidden", err)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, "admin.stale")
}
