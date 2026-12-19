package admin_test

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/admin"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestAuditServiceSQLite(t *testing.T) {
	testAuditService(t, testdb.NewSQLite(t))
}

func TestAuditServicePostgres(t *testing.T) {
	testAuditService(t, testdb.NewPostgres(t))
}

func testAuditService(t *testing.T, h *testdb.Harness) {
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
		t.Fatal(err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	memberViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleUser}}
	svc := admin.NewAuditService(st)

	if _, err := svc.ListAudit(ctx, nil, admin.AuditListFilter{}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("nil viewer ListAudit error = %v, want ErrForbidden", err)
	}
	if _, err := svc.ListAudit(ctx, memberViewer, admin.AuditListFilter{}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("member ListAudit error = %v, want ErrForbidden", err)
	}
	empty, err := svc.ListAudit(ctx, adminViewer, admin.AuditListFilter{})
	if err != nil || empty.Total != 0 || len(empty.Entries) != 0 || empty.Page != 1 || empty.TotalPages != 0 {
		t.Fatalf("empty ListAudit = %+v, %v", empty, err)
	}

	base := time.Date(2026, 8, 9, 10, 11, 12, 0, time.UTC)
	for i, action := range []string{"topic.pin", "admin.rank.update", "post.delete"} {
		if _, err := st.InsertAudit(ctx, store.AuditEntry{
			ActorUserID: h.UserID,
			Action:      action,
			TargetType:  "topic",
			TargetID:    "42",
			Metadata:    `{"index":1}`,
			CreatedAt:   base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := svc.ListAudit(ctx, adminViewer, admin.AuditListFilter{Page: 2, PerPage: 2})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || page.Page != 2 || page.TotalPages != 2 || len(page.Entries) != 1 || page.Entries[0].Action != "topic.pin" {
		t.Fatalf("paged ListAudit = %+v", page)
	}
	clamped, err := svc.ListAudit(ctx, adminViewer, admin.AuditListFilter{Page: 99, PerPage: 2})
	if err != nil || clamped.Page != 2 || len(clamped.Entries) != 1 {
		t.Fatalf("clamped ListAudit = %+v, %v", clamped, err)
	}
	filtered, err := svc.ListAudit(ctx, adminViewer, admin.AuditListFilter{Action: "rank", TargetType: "topic", TargetID: "42"})
	if err != nil || filtered.Total != 1 || len(filtered.Entries) != 1 || filtered.Entries[0].Action != "admin.rank.update" {
		t.Fatalf("filtered ListAudit = %+v, %v", filtered, err)
	}
	account, err := st.GetAdminUserByID(ctx, h.UserID)
	if err != nil {
		t.Fatal(err)
	}
	for name, filter := range map[string]admin.AuditListFilter{
		"actor_username":             {Actor: strings.ToUpper(account.Username)},
		"actor_email":                {Actor: strings.ToUpper(account.Email)},
		"action_substr":              {Action: "TOPIC"},
		"target_type":                {TargetType: "TOPIC"},
		"target_id":                  {TargetID: "42"},
		"wildcard_percent_actor":     {Actor: "%"},
		"wildcard_underscore_action": {Action: "_"},
		"wildcard_type":              {TargetType: "top_c"},
		"wildcard_target":            {TargetID: "%"},
		"no_match":                   {Action: "no-such-action"},
	} {
		got, err := svc.ListAudit(ctx, adminViewer, filter)
		if err != nil {
			t.Fatalf("%s ListAudit: %v", name, err)
		}
		want := int64(3)
		switch name {
		case "action_substr":
			want = 1
		case "wildcard_percent_actor", "wildcard_underscore_action", "wildcard_type", "wildcard_target", "no_match":
			want = 0
		}
		if got.Total != want || int64(len(got.Entries)) != want {
			t.Fatalf("%s ListAudit total/len = %d/%d, want %d", name, got.Total, len(got.Entries), want)
		}
	}

	if _, err := svc.ListAudit(ctx, adminViewer, admin.AuditListFilter{Page: math.MaxInt64}); !errors.Is(err, admin.ErrValidation) {
		t.Fatalf("oversized page audit error = %v, want ErrValidation", err)
	}

	// A stale admin viewer claim is rejected after demotion, and a demotion
	// racing with retrieval cannot expose entries through the SQL role gate.
	if _, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListAudit(ctx, adminViewer, admin.AuditListFilter{}); !errors.Is(err, admin.ErrForbidden) {
		t.Fatalf("stale admin ListAudit error = %v, want ErrForbidden", err)
	}
}

type demotingAuditStore struct {
	store.Store
	demote    func() error
	triggered bool
}

func (s *demotingAuditStore) ListAuditPage(ctx context.Context, filter store.AuditFilter) ([]store.AuditEntry, int64, error) {
	if !s.triggered && s.demote != nil {
		s.triggered = true
		if err := s.demote(); err != nil {
			return nil, 0, err
		}
	}
	return s.Store.ListAuditPage(ctx, filter)
}

func TestAuditServiceDemotionRaceSQLite(t *testing.T) {
	testAuditDemotionRace(t, testdb.NewSQLite(t))
}

func TestAuditServiceDemotionRacePostgres(t *testing.T) {
	testAuditDemotionRace(t, testdb.NewPostgres(t))
}

func testAuditDemotionRace(t *testing.T, h *testdb.Harness) {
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
		t.Fatal(err)
	}
	if _, err := st.InsertAudit(ctx, store.AuditEntry{
		ActorUserID: h.UserID, Action: "race.entry", TargetType: "system", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	adminViewer := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	racing := admin.NewAuditService(&demotingAuditStore{
		Store: st,
		demote: func() error {
			_, err := h.Auth.UpdateRole(ctx, core.ID(h.UserID), core.RoleUser)
			return err
		},
	})
	page, err := racing.ListAudit(ctx, adminViewer, admin.AuditListFilter{})
	if err != nil {
		t.Fatalf("race ListAudit error = %v", err)
	}
	if page.Total != 0 || len(page.Entries) != 0 {
		t.Fatalf("demoted admin received audit entries = %+v", page)
	}
}
