package http

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"testing"
	"time"
)

// Exercises the actual embedded Datastar + persistence plugin in Chromium.
// Only test markup is injected; no application-specific demo is required.
func TestDatastarPersistBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("no Chromium found; set CHROME to exercise local/session persistence")
	}
	srv := httptest.NewServer(browserHome(t, "persist"))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	profile, err := os.MkdirTemp("", "dsx-persist-chrome-")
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
	if err := browser.call(ctx, "Target.attachToTarget",
		map[string]any{"targetId": target.TargetID, "flatten": true}, &attached); err != nil {
		t.Fatal(err)
	}
	session := attached.SessionID
	if err := browser.callSession(ctx, session, "Page.enable", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	if err := browser.callSession(ctx, session, "Page.addScriptToEvaluateOnNewDocument",
		map[string]any{"source": `window.__persistCSP = [];
document.addEventListener("securitypolicyviolation", e =>
  window.__persistCSP.push(e.violatedDirective + " " + e.blockedURI));`}, nil); err != nil {
		t.Fatal(err)
	}
	if err := browser.callSession(ctx, session, "Page.navigate",
		map[string]any{"url": srv.URL + "/"}, nil); err != nil {
		t.Fatal(err)
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expression); err != nil {
			t.Fatalf("persist browser condition failed: %s: %v", expression, err)
		}
	}
	run := func(script string) {
		t.Helper()
		if err := browser.eval(ctx, session, script); err != nil {
			t.Fatal(err)
		}
	}
	wait(`document.getElementById("csp-probe")?.textContent === "1"`)

	// Seed both storage kinds BEFORE plugin attachment. A wrong-type entry
	// must be rejected; a secret unlisted signal must never be persisted.
	run(`(() => {
		localStorage.setItem("dsx:persist:v1:layout-v1:psView", JSON.stringify("grid"));
		localStorage.setItem("dsx:persist:v1:layout-v1:psRows", JSON.stringify(7));
		sessionStorage.setItem("dsx:persist:v1:draft-v1:psDraft", JSON.stringify("recovered"));
		sessionStorage.setItem("dsx:persist:v1:draft-v1:psPinned", JSON.stringify("not-a-boolean"));
	})()`)

	const mount = `(() => {
		const local = document.createElement("div");
		local.id = "persist-local";
		local.setAttribute("data-signals", "{psView: 'list', psRows: 10, psIgnored: 'no-save'}");
		local.setAttribute("data-dsx-persist", "local:layout-v1:psView,psRows");
		document.body.append(local);
		const session = document.createElement("div");
		session.id = "persist-session";
		session.setAttribute("data-signals", "{psDraft: 'blank', psPinned: false}");
		session.setAttribute("data-dsx-persist", "session:draft-v1:psDraft,psPinned");
		document.body.append(session);
		const display = document.createElement("output");
		display.id = "persist-display";
		display.setAttribute("data-text", "$psView + ':' + $psRows + ':' + $psDraft + ':' + $psPinned");
		document.body.append(display);
		const change = document.createElement("button");
		change.id = "persist-change";
		change.setAttribute("data-on:click", "$psView = 'cards'; $psRows = 24; $psDraft = 'edited'; $psPinned = true; $psIgnored = 'private'");
		document.body.append(change);
		const defaults = document.createElement("button");
		defaults.id = "persist-defaults";
		defaults.setAttribute("data-on:click", "$psView = 'list'; $psRows = 10; $psDraft = 'blank'; $psPinned = false");
		document.body.append(defaults);
	})()`

	run(mount)
	wait(`document.querySelector("#persist-display")?.textContent === "grid:7:recovered:false"`)
	wait(`sessionStorage.getItem("dsx:persist:v1:draft-v1:psPinned") === null`)
	run(`document.querySelector("#persist-change").click()`)
	wait(`localStorage.getItem("dsx:persist:v1:layout-v1:psView") === '"cards"' &&
		localStorage.getItem("dsx:persist:v1:layout-v1:psRows") === '24' &&
		sessionStorage.getItem("dsx:persist:v1:draft-v1:psDraft") === '"edited"' &&
		sessionStorage.getItem("dsx:persist:v1:draft-v1:psPinned") === 'true' &&
		localStorage.getItem("dsx:persist:v1:layout-v1:psIgnored") === null`)

	// Both kinds survive a document reload and preserve scalar types.
	var origin float64
	if err := browser.evalInto(ctx, session, `performance.timeOrigin`, &origin); err != nil {
		t.Fatal(err)
	}
	if err := browser.callSession(ctx, session, "Page.reload", map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}
	wait(fmt.Sprintf(`performance.timeOrigin !== %s &&
		document.getElementById("csp-probe")?.textContent === "1"`,
		strconv.FormatFloat(origin, 'g', -1, 64)))
	run(mount)
	wait(`document.querySelector("#persist-display")?.textContent === "cards:24:edited:true"`)

	// Re-attach after a morph without a new data-signals declaration: the
	// restored current value must not be mistaken for the original default,
	// which would accidentally delete its persisted key.
	run(`document.querySelector("#persist-local").remove()`)
	run(`(() => {
		const owner = document.createElement("div");
		owner.id = "persist-local";
		owner.setAttribute("data-dsx-persist", "local:layout-v1:psView,psRows");
		owner.setAttribute("data-text", "$psView + ':' + $psRows");
		document.body.append(owner);
	})()`)
	wait(`document.querySelector("#persist-local")?.textContent === "cards:24" &&
		localStorage.getItem("dsx:persist:v1:layout-v1:psView") === '"cards"' &&
		localStorage.getItem("dsx:persist:v1:layout-v1:psRows") === '24'`)

	// Reset to declared defaults removes keys. No stale storage should
	// override a newly changed default in a future release.
	run(`document.querySelector("#persist-defaults").click()`)
	wait(`localStorage.getItem("dsx:persist:v1:layout-v1:psView") === null &&
		localStorage.getItem("dsx:persist:v1:layout-v1:psRows") === null &&
		sessionStorage.getItem("dsx:persist:v1:draft-v1:psDraft") === null &&
		sessionStorage.getItem("dsx:persist:v1:draft-v1:psPinned") === null`)
	run(`document.querySelector("#persist-change").click()`)
	wait(`localStorage.getItem("dsx:persist:v1:layout-v1:psRows") === '24'`)

	// Removing the owning elements must dispose persistence effects.
	// MutationObserver cleanup happens before the following click task.
	run(`document.querySelector("#persist-local").remove();
		document.querySelector("#persist-session").remove()`)
	run(`document.querySelector("#persist-defaults").click()`)
	var got struct {
		View       string   `json:"view"`
		Rows       string   `json:"rows"`
		Draft      string   `json:"draft"`
		Pinned     string   `json:"pinned"`
		Violations []string `json:"violations"`
	}
	if err := browser.evalInto(ctx, session, `({
		view: localStorage.getItem("dsx:persist:v1:layout-v1:psView"),
		rows: localStorage.getItem("dsx:persist:v1:layout-v1:psRows"),
		draft: sessionStorage.getItem("dsx:persist:v1:draft-v1:psDraft"),
		pinned: sessionStorage.getItem("dsx:persist:v1:draft-v1:psPinned"),
		violations: window.__persistCSP || []
	})`, &got); err != nil {
		t.Fatal(err)
	}
	if got.View != `"cards"` || got.Rows != "24" ||
		got.Draft != `"edited"` || got.Pinned != "true" {
		t.Fatalf("persistence continued after owner removal: %+v", got)
	}
	if len(got.Violations) != 0 {
		t.Fatalf("CSP violations: %v", got.Violations)
	}
}
