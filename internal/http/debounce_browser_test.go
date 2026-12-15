package http

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"
)

// Exercise the core debounce modifier, including its lifecycle and timing.
func TestDatastarDebounceBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the debounce regression")
	}
	inner := browserHome(t, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/debounce-morph" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprint(w, `<input id="db-morph" data-on:input__debounce.300ms="$dbnew++">`)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	profile := t.TempDir()
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-sandbox",
		"--remote-debugging-port=0", "--remote-allow-origins=*",
		"--user-data-dir="+profile, "about:blank",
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
		// Graceful shutdown lets Chromium's children finish profile writes
		// before TempDir cleanup; killing only the parent races those writes.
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
	for _, call := range []struct {
		method string
		params map[string]any
	}{
		{"Page.enable", map[string]any{}},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": `
			window.__debounceCSP = [];
			document.addEventListener("securitypolicyviolation", e =>
				window.__debounceCSP.push(e.violatedDirective + " " + e.blockedURI));`}},
		{"Page.navigate", map[string]any{"url": srv.URL + "/"}},
	} {
		if err := browser.callSession(ctx, session, call.method, call.params, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := browser.waitExpr(ctx, session, `document.getElementById("csp-probe")?.textContent === "1"`); err != nil {
		t.Fatal(err)
	}

	// Await real browser timers and report JS assertion/rejection details; a
	// successful CDP command alone does not mean its expression succeeded.
	var result struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
		Exception json.RawMessage `json:"exceptionDetails"`
	}
	err = browser.callSession(ctx, session, "Runtime.evaluate", map[string]any{
		"awaitPromise": true, "returnByValue": true,
		"expression": `(async () => {
			const { getPath, mergePaths } = await import("/assets/js/datastar.js");
			const assert = (ok, message) => { if (!ok) throw new Error(message); };
			const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
			const until = async predicate => {
				for (let i = 0; i < 100; i++) {
					if (predicate()) return;
					await pause(20);
				}
				throw new Error("timed out waiting for test markup/morph");
			};
			const root = document.createElement("section");
			root.innerHTML = ` + "`" + `
				<div data-signals="{dbdraft: '', dbsettled: '', dbnumber: 0, dbsettlednumber: 0, dbflag: false, dbsettledflag: false, dbraw: 0, dbold: 0, dbnew: 0, dbpatchsource: '', dbpatchout: '', dbunrelated: 0}">
					<input id="db-string" data-bind:dbdraft data-on:input__debounce.300ms="el.isConnected && ($dbsettled = $dbdraft)">
					<input id="db-number" type="number" data-bind:dbnumber data-on:input__debounce.300ms="el.isConnected && ($dbsettlednumber = $dbnumber)">
					<input id="db-flag" type="checkbox" data-bind:dbflag data-on:input__debounce.300ms="el.isConnected && ($dbsettledflag = $dbflag)">
					<output id="db-text" data-text="$dbsettled"></output>
					<output id="db-numeric" data-text="$dbsettlednumber"></output>
					<output id="db-boolean" data-text="$dbsettledflag"></output>
					<input id="db-raw" data-on:input__debounce.300ms="$dbraw++">
					<input id="db-morph" data-on:input__debounce.300ms="$dbold++">
					<button id="db-patch" data-on:click="@get('/debounce-morph')">Morph</button>
					<div id="db-watch" data-on-signal-patch__debounce.300ms="$dbpatchout = $dbpatchsource" data-on-signal-patch-filter="{include: /^dbpatchsource$/}"></div>
				</div>` + "`" + `;
			document.body.append(root);
			await until(() => document.getElementById("db-boolean").textContent === "false");
			assert(getPath("dbdraft") === "" && getPath("dbsettled") === "", "declared string defaults");
			assert(getPath("dbsettlednumber") === 0 && getPath("dbsettledflag") === false, "declared scalar defaults");

			const writes = {dbsettled: 0, dbsettlednumber: 0, dbsettledflag: 0};
			const count = e => {
				for (const key of Object.keys(writes)) if (Object.hasOwn(e.detail, key)) writes[key]++;
			};
			document.addEventListener("datastar-signal-patch", count);
			const input = (id, value) => {
				const el = document.getElementById(id);
				if (el.type === "checkbox") el.checked = value;
				else el.value = value;
				el.dispatchEvent(new Event("input", {bubbles: true}));
				return el;
			};
			const finalText = '<img src=x onerror="throw 1"> & "quoted" \\ $dbraw++ text';
			input("db-string", "a");
			input("db-number", "7");
			input("db-flag", true);
			assert(getPath("dbdraft") === "a" && getPath("dbnumber") === 7 && getPath("dbflag") === true, "bindings must update immediately with scalar types");
			assert(Object.values(writes).every(n => n === 0), "outputs must wait for trailing debounce");
			await pause(40);
			input("db-string", "ab");
			input("db-number", "23");
			input("db-flag", false);
			await pause(40);
			input("db-string", finalText);
			input("db-number", "42");
			input("db-flag", true);
			await pause(420);
			assert(getPath("dbsettled") === finalText && getPath("dbsettlednumber") === 42 && getPath("dbsettledflag") === true, "latest typed scalar values must settle");
			assert(Object.values(writes).every(n => n === 1), "rapid edits must produce exactly one output write each");
			const text = document.getElementById("db-text");
			assert(text.textContent === finalText && text.children.length === 0, "string data must remain text");
			await pause(360);
			assert(Object.values(writes).every(n => n === 1), "no duplicate timers or circular output writes");

			mergePaths([["dbdraft", "programmatic"]]);
			await pause(360);
			assert(getPath("dbsettled") === finalText, "programmatic signal writes do not emit input");

			// Compare the documented guard with unguarded Core cleanup.
			const guarded = input("db-string", "removed");
			const raw = input("db-raw", "queued");
			guarded.remove();
			raw.remove();
			await pause(420);
			assert(getPath("dbsettled") === finalText, "detached owner guard must suppress stale writes");
			assert(getPath("dbraw") === 1, "v1.0.4 cleanup leaves an already scheduled callback alive");
			raw.dispatchEvent(new Event("input"));
			await pause(360);
			assert(getPath("dbraw") === 1, "removed owner's listener must be disposed");

			// A real server patch morphs the same node and replaces its handler.
			const morphed = input("db-morph", "queued");
			document.getElementById("db-patch").click();
			await until(() => document.getElementById("db-morph").getAttribute("data-on:input__debounce.300ms") === "$dbnew++");
			assert(document.getElementById("db-morph") === morphed, "test requires an in-place morph");
			await pause(420);
			assert(getPath("dbold") === 1 && getPath("dbnew") === 0, "in-place morph does not invalidate an old pending callback");
			input("db-morph", "new handler");
			await pause(420);
			assert(getPath("dbold") === 1 && getPath("dbnew") === 1, "morph must replace listener without duplicates");

			// Timing precedes filtering in Core 1.0.4. Unrelated patches can
			// overwrite the pending source event, so this is not a general recipe.
			mergePaths([["dbpatchsource", "suppressed"]]);
			await pause(40);
			mergePaths([["dbunrelated", 1]]);
			await pause(420);
			assert(getPath("dbpatchout") === "", "later unrelated patch suppresses filtered debounce");
			mergePaths([["dbpatchsource", "source only"]]);
			await pause(420);
			assert(getPath("dbpatchout") === "source only", "isolated source patch should settle");
			root.remove();
			document.removeEventListener("datastar-signal-patch", count);
			await pause(360);
			assert(!document.documentElement.hasAttribute("data-nonce"), "nonce mode must be active");
			assert(window.__debounceCSP.length === 0, "CSP violations: " + JSON.stringify(window.__debounceCSP));
			return true;
		})()`,
	}, &result)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Exception) != 0 || !result.Result.Value {
		t.Fatalf("debounce browser regression: result=%v exception=%s", result.Result.Value, result.Exception)
	}
}
