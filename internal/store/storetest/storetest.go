// Package storetest provides shared behavior tests for store.Store
// implementations.
package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/dlukt/gobb/internal/store"
)

// Factory creates a fresh, migrated store and returns an existing user ID that
// can be used as an audit actor.
type Factory func(t *testing.T) (store.Store, string)

// Run executes the shared store behavior suite.
func Run(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("settings", func(t *testing.T) {
		s, _ := factory(t)
		if _, err := s.GetSetting(ctx, "missing"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetSetting missing error = %v, want ErrNotFound", err)
		}
		if err := s.SetSetting(ctx, "site_name", "gobb"); err != nil {
			t.Fatal(err)
		}
		if got, err := s.GetSetting(ctx, "site_name"); err != nil || got != "gobb" {
			t.Fatalf("GetSetting = %q, %v", got, err)
		}
		if err := s.SetSetting(ctx, "site_name", "gobb forum"); err != nil {
			t.Fatal(err)
		}
		if got, err := s.GetSetting(ctx, "site_name"); err != nil || got != "gobb forum" {
			t.Fatalf("GetSetting after update = %q, %v", got, err)
		}
		if err := s.SetSetting(ctx, "a_key", "value"); err != nil {
			t.Fatal(err)
		}
		settings, err := s.ListSettings(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(settings) != 2 || settings["site_name"] != "gobb forum" || settings["a_key"] != "value" {
			t.Fatalf("ListSettings = %v", settings)
		}
	})

	t.Run("groups_and_permissions", func(t *testing.T) {
		s, _ := factory(t)
		if _, err := s.GetGroupBySlug(ctx, "missing"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetGroupBySlug missing error = %v, want ErrNotFound", err)
		}
		group, err := s.EnsureGroup(ctx, store.GroupSeed{
			Name:        "Registered",
			Slug:        "registered",
			Description: "Registered members",
			IsSystem:    true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if group.ID == 0 || group.Name != "Registered" || group.Slug != "registered" ||
			group.Description != "Registered members" || !group.IsSystem ||
			group.CreatedAt.IsZero() || group.UpdatedAt.IsZero() {
			t.Fatalf("EnsureGroup = %+v", group)
		}
		again, err := s.EnsureGroup(ctx, store.GroupSeed{
			Name:        "Renamed",
			Slug:        "registered",
			Description: "Changed",
			IsSystem:    false,
		})
		if err != nil {
			t.Fatal(err)
		}
		if again.ID != group.ID || again.Name != "Registered" || again.Description != "Registered members" || !again.IsSystem {
			t.Fatalf("EnsureGroup existing = %+v, want unchanged %+v", again, group)
		}
		bySlug, err := s.GetGroupBySlug(ctx, "registered")
		if err != nil {
			t.Fatal(err)
		}
		if bySlug.ID != group.ID || bySlug.Name != "Registered" {
			t.Fatalf("GetGroupBySlug = %+v", bySlug)
		}
		guest, err := s.EnsureGroup(ctx, store.GroupSeed{Name: "Guests", Slug: "guests", IsSystem: true})
		if err != nil {
			t.Fatal(err)
		}
		if guest.ID == group.ID {
			t.Fatal("second group reused first group ID")
		}
		groups, err := s.ListGroups(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(groups) != 2 || groups[0].Slug != "registered" || groups[1].Slug != "guests" {
			t.Fatalf("ListGroups = %+v", groups)
		}

		if err := s.EnsureGlobalPermission(ctx, group.ID, "use_pm"); err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureGlobalPermission(ctx, group.ID, "search"); err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureGlobalPermission(ctx, group.ID, "use_pm"); err != nil {
			t.Fatal(err)
		}
		permissions, err := s.ListGlobalPermissions(ctx, group.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(permissions) != 2 || permissions[0] != "search" || permissions[1] != "use_pm" {
			t.Fatalf("ListGlobalPermissions = %v", permissions)
		}
		empty, err := s.ListGlobalPermissions(ctx, guest.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(empty) != 0 {
			t.Fatalf("guest permissions = %v, want empty", empty)
		}
	})

	t.Run("user_groups", func(t *testing.T) {
		s, userID := factory(t)
		if groups, err := s.ListUserGroups(ctx, userID); err != nil || len(groups) != 0 {
			t.Fatalf("initial ListUserGroups = %v, %v", groups, err)
		}
		registered, err := s.EnsureGroup(ctx, store.GroupSeed{Name: "Registered", Slug: "registered", IsSystem: true})
		if err != nil {
			t.Fatal(err)
		}
		admins, err := s.EnsureGroup(ctx, store.GroupSeed{Name: "Administrators", Slug: "administrators", IsSystem: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureUserGroup(ctx, userID, admins.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureUserGroup(ctx, userID, admins.ID); err != nil {
			t.Fatalf("second EnsureUserGroup: %v", err)
		}
		if err := s.EnsureUserGroup(ctx, userID, registered.ID); err != nil {
			t.Fatal(err)
		}
		groups, err := s.ListUserGroups(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if len(groups) != 2 || groups[0].Slug != "registered" || groups[1].Slug != "administrators" {
			t.Fatalf("ListUserGroups = %+v", groups)
		}
		other, err := s.ListUserGroups(ctx, "00000000-0000-0000-0000-000000000000")
		if err != nil || len(other) != 0 {
			t.Fatalf("ListUserGroups unknown user = %v, %v", other, err)
		}
	})

	t.Run("audit", func(t *testing.T) {
		s, userID := factory(t)
		forumID := int64(42)
		entry, err := s.InsertAudit(ctx, store.AuditEntry{
			ActorUserID: userID,
			Action:      "test.action",
			TargetType:  "post",
			TargetID:    "7",
			ForumID:     &forumID,
			Metadata:    `{"reason":"test"}`,
		})
		if err != nil {
			t.Fatal(err)
		}
		var metadata map[string]any
		if err := json.Unmarshal([]byte(entry.Metadata), &metadata); err != nil {
			t.Fatalf("InsertAudit metadata %q: %v", entry.Metadata, err)
		}
		if entry.ID == 0 || entry.ActorUserID != userID || entry.Action != "test.action" ||
			entry.TargetType != "post" || entry.TargetID != "7" ||
			entry.ForumID == nil || *entry.ForumID != 42 ||
			metadata["reason"] != "test" || entry.CreatedAt.IsZero() {
			t.Fatalf("InsertAudit = %+v", entry)
		}
		empty, err := s.InsertAudit(ctx, store.AuditEntry{
			ActorUserID: userID,
			Action:      "test.empty",
			TargetType:  "system",
		})
		if err != nil {
			t.Fatal(err)
		}
		if empty.TargetID != "" || empty.ForumID != nil || empty.Metadata != "{}" {
			t.Fatalf("InsertAudit empty = %+v", empty)
		}
	})

	t.Run("transaction_rollback_and_commit", func(t *testing.T) {
		s, _ := factory(t)
		sentinel := errors.New("rollback")
		err := s.WithTx(ctx, func(tx store.Store) error {
			if err := tx.SetSetting(ctx, "tx_key", "rolled back"); err != nil {
				return err
			}
			value, err := tx.GetSetting(ctx, "tx_key")
			if err != nil || value != "rolled back" {
				t.Fatalf("inside tx GetSetting = %q, %v", value, err)
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("WithTx error = %v, want sentinel", err)
		}
		if _, err := s.GetSetting(ctx, "tx_key"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("rolled-back setting persisted: %v", err)
		}

		if err := s.WithTx(ctx, func(tx store.Store) error {
			return tx.SetSetting(ctx, "tx_commit", "kept")
		}); err != nil {
			t.Fatal(err)
		}
		if value, err := s.GetSetting(ctx, "tx_commit"); err != nil || value != "kept" {
			t.Fatalf("committed setting = %q, %v", value, err)
		}
	})

	t.Run("username_lookup", func(t *testing.T) {
		s, userID := factory(t)
		usernames, err := s.LookupUsernames(ctx, []string{userID, userID, "", "not-a-user"})
		if err != nil {
			t.Fatal(err)
		}
		if len(usernames) != 1 {
			t.Fatalf("LookupUsernames = %+v, want one username", usernames)
		}
		if usernames[userID] == "" {
			t.Fatalf("LookupUsernames missing username for %q", userID)
		}
		if _, ok := usernames["not-a-user"]; ok {
			t.Fatalf("LookupUsernames returned malformed ID entry: %+v", usernames)
		}
		empty, err := s.LookupUsernames(ctx, nil)
		if err != nil || len(empty) != 0 {
			t.Fatalf("LookupUsernames(nil) = %+v, %v", empty, err)
		}

		summaries, err := s.LookupUserSummaries(ctx, []string{userID, userID, "", "not-a-user"})
		if err != nil {
			t.Fatal(err)
		}
		if len(summaries) != 1 {
			t.Fatalf("LookupUserSummaries = %+v, want one summary", summaries)
		}
		summary, ok := summaries[userID]
		if !ok || summary.ID != userID || summary.Username == "" || summary.JoinedAt.IsZero() || summary.PostCount != 0 {
			t.Fatalf("LookupUserSummaries[%q] = %+v, ok=%t", userID, summary, ok)
		}
		emptySummaries, err := s.LookupUserSummaries(ctx, nil)
		if err != nil || len(emptySummaries) != 0 {
			t.Fatalf("LookupUserSummaries(nil) = %+v, %v", emptySummaries, err)
		}
	})

	runGroups(t, factory)
	runReports(t, factory)
	runAdmin(t, factory)
	runBoard(t, factory)
	runReadState(t, factory)
	runCommunity(t, factory)
	runAttachments(t, factory)
	runMaintenance(t, factory)
}
