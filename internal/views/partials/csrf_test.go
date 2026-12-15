package partials

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/auth"
)

func TestCSRFInput(t *testing.T) {
	var buf bytes.Buffer
	ctx := auth.WithCSRFToken(context.Background(), "signed-token")
	if err := CSRFInput().Render(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	html := buf.String()
	if !strings.Contains(html, `type="hidden"`) || !strings.Contains(html, `name="csrf_token"`) ||
		!strings.Contains(html, `value="signed-token"`) {
		t.Fatalf("CSRFInput HTML = %q", html)
	}
}
