package http

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

// Exercise the actual self-hosted Datastar module and real IntersectionObserver
// notifications in Chromium, including visibility entry/exit and DOM cleanup.
func TestDatastarIntersectBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the intersection regression")
	}

	srv := httptest.NewServer(browserHome(t, "intersect"))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	profile, err := os.MkdirTemp("", "dsx-intersect-chrome-")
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
		map[string]any{"source": `window.__ioCSP = [];
document.addEventListener("securitypolicyviolation", e =>
  window.__ioCSP.push(e.violatedDirective + " " + e.blockedURI));`}, nil); err != nil {
		t.Fatal(err)
	}
	if err := browser.callSession(ctx, session, "Emulation.setDeviceMetricsOverride",
		map[string]any{"width": 800, "height": 600, "deviceScaleFactor": 1, "mobile": false}, nil); err != nil {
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
				location: location.href,
				y: window.scrollY,
				height: window.innerHeight,
				display: document.querySelector("#io-display")?.textContent,
				marker: document.querySelector("#io-markers")?.getBoundingClientRect().top,
				violations: window.__ioCSP || []
			})`, &state)
			t.Fatalf("intersection condition failed: %s: %v; state=%s", expression, err, state)
		}
	}
	run := func(script string) {
		t.Helper()
		if err := browser.eval(ctx, session, script); err != nil {
			t.Fatal(err)
		}
	}

	wait(`document.getElementById("csp-probe")?.textContent === "1"`)
	run(`(() => {
		const root = document.createElement("section");
		root.id = "io-root";
		root.setAttribute("data-signals",
			"{ioVisible: false, ioSeen: false, ioNear: false, ioCoreHits: 0}");

		const output = document.createElement("output");
		output.id = "io-display";
		output.setAttribute("data-text",
			"$ioVisible + ':' + $ioSeen + ':' + $ioNear + ':' + $ioCoreHits");
		root.append(output);

		const before = document.createElement("div");
		for (let i = 0; i < 85; i++) {
			const item = document.createElement("p");
			item.textContent = "Before: " + i;
			before.append(item);
		}
		root.append(before);

		const markers = document.createElement("div");
		markers.id = "io-markers";
		for (const [id, key, signal] of [
			["io-live", "data-dsx-intersect", "ioVisible"],
			["io-once", "data-dsx-intersect__once", "ioSeen"],
			["io-margin", "data-dsx-intersect__margin.200", "ioNear"],
			// Datastar Core already handles one-shot visibility actions.
			["io-core", "data-on-intersect__once", "$ioCoreHits++"],
		]) {
			const item = document.createElement("p");
			item.id = id;
			item.textContent = id;
			item.setAttribute(key, signal);
			markers.append(item);
		}
		root.append(markers);

		const after = document.createElement("div");
		for (let i = 0; i < 85; i++) {
			const item = document.createElement("p");
			item.textContent = "After: " + i;
			after.append(item);
		}
		root.append(after);
		document.body.append(root);
	})()`)

	wait(`document.querySelector("#io-display")?.textContent === "false:false:false:0"`)

	// Move the targets below the visible viewport by ~80px. Only the
	// expanded rootMargin observer should report intersection.
	run(`(() => {
		const markers = document.querySelector("#io-markers");
		const top = markers.getBoundingClientRect().top + window.scrollY;
		window.scrollTo(0, top - window.innerHeight - 80);
	})()`)
	wait(`document.querySelector("#io-display")?.textContent === "false:false:true:0"`)

	// Entry sets the live bit and one-shot latch; subsequent exit clears
	// only the live bit. Entry again proves the observer remains reusable.
	run(`document.querySelector("#io-markers").scrollIntoView({block:"center"})`)
	wait(`document.querySelector("#io-display")?.textContent === "true:true:true:1"`)
	run(`window.scrollTo(0, 0)`)
	wait(`document.querySelector("#io-display")?.textContent === "false:true:false:1"`)
	run(`document.querySelector("#io-markers").scrollIntoView({block:"center"})`)
	wait(`document.querySelector("#io-display")?.textContent === "true:true:true:1"`)

	// Cleanup must remove observers and reset live visibility. The once
	// signal is a latched "ever seen" flag and remains true by design.
	run(`document.querySelector("#io-live").remove();
		document.querySelector("#io-margin").remove();
		document.querySelector("#io-once").remove();
		document.querySelector("#io-core").remove()`)
	wait(`document.querySelector("#io-display")?.textContent === "false:true:false:1"`)
	run(`window.scrollTo(0, 0)`)

	var result struct {
		Display    string   `json:"display"`
		NonceLeft  bool     `json:"nonceLeft"`
		Violations []string `json:"violations"`
	}
	if err := browser.evalInto(ctx, session, `({
		display: document.querySelector("#io-display")?.textContent,
		nonceLeft: document.documentElement.hasAttribute("data-nonce"),
		violations: window.__ioCSP || []
	})`, &result); err != nil {
		t.Fatal(err)
	}
	if result.Display != "false:true:false:1" {
		t.Fatalf("intersection state changed after cleanup: %s", result.Display)
	}
	if result.NonceLeft || len(result.Violations) != 0 {
		t.Fatalf("intersection CSP regression: nonceLeft=%v violations=%v",
			result.NonceLeft, result.Violations)
	}
}
