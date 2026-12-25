package admin_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestLastUsableAdministrator(t *testing.T) {
	for _, backend := range []struct {
		name string
		open func(*testing.T) *testdb.Harness
	}{
		{name: "sqlite", open: testdb.NewSQLite},
		{name: "postgres", open: testdb.NewPostgres},
	} {
		t.Run(backend.name, func(t *testing.T) {
			t.Run("active account bans", func(t *testing.T) {
				testAdministratorAccountBans(t, backend.open(t))
			})
			for _, actions := range []string{"role and group", "role and ban", "two bans"} {
				t.Run(actions, func(t *testing.T) {
					testConcurrentAdministratorChanges(t, backend.open(t), actions)
				})
			}
		})
	}
}

func testAdministratorAccountBans(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := t.Context()
	fx := newGroupAdminFixture(t, h)
	bans := admin.NewBanService(fx.st, h.Auth)
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.second.ID, core.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if _, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{User: fx.adminID, Email: fx.second.Email}); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("ban both administrators = %v, want validation error", err)
	}
	expires := time.Now().Add(time.Hour)
	// An existing mixed-case email ban still blocks the backup account.
	email := strings.ToUpper(fx.second.Email)
	active, err := fx.st.CreateBan(ctx, store.Ban{Email: &email, ExpiresAt: &expires, CreatedBy: fx.adminID})
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.adminID, core.RoleUser); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("demote with only a banned backup = %v, want validation error", err)
	}
	if _, err := bans.RevokeBan(ctx, fx.admin, active.ID); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-time.Hour)
	if _, err := fx.st.CreateBan(ctx, store.Ban{UserID: &fx.second.ID, ExpiresAt: &expired, CreatedBy: fx.adminID}); err != nil {
		t.Fatal(err)
	}
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.adminID, core.RoleUser); err != nil {
		t.Fatalf("demote with backup and only revoked/expired matching bans: %v", err)
	}
	if audit := loadBoardAuditRows(t, h, admin.ActionBanCreate); len(audit) != 0 {
		t.Fatalf("rejected ban wrote an audit entry: %v", audit)
	}
	if audit := loadBoardAuditRows(t, h, admin.ActionUserRoleUpdate); len(audit) != 2 {
		t.Fatalf("role audit entries = %v, want promotion and successful demotion", audit)
	}
}

func testConcurrentAdministratorChanges(t *testing.T, h *testdb.Harness, actions string) {
	t.Helper()
	fx := newGroupAdminFixture(t, h)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	group := fx.groupBySlug(t, admin.AdministratorsGroupSlug)
	if err := fx.svc.SetUserRole(ctx, fx.admin, fx.second.ID, core.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	fx.secondViewer.User.Role = core.RoleAdmin
	bans := admin.NewBanService(fx.st, h.Auth)
	first := func() error {
		return fx.svc.SetUserRole(ctx, fx.admin, fx.adminID, core.RoleUser)
	}
	second := func() error {
		_, err := bans.CreateBan(ctx, fx.secondViewer, admin.BanInput{Email: fx.second.Email})
		return err
	}
	switch actions {
	case "role and group":
		second = func() error {
			return fx.svc.RemoveMember(ctx, fx.secondViewer, group.ID, fx.second.ID)
		}
	case "two bans":
		first = func() error {
			_, err := bans.CreateBan(ctx, fx.admin, admin.BanInput{User: fx.adminID})
			return err
		}
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, change := range []func() error{first, second} {
		go func() {
			<-start
			results <- change()
		}()
	}
	close(start)
	var committed, rejected int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			committed++
		case errors.Is(err, admin.ErrValidation):
			rejected++
		default:
			t.Errorf("concurrent change returned unexpected error: %v", err)
		}
	}
	if committed != 1 || rejected != 1 {
		t.Fatalf("concurrent changes committed %d and rejected %d, want one each", committed, rejected)
	}
	var usable int
	for _, userID := range []string{fx.adminID, fx.second.ID} {
		user, err := fx.st.GetAdminUserByID(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		banned, err := fx.st.HasActiveBan(ctx, store.BanCheck{UserID: userID, Email: user.Email}, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		if user.Role == string(core.RoleAdmin) && !banned {
			usable++
		}
	}
	if usable != 1 {
		t.Fatalf("usable administrators after concurrent changes = %d, want 1", usable)
	}
}
