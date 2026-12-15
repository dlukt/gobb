package http

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/dlukt/templ-datastar-starter/internal/datastar"
)

func TestDatastarBundleIsServedByGo(t *testing.T) {
	h := mustHandler(t, "http://127.0.0.1:8080")
	rec := get(t, h, "/assets/js/datastar.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/javascript") {
		t.Fatalf("Content-Type = %q", got)
	}
	body := rec.Body.Bytes()
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != datastar.ClientBundleSHA256 {
		t.Fatalf("served bundle hash = %x, want %s", sum, datastar.ClientBundleSHA256)
	}
	repo, err := os.ReadFile(filepath.Join(moduleRoot(t), "assets/js/datastar.js"))
	if err != nil {
		t.Fatal(err)
	}
	if string(repo) != string(body) {
		t.Fatal("served bundle differs from the vendored file")
	}
	text := string(body)
	if strings.Contains(text, "sourceMappingURL") || strings.Contains(text, "jsdelivr") || strings.Contains(text, "unpkg") {
		t.Fatal("vendored bundle still points at a remote map or CDN")
	}
	if !strings.Contains(text, "// Datastar v1.0.4") || !strings.Contains(text, "datastar-patch-elements") || !strings.Contains(text, "Datastar-Request") {
		t.Fatal("vendored bundle is not the pinned v1.0.4 core file")
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		t.Fatal("no build info")
	}
	var got string
	for _, mod := range info.Deps {
		if mod.Path == datastar.SDKModule {
			got = mod.Version
		}
	}
	if got != datastar.SDKVersion {
		t.Fatalf("SDK %s = %q, want %s", datastar.SDKModule, got, datastar.SDKVersion)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "unsafe-inline") || !strings.Contains(csp, "script-src 'self' 'nonce-") {
		t.Fatalf("asset CSP = %q", csp)
	}
}

func TestPinnedClientDropsNon200Patches(t *testing.T) {
	body, err := os.ReadFile(filepath.Join(moduleRoot(t), "assets/js/datastar.js"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	gate := strings.Index(text, `if(E!==200){if(g!=="never"`)
	if gate < 0 {
		t.Fatal("pinned bundle no longer has the non-200 gate; re-check enhanced status codes")
	}
	kind := strings.Index(text[gate:], "text/html")
	if kind < 0 {
		t.Fatal("content-type handling is not after the status gate")
	}
	window := text[gate : gate+kind]
	if !strings.Contains(window, "return") {
		t.Fatal("non-200 responses reach content-type handling")
	}
}

func assertDocumentNonce(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	nonce := nonceFromCSP(t, rec.Header().Get("Content-Security-Policy"))
	body := rec.Body.String()
	if strings.Contains(rec.Header().Get("Content-Security-Policy"), "unsafe-eval") || strings.Contains(body, "unsafe-eval") {
		t.Fatal("document enabled unsafe-eval")
	}
	if !strings.Contains(body, `data-nonce="`+nonce+`"`) {
		t.Fatal("html data-nonce does not match the CSP nonce")
	}
	if strings.Count(body, "<script ") != strings.Count(body, ` nonce="`+nonce+`"`) {
		t.Fatal("a document script is missing the CSP nonce")
	}
	if strings.Contains(body, `nonce=""`) {
		t.Fatal("empty nonce attribute")
	}
}

func nonceFromCSP(t *testing.T, csp string) string {
	t.Helper()
	const marker = "'nonce-"
	i := strings.Index(csp, marker)
	if i < 0 {
		t.Fatalf("CSP has no nonce: %s", csp)
	}
	rest := csp[i+len(marker):]
	end := strings.Index(rest, "'")
	if end < 0 || end == 0 {
		t.Fatalf("CSP nonce is malformed: %s", csp)
	}
	return rest[:end]
}
