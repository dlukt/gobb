package http

import (
	"context"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestBoardPagesBrowserSmoke(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the board browser smoke")
	}
	fx := newBoardFixture(t)
	srv := httptest.NewServer(fx.handler)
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
	if err := browser.call(ctx, "Target.attachToTarget", map[string]any{
		"targetId": target.TargetID, "flatten": true,
	}, &attached); err != nil {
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
		if err := browser.eval(ctx, session, expression); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(ctx, session, expression); err != nil {
			t.Fatal(err)
		}
	}
	call("Page.enable", map[string]any{})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__boardCSP = [];
document.addEventListener("securitypolicyviolation", e =>
  window.__boardCSP.push(e.violatedDirective + " " + e.blockedURI));`,
	})
	call("Page.navigate", map[string]any{"url": srv.URL + "/"})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "gobb"`)
	wait(`document.querySelector('nav[aria-label="Breadcrumb"]')?.textContent.includes("Board index")`)

	generalHref := forumHref(fx.forums["general"])
	categoryPath := categoryHref(fx.categories["general"])
	var home struct {
		Title       string   `json:"title"`
		ForumLinks  []string `json:"forumLinks"`
		HasLastPost bool     `json:"hasLastPost"`
		CSP         []string `json:"csp"`
	}
	if err := browser.evalInto(ctx, session, `({
		title: document.title,
		forumLinks: [...document.querySelectorAll('a[href^="/f/"]')].map(a => a.getAttribute("href")),
		hasLastPost: document.body.textContent.includes("Recent discussion") && document.body.textContent.includes("bob"),
		csp: window.__boardCSP || []
	})`, &home); err != nil {
		t.Fatal(err)
	}
	if home.Title != "gobb" {
		t.Fatalf("home title = %q, want gobb", home.Title)
	}
	if !slices.Contains(home.ForumLinks, generalHref) {
		t.Fatalf("home forum links = %v, missing %q", home.ForumLinks, generalHref)
	}
	if !home.HasLastPost {
		t.Fatal("home did not render the last-post summary")
	}
	if len(home.CSP) != 0 {
		t.Fatalf("home CSP violations = %v", home.CSP)
	}
	wait(`getComputedStyle(document.querySelector(".forum-index-columns")).display === "grid"`)
	call("Emulation.setDeviceMetricsOverride", map[string]any{
		"width": 320, "height": 800, "deviceScaleFactor": 1, "mobile": true,
	})
	wait(`getComputedStyle(document.querySelector(".forum-index-columns")).display === "none" &&
		document.documentElement.scrollWidth === document.documentElement.clientWidth &&
		[...document.querySelectorAll(".forum-index-count")].some(count => count.innerText.trim() === "4 topics")`)
	call("Emulation.clearDeviceMetricsOverride", nil)

	run(`const search = document.querySelector("#board-search"); search.value = "discussion"; search.form.requestSubmit()`)
	wait(`location.pathname + location.search === "/search?q=discussion" && document.querySelector("h1")?.textContent === "Search"`)
	call("Page.navigate", map[string]any{"url": srv.URL + "/"})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "gobb"`)

	run(`document.querySelector('a[href="` + generalHref + `"]').click()`)
	wait(`location.pathname === "` + forumHref(fx.forums["general"]) + `" && document.querySelector("h1")?.textContent === "General discussion" && document.querySelectorAll("tbody tr").length === 2`)
	var forumState struct {
		Headers []string `json:"headers"`
		Rows    []string `json:"rows"`
		Next    string   `json:"next"`
		CSP     []string `json:"csp"`
	}
	if err := browser.evalInto(ctx, session, `({
		headers: [...document.querySelectorAll("thead th")].map(th => th.textContent.trim()),
		rows: [...document.querySelectorAll("tbody tr")].map(tr => tr.textContent),
		next: document.querySelector('a[rel="next"]')?.getAttribute("href") || "",
		csp: window.__boardCSP || []
	})`, &forumState); err != nil {
		t.Fatal(err)
	}
	for _, header := range []string{"Topic", "Author", "Replies", "Views", "Last post"} {
		if !slices.Contains(forumState.Headers, header) {
			t.Fatalf("forum headers = %v, missing %q", forumState.Headers, header)
		}
	}
	rowText := strings.Join(forumState.Rows, " | ")
	if !strings.Contains(rowText, "Pinned rules") || !strings.Contains(rowText, "Recent discussion") {
		t.Fatalf("forum rows = %q", rowText)
	}
	if forumState.Next != generalHref+"?page=2" {
		t.Fatalf("next link = %q, want %q", forumState.Next, generalHref+"?page=2")
	}
	if len(forumState.CSP) != 0 {
		t.Fatalf("forum CSP violations = %v", forumState.CSP)
	}

	run(`document.querySelector('a[rel="next"]').click()`)
	wait(`location.pathname + location.search === "` + generalHref + `?page=2" && document.querySelector("h1")?.textContent === "General discussion" && document.body.textContent.includes("Middle topic") && !document.body.textContent.includes("Pinned rules")`)
	var prevHref string
	if err := browser.evalInto(ctx, session, `document.querySelector('a[rel="prev"]')?.getAttribute("href") || ""`, &prevHref); err != nil {
		t.Fatal(err)
	}
	if prevHref != generalHref {
		t.Fatalf("prev link = %q, want %q", prevHref, generalHref)
	}

	run(`[...document.querySelectorAll('nav[aria-label="Breadcrumb"] a')].find(a => a.getAttribute("href")?.startsWith("/c/"))?.click()`)
	wait(`location.pathname === "` + categoryPath + `" && document.querySelector("h1")?.textContent === "General" && document.body.textContent.includes("General discussion")`)
	var categoryCSP []string
	if err := browser.evalInto(ctx, session, `window.__boardCSP || []`, &categoryCSP); err != nil {
		t.Fatal(err)
	}
	if len(categoryCSP) != 0 {
		t.Fatalf("category CSP violations = %v", categoryCSP)
	}
}
