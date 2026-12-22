package markdown_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/markdown"
)

func TestRenderAllowedGFMConstructs(t *testing.T) {
	source := "# Heading\n\n" +
		"Paragraph with **bold**, *italic*, ~~strike~~, `code`, and [link](https://example.com).\n\n" +
		"> quoted\n\n" +
		"- one\n- two\n\n" +
		"3. third\n4. fourth\n\n" +
		"- [x] done\n- [ ] todo\n\n" +
		"```go\nfmt.Println(\"hi\")\n```\n\n" +
		"| Left | Center | Right |\n| :--- | :---: | ---: |\n| a | b | c |\n\n" +
		"![alt text](https://example.com/pixel.png \"pixel\")\n\n" +
		"---\n"

	got := markdown.Render(source)
	for _, want := range []string{
		"<h1>Heading</h1>",
		"<strong>bold</strong>",
		"<em>italic</em>",
		"<del>strike</del>",
		"<code>code</code>",
		`<a href="https://example.com" rel="nofollow ugc noopener" target="_blank">link</a>`,
		"<blockquote>",
		"<ul>",
		"<li>one</li>",
		"<ol start=\"3\">",
		`type="checkbox"`,
		"disabled",
		"checked",
		`<pre><code class="language-go">`,
		"fmt.Println",
		"<table>",
		"<thead>",
		"<tbody>",
		`align="center"`,
		`alt="alt text"`,
		`src="https://example.com/pixel.png"`,
		`title="pixel"`,
		"<hr",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Render output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<!--") {
		t.Errorf("Render output kept raw HTML comments:\n%s", got)
	}
}

func TestRenderRawHTMLDisabled(t *testing.T) {
	got := markdown.Render("<script>alert(1)</script>\n\n<b>bold</b> <img src=x onerror=alert(1)>")
	for _, unwanted := range []string{"<script", "</script", "<b>", "<img", "onerror"} {
		if strings.Contains(strings.ToLower(got), unwanted) {
			t.Errorf("rendered raw HTML %q in:\n%s", unwanted, got)
		}
	}
	if !strings.Contains(got, "bold") {
		t.Errorf("text around raw HTML was dropped:\n%s", got)
	}
}

func TestRenderSanitizesXSSPayloads(t *testing.T) {
	tests := []struct {
		name   string
		source string
	}{
		{"script block", `<script>alert("xss")</script>`},
		{"img onerror", `<img src=x onerror=alert(1)>`},
		{"javascript link", `[click](javascript:alert(1))`},
		{"mixed case javascript link", `[click](JaVaScRiPt:alert(1))`},
		{"javascript image", `![img](javascript:alert(1))`},
		{"data image", `![img](data:image/svg+xml;base64,PHN2Zz4=)`},
		{"data link", `[click](data:text/html,<script>alert(1)</script>)`},
		{"vbscript link", `[click](vbscript:msgbox(1))`},
		{"file link", `[click](file:///etc/passwd)`},
		{"iframe", `<iframe src="https://example.com"></iframe>`},
		{"svg onload", `<svg onload=alert(1)></svg>`},
		{"styled div", `<div style="background:url(javascript:alert(1))">x</div>`},
		{"attribute break", `[click](https://example.com" onclick="alert(1))`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := markdown.Render(tc.source)
			lower := strings.ToLower(got)
			for _, unwanted := range []string{
				"<script", "<iframe", "<svg", "<div", `onerror="`, `onclick="`, `onload="`,
				"javascript:", "vbscript:", "data:", "file:", `style="`,
			} {
				if strings.Contains(lower, unwanted) {
					t.Errorf("Render(%q) contains %q:\n%s", tc.source, unwanted, got)
				}
			}
		})
	}
}

func TestSanitizeStoredHTML(t *testing.T) {
	input := `<p id="x" style="color:red">Hello <strong>world</strong></p>` +
		`<script>alert(1)</script>` +
		`<img src="javascript:alert(1)" onerror="alert(1)" alt="evil">` +
		`<img src="mailto:user@example.com" alt="mail">` +
		`<a href="javascript:alert(1)" onclick="x">bad</a>` +
		`<a href="JaVaScRiPt:alert(1)">mixed</a>` +
		`<a href="java&#x73;cript:alert(1)">encoded</a>` +
		`<iframe src="https://example.com"></iframe>` +
		`<a href="https://example.com" rel="opener" target="_top">external</a>` +
		`<a href="/local">local</a>`

	got := markdown.Sanitize(input)
	for _, want := range []string{
		"<p>Hello <strong>world</strong></p>",
		"bad",
		"mixed",
		"encoded",
		`<a href="https://example.com" rel="nofollow ugc noopener" target="_blank">external</a>`,
		`<a href="/local">local</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Sanitize output missing %q:\n%s", want, got)
		}
	}
	lower := strings.ToLower(got)
	for _, unwanted := range []string{
		"<script", "<iframe", `onerror=`, `onclick=`, "javascript:", "style=", `id="x"`,
		`<img`, `rel="opener"`, `target="_top"`,
	} {
		if strings.Contains(lower, unwanted) {
			t.Errorf("Sanitize output contains %q:\n%s", unwanted, got)
		}
	}
	if got != markdown.Sanitize(got) {
		t.Errorf("Sanitize is not idempotent:\nfirst:  %s\nsecond: %s", got, markdown.Sanitize(got))
	}
}

func TestSanitizeKeepsSafeImagesAndLinks(t *testing.T) {
	got := markdown.Sanitize(`<p><img src="https://example.com/a.png" alt="a"><img src="/assets/a.png" alt="b"><a href="mailto:user@example.com">mail</a></p>`)
	for _, want := range []string{
		`src="https://example.com/a.png" alt="a"`,
		`src="/assets/a.png" alt="b"`,
		`<a href="mailto:user@example.com" rel="nofollow ugc noopener" target="_blank">mail</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Sanitize output missing %q:\n%s", want, got)
		}
	}
}

func TestMentionLinkingAfterSanitization(t *testing.T) {
	var calls []string
	renderer := markdown.New(markdown.WithMentionResolver(func(username string) (string, bool) {
		calls = append(calls, username)
		switch username {
		case "alice":
			return "/u/1-alice", true
		case "unsafe":
			return "javascript:alert(1)", true
		default:
			return "", false
		}
	}))

	source := "Hello @alice, @unknown, @unsafe, user@alice.com, `@alice`, [@alice](/t/1).\n\n" +
		"```\n@alice\n```\n"
	got := renderer.Render(source)

	if count := strings.Count(got, `<a href="/u/1-alice">@alice</a>`); count != 1 {
		t.Fatalf("mention link count = %d, want 1:\n%s", count, got)
	}
	for _, want := range []string{
		"@unknown",
		"@unsafe",
		"user@alice.com",
		"<code>@alice</code>",
		`<a href="/t/1">@alice</a>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("mention output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "javascript:") {
		t.Errorf("unsafe mention href leaked:\n%s", got)
	}
	if want := []string{"alice", "unknown", "unsafe"}; !slices.Equal(calls, want) {
		t.Errorf("resolver calls = %v, want %v", calls, want)
	}
}

func TestMentionBoundariesAndEscaping(t *testing.T) {
	renderer := markdown.New(markdown.WithMentionResolver(func(username string) (string, bool) {
		if username == "alice" || username == "alice-smith" {
			return "/u/" + username + `"data-x="y`, true
		}
		return "", false
	}))
	got := renderer.Render("(@alice) @alice-smith! @ab @@alice @alice@example.com")
	if !strings.Contains(got, `(<a href="/u/alice&#34;data-x=&#34;y">@alice</a>)`) {
		t.Errorf("parenthesized mention was not linked:\n%s", got)
	}
	if !strings.Contains(got, `<a href="/u/alice-smith&#34;data-x=&#34;y">@alice-smith</a>!`) {
		t.Errorf("hyphenated mention was not linked:\n%s", got)
	}
	for _, want := range []string{`@ab`, `@@alice`, `@alice@example.com`} {
		if !strings.Contains(got, want) {
			t.Errorf("mention text %q missing:\n%s", want, got)
		}
	}
	if count := strings.Count(got, "<a "); count != 2 {
		t.Errorf("mention link count = %d, want 2:\n%s", count, got)
	}
}

func TestPlainText(t *testing.T) {
	source := "# Title\n\n" +
		"Hello **world** and [link](https://example.com).\n\n" +
		"- [x] done\n- todo\n\n" +
		"| A | B |\n| --- | --- |\n| 1 | 2 |\n\n" +
		"~~gone~~ `code` ![alt text](https://example.com/a.png)\n\n" +
		"<script>alert(1)</script>"
	got := markdown.PlainText(source)
	for _, want := range []string{"Title", "Hello world and link.", "done todo", "A B 1 2", "gone code alt text"} {
		if !strings.Contains(got, want) {
			t.Errorf("PlainText missing %q:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"<", ">", "**", "https://example.com", "Title\n"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("PlainText contains %q:\n%s", unwanted, got)
		}
	}
	if strings.Contains(got, "  ") || got != strings.TrimSpace(got) {
		t.Errorf("PlainText whitespace was not normalized: %q", got)
	}
}

func TestRendererInterface(t *testing.T) {
	var renderer markdown.Renderer = markdown.New()
	if got := renderer.Render("**ok**"); !strings.Contains(got, "<strong>ok</strong>") {
		t.Fatalf("Renderer.Render = %q", got)
	}
	if got := renderer.Sanitize("<script>x</script><p>ok</p>"); got != "<p>ok</p>" {
		t.Fatalf("Renderer.Sanitize = %q", got)
	}
	if got := renderer.PlainText("**ok**"); got != "ok" {
		t.Fatalf("Renderer.PlainText = %q", got)
	}
}

func TestRenderRejectsSchemeRelativeImagesAndBackslashURLs(t *testing.T) {
	rendered := markdown.Render("![bad](//evil.example/a.png) ![ok](/assets/a.png)")
	if strings.Contains(rendered, "evil.example") || strings.Contains(rendered, "<img src=\"//") {
		t.Errorf("scheme-relative image was not removed:\n%s", rendered)
	}
	if !strings.Contains(rendered, `<img src="/assets/a.png"`) {
		t.Errorf("ordinary relative image was removed:\n%s", rendered)
	}

	stored := markdown.Sanitize(`<p><img src="//evil.example/a.png" alt="bad"><img src="/\evil.example/a.png" alt="bad2"><a href="/\evil.example">link</a></p>`)
	if strings.Contains(stored, "evil.example") || strings.Contains(stored, "<img") || strings.Contains(stored, `href=`) {
		t.Errorf("unsafe scheme-relative/backslash URL survived sanitization:\n%s", stored)
	}
}
