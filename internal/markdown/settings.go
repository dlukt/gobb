package markdown

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/dlukt/gobb/internal/store"
)

// Site setting keys for Markdown rendering options.
const (
	SettingAllowImages         = "markdown.allow_images"
	SettingEnableTables        = "markdown.enable_tables"
	SettingEnableTaskLists     = "markdown.enable_task_lists"
	SettingEnableStrikethrough = "markdown.enable_strikethrough"
	SettingLinkify             = "markdown.linkify"
)

// SettingReader reads site settings for configurable Markdown behavior.
type SettingReader interface {
	GetSetting(ctx context.Context, key string) (string, error)
}

// ConfigFromStore loads Markdown feature settings, falling back to the
// documented defaults when a key is missing. Invalid stored boolean values are
// reported as an error.
func ConfigFromStore(ctx context.Context, st SettingReader) (Config, error) {
	cfg := DefaultConfig()
	if st == nil {
		return cfg, nil
	}
	fields := []struct {
		key    string
		target *bool
	}{
		{SettingAllowImages, &cfg.AllowImages},
		{SettingEnableTables, &cfg.EnableTables},
		{SettingEnableTaskLists, &cfg.EnableTaskLists},
		{SettingEnableStrikethrough, &cfg.EnableStrikethrough},
		{SettingLinkify, &cfg.Linkify},
	}
	for _, field := range fields {
		raw, err := st.GetSetting(ctx, field.key)
		switch {
		case err == nil:
			parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw))
			if parseErr != nil {
				return Config{}, fmt.Errorf("invalid %s setting: %w", field.key, parseErr)
			}
			*field.target = parsed
		case errors.Is(err, store.ErrNotFound):
		default:
			return Config{}, err
		}
	}
	return cfg, nil
}
