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

func TestCommunityTogglesAndNotificationBadgeBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the community browser test")
	}
	srv, fx, adapter, sessionToken := newWriteBrowserServer(t)
	ctx := context.Background()
	topic := fx.Topics["recent"]
	topicPath := topicHref(topic)
	svc := forum.NewService(fx.Store)
	if _, err := svc.CreateReply(ctx, fx.Users["bob"].Viewer(), topic.ID, "@alice browser mention", nil); err != nil {
		t.Fatal(err)
	}

	bookmarkPath := "/topics/" + strconv.FormatInt(topic.ID, 10) + "/bookmark"
	subscribePath := "/topics/" + strconv.FormatInt(topic.ID, 10) + "/subscribe"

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
			var state string
			_ = browser.evalInto(runCtx, session, `JSON.stringify({
				href: location.href,
				actions: document.getElementById("topic-actions")?.textContent,
				panel: document.getElementById("notifications-panel")?.textContent,
				badge: document.getElementById("notification-badge")?.outerHTML,
				csp: JSON.parse(sessionStorage.getItem("__communityCSP") || "[]")
			})`, &state)
			t.Fatalf("browser condition failed: %s: %v; state: %s", expression, err, state)
		}
	}
	call("Page.enable", map[string]any{})
	call("Network.enable", map[string]any{})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__communityCSP = [];
document.addEventListener("securitypolicyviolation", e => {
  const violation = e.violatedDirective + " " + e.blockedURI;
  window.__communityCSP.push(violation);
  try {
    const previous = JSON.parse(sessionStorage.getItem("__communityCSP") || "[]");
    previous.push(violation);
    sessionStorage.setItem("__communityCSP", JSON.stringify(previous));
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

	// The navigation badge reflects the unread mention notification.
	call("Page.navigate", map[string]any{"url": srv.URL + "/"})
	wait(`document.readyState === "complete" && document.getElementById("notification-badge")?.getAttribute("aria-label") === "1 unread notifications"`)

	// Topic bookmark and subscription toggles patch in place without navigation.
	call("Page.navigate", map[string]any{"url": srv.URL + topicPath})
	wait(`document.readyState === "complete" && !!document.querySelector('#topic-actions form[action="` + bookmarkPath + `"] button[type="submit"]')`)
	run(`document.querySelector('#topic-actions form[action="` + bookmarkPath + `"] button[type="submit"]').click()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` &&
		document.querySelector('#topic-actions form[action="` + bookmarkPath + `"] button[type="submit"]')?.textContent.trim() === "Remove bookmark" &&
		document.getElementById("topic-actions")?.textContent.includes("Topic bookmarked.")`)
	if _, err := fx.Store.GetBookmark(ctx, fx.Users["alice"].ID, topic.ID); err != nil {
		t.Fatalf("browser bookmark not stored: %v", err)
	}
	run(`document.querySelector('#topic-actions form[action="` + bookmarkPath + `"] button[type="submit"]').click()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` &&
		document.querySelector('#topic-actions form[action="` + bookmarkPath + `"] button[type="submit"]')?.textContent.trim() === "Bookmark" &&
		document.getElementById("topic-actions")?.textContent.includes("Bookmark removed.")`)
	if _, err := fx.Store.GetBookmark(ctx, fx.Users["alice"].ID, topic.ID); err != store.ErrNotFound {
		t.Fatalf("browser bookmark removal = %v, want ErrNotFound", err)
	}

	run(`document.querySelector('#topic-actions form[action="` + subscribePath + `"] button[type="submit"]').click()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` &&
		document.querySelector('#topic-actions form[action="` + subscribePath + `"] button[type="submit"]')?.textContent.trim() === "Unsubscribe" &&
		document.getElementById("topic-actions")?.textContent.includes("Subscribed to topic.")`)
	if _, err := fx.Store.GetTopicSubscription(ctx, fx.Users["alice"].ID, topic.ID); err != nil {
		t.Fatalf("browser subscription not stored: %v", err)
	}

	// Mark-read through Datastar updates the notification list and nav badge.
	call("Page.navigate", map[string]any{"url": srv.URL + "/notifications"})
	wait(`document.readyState === "complete" && document.querySelector("#notifications-panel form[action$=\"/read\"] button[type=\"submit\"]") !== null && document.getElementById("notification-badge")?.getAttribute("aria-label") === "1 unread notifications"`)
	run(`document.querySelector('#notifications-panel form[action$="/read"] button[type="submit"]').click()`)
	wait(`location.pathname === "/notifications" &&
		document.getElementById("notifications-panel")?.textContent.includes("Notification marked as read.") &&
		document.getElementById("notifications-panel")?.textContent.includes("0 unread") &&
		document.getElementById("notification-badge")?.hasAttribute("hidden")`)
	notifications, err := fx.Store.ListNotificationsByUser(ctx, fx.Users["alice"].ID)
	if err != nil || len(notifications) != 1 || notifications[0].ReadAt == nil {
		t.Fatalf("browser mark-read notifications = %+v, %v", notifications, err)
	}
	var csp []string
	if err := browser.evalInto(runCtx, session, `JSON.parse(sessionStorage.getItem("__communityCSP") || "[]")`, &csp); err != nil {
		t.Fatal(err)
	}
	if len(csp) != 0 {
		t.Fatalf("community browser CSP violations = %v", csp)
	}
}
