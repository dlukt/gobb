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

// expectedDefaults pins the documented defaults from docs/SPEC.md §13.
var expectedDefaults = map[string]string{
	"site.name":                               "gobb",
	"site.tagline":                            "",
	"registration.enabled":                    "true",
	"verification.require_email":              "true",
	"pagination.topics_per_page":              "30",
	"pagination.posts_per_page":               "20",
	"pagination.min_posts_per_page":           "5",
	"pagination.max_posts_per_page":           "100",
	"posting.flood_interval_seconds":          "30",
	"posting.edit_window_minutes":             "60",
	"rate_limit.register_per_hour":            "5",
	"rate_limit.login_per_minute":             "10",
	"rate_limit.password_reset_per_hour":      "5",
	"rate_limit.verification_resend_per_hour": "5",
	"rate_limit.email_change_per_hour":        "5",
	"rate_limit.change_password_per_minute":   "5",
	"rate_limit.report_per_hour":              "5",
	"rate_limit.pm_per_minute":                "10",
	"rate_limit.search_per_minute":            "20",
	"rate_limit.markdown_preview_per_minute":  "60",
	"rate_limit.uploads_per_hour":             "30",
	"uploads.max_attachment_bytes":            "10485760",
	"uploads.max_attachments_per_post":        "5",
	"uploads.avatar_max_bytes":                "2097152",
	"uploads.avatar_max_dimension":            "256",
	"profile.signature_max_length":            "500",
	"locale.language":                         "en",
	"locale.default_timezone":                 "UTC",
	"locale.date_format":                      "2006-01-02 15:04",
	"search.min_query_length":                 "3",
	"search.max_query_length":                 "200",
	"search.results_per_page":                 "20",
	"search.excerpt_length":                   "200",
	"markdown.allow_images":                   "true",
	"markdown.enable_tables":                  "true",
	"markdown.enable_task_lists":              "true",
	"markdown.enable_strikethrough":           "true",
	"markdown.linkify":                        "true",
}

var expectedRanks = []seed.Rank{
	{Title: "New Member", MinPosts: 0},
	{Title: "Junior Member", MinPosts: 25},
	{Title: "Member", MinPosts: 100},
	{Title: "Senior Member", MinPosts: 250},
	{Title: "Veteran", MinPosts: 500},
	{Title: "Legend", MinPosts: 1000},
}

func TestDefaultDefinitionsAreConsistent(t *testing.T) {
	seen := make(map[string]bool, len(seed.DefaultSettings))
	for _, setting := range seed.DefaultSettings {
		if setting.Key == "" {
			t.Fatal("default setting has empty key")
		}
		if seen[setting.Key] {
			t.Fatalf("duplicate default setting key %q", setting.Key)
		}
		seen[setting.Key] = true
		want, ok := expectedDefaults[setting.Key]
		if !ok {
			t.Fatalf("unexpected default setting %q = %q", setting.Key, setting.Value)
		}
		if setting.Value != want {
			t.Fatalf("default setting %q = %q, want documented %q", setting.Key, setting.Value, want)
		}
	}
	if len(seen) != len(expectedDefaults) {
		t.Fatalf("default setting count = %d, want %d", len(seen), len(expectedDefaults))
	}

	if len(seed.DefaultRanks) != len(expectedRanks) {
		t.Fatalf("default rank count = %d, want %d", len(seed.DefaultRanks), len(expectedRanks))
	}
	for i, rank := range seed.DefaultRanks {
		if rank != expectedRanks[i] {
			t.Fatalf("default rank[%d] = %+v, want documented %+v", i, rank, expectedRanks[i])
		}
	}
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

	// Production seeding stays limited to system data; board content fixtures
	// live in the test-only internal/testboard package.
	categories, err := st.ListCategories(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 0 {
		t.Fatalf("seed created %d categories, want 0", len(categories))
	}
	forums, err := st.ListForums(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(forums) != 0 {
		t.Fatalf("seed created %d forums, want 0", len(forums))
	}

	settings, err := st.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings) != len(expectedDefaults)+1 {
		t.Fatalf("setting count = %d, want %d", len(settings), len(expectedDefaults)+1)
	}
	if settings["_seed.ranks_initialized"] != "true" {
		t.Fatalf("rank seed marker = %q, want true", settings["_seed.ranks_initialized"])
	}
	for key, want := range expectedDefaults {
		if got, ok := settings[key]; !ok || got != want {
			t.Fatalf("setting %q = %q (present=%v), want %q", key, got, ok, want)
		}
	}

	ranks, err := st.ListRanks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ranks) != len(seed.DefaultRanks) {
		t.Fatalf("rank count = %d, want %d", len(ranks), len(seed.DefaultRanks))
	}
	for i, rank := range seed.DefaultRanks {
		if ranks[i].Title != rank.Title || ranks[i].MinPosts != int64(rank.MinPosts) {
			t.Fatalf("rank[%d] = %+v, want %+v", i, ranks[i], rank)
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

	ranksAgain, err := st.ListRanks(ctx)
	if err != nil || len(ranksAgain) != len(ranks) {
		t.Fatalf("rank count after second seed = %d, %v, want %d", len(ranksAgain), err, len(ranks))
	}
	// Admin rank edits/deletions must survive restarts/seeding.
	if _, err := st.UpdateRank(ctx, store.Rank{ID: ranks[0].ID, Title: "Rookie", MinPosts: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteRank(ctx, ranks[1].ID); err != nil {
		t.Fatal(err)
	}
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("third seed.Apply: %v", err)
	}
	ranksAfter, err := st.ListRanks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ranksAfter) != len(ranks)-1 {
		t.Fatalf("rank count after admin edit/delete + seed = %d, want %d", len(ranksAfter), len(ranks)-1)
	}
	foundRookie := false
	for _, rank := range ranksAfter {
		if rank.ID == ranks[0].ID && rank.Title == "Rookie" && rank.MinPosts == 1 {
			foundRookie = true
		}
		if rank.ID == ranks[1].ID {
			t.Fatalf("deleted rank %d was restored by re-seed", rank.ID)
		}
	}
	if !foundRookie {
		t.Fatal("admin-edited rank did not survive re-seed")
	}

	// Admin-edited global permissions must survive restarts/seeding. Removing a
	// default permission and re-running Apply must not restore it.
	guests, err := st.GetGroupBySlug(ctx, "guests")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteGlobalPermissions(ctx, guests.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureGlobalPermission(ctx, guests.ID, "view_members"); err != nil {
		t.Fatal(err)
	}
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("third seed.Apply: %v", err)
	}
	permissions, err := st.ListGlobalPermissions(ctx, guests.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(permissions) != 1 || permissions[0] != "view_members" {
		t.Fatalf("guests permissions after re-seed = %v, want [view_members]", permissions)
	}
}
