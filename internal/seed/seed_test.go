package seed_test

import (
	"context"
	"testing"

	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestSeedSQLite(t *testing.T) {
	testSeed(t, testdb.NewSQLite(t))
}

func TestSeedPostgres(t *testing.T) {
	testSeed(t, testdb.NewPostgres(t))
}

func testSeed(t *testing.T, h *testdb.Harness) {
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

	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("seed.Apply: %v", err)
	}

	groups, err := st.ListGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != len(seed.SystemGroups) {
		t.Fatalf("group count = %d, want %d", len(groups), len(seed.SystemGroups))
	}
	ids := make(map[string]int64, len(groups))
	for i, systemGroup := range seed.SystemGroups {
		group := groups[i]
		if group.Slug != systemGroup.Slug || group.Name != systemGroup.Name ||
			group.Description != systemGroup.Description || !group.IsSystem {
			t.Fatalf("group[%d] = %+v, want %+v", i, group, systemGroup)
		}
		ids[group.Slug] = group.ID
		permissions, err := st.ListGlobalPermissions(ctx, group.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(permissions) != len(systemGroup.GlobalPermissions) {
			t.Fatalf("%s permissions = %v, want %v", group.Slug, permissions, systemGroup.GlobalPermissions)
		}
		gotPermissions := make(map[string]bool, len(permissions))
		for _, permission := range permissions {
			gotPermissions[permission] = true
		}
		for _, permission := range systemGroup.GlobalPermissions {
			if !gotPermissions[permission] {
				t.Fatalf("%s permissions = %v, missing %q", group.Slug, permissions, permission)
			}
		}
	}

	settings, err := st.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range seed.DefaultSettings {
		if got, ok := settings[setting.Key]; !ok || got != setting.Value {
			t.Fatalf("setting %q = %q (present=%v), want %q", setting.Key, got, ok, setting.Value)
		}
	}

	// Seeding again must not duplicate rows or overwrite admin changes.
	if err := st.SetSetting(ctx, "site.name", "Custom Forum"); err != nil {
		t.Fatal(err)
	}
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("second seed.Apply: %v", err)
	}
	groupsAgain, err := st.ListGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groupsAgain) != len(groups) {
		t.Fatalf("group count after second seed = %d, want %d", len(groupsAgain), len(groups))
	}
	for _, group := range groupsAgain {
		if ids[group.Slug] != group.ID {
			t.Fatalf("group %q ID changed from %d to %d", group.Slug, ids[group.Slug], group.ID)
		}
	}
	if got, err := st.GetSetting(ctx, "site.name"); err != nil || got != "Custom Forum" {
		t.Fatalf("site.name after second seed = %q, %v", got, err)
	}
}
