package forum

import (
	"context"

	"github.com/dlukt/gobb/internal/markdown"
)

func (s *Service) markdownConfig(ctx context.Context) (markdown.Config, error) {
	return markdown.ConfigFromStore(ctx, s.store)
}

// renderMarkdown produces the canonical sanitized HTML cache. Optional feature
// settings filter output at display and preview time, so toggling them can both
// hide and restore markup that was stored earlier.
func (s *Service) renderMarkdown(_ context.Context, source string) string {
	return markdown.Render(source)
}
