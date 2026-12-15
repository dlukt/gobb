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

	"github.com/a-h/templ"
	"github.com/dlukt/templ-datastar-starter/internal/datastar"
)

func TestDatastarResizeBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the resize regression")
	}
	doc, err := os.ReadFile(filepath.Join(moduleRoot(t), "docs/extensions.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "## `data-dsx-resize`")
	_, fenced, _ := strings.Cut(section, "```html\n")
	recipe, _, ok := strings.Cut(fenced, "\n```")
	if !ok || recipe == "" {
		t.Fatal("missing documented resize recipe")
	}
	inner := mustHandler(t, "http://127.0.0.1:8080")
	fixture := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		children := `<link rel="stylesheet" href="/resize.css">` + recipe + `
			<div data-signals="{feedbackWidth: 0, feedbackCompact: false, spareCompact: false}">
				<div id="feedback" data-dsx-resize="width=feedbackWidth;compact=feedbackCompact" data-class:expanded="$feedbackCompact"></div>
			</div>
			<button id="morph-chart" data-on:click="@get('/morph-chart')">Reconfigure chart pane</button>
			<button id="replace-chart" data-on:click="@get('/morph-chart?replace=1')">Replace chart pane</button>`
		if err := renderBrowserFixture(w, r, "resize", children); err != nil {
			t.Errorf("render resize fixture: %v", err)
		}
	}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/resize":
			fixture.ServeHTTP(w, r)
		case "/resize.css":
			w.Header().Set("Content-Type", "text/css")
			_, _ = fmt.Fprint(w, `
				#chart-pane, #feedback { box-sizing: content-box; padding: 8px; border: 2px solid; }
				#chart-pane { width: 480px; height: 100px; }
				#chart-pane.wide { width: 410px; height: 110px; }
				#chart-pane.narrow { width: 319.5px; height: 120px; }
				#chart-pane.band { width: 340px; height: 120px; }
				#chart-pane.subpixel { width: 340.25px; }
				#chart-pane.exit { width: 360px; height: 120px; }
				#feedback { width: 310px; height: 20px; }
				#feedback.expanded { width: 340px; }
			`)
		case "/morph-chart":
			patch := templ.Raw(`<div id="chart-pane" class="band" data-dsx-resize__enter.345__exit.365="width=chart.width;height=chart.height;compact=chart.compact"><div id="chart-plot"></div></div>`)
			if r.URL.Query().Has("replace") {
				patch = templ.Raw(`<section id="chart-pane" class="wide" data-dsx-resize__enter.345__exit.365="width=chart.width;height=chart.height;compact=chart.compact"><div id="chart-plot"></div></section>`)
			}
			if err := datastar.WritePatch(w, r, http.StatusOK, "chart-pane", patch); err != nil {
				t.Errorf("write resize morph: %v", err)
			}
		default:
			inner.ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	if html := get(t, fixture, "/resize").Body.String(); !strings.Contains(html, `data-text="$sampleBudget">20</output>`) {
		t.Fatal("chart must include its sample budget before JavaScript runs")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, chrome, "--headless=new", "--disable-gpu", "--no-sandbox",
		"--remote-debugging-port=0", "--remote-allow-origins=*",
		"--user-data-dir="+t.TempDir(), "about:blank")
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
			_ = browser.call(closeCtx, "Browser.close", nil, nil)
			browser.Close()
		}
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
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
	var target struct{ TargetID string }
	if err := browser.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		t.Fatal(err)
	}
	var attached struct{ SessionID string }
	if err := browser.call(ctx, "Target.attachToTarget", map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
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
		var result struct{ ExceptionDetails json.RawMessage }
		if err := browser.callSession(ctx, session, "Runtime.evaluate", map[string]any{
			"expression": expression, "awaitPromise": true,
		}, &result); err != nil {
			t.Fatal(err)
		}
		if len(result.ExceptionDetails) != 0 {
			t.Fatalf("resize test JS failed: %s", result.ExceptionDetails)
		}
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expression); err != nil {
			var state string
			_ = browser.evalInto(ctx, session, `JSON.stringify({
				width: window.signal?.('chart.width'), height: window.signal?.('chart.height'),
				compact: window.signal?.('chart.compact'), errors: window.resizeTest?.errors
			})`, &state)
			t.Fatalf("%v; resize state: %s", err, state)
		}
	}
	assert := func(expression string) {
		t.Helper()
		var passed bool
		if err := browser.evalInto(ctx, session, expression, &passed); err != nil || !passed {
			var state string
			_ = browser.evalInto(ctx, session, `JSON.stringify({
				errors: window.resizeTest?.errors, frames: window.resizeTest?.frames.size,
				observers: window.resizeTest?.observers.map(({target, disconnected}) => [target.tagName, target.id, disconnected])
			})`, &state)
			t.Fatalf("assertion failed: %s (%v); resize state: %s", expression, err, state)
		}
	}
	call("Page.enable", nil)
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
		const state = window.resizeTest = {
			errors: [], patches: [], observers: [], frames: new Map(), nextFrame: -1, viewport: innerWidth
		};
		window.addEventListener('error', event => state.errors.push(event.message));
		document.addEventListener('securitypolicyviolation', event => state.errors.push(event.violatedDirective));
		document.addEventListener('datastar-signal-patch', event => {
			if (event.detail.chart || Object.hasOwn(event.detail, 'feedbackWidth')) {
				if (state.delivering) state.errors.push('signal written during resize delivery');
				state.patches.push(event.detail);
			}
		});
		if (location.search === '?unavailable') {
			window.ResizeObserver = undefined;
		} else {
			const NativeObserver = window.ResizeObserver;
			window.ResizeObserver = class extends NativeObserver {
				constructor(callback) {
					const record = { callback };
					super(entries => {
						record.width = entries[0].contentRect.width;
						state.delivering = true;
						try { callback(entries); } finally { state.delivering = false; }
					});
					this.record = record;
				}
				observe(target) {
					if (new Error().stack.includes('/assets/js/extensions/resize.js')) {
						this.record.target = target;
						state.observers.push(this.record);
					}
					super.observe(target);
				}
				disconnect() {
					this.record.disconnected = true;
					super.disconnect();
				}
			};
		}
		const raf = window.requestAnimationFrame.bind(window);
		const cancel = window.cancelAnimationFrame.bind(window);
		window.requestAnimationFrame = callback => {
			if (!state.hold || !new Error().stack.includes('/assets/js/extensions/resize.js')) return raf(callback);
			const id = state.nextFrame--;
			state.frames.set(id, callback);
			return id;
		};
		window.cancelAnimationFrame = id => {
			if (!state.frames.delete(id)) cancel(id);
		};
		state.tick = () => new Promise(resolve => raf(() => raf(resolve)));
	`})
	navigate := func(path string) {
		t.Helper()
		call("Page.navigate", map[string]any{"url": srv.URL + path})
		wait(fmt.Sprintf(`location.pathname + location.search === %q && document.getElementById('csp-probe')?.textContent === '1'`, path))
		run(`(async () => { window.signal = (await import('/assets/js/datastar.js')).getPath; })()`)
	}
	navigate("/resize")
	wait(`signal('chart.width') === 480 && signal('chart.height') === 100 && document.getElementById('chart-budget').value === '60'`)
	wait(`document.getElementById('feedback').classList.contains('expanded') && signal('feedbackWidth') === 340`)
	run(`(async () => { for (let i = 0; i < 5; i++) await resizeTest.tick(); })()`)
	assert(`signal('feedbackCompact') === true && signal('feedbackWidth') === 340 &&
		resizeTest.patches.filter(patch => Object.hasOwn(patch, 'feedbackWidth')).length === 3 &&
		resizeTest.observers.length === 2 && resizeTest.errors.length === 0`)

	// Several native measurements before publication yield one latest-value batch.
	run(`resizeTest.patches = []; resizeTest.hold = true; document.getElementById('chart-pane').className = 'wide'`)
	wait(`resizeTest.frames.size === 1`)
	run(`document.getElementById('chart-pane').className = 'narrow'`)
	wait(`resizeTest.observers.find(record => record.target.id === 'chart-pane').width === 319.5`)
	assert(`resizeTest.frames.size === 1 && signal('chart.width') === 480`)
	run(`const [id, callback] = [...resizeTest.frames][0]; resizeTest.frames.delete(id); callback();
		resizeTest.hold = false`)
	assert(`resizeTest.patches.length === 1 && resizeTest.patches[0].chart.width === 320 &&
		resizeTest.patches[0].chart.height === 120 && resizeTest.patches[0].chart.compact === true &&
		document.getElementById('chart-budget').value === '40' && innerWidth === resizeTest.viewport`)

	run(`document.getElementById('chart-pane').className = 'band'`)
	wait(`signal('chart.width') === 340 && signal('chart.compact') === true`)
	run(`resizeTest.patches = []; document.getElementById('chart-pane').classList.add('subpixel')`)
	wait(`resizeTest.observers.find(record => record.target.id === 'chart-pane').width === 340.25`)
	run(`resizeTest.tick()`)
	assert(`resizeTest.patches.length === 0`)
	run(`document.getElementById('chart-pane').className = 'exit'`)
	wait(`signal('chart.width') === 360 && signal('chart.compact') === false`)
	run(`document.getElementById('chart-pane').className = 'band'`)
	wait(`signal('chart.width') === 340 && signal('chart.compact') === false`)

	// A server morph replaces the attribute's modifier spelling on the same node.
	run(`resizeTest.owner = document.getElementById('chart-pane');
		resizeTest.hold = true; resizeTest.owner.className = 'wide'`)
	wait(`resizeTest.frames.size === 1`)
	run(`resizeTest.oldFrame = [...resizeTest.frames.values()][0]; resizeTest.hold = false;
		document.getElementById('morph-chart').click()`)
	wait(`resizeTest.owner.hasAttribute('data-dsx-resize__enter.345__exit.365') && signal('chart.compact') === true`)
	assert(`document.getElementById('chart-pane') === resizeTest.owner && resizeTest.frames.size === 0 &&
		resizeTest.observers.filter(record => record.target === resizeTest.owner && record.disconnected).length === 1`)
	run(`resizeTest.patches = []; resizeTest.oldFrame();
		resizeTest.observers.find(record => record.disconnected).callback([
			{ target: resizeTest.owner, contentRect: { width: 17, height: 17 } }
		]); resizeTest.tick()`)
	assert(`signal('chart.width') === 340 && resizeTest.patches.length === 0`)

	// A tag change adds a new owner before Core processes removal of the old one.
	run(`resizeTest.hold = true; resizeTest.owner.className = 'exit'`)
	wait(`resizeTest.frames.size === 1`)
	run(`resizeTest.oldFrame = [...resizeTest.frames.values()][0]; resizeTest.hold = false;
		document.getElementById('replace-chart').click()`)
	wait(`document.getElementById('chart-pane')?.tagName === 'SECTION'`)
	assert(`!resizeTest.owner.isConnected && resizeTest.errors.length === 0 &&
		resizeTest.frames.size === 0 && resizeTest.observers.filter(record => record.target === resizeTest.owner).every(record => record.disconnected)`)
	wait(`signal('chart.width') === 410 && signal('chart.compact') === false`)
	run(`resizeTest.oldFrame(); resizeTest.owner = document.getElementById('chart-pane'); resizeTest.tick()`)
	assert(`signal('chart.width') === 410 &&
		resizeTest.observers.filter(record => record.target === resizeTest.owner && !record.disconnected).length === 1`)

	run(`resizeTest.hold = true; resizeTest.owner.className = 'band'`)
	wait(`resizeTest.frames.size === 1`)
	run(`resizeTest.oldFrame = [...resizeTest.frames.values()][0]; resizeTest.owner.remove()`)
	wait(`resizeTest.frames.size === 0 && resizeTest.observers.filter(record => record.target === resizeTest.owner).every(record => record.disconnected)`)
	run(`resizeTest.oldFrame(); resizeTest.hold = false;
		const replacement = resizeTest.owner.cloneNode(true); document.body.append(replacement)`)
	wait(`signal('chart.width') === 340 && signal('chart.compact') === true`)
	assert(`resizeTest.errors.length === 0`)

	run(`resizeTest.observerCount = resizeTest.observers.length`)
	for i, binding := range []struct{ attribute, value string }{
		{"data-dsx-resize", "width=chart.width"},
		{"data-dsx-resize", "height=chart.compact"},
		{"data-dsx-resize", "width=missing"},
		{"data-dsx-resize", "width=__proto__.polluted"},
		{"data-dsx-resize__enter.360", "compact=spareCompact"},
	} {
		run(fmt.Sprintf(`{
			const invalid = document.createElement('div');
			invalid.setAttribute(%q, %q);
			document.body.append(invalid);
		}`, binding.attribute, binding.value))
		wait(fmt.Sprintf(`resizeTest.errors.length === %d`, i+1))
	}
	assert(`resizeTest.errors.every(error => error.includes('dsx-resize')) &&
		resizeTest.observers.length === resizeTest.observerCount`)

	navigate("/resize?unavailable")
	assert(`signal('chart.width') === 160 && signal('chart.height') === 0 && signal('chart.compact') === false &&
		document.getElementById('chart-budget').value === '20' && resizeTest.errors.length === 0`)
}
