package markdown_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
)

func TestConfigControlsOptionalFeatures(t *testing.T) {
	source := "# Heading\n\n" +
		"~~strike~~ and https://example.com/bare\n\n" +
		"- [x] done\n\n" +
		"| A | B |\n| - | - |\n| 1 | 2 |\n\n" +
		"![alt](https://example.com/a.png)\n"

	defaultHTML := markdown.RenderWithConfig(source, markdown.DefaultConfig())
	for _, want := range []string{
		"<del>strike</del>",
		`<a href="https://example.com/bare"`,
		`type="checkbox"`,
		"<table>",
		`<img src="https://example.com/a.png" alt="alt"/>`,
	} {
		if !strings.Contains(defaultHTML, want) {
			t.Errorf("default Render missing %q:\n%s", want, defaultHTML)
		}
	}

	disabled := markdown.Config{}
	got := markdown.RenderWithConfig(source, disabled)
	for _, unwanted := range []string{"<del>", `<a href="https://example.com/bare"`, `type="checkbox"`, "<table", "<img"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("disabled Render kept %q:\n%s", unwanted, got)
		}
	}
	if !strings.Contains(got, "<h1>Heading</h1>") {
		t.Errorf("disabled Render dropped normal Markdown:\n%s", got)
	}

	stored := `<p>ok</p><del>strike</del><table><tr><td>x</td></tr></table><input type="checkbox" disabled checked><img src="https://example.com/a.png" alt="a">` +
		`<p><a href="https://example.com/bare" rel="nofollow ugc noopener" target="_blank">https://example.com/bare</a> ` +
		`<a href="https://example.com/label" rel="nofollow ugc noopener" target="_blank">label</a></p>`
	kept := markdown.SanitizeWithConfig(stored, markdown.DefaultConfig())
	for _, want := range []string{"<del>strike</del>", "<table>", `type="checkbox"`, "<img", `href="https://example.com/bare"`, `href="https://example.com/label"`} {
		if !strings.Contains(kept, want) {
			t.Errorf("default Sanitize missing %q:\n%s", want, kept)
		}
	}
	stripped := markdown.SanitizeWithConfig(stored, disabled)
	for _, unwanted := range []string{"<del", "<table", "<input", "<img", `href="https://example.com/bare"`} {
		if strings.Contains(stripped, unwanted) {
			t.Errorf("disabled Sanitize kept %q:\n%s", unwanted, stripped)
		}
	}
	for _, want := range []string{"<p>ok</p>", "https://example.com/bare", `href="https://example.com/label"`} {
		if !strings.Contains(stripped, want) {
			t.Errorf("disabled Sanitize missing %q:\n%s", want, stripped)
		}
	}
	if text := markdown.PlainTextWithConfig("![alt](https://example.com/a.png) **bold**", disabled); strings.Contains(text, "alt") || !strings.Contains(text, "bold") {
		t.Errorf("PlainTextWithConfig = %q", text)
	}
}

type settingsMapReader map[string]string

func (s settingsMapReader) GetSetting(_ context.Context, key string) (string, error) {
	value, ok := s[key]
	if !ok {
		return "", store.ErrNotFound
	}
	return value, nil
}

func TestConfigFromStore(t *testing.T) {
	cfg, err := markdown.ConfigFromStore(context.Background(), nil)
	if err != nil || cfg != markdown.DefaultConfig() {
		t.Fatalf("nil reader ConfigFromStore = %+v, %v", cfg, err)
	}

	missing, err := markdown.ConfigFromStore(context.Background(), settingsMapReader{})
	if err != nil || missing != markdown.DefaultConfig() {
		t.Fatalf("missing settings ConfigFromStore = %+v, %v", missing, err)
	}

	cfg, err = markdown.ConfigFromStore(context.Background(), settingsMapReader{
		markdown.SettingAllowImages:         "false",
		markdown.SettingEnableTables:        "false",
		markdown.SettingEnableTaskLists:     "false",
		markdown.SettingEnableStrikethrough: "false",
		markdown.SettingLinkify:             "false",
	})
	if err != nil {
		t.Fatalf("ConfigFromStore overrides: %v", err)
	}
	if cfg.AllowImages || cfg.EnableTables || cfg.EnableTaskLists || cfg.EnableStrikethrough || cfg.Linkify {
		t.Fatalf("ConfigFromStore overrides = %+v, want all disabled", cfg)
	}

	if _, err := markdown.ConfigFromStore(context.Background(), settingsMapReader{
		markdown.SettingLinkify: "not-a-bool",
	}); err == nil {
		t.Fatal("ConfigFromStore accepted invalid boolean")
	}

	failing := failingSettingsReader{}
	if _, err := markdown.ConfigFromStore(context.Background(), failing); !errors.Is(err, errSettingsRead) {
		t.Fatalf("ConfigFromStore read error = %v", err)
	}
}

var errSettingsRead = errors.New("settings read failed")

type failingSettingsReader struct{}

func (failingSettingsReader) GetSetting(context.Context, string) (string, error) {
	return "", errSettingsRead
}
