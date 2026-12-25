package http

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/dlukt/gobb/internal/datastar"
)

func TestDatastarServerNavigationBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("no Chromium found; set CHROME to verify enhanced GET navigation")
	}

	pearEntered := make(chan struct{}, 1)
	pearCanceled := make(chan struct{}, 1)
	nativeEntered := make(chan struct{}, 1)
	var partialRequests atomic.Int32
	var transportDrops atomic.Int32
	app := mustHandler(t, "http://127.0.0.1:8080")
	fixture := withSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := serveNavigationFixture(w, r); err != nil {
			t.Errorf("serve navigation fixture: %v", err)
		}
	}))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			app.ServeHTTP(w, r)
			return
		}
		if datastar.IsRequest(r) {
			switch r.URL.Query().Get("q") {
			case "pear":
				select {
				case pearEntered <- struct{}{}:
				default:
				}
				<-r.Context().Done()
				select {
				case pearCanceled <- struct{}{}:
				default:
				}
				return
			case "offline":
				http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
				return
			case "transport-drop":
				transportDrops.Add(1)
				// Start a valid SSE response, then break the transport
				// before emitting any Datastar patch. Chromium itself
				// transparently resends idempotent GETs if a connection
				// closes before response headers; counting those socket
				// attempts does NOT test Datastar's retryMaxCount.
				// After headers and one SSE comment, a truncated chunked
				// stream instead exercises Datastar's retry handling.
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cache-Control", "no-cache")
				w.WriteHeader(http.StatusOK)
				_, _ = fmt.Fprint(w, ": transport interrupted before patch\n\n")
				w.(http.Flusher).Flush()
				// Give Chromium a chance to receive the response headers
				// before the socket is torn down; otherwise the test can
				// inadvertently exercise Chrome's pre-header GET replay.
				time.Sleep(25 * time.Millisecond)
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
				return
			case "partial", "partial-hold":
				if r.URL.Query().Get("q") == "partial" {
					partialRequests.Add(1)
				}
				// Send a real Datastar DOM patch without the canonical
				// signal. A finite but incomplete stream must never commit.
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("Cache-Control", "no-cache")
				w.WriteHeader(http.StatusOK)
				marker := "PARTIAL-NAV-STREAM"
				if r.URL.Query().Get("q") == "partial-hold" {
					marker = "DIRTY-FROM-ABORTED-GET"
				}
				_, _ = fmt.Fprintf(w, "event: datastar-patch-elements\ndata: selector #results\ndata: mode outer\ndata: elements <div id=\"results\"><p>%s</p></div>\n\n", marker)
				w.(http.Flusher).Flush()
				if r.URL.Query().Get("q") == "partial-hold" {
					<-r.Context().Done()
				}
				return
			case "hold-native":
				select {
				case nativeEntered <- struct{}{}:
				default:
				}
				<-r.Context().Done()
				return
			}
		}
		fixture.ServeHTTP(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	profile, err := os.MkdirTemp("", "dsx-navigation-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(profile)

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
	defer func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() }()

	wsURL, err := waitDevtools(ctx, stderr)
	if err != nil {
		t.Fatal(err)
	}
	browser, err := dialCDP(ctx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		t.Fatal(err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.call(ctx, "Target.attachToTarget", map[string]any{
		"targetId": target.TargetID, "flatten": true,
	}, &attached); err != nil {
		t.Fatal(err)
	}
	session := attached.SessionID
	if err := browser.callSession(ctx, session, "Page.enable", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := browser.callSession(ctx, session, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__navigationCSP = [];
document.addEventListener("securitypolicyviolation", (e) =>
  window.__navigationCSP.push(e.violatedDirective + " " + e.blockedURI));`,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if err := browser.callSession(ctx, session, "Page.navigate", map[string]any{
		"url": srv.URL + "/search",
	}, nil); err != nil {
		t.Fatal(err)
	}
	wait := func(expr string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expr); err != nil {
			t.Fatal(err)
		}
	}
	run := func(expr string) {
		t.Helper()
		if err := browser.eval(ctx, session, expr); err != nil {
			t.Fatal(err)
		}
	}
	wait(`document.querySelector('[data-dsx-navigate]')?.dataset.dsxNavigateActive === "true"`)
	wait(`document.querySelector("#result-count")?.textContent === "2 results"`)

	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = ' apple ';
		form.requestSubmit();
	})()`)
	wait(`location.pathname + location.search === "/search?q=apple" &&
		document.querySelector("#result-count")?.textContent === "1 result" &&
		document.querySelector("#results")?.textContent.includes("Apple")`)
	wait(`document.querySelector("#dependent-form")?.getAttribute("action") === "/search?q=apple" &&
		document.querySelector('input[name=next]')?.value === "/search?q=apple" &&
		document.querySelector('[data-dsx-navigation-sync="hide-without-query"]')?.hidden === false &&
		document.querySelector('link[rel=canonical]')?.href === "http://127.0.0.1:8080/search?q=apple"`)

	// Back/Forward reloads SSR instead of restoring a stale DOM snapshot.
	run("history.back()")
	wait(`location.pathname + location.search === "/search" &&
		document.querySelector("#result-count")?.textContent === "2 results" &&
		document.querySelector('[name=q]')?.value === ""`)
	wait(`document.querySelector('[data-dsx-navigate]')?.dataset.dsxNavigateActive === "true"`)
	run("history.forward()")
	wait(`location.pathname + location.search === "/search?q=apple" &&
		document.querySelector("#result-count")?.textContent === "1 result"`)
	wait(`document.querySelector('[data-dsx-navigate]')?.dataset.dsxNavigateActive === "true"`)

	// A new filter cancels the pending request for a different URL.
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'pear';
		form.requestSubmit();
	})()`)
	select {
	case <-pearEntered:
	case <-ctx.Done():
		t.Fatal("first enhanced request never reached the server")
	}
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'apple';
		form.requestSubmit();
	})()`)
	select {
	case <-pearCanceled:
	case <-ctx.Done():
		t.Fatal("the replacement request did not cancel the pending pear request")
	}
	wait(`location.search === "?q=apple" &&
		document.querySelector("#results")?.textContent.includes("Apple") &&
		document.querySelector("[data-dsx-navigation-status]")?.textContent === ""`)
	var result string
	if err := browser.evalInto(ctx, session, `JSON.stringify({
		path: location.pathname + location.search,
		count: document.querySelector("#result-count")?.textContent,
		results: document.querySelector("#results")?.textContent,
		csp: window.__navigationCSP || []
	})`, &result); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result, "\"path\":\"/search?q=apple\"") ||
		!strings.Contains(result, "\"count\":\"1 result\"") ||
		!strings.Contains(result, "Apple") ||
		strings.Contains(result, "Pear") ||
		!strings.Contains(result, "\"csp\":[]") {
		t.Fatalf("stale result, wrong URL or CSP violation: %s", result)
	}

	// A non-200 enhanced response cannot push history or patch the list.
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'offline';
		form.requestSubmit();
	})()`)
	wait(`document.querySelector("[data-dsx-navigation-status]")?.textContent.includes("Could not update results")`)
	var after string
	if err := browser.evalInto(ctx, session, `location.pathname + location.search + "|" +
		document.querySelector("#results")?.textContent`, &after); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(after, "/search?q=apple|") || !strings.Contains(after, "Apple") {
		t.Fatal(fmt.Errorf("failed request changed committed state: %s", after))
	}

	// A transport failure after HTTP headers but before any DOM patch must
	// report an error without Datastar retries and keep committed results.
	// Count Datastar's 'retrying' events, not network-level connection
	// attempts: Chromium can replay a GET before response headers itself.
	run(`(() => {
		window.__dsxTransportRetryEvents = 0;
		document.addEventListener("datastar-fetch", e => {
			if (e.detail?.type === "retrying") window.__dsxTransportRetryEvents++;
		});
	})()`)
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'transport-drop';
		form.requestSubmit();
	})()`)
	wait(`document.querySelector("[data-dsx-navigation-status]")?.textContent.includes("Could not update results")`)
	if got := transportDrops.Load(); got < 1 {
		t.Fatal("dropped transport test request never reached the server")
	}
	var retries int
	if err := browser.evalInto(ctx, session, `window.__dsxTransportRetryEvents`, &retries); err != nil {
		t.Fatal(err)
	}
	if retries != 0 {
		t.Fatalf("Datastar retried failed GET %d times (HTTP attempts: %d)", retries, transportDrops.Load())
	}
	var afterDrop string
	if err := browser.evalInto(ctx, session, `location.pathname + location.search + "|" +
		document.querySelector("#results")?.textContent`, &afterDrop); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(afterDrop, "/search?q=apple|") || !strings.Contains(afterDrop, "Apple") {
		t.Fatalf("failed transport mutated the committed result: %s", afterDrop)
	}

	// A failed connection after a Datastar element patch must restore the
	// previous committed document, not leave a mixed URL/list/form state.
	// The session flag confirms the damaged fragment reached Datastar first.
	run(`document.addEventListener("datastar-fetch", e => {
		if (e.detail?.type === "datastar-patch-elements" &&
		    e.detail.argsRaw?.elements?.includes("PARTIAL-NAV-STREAM")) {
			sessionStorage.setItem("dsxSawPartialPatch", "yes");
		}
	})`)
	var beforeReload float64
	if err := browser.evalInto(ctx, session, `performance.timeOrigin`, &beforeReload); err != nil {
		t.Fatal(err)
	}
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'partial';
		form.requestSubmit();
	})()`)
	checkRestored := fmt.Sprintf(`performance.timeOrigin !== %s &&
		location.pathname + location.search === "/search?q=apple" &&
		document.querySelector("#result-count")?.textContent === "1 result" &&
		document.querySelector("#results")?.textContent.includes("Apple") &&
		document.querySelector("#dependent-form")?.getAttribute("action") === "/search?q=apple" &&
		sessionStorage.getItem("dsxSawPartialPatch") === "yes"`, strconv.FormatFloat(beforeReload, 'g', -1, 64))
	if err := browser.waitExpr(ctx, session, checkRestored); err != nil {
		var state string
		_ = browser.evalInto(ctx, session, `JSON.stringify({
			href: location.href, start: performance.timeOrigin,
			sawPatch: sessionStorage.getItem("dsxSawPartialPatch"),
			results: document.querySelector("#results")?.textContent,
			status: document.querySelector("[data-dsx-navigation-status]")?.textContent,
			csp: window.__navigationCSP || []
		})`, &state)
		t.Fatalf("incomplete SSE did not restore the committed SSR view: %v; state=%s; requests=%d", err, state, partialRequests.Load())
	}
	if got := partialRequests.Load(); got != 1 {
		t.Fatalf("partial SSE request count = %d, want exactly one (no retries)", got)
	}

	// A partial patch from a *cancelled predecessor* must be recovered if
	// the replacement request fails without patching any DOM of its own.
	if err := browser.evalInto(ctx, session, `performance.timeOrigin`, &beforeReload); err != nil {
		t.Fatal(err)
	}
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'partial-hold';
		form.requestSubmit();
	})()`)
	wait(`document.querySelector("#results")?.textContent.includes("DIRTY-FROM-ABORTED-GET")`)
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'offline';
		form.requestSubmit();
	})()`)
	wait(fmt.Sprintf(`performance.timeOrigin !== %s &&
		location.pathname + location.search === "/search?q=apple" &&
		document.querySelector("#results")?.textContent.includes("Apple") &&
		document.querySelector("#result-count")?.textContent === "1 result"`, strconv.FormatFloat(beforeReload, 'g', -1, 64)))

	// A named native submitter must still work while an enhanced request
	// is active. The prior Datastar transport listener must be gone before
	// requestSubmit is replayed.
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		form.querySelector('[name=q]').value = 'hold-native';
		form.requestSubmit();
	})()`)
	select {
	case <-nativeEntered:
	case <-ctx.Done():
		t.Fatal("native-fallback setup request never reached the server")
	}
	run(`(() => {
		const form = document.querySelector('[data-dsx-navigate]');
		const button = document.createElement("button");
		button.type = "submit";
		button.name = "native";
		button.value = "yes";
		button.setAttribute("formmethod", "get");
		form.append(button);
		form.querySelector('[name=q]').value = 'apple';
		form.requestSubmit(button);
	})()`)
	wait(`location.pathname === "/search" &&
		new URL(location.href).searchParams.get("native") === "yes" &&
		new URL(location.href).searchParams.get("q") === "apple" &&
		document.querySelector("#result-count")?.textContent === "1 result" &&
		document.querySelector('[data-dsx-navigate]')?.dataset.dsxNavigateActive === "true"`)
}

// The fixture exercises the same full document and SSE protocol with two
// static search results. The production mux only serves the starter page.
func serveNavigationFixture(w http.ResponseWriter, r *http.Request) error {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	path := "/search"
	if query != "" {
		path += "?" + url.Values{"q": {query}}.Encode()
	}
	names := make([]string, 0, 2)
	for _, name := range []string{"Apple", "Pear"} {
		if strings.Contains(strings.ToLower(name), query) {
			names = append(names, name)
		}
	}
	count := fmt.Sprintf("%d results", len(names))
	if len(names) == 1 {
		count = "1 result"
	}
	countHTML := fmt.Sprintf(`<p id="result-count">%s</p>`, count)
	resultsHTML := fmt.Sprintf(`<div id="results">%s</div>`, strings.Join(names, ", "))
	if datastar.IsRequest(r) {
		return datastar.WriteSSE(w, r, []datastar.Element{
			{ID: "result-count", Component: templ.Raw(countHTML)},
			{ID: "results", Component: templ.Raw(resultsHTML)},
		}, map[string]string{"navigationURL": path})
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	hidden := ""
	if query == "" {
		hidden = "hidden"
	}
	body := fmt.Sprintf(`
		<form action="/search" method="get" data-dsx-navigate="navigationURL">
			<input name="q" value="%s">
			<button type="submit">Search</button>
			<p data-dsx-navigation-status role="status"></p>
		</form>
		<form id="dependent-form" action="%s" data-dsx-navigation-sync="action">
			<input type="hidden" name="next" value="%s" data-dsx-navigation-sync="value">
		</form>
		<a href="/search" data-dsx-navigation-sync="hide-without-query" %s>Clear</a>
		%s%s`, templ.EscapeString(query), templ.EscapeString(path), templ.EscapeString(path), hidden, countHTML, resultsHTML)
	return renderBrowserFixture(w, r, "navigate", body)
}
