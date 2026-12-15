package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Test both documented approaches under the real base layout and CSP.
// Actual clipboard permissions and controlled pending writes cover distinct cases.
func TestDatastarClipboardBrowser(t *testing.T) {
	t.Run("Core", func(t *testing.T) {
		testClipboardBrowser(t, "## Copying public text — use the Clipboard API",
			"Copy failed. Select the URL and copy it manually.", false)
	})
	t.Run("Extension", func(t *testing.T) {
		testClipboardBrowser(t, "## `data-dsx-clipboard` — copy explicit public text",
			"Copy failed. Select the text and copy it manually.", true)
	})
}

func testClipboardBrowser(t *testing.T, heading, failure string, extension bool) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the clipboard regression")
	}
	doc, err := os.ReadFile(filepath.Join(moduleRoot(t), "docs/extensions.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), heading)
	if !ok {
		t.Fatal("missing documented clipboard recipe")
	}
	_, fenced, ok := strings.Cut(section, "```html\n")
	if !ok {
		t.Fatal("missing clipboard HTML example")
	}
	recipe, _, ok := strings.Cut(fenced, "\n```")
	if !ok {
		t.Fatal("unterminated clipboard HTML example")
	}
	inner := mustHandler(t, "http://127.0.0.1:8080")
	fixture := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/clipboard-morph" {
			_, _ = w.Write([]byte(strings.ReplaceAll(recipe, "https://example.com/docs/", "https://example.com/docs/next/")))
			return
		}
		children := recipe + `<button id="fixture-morph" data-on:click="@get('/clipboard-morph')">Morph copy source</button>`
		if err := renderBrowserFixture(w, r, "clipboard", children); err != nil {
			t.Errorf("render clipboard fixture: %v", err)
		}
	}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/clipboard-") {
			fixture.ServeHTTP(w, r)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-sandbox",
		"--remote-debugging-port=0", "--remote-allow-origins=*",
		"--user-data-dir="+t.TempDir(), "about:blank",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var browser *cdpConn
	defer func() {
		if browser != nil {
			closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer closeCancel()
			_ = browser.call(closeCtx, "Browser.close", map[string]any{}, nil)
			browser.Close()
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}()
	wsURL, err := waitDevtools(ctx, stderr)
	if err != nil {
		t.Fatal(err)
	}
	browser, err = dialCDP(ctx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		t.Fatal(err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.call(ctx, "Target.attachToTarget",
		map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
		t.Fatal(err)
	}
	session := attached.SessionID
	call := func(method string, params map[string]any) {
		t.Helper()
		if err := browser.callSession(ctx, session, method, params, nil); err != nil {
			t.Fatal(err)
		}
	}
	run := func(expression string) {
		t.Helper()
		var result struct {
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		if err := browser.callSession(ctx, session, "Runtime.evaluate", map[string]any{
			"expression": expression, "awaitPromise": true,
		}, &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Exception) != 0 {
			t.Fatalf("clipboard JS failed: %s", result.Exception)
		}
	}
	assert := func(expression string) {
		t.Helper()
		message, _ := json.Marshal(expression)
		run(`if (!(` + expression + `)) throw new Error(` + string(message) + `)`)
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expression); err != nil {
			var state string
			_ = browser.evalInto(ctx, session, `JSON.stringify({url: location.href,
				status: document.getElementById('copy-share-status')?.textContent,
				pending: document.getElementById('copy-share-button')?.getAttribute('aria-disabled'),
				csp: window.__clipboardCSP})`, &state)
			t.Fatalf("%v; clipboard state: %s", err, state)
		}
	}
	loadCount := 0
	load := func() {
		t.Helper()
		loadCount++
		path := fmt.Sprintf("/clipboard-recipe?fixture=%d", loadCount)
		call("Page.navigate", map[string]any{"url": srv.URL + path})
		wait(fmt.Sprintf(`location.pathname + location.search === %q && document.getElementById('csp-probe')?.textContent === '1' && document.getElementById('copy-share-button')?.hidden === false`, path))
		call("Page.bringToFront", map[string]any{})
	}
	pressButton := func(id, key, code string, vk int, text string) {
		t.Helper()
		if err := pressFocus(ctx, browser, session, id); err != nil {
			t.Fatal(err)
		}
		if err := pressKey(ctx, browser, session, key, code, vk, text); err != nil {
			t.Fatal(err)
		}
	}
	press := func(key, code string, vk int, text string) {
		t.Helper()
		pressButton("copy-share-button", key, code, vk, text)
	}
	checkCSP := func() {
		t.Helper()
		assert(`!document.documentElement.hasAttribute('data-nonce') && window.__clipboardCSP.length === 0`)
	}
	call("Page.enable", map[string]any{})
	call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
		window.__clipboardCSP = [];
		document.addEventListener('securitypolicyviolation', e =>
			window.__clipboardCSP.push(e.violatedDirective + ' ' + e.blockedURI));`})

	// The actual browser API must write the expected explicit text. Reading
	// that known test value is verification only, never part of the recipe.
	if err := browser.call(ctx, "Browser.grantPermissions", map[string]any{
		"origin": srv.URL, "permissions": []string{"clipboardReadWrite", "clipboardSanitizedWrite"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	load()
	assert(`isSecureContext && document.getElementById('copy-share-status').getAttribute('role') === 'status' && document.getElementById('copy-share-status').getAttribute('aria-live') === 'polite'`)
	run(`document.getElementById('copy-share-button').click()`)
	assert(`document.getElementById('copy-share-status').textContent === ''`)
	press("Enter", "Enter", 13, "\r")
	wait(`document.getElementById('copy-share-status').textContent === 'Copied.' && !document.getElementById('copy-share-button').hasAttribute('aria-disabled')`)
	assert(`document.activeElement.id === 'copy-share-button'`)
	run(`(async () => { if (await navigator.clipboard.readText() !== 'https://example.com/docs/') throw new Error('clipboard text differs from explicit public source'); })()`)
	checkCSP()
	if extension {
		wait(`document.getElementById('copy-example-button').hidden === false`)
		assert(`document.getElementById('copy-example-status').textContent === ''`)
		pressButton("copy-example-button", " ", "Space", 32, " ")
		wait(`document.getElementById('copy-example-status').textContent === 'Copied.'`)
		run(`(async () => {
			const text = await navigator.clipboard.readText();
			if (text !== 'fmt.Println("hello")\nfmt.Println("world")') throw new Error('clipboard lost multiline text');
		})()`)
		run(`document.getElementById('public-share-url').type = 'password'`)
		press("Enter", "Enter", 13, "\r")
		wait(`document.getElementById('copy-share-status').textContent === ` + fmt.Sprintf("%q", failure))
		run(`(async () => {
			if (await navigator.clipboard.readText() !== document.getElementById('public-example').value)
				throw new Error('the password field overwrote the clipboard');
		})()`)
		checkCSP()
		load()
	}

	// Denial is a real browser permission override, not a rejected API mock.
	for _, unsanitized := range []bool{false, true} {
		if err := browser.call(ctx, "Browser.setPermission", map[string]any{
			"origin": srv.URL, "setting": "denied",
			"permission": map[string]any{"name": "clipboard-write", "allowWithoutSanitization": unsanitized},
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	press(" ", "Space", 32, " ")
	wait(`document.getElementById('copy-share-status').textContent === ` + fmt.Sprintf("%q", failure) + ` && !document.getElementById('copy-share-button').hasAttribute('aria-disabled')`)
	checkCSP()

	// Unavailable APIs and insecure contexts use the same manual-copy status.
	load()
	run(`Object.defineProperty(navigator, 'clipboard', {configurable: true, value: undefined})`)
	press("Enter", "Enter", 13, "\r")
	wait(`document.getElementById('copy-share-status').textContent.startsWith('Copy failed.')`)
	checkCSP()
	load()
	run(`Object.defineProperty(window, 'isSecureContext', {configurable: true, value: false})`)
	press("Enter", "Enter", 13, "\r")
	wait(`document.getElementById('copy-share-status').textContent.startsWith('Copy failed.')`)
	checkCSP()

	// Controlled promises isolate pending feedback and stale completion;
	// they do not stand in for the real success/denial checks above.
	installPendingWrite := func() {
		t.Helper()
		load()
		run(`window.__copyCalls = 0;
			navigator.clipboard.writeText = () => {
				window.__copyCalls++;
				return new Promise(resolve => { window.__finishCopy = resolve; });
			};`)
		press("Enter", "Enter", 13, "\r")
		assert(`document.getElementById('copy-share-status').textContent === 'Copying...' && document.getElementById('copy-share-button').getAttribute('aria-disabled') === 'true' && document.activeElement.id === 'copy-share-button'`)
		press(" ", "Space", 32, " ")
		assert(`window.__copyCalls === 1`)
	}
	installPendingWrite()
	run(`window.__oldOwner = document.getElementById('copy-share-url');
		window.__oldStatus = document.getElementById('copy-share-status');
		const replacement = window.__oldOwner.cloneNode(true);
		replacement.querySelector('#copy-share-status').textContent = '';
		replacement.querySelector('button').removeAttribute('aria-disabled');
		window.__oldOwner.replaceWith(replacement);
		window.__finishCopy();`)
	wait(`!window.__oldOwner.querySelector('button').hasAttribute('aria-disabled')`)
	assert(`window.__oldStatus.textContent === 'Copying...' && document.getElementById('copy-share-status').textContent === ''`)
	checkCSP()

	installPendingWrite()
	run(`window.__sameButton = document.getElementById('copy-share-button');
		document.getElementById('fixture-morph').click()`)
	wait(`document.getElementById('public-share-url').value === 'https://example.com/docs/next/'`)
	assert(`document.getElementById('copy-share-button') === window.__sameButton`)
	run(`(async () => { window.__finishCopy(); await Promise.resolve(); await Promise.resolve(); })()`)
	assert(`document.getElementById('copy-share-status').textContent === '' && !document.getElementById('copy-share-button').hasAttribute('aria-disabled')`)
	checkCSP()
	if extension {
		assert(`!window.__sameButton.hidden`)
		installPendingWrite()
		run(`document.getElementById('copy-share-button').removeAttribute('data-dsx-clipboard')`)
		wait(`document.getElementById('copy-share-button').hidden && !document.getElementById('copy-share-button').hasAttribute('aria-disabled')`)
		run(`(async () => { window.__finishCopy(); await Promise.resolve(); })()`)
		assert(`document.getElementById('copy-share-status').textContent === ''`)
		run(`document.getElementById('copy-share-button').setAttribute('data-dsx-clipboard', 'public-share-url -> copy-share-status')`)
		wait(`!document.getElementById('copy-share-button').hidden`)
		press("Enter", "Enter", 13, "\r")
		assert(`window.__copyCalls === 2`)
		run(`window.__finishCopy()`)
		wait(`document.getElementById('copy-share-status').textContent === 'Copied.'`)
		checkCSP()
	}

	// No-JS clients retain a visible, focusable, selectable readonly value;
	// the optional copy button stays hidden rather than becoming a dead UI.
	call("Emulation.setScriptExecutionDisabled", map[string]any{"value": true})
	call("Page.navigate", map[string]any{"url": srv.URL + "/clipboard-nojs"})
	wait(`location.pathname === '/clipboard-nojs' && document.getElementById('public-share-url') !== null`)
	assert(`document.getElementById('copy-share-button').hidden && document.getElementById('csp-probe').textContent !== '1'`)
	run(`const source = document.getElementById('public-share-url'); source.focus(); source.select()`)
	assert(`document.activeElement.id === 'public-share-url' && document.activeElement.readOnly && document.activeElement.value === 'https://example.com/docs/' && document.activeElement.selectionStart === 0 && document.activeElement.selectionEnd === document.activeElement.value.length`)
	if extension {
		assert(`document.getElementById('copy-example-button').hidden`)
		run(`const example = document.getElementById('public-example'); example.focus(); example.select()`)
		assert(`document.activeElement.id === 'public-example' && document.activeElement.readOnly && document.activeElement.selectionStart === 0 && document.activeElement.selectionEnd === document.activeElement.value.length`)
	}
}
