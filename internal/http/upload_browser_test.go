package http

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestUploadFormsBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the upload browser test")
	}
	srv, fx, adapter, sessionToken := newWriteBrowserServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	dir := t.TempDir()
	avatarPath := filepath.Join(dir, "browser-avatar.png")
	if err := os.WriteFile(avatarPath, httpAPNG(t, 300, 150), 0o600); err != nil {
		t.Fatal(err)
	}
	attachmentPath := filepath.Join(dir, "browser-notes.txt")
	if err := os.WriteFile(attachmentPath, []byte("browser attachment"), 0o600); err != nil {
		t.Fatal(err)
	}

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
			var state string
			_ = browser.evalInto(ctx, session, `JSON.stringify({
				href: location.href,
				text: document.body.textContent.slice(0, 500),
				csp: JSON.parse(sessionStorage.getItem("__uploadCSP") || "[]")
			})`, &state)
			t.Fatalf("browser condition failed: %s: %v; state: %s", expression, err, state)
		}
	}
	setInputFiles := func(selector string, files ...string) {
		t.Helper()
		var doc struct {
			Root struct {
				NodeID int `json:"nodeId"`
			} `json:"root"`
		}
		if err := browser.callSession(ctx, session, "DOM.getDocument", map[string]any{"depth": 0}, &doc); err != nil {
			t.Fatal(err)
		}
		var node struct {
			NodeID int `json:"nodeId"`
		}
		if err := browser.callSession(ctx, session, "DOM.querySelector", map[string]any{
			"nodeId": doc.Root.NodeID, "selector": selector,
		}, &node); err != nil {
			t.Fatal(err)
		}
		if node.NodeID == 0 {
			t.Fatalf("selector %s not found", selector)
		}
		if err := browser.callSession(ctx, session, "DOM.setFileInputFiles", map[string]any{
			"nodeId": node.NodeID, "files": files,
		}, nil); err != nil {
			t.Fatalf("setFileInputFiles(%s): %v", selector, err)
		}
	}

	call("Page.enable", map[string]any{})
	call("Network.enable", map[string]any{})
	call("DOM.enable", map[string]any{})
	call("Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source": `window.__uploadCSP = [];
document.addEventListener("securitypolicyviolation", e => {
  const violation = e.violatedDirective + " " + e.blockedURI;
  window.__uploadCSP.push(violation);
  try {
    const previous = JSON.parse(sessionStorage.getItem("__uploadCSP") || "[]");
    previous.push(violation);
    sessionStorage.setItem("__uploadCSP", JSON.stringify(previous));
  } catch (_) {}
});`,
	})
	if err := browser.callSession(ctx, session, "Network.setCookie", map[string]any{
		"name":     adapter.SessionCookieName(),
		"value":    sessionToken,
		"url":      srv.URL + "/",
		"path":     "/",
		"httpOnly": true,
		"sameSite": "Lax",
	}, nil); err != nil {
		t.Fatalf("set session cookie: %v", err)
	}

	// Upload an avatar from the profile settings form.
	aliceID := fx.Users["alice"].ID
	call("Page.navigate", map[string]any{"url": srv.URL + "/settings/profile"})
	wait(`document.readyState === "complete" && !!document.getElementById("profile-avatar")`)
	setInputFiles("#profile-avatar", avatarPath)
	run(`document.querySelector('form[action="/settings/profile"]').requestSubmit()`)
	wait(`location.pathname === "/settings/profile" && document.body.textContent.includes("Your profile has been updated.") && !!document.querySelector('img[src="/avatars/` + aliceID + `"]')`)
	profile, err := fx.Store.GetUserProfile(context.Background(), aliceID)
	if err != nil || profile.AvatarKey == nil {
		t.Fatalf("browser avatar upload profile = %+v, %v", profile, err)
	}

	// Upload an attachment from the new topic form.
	general := fx.Forums["general"]
	call("Page.navigate", map[string]any{"url": srv.URL + "/new-topic?forum=" + strconv.FormatInt(general.ID, 10)})
	wait(`document.readyState === "complete" && !!document.getElementById("topic-attachments")`)
	setInputFiles("#topic-attachments", attachmentPath)
	run(`(() => {
		const form = document.getElementById("new-topic-form");
		form.elements.title.value = "Browser upload topic";
		form.elements.body.value = "Topic body with a browser attachment";
		form.requestSubmit();
	})()`)
	wait(`location.pathname.startsWith("/t/") && document.body.textContent.includes("browser-notes.txt") && document.querySelector(".attachment-card") !== null`)
	topic, err := fx.Store.GetTopicBySlug(context.Background(), general.ID, "browser-upload-topic")
	if err != nil {
		t.Fatalf("browser upload topic lookup: %v", err)
	}
	posts, err := fx.Store.ListPostsByTopic(context.Background(), topic.ID, 10, 0)
	if err != nil || len(posts) != 1 {
		t.Fatalf("browser upload posts = %+v, %v", posts, err)
	}
	attachments, err := fx.Store.ListAttachmentsByPost(context.Background(), posts[0].ID)
	if err != nil || len(attachments) != 1 || attachments[0].OriginalName != "browser-notes.txt" {
		t.Fatalf("browser upload attachments = %+v, %v", attachments, err)
	}
	var csp []string
	if err := browser.evalInto(ctx, session, `JSON.parse(sessionStorage.getItem("__uploadCSP") || "[]")`, &csp); err != nil {
		t.Fatal(err)
	}
	if len(csp) != 0 {
		t.Fatalf("upload browser CSP violations = %v", csp)
	}
}
