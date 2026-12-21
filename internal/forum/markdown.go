package forum

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/dlukt/gobb/internal/markdown"
)

// MentionedUser identifies a user resolved from an @username mention.
type MentionedUser struct {
	ID       string
	Username string
}

func (s *Service) markdownConfig(ctx context.Context) (markdown.Config, error) {
	return markdown.ConfigFromStore(ctx, s.store)
}

// renderPostMarkdown produces the canonical sanitized HTML cache with mention
// links resolved against existing usernames. Optional feature settings filter
// output at display and preview time, so toggling them can both hide and
// restore markup that was stored earlier.
func (s *Service) renderPostMarkdown(ctx context.Context, source string) (string, []MentionedUser, error) {
	return s.renderMarkdownPipeline(ctx, source, markdown.DefaultConfig())
}

// RenderMarkdownPreview renders the live preview using current site Markdown
// settings and the same post-sanitization mention linking as stored posts.
func (s *Service) RenderMarkdownPreview(ctx context.Context, source string) (string, error) {
	cfg, err := s.markdownConfig(ctx)
	if err != nil {
		return "", err
	}
	rendered, _, err := s.renderMarkdownPipeline(ctx, source, cfg)
	return rendered, err
}

func (s *Service) renderMarkdownPipeline(ctx context.Context, source string, cfg markdown.Config) (string, []MentionedUser, error) {
	candidates := make(map[string]struct{})
	collector := markdown.NewWithConfig(cfg, markdown.WithMentionResolver(func(username string) (string, bool) {
		if key := strings.ToLower(strings.TrimSpace(username)); key != "" {
			candidates[key] = struct{}{}
		}
		return "", false
	}))
	_ = collector.Render(source)
	if len(candidates) == 0 {
		return markdown.RenderWithConfig(source, cfg), nil, nil
	}
	names := make([]string, 0, len(candidates))
	for name := range candidates {
		names = append(names, name)
	}
	sort.Strings(names)
	refs, err := s.store.LookupUserRefsByUsernames(ctx, names)
	if err != nil {
		return "", nil, err
	}
	matched := make(map[string]MentionedUser)
	renderer := markdown.NewWithConfig(cfg, markdown.WithMentionResolver(func(username string) (string, bool) {
		key := strings.ToLower(strings.TrimSpace(username))
		ref, ok := refs[key]
		if !ok {
			return "", false
		}
		matched[key] = MentionedUser{ID: ref.ID, Username: ref.Username}
		return fmt.Sprintf("/u/%s-%s", url.PathEscape(ref.ID), url.PathEscape(ref.Username)), true
	}))
	rendered := renderer.Render(source)
	mentioned := make([]MentionedUser, 0, len(matched))
	for _, user := range matched {
		mentioned = append(mentioned, user)
	}
	sort.Slice(mentioned, func(i, j int) bool {
		return strings.ToLower(mentioned[i].Username) < strings.ToLower(mentioned[j].Username)
	})
	return rendered, mentioned, nil
}
