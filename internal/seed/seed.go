// Package seed applies gobb's idempotent system seed data.
package seed

import (
	"context"
	"errors"
	"fmt"

	"github.com/dlukt/gobb/internal/store"
)

// SystemGroup describes a built-in group and its default global permissions.
type SystemGroup struct {
	Slug              string
	Name              string
	Description       string
	GlobalPermissions []string
}

// SystemGroups are the built-in groups created on every startup if missing.
var SystemGroups = []SystemGroup{
	{
		Slug:              "guests",
		Name:              "Guests",
		Description:       "Anonymous visitors",
		GlobalPermissions: []string{"search"},
	},
	{
		Slug:              "registered",
		Name:              "Registered",
		Description:       "Registered members",
		GlobalPermissions: []string{"view_members", "search", "use_pm"},
	},
	{
		Slug:              "moderators",
		Name:              "Moderators",
		Description:       "Forum moderators",
		GlobalPermissions: []string{"view_members", "search", "use_pm"},
	},
	{
		Slug:              "administrators",
		Name:              "Administrators",
		Description:       "Forum administrators",
		GlobalPermissions: []string{"view_members", "search", "use_pm"},
	},
}

// Setting is a default site setting key/value pair.
type Setting struct {
	Key   string
	Value string
}

// DefaultSettings are inserted only when the key does not already exist.
var DefaultSettings = []Setting{
	{Key: "site.name", Value: "gobb"},
	{Key: "site.tagline", Value: ""},
	{Key: "registration.enabled", Value: "true"},
	{Key: "verification.require_email", Value: "true"},
	{Key: "pagination.topics_per_page", Value: "30"},
	{Key: "pagination.posts_per_page", Value: "20"},
}

// DefaultForumPermissions maps group slugs to the permissions granted when a
// public forum is created. Administrators bypass forum permission checks.
// Consumed when forum creation is implemented in M2.
var DefaultForumPermissions = map[string][]string{
	"guests":     {"view"},
	"registered": {"view", "post_topic", "reply", "attach"},
}

// Apply creates missing system groups, global permissions, and default site
// settings in one transaction. Existing rows and settings are left unchanged.
func Apply(ctx context.Context, st store.Store) error {
	return st.WithTx(ctx, func(tx store.Store) error {
		for _, systemGroup := range SystemGroups {
			group, err := tx.EnsureGroup(ctx, store.GroupSeed{
				Name:        systemGroup.Name,
				Slug:        systemGroup.Slug,
				Description: systemGroup.Description,
				IsSystem:    true,
			})
			if err != nil {
				return fmt.Errorf("seed group %q: %w", systemGroup.Slug, err)
			}
			for _, permission := range systemGroup.GlobalPermissions {
				if err := tx.EnsureGlobalPermission(ctx, group.ID, permission); err != nil {
					return fmt.Errorf("seed permission %q for group %q: %w", permission, systemGroup.Slug, err)
				}
			}
		}

		for _, setting := range DefaultSettings {
			_, err := tx.GetSetting(ctx, setting.Key)
			if err == nil {
				continue
			}
			if !errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("read setting %q: %w", setting.Key, err)
			}
			if err := tx.SetSetting(ctx, setting.Key, setting.Value); err != nil {
				return fmt.Errorf("seed setting %q: %w", setting.Key, err)
			}
		}
		return nil
	})
}
