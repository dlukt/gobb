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

func TestModerationActionsBrowser(t *testing.T) {
	chrome := findChrome(t)
	if chrome == "" {
		t.Skip("Chromium is unavailable; set CHROME to run the moderation browser test")
	}
	srv, fx, adapter, sessionToken := newWriteBrowserServer(t)
	ctx := context.Background()
	general := fx.Forums["general"]
	announcements := fx.Forums["announcements"]
	if err := fx.Store.SetSetting(ctx, "pagination.posts_per_page", "2"); err != nil {
		t.Fatal(err)
	}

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
	if _, err := svc.CreateReply(ctx, bobViewer, created.Topic.ID, "Unselected middle reply", nil); err != nil {
		t.Fatal(err)
	}
	last, err := svc.CreateReply(ctx, bobViewer, created.Topic.ID, "Last browser reply with \x60<em id=split-excerpt-probe>markup</em>\x60", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateTopic(ctx, fx.Users["admin"].Viewer(), fx.Forums["private"].ID, "Browser moderation private target", "Hidden from the merge picker."); err != nil {
		t.Fatal(err)
	}
	topicPath := topicHref(created.Topic)
	replyID := strconv.FormatInt(reply.Post.ID, 10)
	lastID := strconv.FormatInt(last.Post.ID, 10)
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

	// Select one reply on each page, then return to the first page to confirm.
	run(`document.querySelector('a[href="` + modTopicBase + `/split"]').click()`)
	wait(`location.pathname === ` + strconv.Quote(modTopicBase+"/split") + ` && document.querySelector('#mod-split-form input[type=checkbox][value="` + replyID + `"]')?.closest("label").textContent.includes("Post #2 by bob")`)
	run(`(() => {
		const form = document.getElementById("mod-split-form");
		form.elements.title.value = "Browser split";
		form.elements.forum_id.value = ` + strconv.FormatInt(announcements.ID, 10) + `;
		form.querySelector('input[type=checkbox][value="` + replyID + `"]').click();
		form.querySelector('button[name=selection_page][value="2"]').click();
	})()`)
	wait(`(() => {
		const form = document.getElementById("mod-split-form");
		const choice = form?.querySelector('input[type=checkbox][value="` + lastID + `"]')?.closest("label");
		return choice?.textContent.includes("Post #4 by bob") &&
			choice.textContent.includes("<em id=split-excerpt-probe>markup</em>") &&
			!choice.querySelector("#split-excerpt-probe") &&
			form.textContent.includes("1 selected on other pages") &&
			form.elements.title.value === "Browser split" &&
			form.elements.forum_id.value === "` + strconv.FormatInt(announcements.ID, 10) + `";
	})()`)
	run(`document.querySelector('#mod-split-form input[type=checkbox][value="` + lastID + `"]').click();
		document.querySelector('#mod-split-form button[name=selection_page][value="1"]').click()`)
	wait(`document.querySelector('#mod-split-form input[type=checkbox][value="` + replyID + `"]')?.checked &&
		document.querySelector('#mod-split-form input[type=hidden][name=post_ids][value="` + lastID + `"]') &&
		document.querySelector('#mod-split-form')?.textContent.includes("1 selected on other pages")`)
	run(`document.querySelector('#mod-split-form button[type=submit]:not([name])').click()`)
	wait(`location.pathname.startsWith("/t/") && location.pathname.includes("-browser-split") &&
		document.body.textContent.includes("Posts split into a new topic.") &&
		document.body.textContent.includes("Reply browser body") && document.body.textContent.includes("Last browser reply")`)
	var splitPath string
	if err := browser.evalInto(runCtx, session, `location.pathname`, &splitPath); err != nil {
		t.Fatal(err)
	}
	splitID := topicIDFromLocation(t, splitPath)
	checkPermalinks := func(path, query string) {
		t.Helper()
		for _, id := range []string{replyID, lastID} {
			call("Page.navigate", map[string]any{"url": srv.URL + "/p/" + id})
			wait(`location.pathname === ` + strconv.Quote(path) + ` && location.search === ` + strconv.Quote(query) + `
				&& location.hash === "#post-` + id + `" && !!document.getElementById("post-` + id + `")`)
		}
	}
	checkPermalinks(splitPath, "")

	// Search allowed destinations, review both topics, then explicitly confirm.
	mergePath := topicModerationPath(splitID, "merge")
	run(`document.querySelector('a[href="` + mergePath + `"]').click()`)
	wait(`location.pathname === ` + strconv.Quote(mergePath) + ` && !!document.getElementById("mod-merge-search") && !document.getElementById("mod-merge-form")`)
	run(`document.getElementById("mod-merge-query").value = "bRoWsEr MoDeRaTiOn";
		document.querySelector('#mod-merge-search button[type=submit]').click()`)
	wait(`new URLSearchParams(location.search).get("q") === "bRoWsEr MoDeRaTiOn" &&
		document.querySelector('ul[aria-label="Destination topics"] a[aria-label="Preview merge into Browser moderation"]') &&
		!document.body.textContent.includes("Browser moderation private target")`)
	run(`document.querySelector('a[aria-label="Preview merge into Browser moderation"]').click()`)
	wait(`document.querySelector('#mod-merge-form input[name=target_topic_id]')?.value === "` + topicID + `" &&
		document.querySelector("main dl")?.textContent.includes("Browser split") &&
		document.querySelector("main dl")?.textContent.includes("Browser moderation") &&
		document.querySelector("main dl")?.textContent.includes("Announcements") &&
		document.querySelector("main dl")?.textContent.includes("General discussion") &&
		document.querySelector('#mod-merge-form button[type=submit]')?.textContent.includes("Confirm merge")`)
	splitBeforeMerge, err := fx.Store.GetTopicByID(ctx, splitID)
	if err != nil || splitBeforeMerge.MergedIntoTopicID != nil {
		t.Fatalf("preview changed the source topic: %+v, %v", splitBeforeMerge, err)
	}
	run(`document.querySelector('#mod-merge-form button[type=submit]').click()`)
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Topics merged.") && document.body.textContent.includes("Unselected middle reply")`)
	checkPermalinks(topicPath, "?page=2")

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
	wait(`location.pathname === ` + strconv.Quote(topicPath) + ` && document.body.textContent.includes("Topic restored.") && document.body.textContent.includes("First browser body") && document.body.textContent.includes("Unselected middle reply")`)

	// Ensure no CSP violations occurred during the moderation flows.
	var csp []string
	if err := browser.evalInto(runCtx, session, `JSON.parse(sessionStorage.getItem("__modCSP") || "[]")`, &csp); err != nil {
		t.Fatal(err)
	}
	if len(csp) != 0 {
		t.Fatalf("moderation page CSP violations = %v", csp)
	}
}
