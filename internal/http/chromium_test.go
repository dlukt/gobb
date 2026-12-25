package http

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/dlukt/gobb/internal/views/layouts"
)

func findChrome(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("CHROME"); p != "" {
		return p
	}
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".cache/ms-playwright/chromium-*/chrome-linux/chrome"))
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1]
}

func waitDevtools(ctx context.Context, stderr io.Reader) (string, error) {
	sc := bufio.NewScanner(stderr)
	ch := make(chan string, 1)
	go func() {
		for sc.Scan() {
			line := sc.Text()
			if i := strings.Index(line, "ws://"); i >= 0 {
				ch <- strings.TrimSpace(line[i:])
				return
			}
		}
		ch <- ""
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case url := <-ch:
		if url == "" {
			return "", fmt.Errorf("chrome did not print a DevTools URL")
		}
		return url, nil
	}
}

type cdpConn struct {
	conn net.Conn
	r    *bufio.Reader
	next int
}

type cdpProtocolError struct {
	method  string
	message string
}

func (err *cdpProtocolError) Error() string {
	return err.method + ": " + err.message
}

func dialCDP(ctx context.Context, wsURL string) (*cdpConn, error) {
	rest := strings.TrimPrefix(wsURL, "ws://")
	host, path, ok := strings.Cut(rest, "/")
	if !ok {
		return nil, fmt.Errorf("bad devtools url %s", wsURL)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString([]byte("browser-test-cdp"))
	req := fmt.Sprintf("GET /%s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, host, key)
	if _, err := io.WriteString(conn, req); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, err
	}
	if !strings.Contains(status, "101") {
		conn.Close()
		return nil, fmt.Errorf("devtools handshake: %s", strings.TrimSpace(status))
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, err
		}
		if line == "\r\n" {
			break
		}
	}
	return &cdpConn{conn: conn, r: br, next: 1}, nil
}

func (c *cdpConn) Close() error { return c.conn.Close() }

func (c *cdpConn) call(ctx context.Context, method string, params any, out any) error {
	return c.callSession(ctx, "", method, params, out)
}

func (c *cdpConn) callSession(ctx context.Context, sessionID, method string, params any, out any) error {
	id := c.next
	c.next++
	msg := map[string]any{"id": id, "method": method, "params": params}
	if sessionID != "" {
		msg["sessionId"] = sessionID
	}
	if err := c.writeJSON(msg); err != nil {
		return err
	}
	for {
		var env struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := c.readJSON(ctx, &env); err != nil {
			return err
		}
		if env.ID != id {
			continue
		}
		if env.Error != nil {
			return &cdpProtocolError{method: method, message: env.Error.Message}
		}
		if out != nil && len(env.Result) > 0 {
			return json.Unmarshal(env.Result, out)
		}
		return nil
	}
}

func (c *cdpConn) waitExpr(ctx context.Context, sessionID, expression string) error {
	deadline := time.Now().Add(8 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	// The new URL can be visible before Chromium finishes parsing the document.
	condition := "document.readyState !== 'loading' && Boolean((\n" + expression + "\n))"
	for {
		var ready bool
		err := c.evalInto(ctx, sessionID, condition, &ready)
		var protocolErr *cdpProtocolError
		// Chromium can replace the execution context during the evaluation.
		if err != nil && (!errors.As(err, &protocolErr) || protocolErr.message != "Inspected target navigated or closed") {
			return err
		}
		if ready {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for %s", expression)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (c *cdpConn) eval(ctx context.Context, sessionID, expression string) error {
	return c.evalInto(ctx, sessionID, expression, nil)
}

func (c *cdpConn) evalInto(ctx context.Context, sessionID, expression string, out any) error {
	var result struct {
		Result struct {
			Value       json.RawMessage `json:"value"`
			Type        string          `json:"type"`
			Description string          `json:"description"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := c.callSession(ctx, sessionID, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
	}, &result); err != nil {
		return err
	}
	if result.ExceptionDetails != nil {
		description := result.Result.Description
		if description == "" {
			description = result.ExceptionDetails.Text
		}
		return fmt.Errorf("evaluating %q: %s", expression, description)
	}
	if out == nil {
		return nil
	}
	if len(result.Result.Value) == 0 {
		return fmt.Errorf("evaluating %q: no JSON value for JavaScript type %q", expression, result.Result.Type)
	}
	return json.Unmarshal(result.Result.Value, out)
}

func (c *cdpConn) writeJSON(v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	mask := []byte{1, 2, 3, 4}
	frame := []byte{0x81}
	n := len(body)
	switch {
	case n < 126:
		frame = append(frame, byte(0x80|n))
	case n < 65536:
		frame = append(frame, 0x80|126, byte(n>>8), byte(n))
	default:
		return fmt.Errorf("cdp message too long")
	}
	frame = append(frame, mask...)
	for i, b := range body {
		frame = append(frame, b^mask[i%4])
	}
	_, err = c.conn.Write(frame)
	return err
}

func (c *cdpConn) readJSON(ctx context.Context, out any) error {
	_ = c.conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetReadDeadline(dl)
	}
	for {
		hdr := make([]byte, 2)
		if _, err := io.ReadFull(c.r, hdr); err != nil {
			return err
		}
		opcode := hdr[0] & 0x0f
		length := int(hdr[1] & 0x7f)
		switch length {
		case 126:
			ext := make([]byte, 2)
			if _, err := io.ReadFull(c.r, ext); err != nil {
				return err
			}
			length = int(binary.BigEndian.Uint16(ext))
		case 127:
			return fmt.Errorf("cdp frame too long")
		}
		payload := make([]byte, length)
		if _, err := io.ReadFull(c.r, payload); err != nil {
			return err
		}
		if opcode == 0x8 {
			return io.EOF
		}
		if opcode == 0x9 {
			pong := []byte{0x8a, 0}
			_, _ = c.conn.Write(pong)
			continue
		}
		if opcode != 0x1 {
			continue
		}
		return json.Unmarshal(payload, out)
	}
}

func pressFocus(ctx context.Context, browser *cdpConn, session, id string) error {
	return browser.eval(ctx, session, fmt.Sprintf("document.getElementById(%q).focus()", id))
}

func pressKey(ctx context.Context, browser *cdpConn, session, key, code string, vk int, text string) error {
	for _, typ := range []string{"keyDown", "keyUp"} {
		params := map[string]any{
			"type":                  typ,
			"key":                   key,
			"code":                  code,
			"windowsVirtualKeyCode": vk,
			"nativeVirtualKeyCode":  vk,
		}
		if text != "" && typ == "keyDown" {
			params["text"] = text
		}
		if err := browser.callSession(ctx, session, "Input.dispatchKeyEvent", params, nil); err != nil {
			return err
		}
	}
	return nil
}

// browserHome serves a fixture document at / and the real handler elsewhere.
func browserHome(t *testing.T, extension string) http.Handler {
	t.Helper()
	app := mustHandler(t, "http://127.0.0.1:8080")
	fixture := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if err := renderBrowserFixture(w, r, extension, ""); err != nil {
			t.Errorf("render browser fixture: %v", err)
		}
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			fixture.ServeHTTP(w, r)
			return
		}
		app.ServeHTTP(w, r)
	})
}

// Fixture markup and extension names are supplied by the tests.
func renderBrowserFixture(w io.Writer, r *http.Request, extension, body string) error {
	body += `<span id="csp-probe" hidden data-signals:cspprobe="0" data-text="$cspprobe" data-init="$cspprobe = 1"></span>`
	if extension != "" {
		body += fmt.Sprintf(`<script type="module" nonce="%s" src="/assets/js/extensions/%s.js"></script>`,
			templ.GetNonce(r.Context()), extension)
	}
	ctx := templ.WithChildren(r.Context(), templ.Raw(body))
	canonical := "http://127.0.0.1:8080" + r.URL.RequestURI()
	return layouts.Base(layouts.Page{
		Title:      "Browser fixture",
		Canonical:  canonical,
		SiteName:   "gobb",
		ActivePath: r.URL.Path,
	}).Render(ctx, w)
}
