package database_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/database"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestOpenSQLitePragmas(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := database.OpenSQLite(ctx, "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journalMode); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", journalMode)
	}
	var foreignKeys, busyTimeout, synchronous int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if foreignKeys != 1 {
		t.Fatalf("foreign_keys = %d, want 1", foreignKeys)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("busy_timeout = %d, want 5000", busyTimeout)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatal(err)
	}
	if synchronous != 1 {
		t.Fatalf("synchronous = %d, want 1 (NORMAL)", synchronous)
	}
}

func TestMigrateForumSQLite(t *testing.T) {
	h := testdb.NewSQLite(t)
	assertTables(t, h, "users", "site_settings", "groups", "global_permissions", "user_groups", "audit_log", "goose_db_version")
	if err := h.DB.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if err := h.DB.MigrateForum(context.Background()); err != nil {
		t.Fatalf("second MigrateForum: %v", err)
	}
}

func TestMigrateForumPostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	assertTables(t, h, "users", "site_settings", "groups", "global_permissions", "user_groups", "audit_log", "goose_db_version")
	if err := h.DB.Ping(context.Background()); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if err := h.DB.MigrateForum(context.Background()); err != nil {
		t.Fatalf("second MigrateForum: %v", err)
	}
}

func assertTables(t *testing.T, h *testdb.Harness, tables ...string) {
	t.Helper()
	ctx := context.Background()
	for _, table := range tables {
		var exists bool
		var err error
		if h.DB.Driver == "sqlite" {
			err = h.DB.SQLite.QueryRowContext(ctx,
				`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, table,
			).Scan(&exists)
		} else {
			err = h.DB.Postgres.QueryRow(ctx,
				`SELECT EXISTS(
					SELECT 1 FROM information_schema.tables
					WHERE table_schema = current_schema() AND table_name = $1
				)`, table,
			).Scan(&exists)
		}
		if err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if !exists {
			t.Errorf("table %s does not exist", table)
		}
	}
}
