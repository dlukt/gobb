package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDatastarNetworkBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the network hint regression")
	}

	doc, err := os.ReadFile(filepath.Join(moduleRoot(t), "docs/extensions.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(doc), "## `data-dsx-network`")
	_, fenced, _ := strings.Cut(section, "```html\n")
	recipe, _, ok := strings.Cut(fenced, "\n```")
	if !ok || recipe == "" {
		t.Fatal("missing documented network hint recipe")
	}
	inner := mustHandler(t, "http://127.0.0.1:8080")
	fixture := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		children := recipe
		if err := renderBrowserFixture(w, r, "network", children); err != nil {
			t.Errorf("render network hint fixture: %v", err)
		}
	}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/network" {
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
	wsURL, err := waitDevtools(ctx, stderr)
	var browser *cdpConn
	defer func() {
		if browser != nil {
			closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer closeCancel()
			_ = browser.call(closeCtx, "Browser.close", nil, nil)
			browser.Close()
		} else {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()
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
		var result struct {
			Exception json.RawMessage `json:"exceptionDetails"`
		}
		if err := browser.callSession(ctx, session, "Runtime.evaluate", map[string]any{
			"expression": expression, "awaitPromise": true,
		}, &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Exception) != 0 {
			t.Fatalf("network hint JS failed: %s", result.Exception)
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
			t.Fatal(err)
		}
	}
	setOffline := func(offline bool) {
		t.Helper()
		// Override the browser hint and its native events while local HTTP remains usable.
		call("Network.overrideNetworkState", map[string]any{
			"offline": offline, "latency": 0, "downloadThroughput": -1, "uploadThroughput": -1,
		})
	}

	call("Page.enable", nil)
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
		if (location.search === '?missing') {
			Object.defineProperty(navigator, 'onLine', {value: undefined});
		}
		window.networkTest = {
			listeners: [], patches: [], violations: [],
			status: () => document.querySelector('[role="status"]'),
			snapshot: () => JSON.stringify([location.href, history.length, history.state,
				{...localStorage}, {...sessionStorage}]),
		};
		const test = window.networkTest;
		test.initialSnapshot = test.snapshot();
		test.active = () => test.listeners.filter(record => !record.removed);
		document.addEventListener('datastar-signal-patch', event => {
			if (Object.hasOwn(event.detail.ui ?? {}, 'browserOnline')) {
				test.patches.push(event.detail.ui.browserOnline);
			}
		});
		document.addEventListener('securitypolicyviolation', event => test.violations.push(event.violatedDirective));
		const add = window.addEventListener.bind(window);
		const remove = window.removeEventListener.bind(window);
		window.addEventListener = (type, callback, options) => {
			if (type === 'online' || type === 'offline') test.listeners.push({type, callback, removed: false});
			add(type, callback, options);
		};
		window.removeEventListener = (type, callback, options) => {
			for (const record of test.active()) {
				if (record.type === type && record.callback === callback) record.removed = true;
			}
			remove(type, callback, options);
		};
	`})
	setOffline(true)
	call("Page.navigate", map[string]any{"url": srv.URL + "/network"})
	const ready = `document.getElementById('csp-probe')?.textContent === '1'`
	wait(ready)
	assert(`navigator.onLine === false &&
		networkTest.status()?.textContent === 'Your browser appears to be offline.' &&
		networkTest.active().map(record => record.type).sort().join() === 'offline,online'`)
	run(`networkTest.patches.length = 0`)

	setOffline(false)
	wait(`networkTest.status()?.textContent === ''`)
	run(`window.dispatchEvent(new Event('online')); window.dispatchEvent(new Event('offline'))`)
	assert(`networkTest.patches.join() === 'true'`)
	setOffline(true)
	wait(`networkTest.status()?.textContent === 'Your browser appears to be offline.'`)
	assert(`networkTest.patches.join() === 'true,false'`)

	run(`(async () => {
		const {getPath, mergePaths} = await import('/assets/js/datastar.js');
		networkTest.get = getPath;
		mergePaths([['ui.otherOnline', true], ['ui.wrongType', 'ready']]);
		const options = document.createElement('div');
		options.innerHTML = '<div data-dsx-network="ui.browserOnline"></div>' +
			'<div data-dsx-network="ui.otherOnline"></div>';
		document.body.append(options);
	})()`)
	assert(`networkTest.active().length === 2 && networkTest.get('ui.otherOnline') === true`)

	// Reconfigure the live element and explicitly deliver a callback from its old binding.
	run(`networkTest.status().setAttribute('data-dsx-network', 'ui.otherOnline')`)
	wait(`networkTest.get('ui.otherOnline') === false && networkTest.listeners.length === 4`)
	setOffline(false)
	wait(`networkTest.get('ui.otherOnline') === true`)
	run(`networkTest.listeners[0].callback()`)
	assert(`networkTest.get('ui.browserOnline') === false &&
		networkTest.active().length === 2 && networkTest.listeners.slice(0, 2).every(record => record.removed)`)

	run(`networkTest.status().removeAttribute('data-dsx-network')`)
	wait(`networkTest.active().length === 0`)
	setOffline(true)
	run(`networkTest.listeners[2].callback(); window.dispatchEvent(new Event('offline'))`)
	assert(`networkTest.get('ui.otherOnline') === true`)

	run(`const invalid = document.createElement('div');
		invalid.innerHTML = '<div data-dsx-network="ui.missing"></div>' +
			'<div data-dsx-network="ui.wrongType"></div>' +
			'<div data-dsx-network="ui.constructor"></div>' +
			'<div data-dsx-network="ui.otherOnline = false"></div>' +
			'<div data-dsx-network__unsupported="ui.otherOnline"></div>';
		document.body.append(invalid)`)
	assert(`networkTest.active().length === 0 && networkTest.get('ui.missing') === undefined &&
		networkTest.get('ui.wrongType') === 'ready' && networkTest.get('ui.otherOnline') === true`)

	run(`networkTest.status().setAttribute('data-dsx-network', 'ui.otherOnline')`)
	wait(`networkTest.get('ui.otherOnline') === false && networkTest.active().length === 2`)
	run(`networkTest.status().remove()`)
	wait(`networkTest.active().length === 0`)
	setOffline(false)
	run(`for (const record of networkTest.listeners) record.callback()`)
	assert(`networkTest.get('ui.browserOnline') === false && networkTest.get('ui.otherOnline') === false &&
		networkTest.snapshot() === networkTest.initialSnapshot && networkTest.violations.length === 0`)

	call("Page.navigate", map[string]any{"url": srv.URL + "/network?missing"})
	wait(`location.search === '?missing' && ` + ready)
	run(`window.dispatchEvent(new Event('offline'))`)
	assert(`navigator.onLine === undefined && networkTest.status()?.textContent === '' &&
		networkTest.patches.join() === 'true' && networkTest.listeners.length === 0 &&
		networkTest.violations.length === 0`)
}
