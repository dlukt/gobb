package http

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
)

func TestModerationActionsBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the moderation browser test")
	}
	srv, fx, adapter, sessionToken := newWriteBrowserServer(t)
	ctx := context.Background()
	general := fx.Forums["general"]
	announcements := fx.Forums["announcements"]

	// Grant the logged-in fixture user (alice) moderator permissions on both forums.
	moderators, err := fx.Store.GetGroupBySlug(ctx, "moderators")
	if err != nil {
		t.Fatal(err)
	}
	aliceID := fx.Users["alice"].ID
	if err := fx.Store.EnsureUserGroup(ctx, aliceID, moderators.ID); err != nil {
		t.Fatal(err)
	}
	for _, board := range []store.Forum{general, announcements} {
		for _, permission := range []forum.Permission{forum.PermissionView, forum.PermissionModerate} {
			if err := fx.Store.EnsureForumPermission(ctx, board.ID, moderators.ID, string(permission)); err != nil {
				t.Fatal(err)
			}
		}
	}
	svc := forum.NewService(fx.Store)
	aliceViewer := fx.Users["alice"].Viewer()
	bobViewer := fx.Users["bob"].Viewer()
	created, err := svc.CreateTopic(ctx, aliceViewer, general.ID, "Browser moderation", "First browser body")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := svc.CreateReply(ctx, bobViewer, created.Topic.ID, "Reply browser body", nil)
	if err != nil {
		t.Fatal(err)
	}
	topicPath := topicHref(created.Topic)
	replyID := strconv.FormatInt(reply.Post.ID, 10)
	replyDeleteAction := "/mod/posts/" + replyID + "/delete"
	replyRestoreAction := "/mod/posts/" + replyID + "/restore"
	topicID := strconv.FormatInt(created.Topic.ID, 10)
	modTopicBase := "/mod/topics/" + topicID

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
		"source": `window.__modCSP = [];
document.addEventListener("securitypolicyviolation", e => {
  const violation = e.violatedDirective + " " + e.blockedURI;
  window.__modCSP.push(violation);
  try {
    const previous = JSON.parse(sessionStorage.getItem("__modCSP") || "[]");
    previous.push(violation);
    sessionStorage.setItem("__modCSP", JSON.stringify(previous));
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
	call("Page.navigate", map[string]any{"url": srv.URL + topicPath})
	wait(`document.readyState === "complete" && document.querySelector("h1")?.textContent === "Browser moderation" && !!document.querySelector('form[action="` + modTopicBase + `/pin"]')`)

	// Pin and lock through the moderation forms.
	run(`document.querySelector('form[action="` + modTopicBase + `/pin"]').requestSubmit()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Topic pinned.") && document.body.textContent.includes("Pinned") && document.body.textContent.includes("Unpin")`)
	run(`document.querySelector('form[action="` + modTopicBase + `/lock"]').requestSubmit()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Topic locked.") && document.body.textContent.includes("Locked") && document.body.textContent.includes("Unlock")`)

	// Delete and restore a reply, including the moderator placeholder state.
	run(`document.querySelector('form[action="` + replyDeleteAction + `"]').requestSubmit()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Post deleted.") && document.body.textContent.includes("This post was deleted.") && !!document.querySelector('form[action="` + replyRestoreAction + `"]')`)
	run(`document.querySelector('form[action="` + replyRestoreAction + `"]').requestSubmit()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Post restored.") && document.body.textContent.includes("Reply browser body")`)

	// Split the reply into a new topic in Announcements.
	run(`(() => {
		const details = document.getElementById("mod-split-panel");
		if (details) details.open = true;
		const form = document.getElementById("mod-split-form");
		form.elements.title.value = "Browser split";
		form.elements.forum_id.value = ` + strconv.FormatInt(announcements.ID, 10) + `;
		const checkbox = form.querySelector('input[name="post_ids"][value="` + replyID + `"]');
		checkbox.checked = true;
		form.requestSubmit();
	})()`)
	wait(`location.pathname.startsWith("/t/") && location.pathname.includes("-browser-split") && document.body.textContent.includes("Posts split into a new topic.") && document.body.textContent.includes("Browser split") && document.body.textContent.includes("Reply browser body")`)
	splitPath := ""
	var splitLocation struct {
		Pathname string `json:"pathname"`
	}
	if err := browser.evalInto(runCtx, session, `({pathname: location.pathname})`, &splitLocation); err != nil {
		t.Fatal(err)
	}
	splitPath = splitLocation.Pathname
	splitID := topicIDFromLocation(t, splitPath)
	splitTopicID := strconv.FormatInt(splitID, 10)

	// Merge the split topic back into the original topic.
	run(`(() => {
		const details = document.getElementById("mod-merge-panel");
		if (details) details.open = true;
		const form = document.getElementById("mod-merge-form");
		form.elements.target_topic_id.value = ` + topicID + `;
		form.requestSubmit();
	})()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Topics merged.") && document.body.textContent.includes("Reply browser body") && document.body.textContent.includes("Post #2")`)

	// Move to Announcements, delete the topic, then restore it from the forum list.
	run(`(() => {
		const details = document.getElementById("mod-move-panel");
		if (details) details.open = true;
		const form = document.getElementById("mod-move-form");
		form.elements.forum_id.value = ` + strconv.FormatInt(announcements.ID, 10) + `;
		form.requestSubmit();
	})()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Topic moved.")`)
	moved, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.ForumID != announcements.ID {
		t.Fatalf("browser move target forum = %d, want %d", moved.ForumID, announcements.ID)
	}
	const deletePanel = `document.getElementById("delete-topic-panel")`
	const deleteWarning = `document.body.innerText.includes("Deleting this topic hides the entire discussion, including any replies.")`
	wait(deletePanel + `?.open === false && !` + deleteWarning)
	run(deletePanel + `.querySelector("summary").click()`)
	wait(deletePanel + `.open && ` + deleteWarning)
	run(deletePanel + `.querySelector("summary").click()`)
	wait(deletePanel + `.open === false && !` + deleteWarning)
	run(deletePanel + `.querySelector("summary").click()`)
	run(`document.querySelector("#delete-topic-form button[type=submit]").click()`)
	forumPath := forumHref(announcements)
	wait(`location.pathname === ` + strconv.Quote(forumPath) + ` && document.body.textContent.includes("Topic deleted.") && document.body.textContent.includes("Browser moderation") && document.body.textContent.includes("Deleted") && !!document.querySelector('form[action="` + modTopicBase + `/restore"]')`)
	run(`document.querySelector('form[action="` + modTopicBase + `/restore"]').requestSubmit()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Topic restored.") && document.body.textContent.includes("First browser body") && document.body.textContent.includes("Reply browser body")`)

	// Ensure no CSP violations occurred during the moderation flows.
	var csp []string
	if err := browser.evalInto(runCtx, session, `JSON.parse(sessionStorage.getItem("__modCSP") || "[]")`, &csp); err != nil {
		t.Fatal(err)
	}
	if len(csp) != 0 {
		t.Fatalf("moderation page CSP violations = %v", csp)
	}
	_ = splitTopicID
	_ = strings.TrimSpace
}
