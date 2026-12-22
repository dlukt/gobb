package http

import (
	"context"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
)

func TestReportResolutionDialogsBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the report dialog browser test")
	}
	srv, fx, adapter, sessionToken := newWriteBrowserServer(t)
	ctx := context.Background()
	general := fx.Forums["general"]
	moderators, err := fx.Store.GetGroupBySlug(ctx, "moderators")
	if err != nil {
		t.Fatal(err)
	}
	aliceID := fx.Users["alice"].ID
	if err := fx.Store.EnsureUserGroup(ctx, aliceID, moderators.ID); err != nil {
		t.Fatal(err)
	}
	for _, permission := range []forum.Permission{forum.PermissionView, forum.PermissionModerate} {
		if err := fx.Store.EnsureForumPermission(ctx, general.ID, moderators.ID, string(permission)); err != nil {
			t.Fatal(err)
		}
	}
	svc := forum.NewService(fx.Store)
	created, err := svc.CreateTopic(ctx, fx.Users["alice"].Viewer(), general.ID, "Browser report topic", "First browser report body")
	if err != nil {
		t.Fatal(err)
	}
	first, err := svc.SubmitReport(ctx, fx.Users["bob"].Viewer(), created.Post.ID, "spam", "First browser report")
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.SubmitReport(ctx, fx.Users["bob"].Viewer(), created.Post.ID, "duplicate", "Second browser report")
	if err != nil {
		t.Fatal(err)
	}
	firstID := strconv.FormatInt(first.ID, 10)
	secondID := strconv.FormatInt(second.ID, 10)
	firstResolveDialog := "report-resolve-" + firstID
	firstResolveTrigger := `[data-templ-controls="` + firstResolveDialog + `"]`
	secondDismissDialog := "report-dismiss-" + secondID
	secondDismissTrigger := `[data-templ-controls="` + secondDismissDialog + `"]`

	runCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, chrome,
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
	wsURL, err := waitDevtools(runCtx, stderr)
	if err != nil {
		t.Fatal(err)
	}
	browser, err = dialCDP(runCtx, wsURL)
	if err != nil {
		t.Fatal(err)
	}
	var target struct {
		TargetID string `json:"targetId"`
	}
	if err := browser.call(runCtx, "Target.createTarget", map[string]any{"url": "about:blank"}, &target); err != nil {
		t.Fatal(err)
	}
	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := browser.call(runCtx, "Target.attachToTarget", map[string]any{
		"targetId": target.TargetID, "flatten": true,
	}, &attached); err != nil {
		t.Fatal(err)
	}
	session := attached.SessionID
	call := func(method string, params map[string]any) {
		t.Helper()
		if err := browser.callSession(runCtx, session, method, params, nil); err != nil {
			t.Fatal(err)
		}
	}
	run := func(expression string) {
		t.Helper()
		if err := browser.eval(runCtx, session, expression); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(expression string) {
		t.Helper()
		if err := browser.waitExpr(runCtx, session, expression); err != nil {
			t.Fatal(err)
		}
	}
	call("Page.enable", map[string]any{})
	call("Network.enable", map[string]any{})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__reportCSP = [];
document.addEventListener("securitypolicyviolation", e => {
  const violation = e.violatedDirective + " " + e.blockedURI;
  window.__reportCSP.push(violation);
  try {
    const previous = JSON.parse(sessionStorage.getItem("__reportCSP") || "[]");
    previous.push(violation);
    sessionStorage.setItem("__reportCSP", JSON.stringify(previous));
  } catch (_) {}
});`,
	})
	if err := browser.callSession(runCtx, session, "Network.setCookie", map[string]any{
		"name":     adapter.SessionCookieName(),
		"value":    sessionToken,
		"url":      srv.URL + "/",
		"path":     "/",
		"httpOnly": true,
		"sameSite": "Lax",
	}, nil); err != nil {
		t.Fatalf("set session cookie: %v", err)
	}
	call("Page.navigate", map[string]any{"url": srv.URL + "/mod/reports"})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "Report queue" && !!document.querySelector(` + strconv.Quote(firstResolveTrigger) + `) && !!document.querySelector(` + strconv.Quote(secondDismissTrigger) + `)`)
	wait(`document.querySelectorAll("[data-templ-portal]").length >= 4 && [...document.querySelectorAll("[data-templ-portal]")].every(p => p.hidden)`)

	dialogOpen := func(dialogID string) string {
		return `(() => {
			const d = document.getElementById(` + strconv.Quote(dialogID) + `);
			if (!d) return false;
			const portal = d.closest("[data-base-ui-portal]");
			if (!portal || portal.hidden) return false;
			const title = d.querySelector("[data-slot=dialog-title]");
			const desc = d.querySelector("[data-slot=dialog-description]");
			return !!title && d.getAttribute("aria-labelledby") === title.id &&
				!!desc && d.getAttribute("aria-describedby") === desc.id &&
				!!document.activeElement && d.contains(document.activeElement);
		})()`
	}
	dialogClosed := func(dialogID string) string {
		return `(() => {
			const d = document.getElementById(` + strconv.Quote(dialogID) + `);
			if (!d) return true;
			const portal = d.closest("[data-base-ui-portal]");
			return !portal || portal.hidden;
		})()`
	}

	// Open the resolve dialog, verify ARIA/focus wiring, trap Tab, and close
	// with Escape returning focus to the trigger.
	run(`document.querySelector(` + strconv.Quote(firstResolveTrigger) + `).click()`)
	wait(dialogOpen(firstResolveDialog))
	wait(`document.getElementById(` + strconv.Quote(firstResolveDialog) + `)?.getAttribute("aria-modal") === "true"`)
	for i := 0; i < 4; i++ {
		if err := pressKey(runCtx, browser, session, "Tab", "Tab", 9, ""); err != nil {
			t.Fatal(err)
		}
		wait(dialogOpen(firstResolveDialog))
	}
	if err := pressKey(runCtx, browser, session, "Escape", "Escape", 27, ""); err != nil {
		t.Fatal(err)
	}
	wait(dialogClosed(firstResolveDialog) + ` && document.activeElement === document.querySelector(` + strconv.Quote(firstResolveTrigger) + `)`)

	// Reopen and verify the explicit close button also unmounts the dialog.
	run(`document.querySelector(` + strconv.Quote(firstResolveTrigger) + `).click()`)
	wait(dialogOpen(firstResolveDialog))
	run(`document.querySelector('#` + firstResolveDialog + ` [data-templ-dialog-close="` + firstResolveDialog + `"]').click()`)
	wait(dialogClosed(firstResolveDialog))

	// Confirm resolve through Datastar; the queue patches in place, the dialog
	// portal unmounts, and no navigation occurs.
	run(`document.querySelector(` + strconv.Quote(firstResolveTrigger) + `).click()`)
	wait(dialogOpen(firstResolveDialog))
	run(`document.querySelector('#` + firstResolveDialog + ` button[type="submit"]').click()`)
	wait(`location.pathname === "/mod/reports" && document.getElementById("report-queue")?.textContent.includes("Report resolved.") && !document.getElementById("report-queue")?.textContent.includes("Report #` + firstID + `") && !document.getElementById(` + strconv.Quote(firstResolveDialog) + `)`)
	resolved, err := fx.Store.GetReportByID(ctx, first.ID)
	if err != nil || resolved.Status != store.ReportStatusResolved || resolved.ResolvedBy == nil || *resolved.ResolvedBy != aliceID {
		t.Fatalf("resolved report = %+v, %v", resolved, err)
	}

	// Confirm dismiss on the second report through its own dialog.
	run(`document.querySelector(` + strconv.Quote(secondDismissTrigger) + `).click()`)
	wait(dialogOpen(secondDismissDialog))
	run(`document.querySelector('#` + secondDismissDialog + ` button[type="submit"]').click()`)
	wait(`location.pathname === "/mod/reports" && document.getElementById("report-queue")?.textContent.includes("Report dismissed.") && document.getElementById("report-queue")?.textContent.includes("No reports match this filter.") && !document.getElementById(` + strconv.Quote(secondDismissDialog) + `)`)
	dismissed, err := fx.Store.GetReportByID(ctx, second.ID)
	if err != nil || dismissed.Status != store.ReportStatusDismissed || dismissed.ResolvedBy == nil || *dismissed.ResolvedBy != aliceID {
		t.Fatalf("dismissed report = %+v, %v", dismissed, err)
	}

	var csp []string
	if err := browser.evalInto(runCtx, session, `JSON.parse(sessionStorage.getItem("__reportCSP") || "[]")`, &csp); err != nil {
		t.Fatal(err)
	}
	if len(csp) != 0 {
		t.Fatalf("report dialog CSP violations = %v", csp)
	}
}
