//go:build e2e

package e2e

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/datastar"
)

func TestProductionBinary(t *testing.T) {
	bin := filepath.Join(moduleRoot(t), "bin", "server")
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("missing %s (run make build): %v", bin, err)
	}

	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"ADDR=127.0.0.1:0",
		"BASE_URL=https://example.com",
		"DATA_DIR="+dataDir,
	)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	addr := waitForListen(t, stdout, stderr)
	client := &http.Client{Timeout: 5 * time.Second}
	base := "http://" + addr

	health, err := client.Get(base + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer health.Body.Close()
	if health.StatusCode != http.StatusOK {
		t.Fatalf("healthz status = %d", health.StatusCode)
	}
	healthBody, err := io.ReadAll(health.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(healthBody) != "ok\n" {
		t.Fatalf("healthz body = %q", healthBody)
	}

	home, err := client.Get(base + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer home.Body.Close()
	homeBody, err := io.ReadAll(home.Body)
	if err != nil {
		t.Fatal(err)
	}
	html := string(homeBody)
	if home.StatusCode != http.StatusOK {
		t.Fatalf("home status=%d body=%s", home.StatusCode, html)
	}
	requireContains(t, html, "<h1>gobb</h1>", "Board index", "Community", "General Discussion", "Welcome to the forum!",
		`action="/search"`, "Board statistics", "1 topic", "1 post")
	guest := newSession(t, base)
	welcomeID := firstMatchInt(t, html, `href="/t/(\d+)-welcome-to-the-forum"`)
	welcomePath := fmt.Sprintf("/t/%d-welcome-to-the-forum", welcomeID)
	welcome := guest.get(welcomePath).requireStatus(t, http.StatusOK)
	requireContains(t, welcome.text(), "Welcome to the forum!", "Reply here to introduce yourself", "Board.Team", "Pinned")
	postID := firstMatchInt(t, html, `href="/p/(\d+)"`)
	permalink := guest.get(fmt.Sprintf("/p/%d", postID)).requireStatus(t, http.StatusFound)
	if want := fmt.Sprintf("%s#post-%d", welcomePath, postID); permalink.location != want {
		t.Fatalf("welcome post permalink = %q, want %q", permalink.location, want)
	}
	results := guest.get("/search?q=introduce").requireStatus(t, http.StatusOK)
	requireContains(t, results.text(), "Welcome to the forum!")
	if !strings.Contains(html, `href="https://example.com/"`) {
		t.Fatal("binary did not emit the configured canonical URL")
	}
	if strings.Contains(strings.ToLower(html), "unpkg.com") || strings.Contains(html, "jsdelivr") {
		t.Fatalf("binary HTML references a CDN: %s", html)
	}
	csp := home.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self' 'nonce-") ||
		strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "unsafe-inline") {
		t.Fatalf("binary must serve Core under strict nonce CSP: %q", csp)
	}

	for _, path := range []string{
		"/assets/css/tokens.css",
		"/assets/css/app.css",
		"/assets/css/ui.css",
		"/assets/js/datastar.js",
	} {
		res, err := client.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusOK || len(body) == 0 {
			t.Fatalf("%s status=%d len=%d", path, res.StatusCode, len(body))
		}
		if !strings.Contains(html, path) {
			t.Fatalf("home HTML does not reference %s", path)
		}
		if path == "/assets/js/datastar.js" {
			sum := sha256.Sum256(body)
			if got := hex.EncodeToString(sum[:]); got != datastar.ClientBundleSHA256 {
				t.Fatalf("binary Core checksum = %s, want pinned %s", got, datastar.ClientBundleSHA256)
			}
		}
	}
	const marker = `src="/assets/js/shadcn-templ-`
	start := strings.Index(html, marker)
	if start < 0 {
		t.Fatal("binary HTML does not reference the behavior script")
	}
	rest := html[start+len(`src="`):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		t.Fatal("malformed behavior script src")
	}
	script, err := client.Get(base + rest[:end])
	if err != nil {
		t.Fatal(err)
	}
	scriptBody, err := io.ReadAll(script.Body)
	script.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if script.StatusCode != http.StatusOK || len(scriptBody) == 0 {
		t.Fatalf("behavior script status=%d len=%d", script.StatusCode, len(scriptBody))
	}

	missing, err := client.Get(base + "/missing")
	if err != nil {
		t.Fatal(err)
	}
	defer missing.Body.Close()
	missingBody, err := io.ReadAll(missing.Body)
	if err != nil {
		t.Fatal(err)
	}
	if missing.StatusCode != http.StatusNotFound || !strings.Contains(string(missingBody), "Page not found") {
		t.Fatalf("missing status=%d body=%s", missing.StatusCode, missingBody)
	}
}

func TestCreateAdminCommand(t *testing.T) {
	bin := filepath.Join(moduleRoot(t), "bin", "server")
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("missing %s (run make build): %v", bin, err)
	}
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	run := func(email string, extraEnv ...string) (string, error) {
		cmd := exec.Command(bin, "create-admin",
			"--username=e2eadmin",
			"--email="+email,
			"--password=E2ePassword123!",
		)
		cmd.Env = append(os.Environ(), append(extraEnv,
			"DATA_DIR="+dataDir,
			"BASE_URL=https://example.com",
			"LOG_LEVEL=error",
		)...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	output, err := run("e2e@example.com")
	if err != nil {
		t.Fatalf("create-admin failed: %v\n%s", err, output)
	}
	if !strings.Contains(output, `created administrator "e2eadmin" <e2e@example.com>`) {
		t.Fatalf("create-admin output = %q", output)
	}
	if strings.Contains(output, "E2ePassword123!") {
		t.Fatal("create-admin output leaked password")
	}
	duplicateOutput, err := run("e2e@example.com")
	if err == nil {
		t.Fatal("duplicate create-admin succeeded")
	}
	if !strings.Contains(duplicateOutput, "already registered") {
		t.Fatalf("duplicate create-admin output = %q", duplicateOutput)
	}
}

func waitForListen(t *testing.T, stdout io.Reader, stderr io.Reader) string {
	t.Helper()
	errCh := make(chan string, 1)
	go func() {
		b, _ := io.ReadAll(stderr)
		errCh <- string(b)
	}()
	type result struct {
		addr string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "listening on ") {
				ch <- result{addr: strings.TrimPrefix(line, "listening on ")}
				return
			}
		}
		ch <- result{err: sc.Err()}
	}()
	select {
	case res := <-ch:
		if res.err != nil || res.addr == "" {
			select {
			case msg := <-errCh:
				t.Fatalf("server did not report a listen address: %v; stderr: %s", res.err, msg)
			case <-time.After(time.Second):
				t.Fatalf("server did not report a listen address: %v", res.err)
			}
		}
		return res.addr
	case <-time.After(10 * time.Second):
		select {
		case msg := <-errCh:
			t.Fatalf("timed out waiting for listen; stderr: %s", msg)
		default:
			t.Fatal("timed out waiting for listen")
		}
	}
	return ""
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}
