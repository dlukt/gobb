package http

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Real Chromium regression for Datastar Core's optional matchMedia bridge.
// Browser emulation changes actual MediaQueryList matches, not mocked events.
func TestDatastarMediaBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("no Chromium available; set CHROME to run media-query regression")
	}
	srv := httptest.NewServer(browserHome(t, "media"))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	profile, err := os.MkdirTemp("", "dsx-media-chrome-")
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
	if err := browser.call(ctx, "Target.createTarget",
		map[string]any{"url": "about:blank"}, &target); err != nil {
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
		map[string]any{"source": `window.__dsxMediaCSP = [];
document.addEventListener("securitypolicyviolation", event =>
  window.__dsxMediaCSP.push(event.violatedDirective + " " + event.blockedURI));`}, nil); err != nil {
		t.Fatal(err)
	}
	if err := browser.callSession(ctx, session, "Page.navigate",
		map[string]any{"url": srv.URL + "/"}, nil); err != nil {
		t.Fatal(err)
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expression); err != nil {
			var state string
			_ = browser.evalInto(ctx, session, `JSON.stringify({
				href: location.href, display: document.querySelector("#media-display")?.textContent,
				owner: !!document.querySelector("#media-owner"),
				dark: matchMedia("(prefers-color-scheme: dark)").matches,
				reduce: matchMedia("(prefers-reduced-motion: reduce)").matches,
				compact: matchMedia("(max-width: 800px)").matches,
				csp: window.__dsxMediaCSP || []
			})`, &state)
			t.Fatalf("media condition failed: %s: %v; browser state: %s", expression, err, state)
		}
	}
	run := func(script string) {
		t.Helper()
		if err := browser.eval(ctx, session, script); err != nil {
			t.Fatal(err)
		}
	}
	emulateWidth := func(width int) {
		t.Helper()
		if err := browser.callSession(ctx, session,
			"Emulation.setDeviceMetricsOverride",
			map[string]any{"width": width, "height": 800, "deviceScaleFactor": 1, "mobile": false}, nil); err != nil {
			t.Fatal(err)
		}
	}
	emulatePreferences := func(dark, reduce bool) {
		t.Helper()
		scheme, motion := "light", "no-preference"
		if dark {
			scheme = "dark"
		}
		if reduce {
			motion = "reduce"
		}
		if err := browser.callSession(ctx, session, "Emulation.setEmulatedMedia",
			map[string]any{"media": "screen", "features": []map[string]string{
				{"name": "prefers-color-scheme", "value": scheme},
				{"name": "prefers-reduced-motion", "value": motion},
			}}, nil); err != nil {
			t.Fatal(err)
		}
	}

	wait(`document.getElementById("csp-probe")?.textContent === "1"`)
	emulateWidth(1024)
	emulatePreferences(true, true)
	wait(`matchMedia("(prefers-color-scheme: dark)").matches &&
		matchMedia("(prefers-reduced-motion: reduce)").matches &&
		!matchMedia("(max-width: 800px)").matches`)

	// Install only test markup; no application-specific sample is committed.
	run(`(() => {
		const owner = document.createElement("div");
		owner.id = "media-owner";
		owner.setAttribute("data-signals",
			"{mmDark: false, mmReduce: false, mmCompact: false}");
		owner.setAttribute("data-dsx-media",
			"mmDark=(prefers-color-scheme: dark); mmReduce=(prefers-reduced-motion: reduce); mmCompact=(max-width: 800px)");
		document.body.append(owner);
		const display = document.createElement("output");
		display.id = "media-display";
		display.setAttribute("data-text",
			"$mmDark + ':' + $mmReduce + ':' + $mmCompact");
		document.body.append(display);
	})()`)
	wait(`document.querySelector("#media-display")?.textContent === "true:true:false"`)

	// Real MediaQueryList "change" events must update all three signals.
	emulateWidth(600)
	emulatePreferences(false, false)
	wait(`document.querySelector("#media-display")?.textContent === "false:false:true"`)
	wait(`matchMedia("(max-width: 800px)").matches`)

	// Removing the owner must dispose all listeners. Subsequent preference
	// changes must not mutate the remaining consumer's Datastar signals.
	run(`document.querySelector("#media-owner").remove()`)
	wait(`document.querySelector("#media-owner") === null`)
	// Independent one-shot observers prove each browser change event has
	// actually fired before we assert that Datastar no longer reacts.
	run(`(() => {
		window.__dsxMediaObserved = new Set();
		for (const [name, query] of [
			["dark", "(prefers-color-scheme: dark)"],
			["reduce", "(prefers-reduced-motion: reduce)"],
			["compact", "(max-width: 800px)"],
		]) {
			matchMedia(query).addEventListener("change", () => {
				window.__dsxMediaObserved.add(name);
			}, {once: true});
		}
	})()`)
	emulateWidth(1024)
	emulatePreferences(true, true)
	wait(`window.__dsxMediaObserved?.size === 3 &&
		matchMedia("(prefers-color-scheme: dark)").matches &&
		matchMedia("(prefers-reduced-motion: reduce)").matches &&
		!matchMedia("(max-width: 800px)").matches`)
	var result struct {
		Display    string   `json:"display"`
		Violations []string `json:"violations"`
		NonceLeft  bool     `json:"nonceLeft"`
	}
	if err := browser.evalInto(ctx, session, `({
		display: document.querySelector("#media-display")?.textContent,
		violations: window.__dsxMediaCSP || [],
		nonceLeft: document.documentElement.hasAttribute("data-nonce")
	})`, &result); err != nil {
		t.Fatal(err)
	}
	if result.Display != "false:false:true" {
		t.Fatalf("media signals updated after their owner was removed: %q", result.Display)
	}
	if result.NonceLeft || len(result.Violations) != 0 {
		t.Fatalf("media CSP regression: nonceLeft=%v violations=%v",
			result.NonceLeft, result.Violations)
	}
}
