package admin_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestCreateAdminSQLite(t *testing.T) {
	testCreateAdmin(t, testdb.NewSQLite(t))
}

func TestCreateAdminPostgres(t *testing.T) {
	testCreateAdmin(t, testdb.NewPostgres(t))
}

func testCreateAdmin(t *testing.T, h *testdb.Harness) {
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

	mailer := &admin.Mailer{}
	authSvc, err := auth.OpenServiceWithMailer(ctx, h.Config, mailer)
	if err != nil {
		t.Fatalf("open auth service: %v", err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authSvc.Close(closeCtx)
	}()

	creator := &admin.Creator{Auth: authSvc, Mailer: mailer}
	input := admin.Input{
		Username: "siteadmin",
		Email:    "SiteAdmin@Example.com",
		Password: "TestPassword123!",
	}
	result, err := creator.Create(ctx, input)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if result.User.Role != core.RoleAdmin || !result.User.IsVerified || result.User.VerifiedAt == nil {
		t.Fatalf("created user = %+v", result.User)
	}
	if result.User.Email != "siteadmin@example.com" || result.User.Username != "siteadmin" {
		t.Fatalf("created identity = %+v", result.User)
	}
	if result.Group.Slug != admin.AdministratorsGroupSlug || result.Audit.Action != admin.ActionCreateAdmin {
		t.Fatalf("result = %+v", result)
	}
	groups, err := st.ListUserGroups(ctx, string(result.User.ID))
	if err != nil || len(groups) != 1 || groups[0].Slug != admin.AdministratorsGroupSlug {
		t.Fatalf("ListUserGroups = %+v, %v", groups, err)
	}

	// The verification mail was captured and consumed without delivery, and
	// the account can sign in with admin privileges.
	login, err := authSvc.Login(ctx, core.LoginCommand{
		Email:    "siteadmin@example.com",
		Password: input.Password,
	})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if login.User.Role != core.RoleAdmin || !login.User.IsVerified {
		t.Fatalf("login user = %+v", login.User)
	}

	if _, err := creator.Create(ctx, admin.Input{
		Username: "othersiteadmin",
		Email:    "siteadmin@example.com",
		Password: "TestPassword456!",
	}); !errors.Is(err, core.ErrEmailExists) {
		t.Fatalf("duplicate email error = %v, want ErrEmailExists", err)
	}
	if _, err := creator.Create(ctx, admin.Input{
		Username: "SITEADMIN",
		Email:    "other@example.com",
		Password: "TestPassword456!",
	}); !errors.Is(err, core.ErrUsernameExists) {
		t.Fatalf("duplicate username error = %v, want ErrUsernameExists", err)
	}
}

func TestCreateAdminMissingGroupCleansUpSQLite(t *testing.T) {
	testCreateAdminMissingGroupCleansUp(t, testdb.NewSQLite(t))
}

func TestCreateAdminMissingGroupCleansUpPostgres(t *testing.T) {
	testCreateAdminMissingGroupCleansUp(t, testdb.NewPostgres(t))
}

func testCreateAdminMissingGroupCleansUp(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	creator, authSvc := openAdminCreator(t, h.Config, &admin.Mailer{})

	_, err := creator.Create(ctx, admin.Input{
		Username: "nogroupadmin",
		Email:    "nogroup@example.com",
		Password: "TestPassword123!",
	})
	if err == nil || !strings.Contains(err.Error(), "administrators group not found") {
		t.Fatalf("Create error = %v", err)
	}
	if _, err := authSvc.Login(ctx, core.LoginCommand{
		Email:    "nogroup@example.com",
		Password: "TestPassword123!",
	}); !errors.Is(err, core.ErrInvalidCredentials) {
		t.Fatalf("failed create-admin left a usable account: %v", err)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM users WHERE email = ?`, 0, "nogroup@example.com")
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, admin.ActionCreateAdmin)
}

func TestCreateAdminTransactionFailureRollsBackAndCleansUp(t *testing.T) {
	h := testdb.NewSQLite(t)
	ctx := context.Background()
	st := sqlitestore.New(h.DB.SQLite)
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DB.SQLite.ExecContext(ctx, `
		CREATE TRIGGER fail_audit
		BEFORE INSERT ON audit_log
		BEGIN
			SELECT RAISE(ABORT, 'audit failure injected');
		END`); err != nil {
		t.Fatal(err)
	}
	mailer := &admin.Mailer{}
	creator, authSvc := openAdminCreator(t, h.Config, mailer)

	_, err := creator.Create(ctx, admin.Input{
		Username: "failedadmin",
		Email:    "failed@example.com",
		Password: "TestPassword123!",
	})
	if err == nil || !strings.Contains(err.Error(), "audit failure injected") {
		t.Fatalf("Create error = %v", err)
	}
	if _, err := authSvc.Login(ctx, core.LoginCommand{
		Email:    "failed@example.com",
		Password: "TestPassword123!",
	}); !errors.Is(err, core.ErrInvalidCredentials) {
		t.Fatalf("failed create-admin left a usable account: %v", err)
	}
	assertCount(t, h, `SELECT COUNT(*) FROM users WHERE email = ?`, 0, "failed@example.com")
	assertCount(t, h, `SELECT COUNT(*) FROM users WHERE role = ?`, 0, string(core.RoleAdmin))
	assertCount(t, h, `SELECT COUNT(*) FROM user_groups`, 0)
	assertCount(t, h, `SELECT COUNT(*) FROM audit_log WHERE action = ?`, 0, admin.ActionCreateAdmin)
}

func openAdminCreator(t *testing.T, cfg config.Config, mailer *admin.Mailer) (*admin.Creator, authpkg.ManagementService) {
	t.Helper()
	authSvc, err := auth.OpenServiceWithMailer(context.Background(), cfg, mailer)
	if err != nil {
		t.Fatalf("open auth service: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authSvc.Close(closeCtx)
	})
	return &admin.Creator{Auth: authSvc, Mailer: mailer}, authSvc
}

func assertCount(t *testing.T, h *testdb.Harness, query string, want int, args ...any) {
	t.Helper()
	ctx := context.Background()
	var got int
	var err error
	switch h.DB.Driver {
	case "sqlite":
		err = h.DB.SQLite.QueryRowContext(ctx, query, args...).Scan(&got)
	case "postgres":
		placeholders := strings.Count(query, "?")
		for i := 1; i <= placeholders; i++ {
			query = strings.Replace(query, "?", fmt.Sprintf("$%d", i), 1)
		}
		err = h.DB.Postgres.QueryRow(ctx, query, args...).Scan(&got)
	default:
		t.Fatalf("unexpected driver %q", h.DB.Driver)
	}
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	if got != want {
		t.Fatalf("%q = %d, want %d", query, got, want)
	}
}
