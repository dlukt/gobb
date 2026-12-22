// Package markdown renders GitHub-flavored Markdown into sanitized HTML and
// extracts plain text for search indexing.
package markdown

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Renderer converts authored markup into sanitized HTML and plain text. It is
// an interface so another parser (for example BBCode) can be added later.
type Renderer interface {
	Render(source string) string
	Sanitize(html string) string
	PlainText(source string) string
}

// MentionResolver maps a validated @username mention to a site-relative link
// target after sanitization. Return ok=false to leave the mention as plain
// text. Resolvers may be called concurrently.
type MentionResolver func(username string) (href string, ok bool)

// Option configures a Markdown renderer.
type Option func(*Markdown)

// Config controls optional GitHub-flavored Markdown features. Use DefaultConfig
// for the documented defaults.
type Config struct {
	EnableTables        bool
	EnableTaskLists     bool
	EnableStrikethrough bool
	Linkify             bool
	AllowImages         bool
}

// DefaultConfig returns the default Markdown feature configuration: all
// supported GFM extensions and safe images enabled.
func DefaultConfig() Config {
	return Config{
		EnableTables:        true,
		EnableTaskLists:     true,
		EnableStrikethrough: true,
		Linkify:             true,
		AllowImages:         true,
	}
}

// WithMentionResolver installs a post-sanitization mention linker.
func WithMentionResolver(resolver MentionResolver) Option {
	return func(m *Markdown) {
		m.mentions = resolver
	}
}

// Markdown implements Renderer using Goldmark GFM with raw HTML disabled and a
// strict bluemonday allowlist.
type Markdown struct {
	goldmark goldmark.Markdown
	policy   *bluemonday.Policy
	mentions MentionResolver
	config   Config
}

var _ Renderer = (*Markdown)(nil)

// New returns a Markdown renderer. The renderer is safe for concurrent use when
// its mention resolver is safe for concurrent use.
func New(opts ...Option) *Markdown {
	return NewWithConfig(DefaultConfig(), opts...)
}

// NewWithConfig returns a Markdown renderer using cfg for optional features.
// It is safe for concurrent use when its mention resolver is safe for
// concurrent use.
func NewWithConfig(cfg Config, opts ...Option) *Markdown {
	m := &Markdown{
		goldmark: newGoldmark(cfg),
		policy:   newPolicy(cfg),
		config:   cfg,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(m)
		}
	}
	return m
}

var defaultRenderer = New()

// Render converts source Markdown to sanitized HTML using the default renderer.
func Render(source string) string {
	return defaultRenderer.Render(source)
}

// Sanitize applies the strict allowlist to HTML using the default renderer.
func Sanitize(html string) string {
	return defaultRenderer.Sanitize(html)
}

// PlainText converts source Markdown to normalized plain text using the default
// renderer.
func PlainText(source string) string {
	return defaultRenderer.PlainText(source)
}

// RenderWithConfig converts source Markdown to sanitized HTML using cfg.
func RenderWithConfig(source string, cfg Config) string {
	return NewWithConfig(cfg).Render(source)
}

// SanitizeWithConfig applies the strict allowlist using cfg.
func SanitizeWithConfig(html string, cfg Config) string {
	return NewWithConfig(cfg).Sanitize(html)
}

// PlainTextWithConfig converts source Markdown to normalized plain text using
// cfg.
func PlainTextWithConfig(source string, cfg Config) string {
	return NewWithConfig(cfg).PlainText(source)
}

func newGoldmark(cfg Config) goldmark.Markdown {
	// Raw HTML remains disabled because html.WithUnsafe is intentionally not
	// set. Raw HTML nodes become omitted comments, which the sanitizer strips.
	// Table alignment uses the align attribute instead of inline styles.
	var extensions []goldmark.Extender
	if cfg.Linkify {
		extensions = append(extensions, extension.Linkify)
	}
	if cfg.EnableTables {
		extensions = append(extensions, extension.NewTable(extension.WithTableCellAlignMethod(extension.TableCellAlignAttribute)))
	}
	if cfg.EnableStrikethrough {
		extensions = append(extensions, extension.Strikethrough)
	}
	if cfg.EnableTaskLists {
		extensions = append(extensions, extension.TaskList)
	}
	var options []goldmark.Option
	if len(extensions) > 0 {
		options = append(options, goldmark.WithExtensions(extensions...))
	}
	return goldmark.New(options...)
}

var (
	orderedListStartPattern = regexp.MustCompile(`^[0-9]{1,9}$`)
	tableAlignPattern       = regexp.MustCompile(`(?i)^(left|center|right)$`)
	codeLanguagePattern     = regexp.MustCompile(`^language-[A-Za-z0-9_+-]{1,32}$`)
	checkboxTypePattern     = regexp.MustCompile(`(?i)^checkbox$`)
	booleanAttrPattern      = regexp.MustCompile(`(?i)^(checked|disabled)?$`)
)

func newPolicy(cfg Config) *bluemonday.Policy {
	p := bluemonday.NewPolicy()

	// Only allow the URL forms needed by Markdown links and images. The image
	// scheme is narrowed further in rewriteHTML.
	p.RequireParseableURLs(true)
	p.AllowRelativeURLs(true)
	p.AllowURLSchemes("http", "https", "mailto")

	elements := []string{
		"h1", "h2", "h3", "h4", "h5", "h6",
		"p", "br", "hr", "blockquote",
		"ul", "ol", "li",
		"pre", "code",
		"em", "strong",
		"a",
	}
	if cfg.EnableStrikethrough {
		elements = append(elements, "del")
	}
	if cfg.EnableTables {
		elements = append(elements, "table", "thead", "tbody", "tr", "th", "td")
	}
	if cfg.EnableTaskLists {
		elements = append(elements, "input")
	}
	if cfg.AllowImages {
		elements = append(elements, "img")
	}
	p.AllowElements(elements...)

	p.AllowAttrs("href").OnElements("a")
	p.AllowAttrs("title").OnElements("a")
	if cfg.AllowImages {
		p.AllowAttrs("title").OnElements("img")
		p.AllowAttrs("src", "alt").OnElements("img")
	}
	p.AllowAttrs("start").Matching(orderedListStartPattern).OnElements("ol")
	if cfg.EnableTables {
		p.AllowAttrs("align").Matching(tableAlignPattern).OnElements("th", "td")
	}
	p.AllowAttrs("class").Matching(codeLanguagePattern).OnElements("code")
	if cfg.EnableTaskLists {
		p.AllowAttrs("type").Matching(checkboxTypePattern).OnElements("input")
		p.AllowAttrs("disabled", "checked").Matching(booleanAttrPattern).OnElements("input")
	}

	return p
}

// Render converts source Markdown to sanitized HTML.
func (m *Markdown) Render(source string) string {
	var out bytes.Buffer
	if err := m.goldmark.Convert([]byte(source), &out); err != nil {
		return xhtml.EscapeString(source)
	}
	return m.process(out.String())
}

// Sanitize applies the strict allowlist to existing HTML. Stored body_html
// should still pass through this before being trusted.
func (m *Markdown) Sanitize(html string) string {
	return m.process(html)
}

// PlainText converts source Markdown to normalized plain text for search.
func (m *Markdown) PlainText(source string) string {
	return htmlToText(m.Render(source))
}

func (m *Markdown) process(raw string) string {
	clean := m.policy.Sanitize(raw)
	return m.rewriteHTML(clean)
}

func (m *Markdown) rewriteHTML(sanitized string) string {
	context := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := xhtml.ParseFragment(strings.NewReader(sanitized), context)
	if err != nil {
		return sanitized
	}
	root := &xhtml.Node{Type: xhtml.ElementNode, Data: "div", DataAtom: atom.Div}
	for _, node := range nodes {
		root.AppendChild(node)
	}
	for child := root.FirstChild; child != nil; {
		next := child.NextSibling
		m.processNode(child, false)
		child = next
	}
	var out strings.Builder
	for child := root.FirstChild; child != nil; child = child.NextSibling {
		if err := xhtml.Render(&out, child); err != nil {
			return sanitized
		}
	}
	return out.String()
}

func (m *Markdown) processNode(node *xhtml.Node, skipMentions bool) {
	switch node.Type {
	case xhtml.ElementNode:
		switch node.Data {
		case "a":
			if !m.config.Linkify && isAutoLinkedAnchor(node) {
				unwrapNode(node)
				return
			}
			processLink(node)
			skipMentions = true
		case "img":
			if !m.config.AllowImages || !validImage(node) {
				removeNode(node)
				return
			}
		case "code", "pre":
			skipMentions = true
		}
		for child := node.FirstChild; child != nil; {
			next := child.NextSibling
			m.processNode(child, skipMentions)
			child = next
		}
	case xhtml.TextNode:
		if !skipMentions && m.mentions != nil {
			m.linkMentions(node)
		}
	}
}

func isAutoLinkedAnchor(node *xhtml.Node) bool {
	href, ok := attribute(node, "href")
	if !ok || href == "" {
		return false
	}
	if node.FirstChild == nil || node.FirstChild != node.LastChild {
		return false
	}
	child := node.FirstChild
	if child.Type != xhtml.TextNode {
		return false
	}
	if child.Data == href {
		return true
	}
	if strings.HasPrefix(strings.ToLower(href), "mailto:") && href[len("mailto:"):] == child.Data {
		return true
	}
	return false
}

func unwrapNode(node *xhtml.Node) {
	parent := node.Parent
	if parent == nil {
		return
	}
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		node.RemoveChild(child)
		parent.InsertBefore(child, node)
		child = next
	}
	parent.RemoveChild(node)
}

func processLink(node *xhtml.Node) {
	removeAttribute(node, "rel")
	removeAttribute(node, "target")
	href, ok := attribute(node, "href")
	if !ok {
		return
	}
	if unsafeURLString(href) {
		removeAttribute(node, "href")
		return
	}
	u, err := url.Parse(href)
	if err != nil || !allowedLinkScheme(u) {
		removeAttribute(node, "href")
		return
	}
	if isExternalURL(u) {
		setAttribute(node, "rel", "nofollow ugc noopener")
		setAttribute(node, "target", "_blank")
	}
}

func allowedLinkScheme(u *url.URL) bool {
	switch strings.ToLower(u.Scheme) {
	case "":
		return true
	case "http", "https", "mailto":
		return true
	default:
		return false
	}
}

func isExternalURL(u *url.URL) bool {
	return u.Scheme != "" || u.Host != ""
}

func validImage(node *xhtml.Node) bool {
	src, ok := attribute(node, "src")
	if !ok || strings.TrimSpace(src) == "" {
		return false
	}
	if unsafeURLString(src) {
		return false
	}
	u, err := url.Parse(src)
	if err != nil || u.User != nil {
		return false
	}
	if u.Scheme == "" {
		// Allow ordinary relative paths, not scheme-relative hosts or
		// backslash-normalized external URLs.
		return u.Host == "" && !strings.HasPrefix(strings.TrimSpace(src), "//")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return true
	default:
		return false
	}
}

func unsafeURLString(raw string) bool {
	if strings.ContainsAny(raw, "\\\r\n\t\x00") {
		return true
	}
	lower := strings.ToLower(raw)
	return strings.Contains(lower, "%5c") ||
		strings.Contains(lower, "%0d") ||
		strings.Contains(lower, "%0a") ||
		strings.Contains(lower, "%00")
}

const (
	minUsernameLength = 3
	maxUsernameLength = 30
)

type mentionToken struct {
	start int
	end   int
	href  string
}

func (m *Markdown) linkMentions(node *xhtml.Node) {
	if node.Parent == nil {
		return
	}
	data := node.Data
	var tokens []mentionToken
	for i := 0; i < len(data); {
		if data[i] != '@' {
			i++
			continue
		}
		if i > 0 && (isUsernameByte(data[i-1]) || data[i-1] == '@') {
			i++
			continue
		}
		start := i + 1
		end := start
		for end < len(data) && isUsernameByte(data[end]) {
			end++
		}
		length := end - start
		if length < minUsernameLength || length > maxUsernameLength {
			i++
			continue
		}
		if end < len(data) && data[end] == '@' {
			i = end
			continue
		}
		username := data[start:end]
		href, ok := m.mentions(username)
		if !ok || !safeMentionHref(href) {
			i = end
			continue
		}
		tokens = append(tokens, mentionToken{
			start: i,
			end:   end,
			href:  href,
		})
		i = end
	}
	if len(tokens) == 0 {
		return
	}

	parent := node.Parent
	last := 0
	for _, token := range tokens {
		if token.start > last {
			parent.InsertBefore(&xhtml.Node{Type: xhtml.TextNode, Data: data[last:token.start]}, node)
		}
		link := &xhtml.Node{
			Type:     xhtml.ElementNode,
			Data:     "a",
			DataAtom: atom.A,
			Attr:     []xhtml.Attribute{{Key: "href", Val: token.href}},
		}
		link.AppendChild(&xhtml.Node{Type: xhtml.TextNode, Data: data[token.start:token.end]})
		parent.InsertBefore(link, node)
		last = token.end
	}
	if last < len(data) {
		parent.InsertBefore(&xhtml.Node{Type: xhtml.TextNode, Data: data[last:]}, node)
	}
	parent.RemoveChild(node)
}

func isUsernameByte(b byte) bool {
	return (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') ||
		b == '_' || b == '-'
}

func safeMentionHref(href string) bool {
	if href == "" || !strings.HasPrefix(href, "/") || strings.HasPrefix(href, "//") {
		return false
	}
	if strings.ContainsAny(href, " \t\r\n") {
		return false
	}
	u, err := url.Parse(href)
	if err != nil {
		return false
	}
	return u.Scheme == "" && u.Host == "" && u.User == nil
}

func attribute(node *xhtml.Node, key string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Key == key {
			return attr.Val, true
		}
	}
	return "", false
}

func setAttribute(node *xhtml.Node, key, value string) {
	for i := range node.Attr {
		if node.Attr[i].Key == key {
			node.Attr[i].Val = value
			return
		}
	}
	node.Attr = append(node.Attr, xhtml.Attribute{Key: key, Val: value})
}

func removeAttribute(node *xhtml.Node, key string) {
	attrs := node.Attr[:0]
	for _, attr := range node.Attr {
		if attr.Key != key {
			attrs = append(attrs, attr)
		}
	}
	node.Attr = attrs
}

func removeNode(node *xhtml.Node) {
	if node.Parent != nil {
		node.Parent.RemoveChild(node)
	}
}
