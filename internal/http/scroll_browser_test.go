package http

import (
	"bytes"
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

// Verify the discovery alternative itself: exact documented CSS and HTML,
// with native scrolling rather than another signal/listener extension.
func TestDatastarScrollCSSBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the scroll CSS regression")
	}
	doc, err := os.ReadFile(filepath.Join(moduleRoot(t), "docs/extensions.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(doc), "## Scroll-driven appearance — prefer CSS")
	if !ok {
		t.Fatal("missing documented scroll CSS recipe")
	}
	fence := func(language string) string {
		t.Helper()
		_, content, ok := strings.Cut(section, "```"+language+"\n")
		if !ok {
			t.Fatalf("missing scroll %s example", language)
		}
		content, _, ok = strings.Cut(content, "\n```")
		if !ok {
			t.Fatalf("unterminated scroll %s example", language)
		}
		return content
	}
	recipe, css := fence("html"), fence("css")
	recipeJSON, err := json.Marshal(recipe)
	if err != nil {
		t.Fatal(err)
	}
	baselineCSS, _, ok := strings.Cut(css, "@supports")
	if !ok {
		t.Fatal("missing feature-detected scroll enhancement")
	}
	copyReader := func(name string) string {
		return strings.NewReplacer(
			`id="reader-panel"`, `id="reader-`+name+`"`,
			`id="reader-title"`, `id="reader-`+name+`-title"`,
			`aria-labelledby="reader-title"`, `aria-labelledby="reader-`+name+`-title"`,
		).Replace(recipe)
	}
	nested := strings.Replace(copyReader("outer"), "</article>", copyReader("inner")+"</article>", 1)
	inner := mustHandler(t, "http://127.0.0.1:8080")
	fixture := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/scroll-recipe.css" {
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
			style := css
			if r.URL.Query().Get("baseline") == "1" {
				style = baselineCSS
			}
			// Test-only document overflow; the recipe itself owns only its container.
			_, _ = w.Write([]byte(style + "\n.scroll-fixture-spacer { block-size: 100vh; }"))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/scroll-morph" {
			_, _ = w.Write([]byte(strings.Replace(recipe, `class="reader-panel"`, `class="reader-panel" data-revision="2"`, 1)))
			return
		}
		children := `<div class="scroll-fixture-spacer"></div>` + recipe + nested +
			`<button id="scroll-morph" data-on:click="@get('/scroll-morph')">Morph fixture</button><div class="scroll-fixture-spacer"></div>`
		var page bytes.Buffer
		if err := renderBrowserFixture(&page, r, "", children); err != nil {
			t.Errorf("render scroll CSS fixture: %v", err)
			return
		}
		styleURL := "/scroll-recipe.css"
		if r.URL.Path == "/scroll-baseline" {
			styleURL += "?baseline=1"
		}
		_, _ = w.Write(bytes.Replace(page.Bytes(), []byte("</head>"), []byte(`<link rel="stylesheet" href="`+styleURL+`"></head>`), 1))
	}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/scroll-") {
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
			t.Fatalf("scroll CSS JS failed: %s", result.Exception)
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
				top: document.getElementById('reader-panel')?.scrollTop,
				focus: document.activeElement?.id,
				style: document.querySelector('.reader-progress') && getComputedStyle(document.querySelector('.reader-progress')).transform,
				csp: window.__scrollCSP})`, &state)
			t.Fatalf("%v; scroll CSS state: %s", err, state)
		}
	}

	press := func(key, code string, vk int) {
		t.Helper()
		if err := pressFocus(ctx, browser, session, "reader-panel"); err != nil {
			t.Fatal(err)
		}
		if err := pressKey(ctx, browser, session, key, code, vk, ""); err != nil {
			t.Fatal(err)
		}
	}
	home := func() {
		t.Helper()
		// Isolate native Home from any in-flight End animation. An instant
		// midpoint cancels that motion and establishes a checked start state.
		run(`(() => { const panel = window.__reader('reader-panel'); panel.scrollTo({top: (panel.scrollHeight - panel.clientHeight) / 2, behavior: 'instant'}); })()`)
		wait(`Math.abs(window.__ratio('reader-panel') - 0.5) < 0.03 && (!window.__timelines || Math.abs(window.__progress('reader-panel') - 0.5) < 0.03)`)
		press("Home", "Home", 36)
	}
	helpers := func() {
		t.Helper()
		run(`window.__timelines = CSS.supports('scroll-timeline', '--reader-scroll block') && CSS.supports('animation-timeline', '--reader-scroll');
            window.__reader = id => document.getElementById(id);
            window.__progress = id => new DOMMatrixReadOnly(getComputedStyle(window.__reader(id).querySelector('.reader-progress')).transform).a;
            window.__ratio = id => { const el = window.__reader(id); return el.scrollTop / (el.scrollHeight - el.clientHeight); };
            window.__sticky = id => { const el = window.__reader(id); return Math.abs(el.querySelector('.reader-header').getBoundingClientRect().top - el.getBoundingClientRect().top - el.clientTop) < 1.1; };
            window.__frames = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));`)
	}
	load := func(path string, scripts bool) {
		t.Helper()
		call("Page.navigate", map[string]any{"url": srv.URL + path})
		condition := fmt.Sprintf(`location.pathname === %q && document.getElementById('reader-panel') && getComputedStyle(document.querySelector('.reader-header')).position === 'sticky'`, path)
		if scripts {
			condition += ` && document.getElementById('csp-probe')?.textContent === '1'`
		}
		wait(condition)
		call("Page.bringToFront", map[string]any{})
		helpers()
	}
	motion := func(value string) {
		t.Helper()
		call("Emulation.setEmulatedMedia", map[string]any{"features": []map[string]string{{"name": "prefers-reduced-motion", "value": value}}})
	}
	call("Page.enable", map[string]any{})
	call("Emulation.setFocusEmulationEnabled", map[string]any{"enabled": true})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
        window.__scrollCSP = []; window.__scrollPatches = 0;
        document.addEventListener('securitypolicyviolation', e => window.__scrollCSP.push(e.violatedDirective + ' ' + e.blockedURI));
        document.addEventListener('datastar-signal-patch', () => window.__scrollPatches++);`})
	motion("no-preference")
	load("/scroll-recipe", true)
	var timelines bool
	if err := browser.evalInto(ctx, session, `window.__timelines`, &timelines); err != nil {
		t.Fatal(err)
	}
	if !timelines {
		t.Log("Named CSS scroll timelines unavailable; enhanced progress coverage unavailable, checking static baseline")
	}
	run(`window.__scrollPatches = 0;
        window.__beforeScroll = JSON.stringify([location.href, history.length, {...localStorage}, {...sessionStorage}]);
        window.__reader('reader-panel').scrollIntoView({block:'center'});`)
	assert(`window.__reader('reader-panel').scrollHeight > window.__reader('reader-panel').clientHeight && window.__reader('reader-panel').scrollTop === 0 && window.__sticky('reader-panel')`)
	wait(`!window.__timelines || window.__progress('reader-panel') < 0.01`)
	run(`window.__reader('reader-panel').scrollTop = window.__reader('reader-panel').scrollHeight`)
	wait(`window.__ratio('reader-panel') > 0.99 && (!window.__timelines || window.__progress('reader-panel') > 0.99)`)
	assert(`window.__sticky('reader-panel')`)
	run(`window.__reader('reader-panel').scrollTop = (window.__reader('reader-panel').scrollHeight - window.__reader('reader-panel').clientHeight) / 2`)
	wait(`Math.abs(window.__ratio('reader-panel') - 0.5) < 0.03 && (!window.__timelines || Math.abs(window.__progress('reader-panel') - 0.5) < 0.03)`)
	run(`(async () => { window.scrollBy(0, 100); await window.__frames(); })()`)
	assert(`Math.abs(window.__ratio('reader-panel') - 0.5) < 0.03 && (!window.__timelines || Math.abs(window.__progress('reader-panel') - 0.5) < 0.03)`)

	// Native keyboard scrolling, including a return to top, needs no handler.
	press("End", "End", 35)
	wait(`window.__ratio('reader-panel') > 0.99 && (!window.__timelines || window.__progress('reader-panel') > 0.99)`)
	home()
	wait(`window.__reader('reader-panel').scrollTop === 0 && (!window.__timelines || window.__progress('reader-panel') < 0.01)`)
	assert(`document.activeElement.id === 'reader-panel' && window.__sticky('reader-panel')`)

	// Two nested owners use the same CSS name but their own nearest timeline.
	run(`const outer = window.__reader('reader-outer'), inner = window.__reader('reader-inner');
        outer.scrollTop = (outer.scrollHeight - outer.clientHeight) / 2;
        inner.scrollTop = inner.scrollHeight;`)
	wait(`Math.abs(window.__ratio('reader-outer') - 0.5) < 0.03 && window.__ratio('reader-inner') > 0.99 && (!window.__timelines || (Math.abs(window.__progress('reader-outer') - 0.5) < 0.03 && window.__progress('reader-inner') > 0.99))`)
	assert(`window.__reader('reader-panel').scrollTop === 0 && window.__sticky('reader-outer')`)
	run(`window.__reader('reader-inner').scrollTop = 0`)
	wait(`window.__reader('reader-inner').scrollTop === 0 && Math.abs(window.__ratio('reader-outer') - 0.5) < 0.03 && (!window.__timelines || (window.__progress('reader-inner') < 0.01 && Math.abs(window.__progress('reader-outer') - 0.5) < 0.03))`)
	run(`window.__reader('reader-outer').scrollTop = 0`)
	wait(`!window.__timelines || window.__progress('reader-outer') < 0.01`)

	// CSS recomputes from the actual retained position after a real Core morph.
	run(`window.__samePanel = window.__reader('reader-panel');
        window.__samePanel.scrollTop = (window.__samePanel.scrollHeight - window.__samePanel.clientHeight) / 2;
        document.getElementById('scroll-morph').click()`)
	wait(`window.__reader('reader-panel')?.dataset.revision === '2'`)
	wait(`!window.__timelines || Math.abs(window.__progress('reader-panel') - window.__ratio('reader-panel')) < 0.03`)
	assert(`window.__reader('reader-panel') === window.__samePanel && window.__sticky('reader-panel')`)
	run(`window.__oldProgress = window.__samePanel.querySelector('.reader-progress'); window.__samePanel.remove()`)
	run(`(async () => { window.scrollBy(0, 100); await window.__frames(); })()`)
	assert(`!window.__oldProgress.isConnected && window.__oldProgress.getAnimations().length === 0 && window.__scrollPatches === 0`)
	run(`document.body.insertAdjacentHTML('beforeend', ` + string(recipeJSON) + `)`)
	wait(`window.__reader('reader-panel').scrollTop === 0 && (!window.__timelines || window.__progress('reader-panel') < 0.01)`)
	assert(`window.__scrollPatches === 0 && window.__beforeScroll === JSON.stringify([location.href, history.length, {...localStorage}, {...sessionStorage}]) && window.__scrollCSP.length === 0 && !document.documentElement.hasAttribute('data-nonce')`)

	motion("reduce")
	wait(`matchMedia('(prefers-reduced-motion: reduce)').matches && getComputedStyle(document.querySelector('#reader-panel .reader-progress')).visibility === 'hidden' && getComputedStyle(document.querySelector('#reader-panel .reader-progress')).animationName === 'none'`)
	press("End", "End", 35)
	wait(`window.__ratio('reader-panel') > 0.99`)
	assert(`window.__sticky('reader-panel') && window.__progress('reader-panel') === 0`)
	motion("no-preference")

	// Force the stylesheet's baseline rules to model an inactive @supports
	// block without pretending to have tested another browser engine.
	load("/scroll-baseline", true)
	press("End", "End", 35)
	wait(`window.__ratio('reader-panel') > 0.99`)
	assert(`window.__sticky('reader-panel') && getComputedStyle(document.querySelector('#reader-panel .reader-progress')).visibility === 'hidden' && getComputedStyle(document.querySelector('#reader-panel .reader-progress')).animationName === 'none' && window.__scrollCSP.length === 0`)

	call("Emulation.setScriptExecutionDisabled", map[string]any{"value": true})
	load("/scroll-nojs", false)
	assert(`document.getElementById('csp-probe').textContent !== '1'`)
	press("End", "End", 35)
	wait(`window.__ratio('reader-panel') > 0.99 && (!window.__timelines || window.__progress('reader-panel') > 0.99)`)
	assert(`window.__sticky('reader-panel')`)
	home()
	wait(`window.__reader('reader-panel').scrollTop === 0 && (!window.__timelines || window.__progress('reader-panel') < 0.01)`)
}
