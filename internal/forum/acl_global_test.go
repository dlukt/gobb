package forum_test

import (
	"context"
	"errors"
	"testing"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestGlobalPermissionResolutionSQLite(t *testing.T) {
	testGlobalPermissionResolution(t, testdb.NewSQLite(t))
}

func TestGlobalPermissionResolutionPostgres(t *testing.T) {
	testGlobalPermissionResolution(t, testdb.NewPostgres(t))
}

func testGlobalPermissionResolution(t *testing.T, h *testdb.Harness) {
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
	registered, err := st.GetGroupBySlug(ctx, "registered")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, h.UserID, registered.ID); err != nil {
		t.Fatal(err)
	}
	customGroup, err := st.EnsureGroup(ctx, store.GroupSeed{Name: "Custom", Slug: "custom"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureGlobalPermission(ctx, customGroup.ID, string(forum.GlobalPermissionViewMembers)); err != nil {
		t.Fatal(err)
	}
	second, err := h.Auth.Register(ctx, core.RegisterCommand{
		Email:    "global-custom@example.com",
		Username: "globalcustom",
		Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, string(second.User.ID), customGroup.ID); err != nil {
		t.Fatal(err)
	}

	authorizer := forum.NewAuthorizer(st)
	guest := &appauth.Viewer{}
	registeredViewer := &appauth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleUser}}
	customViewer := &appauth.Viewer{User: &core.UserPublic{ID: second.User.ID, Role: core.RoleUser}}
	adminViewer := &appauth.Viewer{User: &core.UserPublic{ID: second.User.ID, Role: core.RoleAdmin}}

	check := func(name string, viewer *appauth.Viewer, want map[forum.GlobalPermission]bool) {
		t.Helper()
		set, err := authorizer.GlobalPermissions(ctx, viewer)
		if err != nil {
			t.Fatalf("%s GlobalPermissions: %v", name, err)
		}
		for _, permission := range forum.AllGlobalPermissions() {
			if set.Has(permission) != want[permission] {
				t.Errorf("%s Has(%q) = %t, want %t", name, permission, set.Has(permission), want[permission])
			}
		}
		for permission, allowed := range want {
			got, err := authorizer.CanGlobal(ctx, viewer, permission)
			if err != nil || got != allowed {
				t.Errorf("%s CanGlobal(%q) = %t, %v; want %t", name, permission, got, err, allowed)
			}
			err = authorizer.RequireGlobal(ctx, viewer, permission)
			if allowed && err != nil {
				t.Errorf("%s RequireGlobal(%q) = %v, want nil", name, permission, err)
			}
			if !allowed && !errors.Is(err, forum.ErrForbidden) {
				t.Errorf("%s RequireGlobal(%q) = %v, want ErrForbidden", name, permission, err)
			}
		}
	}

	check("guest", guest, map[forum.GlobalPermission]bool{
		forum.GlobalPermissionViewMembers: false,
		forum.GlobalPermissionSearch:      true,
		forum.GlobalPermissionUsePM:       false,
	})
	check("registered", registeredViewer, map[forum.GlobalPermission]bool{
		forum.GlobalPermissionViewMembers: true,
		forum.GlobalPermissionSearch:      true,
		forum.GlobalPermissionUsePM:       true,
	})
	check("custom", customViewer, map[forum.GlobalPermission]bool{
		forum.GlobalPermissionViewMembers: true,
		forum.GlobalPermissionSearch:      false,
		forum.GlobalPermissionUsePM:       false,
	})
	check("admin", adminViewer, map[forum.GlobalPermission]bool{
		forum.GlobalPermissionViewMembers: true,
		forum.GlobalPermissionSearch:      true,
		forum.GlobalPermissionUsePM:       true,
	})

	if err := st.DeleteGlobalPermissions(ctx, registered.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureGlobalPermission(ctx, registered.ID, string(forum.GlobalPermissionUsePM)); err != nil {
		t.Fatal(err)
	}
	check("registered-changed", registeredViewer, map[forum.GlobalPermission]bool{
		forum.GlobalPermissionViewMembers: false,
		forum.GlobalPermissionSearch:      false,
		forum.GlobalPermissionUsePM:       true,
	})
}
