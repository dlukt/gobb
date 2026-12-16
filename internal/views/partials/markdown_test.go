package partials

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
)

func renderPartial(t *testing.T, component templ.Component) string {
	t.Helper()
	var buf bytes.Buffer
	if err := component.Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestMarkdownRendersAllowedConstructs(t *testing.T) {
	html := renderPartial(t, Markdown("# Heading\n\n**bold** [link](https://example.com)\n\n<script>alert(1)</script>"))
	for _, want := range []string{
		`<div class="markdown-body">`,
		"<h1>Heading</h1>",
		"<strong>bold</strong>",
		`<a href="https://example.com" rel="nofollow ugc noopener" target="_blank">link</a>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("Markdown partial missing %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "<script") {
		t.Fatalf("Markdown partial rendered a script tag: %s", html)
	}
}

func TestMarkdownHTMLSanitizesStoredPostBody(t *testing.T) {
	stored := `<p>Stored <em>post</em></p>` +
		`<script>alert(1)</script>` +
		`<img src="javascript:alert(1)" onerror="alert(2)">` +
		`<p><a href="https://example.com">external</a></p>`
	html := renderPartial(t, MarkdownHTML(stored))
	for _, want := range []string{
		`<div class="markdown-body">`,
		"<p>Stored <em>post</em></p>",
		`<a href="https://example.com" rel="nofollow ugc noopener" target="_blank">external</a>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("MarkdownHTML partial missing %q:\n%s", want, html)
		}
	}
	for _, unwanted := range []string{"<script", "onerror", "javascript:", "<img"} {
		if strings.Contains(strings.ToLower(html), unwanted) {
			t.Errorf("MarkdownHTML partial contains %q:\n%s", unwanted, html)
		}
	}
}
