// Package seed applies gobb's idempotent system seed data.
package seed

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

const (
	ranksSeededSettingKey = "_seed.ranks_initialized"
	siteNameSettingKey    = "site.name"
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
// Values and their meanings are documented in docs/SPEC.md §13.
var DefaultSettings = []Setting{
	{Key: siteNameSettingKey, Value: "gobb"},
	{Key: "site.tagline", Value: ""},
	{Key: "registration.enabled", Value: "true"},
	{Key: "verification.require_email", Value: "true"},

	// Pagination (topics per page, and posts per page with user override bounds).
	{Key: "pagination.topics_per_page", Value: "30"},
	{Key: "pagination.posts_per_page", Value: "20"},
	{Key: "pagination.min_posts_per_page", Value: "5"},
	{Key: "pagination.max_posts_per_page", Value: "100"},

	// Posting flood control and the own-post edit/delete window.
	{Key: "posting.flood_interval_seconds", Value: "30"},
	{Key: "posting.edit_window_minutes", Value: "60"},

	// In-process rate limits (windows documented in docs/SPEC.md §13).
	{Key: "rate_limit.register_per_hour", Value: "5"},
	{Key: "rate_limit.login_per_minute", Value: "10"},
	{Key: "rate_limit.password_reset_per_hour", Value: "5"},
	{Key: "rate_limit.verification_resend_per_hour", Value: "5"},
	{Key: "rate_limit.email_change_per_hour", Value: "5"},
	{Key: "rate_limit.change_password_per_minute", Value: "5"},
	{Key: "rate_limit.report_per_hour", Value: "5"},
	{Key: "rate_limit.pm_per_minute", Value: "10"},
	{Key: "rate_limit.search_per_minute", Value: "20"},
	{Key: "rate_limit.markdown_preview_per_minute", Value: "60"},
	{Key: "rate_limit.uploads_per_hour", Value: "30"},

	// Upload, avatar, and profile limits.
	{Key: "uploads.max_attachment_bytes", Value: "10485760"},
	{Key: "uploads.max_attachments_per_post", Value: "5"},
	{Key: "uploads.avatar_max_bytes", Value: "2097152"},
	{Key: "uploads.avatar_max_dimension", Value: "256"},
	{Key: "profile.signature_max_length", Value: "500"},

	// Locale and date display.
	{Key: "locale.language", Value: "en"},
	{Key: "locale.default_timezone", Value: "UTC"},
	{Key: "locale.date_format", Value: "2006-01-02 15:04"},

	// Search bounds and presentation.
	{Key: "search.min_query_length", Value: "3"},
	{Key: "search.max_query_length", Value: "200"},
	{Key: "search.results_per_page", Value: "20"},
	{Key: "search.excerpt_length", Value: "200"},

	// Markdown rendering options.
	{Key: "markdown.allow_images", Value: "true"},
	{Key: "markdown.enable_tables", Value: "true"},
	{Key: "markdown.enable_task_lists", Value: "true"},
	{Key: "markdown.enable_strikethrough", Value: "true"},
	{Key: "markdown.linkify", Value: "true"},
}

// Rank describes a default post-count rank.
type Rank struct {
	Title    string
	MinPosts int
}

// DefaultRanks are the seeded rank titles and post-count thresholds, ordered
// from lowest to highest. Administrators can edit or delete them after the
// one-time rank seed runs.
var DefaultRanks = []Rank{
	{Title: "New Member", MinPosts: 0},
	{Title: "Junior Member", MinPosts: 25},
	{Title: "Member", MinPosts: 100},
	{Title: "Senior Member", MinPosts: 250},
	{Title: "Veteran", MinPosts: 500},
	{Title: "Legend", MinPosts: 1000},
}

// DefaultForumPermissions maps group slugs to the permissions granted when a
// public forum is created. Administrators bypass forum permission checks.
var DefaultForumPermissions = map[string][]string{
	"guests":     {"view"},
	"registered": {"view", "post_topic", "reply", "attach"},
}

// Apply creates missing system groups, global permissions, default site
// settings, and the initial rank set in one transaction. Existing rows and
// settings are left unchanged.
func Apply(ctx context.Context, st store.Store) error {
	return apply(ctx, st, false)
}

// ApplyInstallation applies system defaults and seeds the starter board on
// the first startup of a fresh installation.
func ApplyInstallation(ctx context.Context, st store.Store) error {
	return apply(ctx, st, true)
}

func apply(ctx context.Context, st store.Store, seedStarterBoard bool) error {
	return st.WithTx(ctx, func(tx store.Store) error {
		var firstStartup bool
		if seedStarterBoard {
			if err := tx.LockSettingsGate(ctx); err != nil {
				return fmt.Errorf("lock seed settings: %w", err)
			}
			// Every prior installation already seeded a site name, including
			// boards whose administrators never created any categories.
			_, err := tx.GetSetting(ctx, siteNameSettingKey)
			firstStartup = errors.Is(err, store.ErrNotFound)
			if err != nil && !firstStartup {
				return fmt.Errorf("check installation settings: %w", err)
			}
		}
		for _, systemGroup := range SystemGroups {
			// Seed default global permissions only when creating a system group.
			// Administrators may later revoke them and a restart must not restore
			// those edits.
			_, getErr := tx.GetGroupBySlug(ctx, systemGroup.Slug)
			created := errors.Is(getErr, store.ErrNotFound)
			if getErr != nil && !created {
				return fmt.Errorf("look up group %q: %w", systemGroup.Slug, getErr)
			}
			group, err := tx.EnsureGroup(ctx, store.GroupSeed{
				Name:        systemGroup.Name,
				Slug:        systemGroup.Slug,
				Description: systemGroup.Description,
				IsSystem:    true,
			})
			if err != nil {
				return fmt.Errorf("seed group %q: %w", systemGroup.Slug, err)
			}
			if !created {
				continue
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

		// Seed default ranks once. A persisted marker preserves administrator
		// edits and intentional rank deletions across restarts.
		_, markerErr := tx.GetSetting(ctx, ranksSeededSettingKey)
		switch {
		case markerErr == nil:
		case errors.Is(markerErr, store.ErrNotFound):
			existing, err := tx.ListRanks(ctx)
			if err != nil {
				return fmt.Errorf("list ranks before seeding: %w", err)
			}
			if len(existing) == 0 {
				now := time.Now().UTC()
				for _, rank := range DefaultRanks {
					if _, err := tx.CreateRank(ctx, store.Rank{
						Title:     rank.Title,
						MinPosts:  int64(rank.MinPosts),
						CreatedAt: now,
						UpdatedAt: now,
					}); err != nil {
						return fmt.Errorf("seed rank %q: %w", rank.Title, err)
					}
				}
			}
			if err := tx.SetSetting(ctx, ranksSeededSettingKey, "true"); err != nil {
				return fmt.Errorf("record rank seed marker: %w", err)
			}
		default:
			return fmt.Errorf("read rank seed marker: %w", markerErr)
		}
		if firstStartup {
			if err := applyStarterBoard(ctx, tx); err != nil {
				return fmt.Errorf("seed starter board: %w", err)
			}
		}
		return nil
	})
}
