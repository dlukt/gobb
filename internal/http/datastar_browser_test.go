package http

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestDatastarNonceModeInBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("no Chromium found; set CHROME to cover Datastar nonce mode")
	}
	srv := httptest.NewServer(browserHome(t, "query"))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	violations, probe, nonceLeft, err := exerciseDatastarCSP(ctx, chrome, srv.URL+"/")
	if err != nil {
		t.Fatal(err)
	}
	if probe != "1" {
		t.Fatalf("csp probe = %q, want 1; nonce mode did not run the static expression", probe)
	}
	if nonceLeft {
		t.Fatal("Datastar left data-nonce on html; CSP mode did not engage")
	}
	for _, v := range violations {
		if strings.Contains(v, "unsafe-eval") || strings.Contains(v, "eval") {
			t.Fatalf("CSP violation: %s", v)
		}
	}
}

func exerciseDatastarCSP(ctx context.Context, chrome, pageURL string) (violations []string, probe string, nonceLeft bool, err error) {
	profile, err := os.MkdirTemp("", "datastar-chrome-")
	if err != nil {
		return nil, "", false, err
	}
	defer os.RemoveAll(profile)

	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--remote-debugging-port=0",
		"--remote-allow-origins=*",
		"--user-data-dir="+profile,
		"about:blank",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, "", false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, "", false, err
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	wsURL, err := waitDevtools(ctx, stderr)
	if err != nil {
		return nil, "", false, err
	}
	browser, err := dialCDP(ctx, wsURL)
	if err != nil {
		return nil, "", false, err
	}
	defer browser.Close()

	var created struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.call(ctx, "Target.createTarget", map[string]any{"url": "about:blank"}, &created); err != nil {
		return nil, "", false, err
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.call(ctx, "Target.attachToTarget", map[string]any{
		"targetId": created.TargetID,
		"flatten":  true,
	}, &attached); err != nil {
		return nil, "", false, err
	}
	session := attached.SessionID
	if err := browser.callSession(ctx, session, "Page.enable", map[string]any{}, nil); err != nil {
		return nil, "", false, err
	}
	if err := browser.callSession(ctx, session, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__csp = [];
document.addEventListener('securitypolicyviolation', (e) => {
  window.__csp.push(e.violatedDirective + ' ' + e.blockedURI);
});`,
	}, nil); err != nil {
		return nil, "", false, err
	}
	if err := browser.callSession(ctx, session, "Page.navigate", map[string]any{"url": pageURL}, nil); err != nil {
		return nil, "", false, err
	}
	if err := browser.waitExpr(ctx, session, `!!(document.getElementById('csp-probe') && document.getElementById('csp-probe').textContent === '1')`); err != nil {
		return nil, "", false, fmt.Errorf("probe did not become 1: %w", err)
	}
	// Exercise the optional extension against the real vendored Datastar module.
	// No application-specific markup is committed to the home page.
	if err := browser.eval(ctx, session, `(() => {
	  history.replaceState({}, "", "/?demoView=grid&lang=en#section");
	  const owner = document.createElement("div");
	  owner.id = "dsx-test";
	  owner.setAttribute("data-signals", "{demoView: 'list'}");
	  owner.setAttribute("data-dsx-query", "demoView");
	  owner.setAttribute("data-text", "$demoView");
	  document.body.append(owner);
	  const button = document.createElement("button");
	  button.id = "dsx-change";
	  button.type = "button";
	  button.setAttribute("data-on:click", "$demoView = 'cards'");
	  document.body.append(button);
	})()`); err != nil {
		return nil, "", false, err
	}
	if err := browser.waitExpr(ctx, session, `document.getElementById("dsx-test")?.textContent === "grid"`); err != nil {
		return nil, "", false, fmt.Errorf("dsx-query failed URL hydration: %w", err)
	}
	if err := browser.eval(ctx, session, `document.getElementById("dsx-change").click()`); err != nil {
		return nil, "", false, err
	}
	if err := browser.waitExpr(ctx, session, `new URL(location.href).searchParams.get("demoView") === "cards" && new URL(location.href).searchParams.get("lang") === "en" && location.hash === "#section"`); err != nil {
		return nil, "", false, fmt.Errorf("dsx-query failed reactive URL update: %w", err)
	}
	if err := browser.eval(ctx, session, `(() => {
	  history.pushState({test: 1}, "", "/?demoView=timeline&lang=en#section");
	  dispatchEvent(new PopStateEvent("popstate"));
	})()`); err != nil {
		return nil, "", false, err
	}
	if err := browser.waitExpr(ctx, session, `document.getElementById("dsx-test")?.textContent === "timeline"`); err != nil {
		return nil, "", false, fmt.Errorf("dsx-query failed popstate restore: %w", err)
	}
	if err := browser.eval(ctx, session, `document.getElementById("dsx-test").remove()`); err != nil {
		return nil, "", false, err
	}
	if err := browser.eval(ctx, session, `document.getElementById("dsx-change").click()`); err != nil {
		return nil, "", false, err
	}
	var afterRemoval string
	if err := browser.evalInto(ctx, session, `location.pathname + location.search + location.hash`, &afterRemoval); err != nil {
		return nil, "", false, err
	}
	if afterRemoval != "/?demoView=timeline&lang=en#section" {
		return nil, "", false, fmt.Errorf("dsx-query did not clean up after DOM removal: %s", afterRemoval)
	}
	var got struct {
		Probe     string   `json:"probe"`
		NonceLeft bool     `json:"nonceLeft"`
		CSP       []string `json:"csp"`
	}
	if err := browser.evalInto(ctx, session, `({
		probe: document.getElementById('csp-probe').textContent,
		nonceLeft: document.documentElement.hasAttribute('data-nonce'),
		csp: window.__csp || []
	})`, &got); err != nil {
		return nil, "", false, err
	}
	return got.CSP, got.Probe, got.NonceLeft, nil
}
