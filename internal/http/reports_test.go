package http

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func grantHTTPModerator(t *testing.T, wf *writeFixture, userKey string, boards ...store.Forum) {
	t.Helper()
	ctx := context.Background()
	moderators := wf.board.Groups["moderators"]
	user, ok := wf.board.Users[userKey]
	if !ok {
		t.Fatalf("unknown fixture user %q", userKey)
	}
	if err := wf.board.Store.EnsureUserGroup(ctx, user.ID, moderators.ID); err != nil {
		t.Fatalf("add %s to moderators: %v", userKey, err)
	}
	for _, board := range boards {
		for _, permission := range []forum.Permission{forum.PermissionView, forum.PermissionModerate} {
			if err := wf.board.Store.EnsureForumPermission(ctx, board.ID, moderators.ID, string(permission)); err != nil {
				t.Fatalf("grant %s on forum %d: %v", permission, board.ID, err)
			}
		}
	}
}

func TestReportSubmissionHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		board := wf.board.Forums["general"]
		_, post := createHTTPTopic(t, wf, board, "Reportable topic", "Reportable **body**")
		reportPath := fmt.Sprintf("/posts/%d/report", post.ID)
		postPath := fmt.Sprintf("/p/%d", post.ID)

		// The topic page exposes a CSRF-protected report form to writers only.
		page := wf.alice.get("/t/" + strconv.FormatInt(post.TopicID, 10) + "-reportable-topic")
		if page.Code != http.StatusOK {
			t.Fatalf("topic page status = %d, body = %s", page.Code, page.Body.String())
		}
		mustContainAll(t, page.Body.String(),
			`action="`+reportPath+`"`,
			`aria-label="Report post #1"`,
			`name="reason"`,
			`name="details"`,
			`id="report-reason-`+strconv.FormatInt(post.ID, 10)+`"`,
			`name="csrf_token"`,
		)
		guest := newAccountClient(fx)
		guestPage := guest.get("/t/" + strconv.FormatInt(post.TopicID, 10) + "-reportable-topic")
		if guestPage.Code != http.StatusOK {
			t.Fatalf("guest topic page status = %d", guestPage.Code)
		}
		mustContainNone(t, guestPage.Body.String(), reportPath, `aria-label="Report post #1"`)

		if rec := guest.postForm(reportPath, url.Values{"reason": {"spam"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest report status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}
		if rec := wf.alice.postFormWithoutToken(reportPath, url.Values{"reason": {"spam"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("report without CSRF status = %d, want 403", rec.Code)
		}
		if rec := wf.alice.postForm("/posts/999999/report", url.Values{"reason": {"spam"}}); rec.Code != http.StatusNotFound {
			t.Fatalf("missing post report status = %d, want 404", rec.Code)
		}
		invalid := wf.alice.postForm(reportPath, url.Values{"reason": {"   "}})
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("empty reason status = %d, want 400, body=%s", invalid.Code, invalid.Body.String())
		}
		mustContainAll(t, invalid.Body.String(), "Enter a reason for the report.")
		tooLong := wf.alice.postForm(reportPath, url.Values{
			"reason":  {"spam"},
			"details": {strings.Repeat("d", forum.MaxReportDetailsRunes+1)},
		})
		if tooLong.Code != http.StatusBadRequest {
			t.Fatalf("long details status = %d, want 400", tooLong.Code)
		}

		fx.limiter.reset()
		rec := wf.alice.postForm(reportPath, url.Values{
			"reason":  {"spam"},
			"details": {"Repeated off-topic posts"},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != postPath {
			t.Fatalf("report submit status = %d location = %q body = %s", rec.Code, rec.Header().Get("Location"), rec.Body.String())
		}
		call := fx.limiter.lastCall()
		if call.key != "report:user:"+wf.aliceID || call.limit != 5 || call.window != time.Hour {
			t.Fatalf("report rate-limit call = %+v", call)
		}
		reports, total, err := fx.store.ListReportsPage(ctx, store.ReportFilter{
			Status: store.ReportStatusOpen, ViewerUserID: wf.board.Users["admin"].ID, Limit: 10,
		})
		if err != nil || total != 1 || len(reports) != 1 {
			t.Fatalf("stored reports = %+v/%d, %v", reports, total, err)
		}
		stored := reports[0].Report
		if stored.ReporterUserID != wf.aliceID || stored.TargetID != post.ID || stored.Reason != "spam" ||
			stored.Details != "Repeated off-topic posts" || stored.Status != store.ReportStatusOpen {
			t.Fatalf("stored report = %+v", stored)
		}

		// Rate limits apply before submission.
		fx.limiter.allow = false
		limited := wf.alice.postForm(reportPath, url.Values{"reason": {"spam"}})
		fx.limiter.allow = true
		if limited.Code != http.StatusTooManyRequests || limited.Header().Get("Retry-After") != "3600" {
			t.Fatalf("limited report status = %d retry=%q", limited.Code, limited.Header().Get("Retry-After"))
		}
		mustContainAll(t, limited.Body.String(), "Too many requests")

		// Unverified users cannot report.
		fx.registerUser(t, "unverified-report@example.com", "unverifiedreport", "TestPassword123!", false)
		unverified := loginAccountClient(t, fx, "unverified-report@example.com", "TestPassword123!")
		if rec := unverified.postForm(reportPath, url.Values{"reason": {"spam"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified report status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}

		// The permalink target resolves to the reported post anchor.
		permalink := wf.alice.get(postPath)
		if permalink.Code != http.StatusFound || !strings.HasSuffix(permalink.Header().Get("Location"), "#post-"+strconv.FormatInt(post.ID, 10)) {
			t.Fatalf("report redirect target = %d %q", permalink.Code, permalink.Header().Get("Location"))
		}
	})
}

func TestReportQueueHTTPAndPermissions(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		board := wf.board.Forums["general"]
		other := wf.createForum("report-other", false)
		topic, post := createHTTPTopic(t, wf, board, "Moderated report topic", "First post")
		_, otherPost := createHTTPTopic(t, wf, other, "Other report topic", "Other post")

		// Submit one report in general and one in the other forum.
		if rec := wf.alice.postForm(fmt.Sprintf("/posts/%d/report", post.ID), url.Values{
			"reason": {"spam"}, "details": {"Visible report details"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("submit general report status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := wf.alice.postForm(fmt.Sprintf("/posts/%d/report", otherPost.ID), url.Values{
			"reason": {"off-topic"}, "details": {"Other forum report details"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("submit other report status = %d, body = %s", rec.Code, rec.Body.String())
		}
		reports, total, err := fx.store.ListReportsPage(ctx, store.ReportFilter{
			Status: store.ReportStatusOpen, ViewerUserID: wf.board.Users["admin"].ID, Limit: 10,
		})
		if err != nil || total != 2 || len(reports) != 2 {
			t.Fatalf("open reports = %+v/%d, %v", reports, total, err)
		}
		reportByPost := map[int64]store.Report{}
		for _, listing := range reports {
			reportByPost[listing.PostID] = listing.Report
		}
		generalReport := reportByPost[post.ID]
		otherReport := reportByPost[otherPost.ID]

		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		guest := newAccountClient(fx)
		if rec := guest.get("/mod/reports"); rec.Code != http.StatusForbidden {
			t.Fatalf("guest GET /mod/reports status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}
		if rec := bob.get("/mod/reports"); rec.Code != http.StatusForbidden {
			t.Fatalf("non-moderator GET /mod/reports status = %d, want 403, body=%s", rec.Code, rec.Body.String())
		} else {
			mustContainAll(t, rec.Body.String(), "Permission denied")
		}
		fx.registerUser(t, "unverified-modqueue@example.com", "unverifiedmodqueue", "TestPassword123!", false)
		unverified := loginAccountClient(t, fx, "unverified-modqueue@example.com", "TestPassword123!")
		if rec := unverified.get("/mod/reports"); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified GET /mod/reports status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}

		grantHTTPModerator(t, wf, "bob", board)
		queue := bob.get("/mod/reports")
		if queue.Code != http.StatusOK {
			t.Fatalf("moderator GET /mod/reports status = %d, body = %s", queue.Code, queue.Body.String())
		}
		if got := queue.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("report queue Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, queue)
		mustContainAll(t, queue.Body.String(),
			"Report queue",
			"Only board administrators can create or revoke site-wide account, email, and IP bans.",
			"send the report number, a link to the reported post, and your reason to a board administrator by private message",
			`aria-current="page"`,
			"Report #"+strconv.FormatInt(generalReport.ID, 10),
			"Visible report details",
			"Moderated report topic",
			"General discussion",
			"Reported by",
			"alice",
			`href="/p/`+strconv.FormatInt(post.ID, 10)+`"`,
			`action="/mod/reports/`+strconv.FormatInt(generalReport.ID, 10)+`/resolve"`,
			`name="action"`,
			`value="resolve"`,
			`value="dismiss"`,
		)
		mustContainNone(t, queue.Body.String(),
			"Other forum report details",
			"Other report topic",
			"Report #"+strconv.FormatInt(otherReport.ID, 10),
		)
		emptyResolved := bob.get("/mod/reports?status=resolved")
		if emptyResolved.Code != http.StatusOK {
			t.Fatalf("resolved queue status = %d", emptyResolved.Code)
		}
		mustContainAll(t, emptyResolved.Body.String(), "No reports match this filter.")
		if rec := bob.get("/mod/reports?status=bogus"); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid status queue status = %d, want 400", rec.Code)
		}
		if rec := bob.get("/mod/reports?page=2"); rec.Code != http.StatusNotFound {
			t.Fatalf("out-of-range queue page status = %d, want 404", rec.Code)
		}

		// CSRF, action validation, and permission enforcement.
		resolvePath := "/mod/reports/" + strconv.FormatInt(generalReport.ID, 10) + "/resolve"
		if rec := bob.postFormWithoutToken(resolvePath, url.Values{"action": {"resolve"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("resolve without CSRF status = %d, want 403", rec.Code)
		}
		if rec := bob.postForm("/mod/reports/999999/resolve", url.Values{"action": {"resolve"}}); rec.Code != http.StatusNotFound {
			t.Fatalf("resolve missing report status = %d, want 404", rec.Code)
		}
		if rec := bob.postForm(resolvePath, url.Values{"action": {"bogus"}}); rec.Code != http.StatusBadRequest {
			t.Fatalf("resolve invalid action status = %d, want 400", rec.Code)
		}
		if rec := bob.postForm("/mod/reports/"+strconv.FormatInt(otherReport.ID, 10)+"/resolve", url.Values{"action": {"resolve"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("resolve unmoderated forum report status = %d, want 403", rec.Code)
		}
		resolvedRec := bob.postForm(resolvePath, url.Values{"action": {"resolve"}})
		if resolvedRec.Code != http.StatusSeeOther || resolvedRec.Header().Get("Location") != "/mod/reports" {
			t.Fatalf("resolve response = %d %q body=%s", resolvedRec.Code, resolvedRec.Header().Get("Location"), resolvedRec.Body.String())
		}
		resolved, err := fx.store.GetReportByID(ctx, generalReport.ID)
		if err != nil || resolved.Status != store.ReportStatusResolved || resolved.ResolvedBy == nil || *resolved.ResolvedBy != wf.bobID {
			t.Fatalf("resolved report = %+v, %v", resolved, err)
		}
		again := bob.postForm(resolvePath, url.Values{"action": {"dismiss"}})
		if again.Code != http.StatusConflict {
			t.Fatalf("second resolve status = %d, want 409", again.Code)
		}
		mustContainAll(t, again.Body.String(), "Report already handled")

		resolvedList := bob.get("/mod/reports?status=resolved")
		if resolvedList.Code != http.StatusOK {
			t.Fatalf("resolved queue after resolve status = %d", resolvedList.Code)
		}
		mustContainAll(t, resolvedList.Body.String(),
			"Report #"+strconv.FormatInt(generalReport.ID, 10),
			"Resolved",
			"Handled",
			"bob",
		)

		// Dismissing another report records the dismissed status.
		secondReport := store.Report{}
		secondReport, err = forum.NewService(fx.store).SubmitReport(ctx, wf.board.Users["alice"].Viewer(), post.ID, "duplicate", "")
		if err != nil {
			t.Fatal(err)
		}
		dismissRec := bob.postForm("/mod/reports/"+strconv.FormatInt(secondReport.ID, 10)+"/resolve", url.Values{"action": {"dismissed"}})
		if dismissRec.Code != http.StatusSeeOther {
			t.Fatalf("dismiss status = %d, body = %s", dismissRec.Code, dismissRec.Body.String())
		}
		dismissed, err := fx.store.GetReportByID(ctx, secondReport.ID)
		if err != nil || dismissed.Status != store.ReportStatusDismissed || dismissed.ResolvedBy == nil || *dismissed.ResolvedBy != wf.bobID {
			t.Fatalf("dismissed report = %+v, %v", dismissed, err)
		}

		// Admin report page shows all forums and can resolve/dismiss.
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		if rec := bob.get("/admin/reports"); rec.Code != http.StatusForbidden {
			t.Fatalf("moderator GET /admin/reports status = %d, want 403", rec.Code)
		}
		adminPage := admin.get("/admin/reports")
		if adminPage.Code != http.StatusOK {
			t.Fatalf("admin GET /admin/reports status = %d, body = %s", adminPage.Code, adminPage.Body.String())
		}
		mustContainAll(t, adminPage.Body.String(),
			"Administration",
			"Reports",
			"Other forum report details",
			"Report #"+strconv.FormatInt(otherReport.ID, 10),
			`action="/admin/reports/`+strconv.FormatInt(otherReport.ID, 10)+`/resolve"`,
		)
		mustContainNone(t, adminPage.Body.String(), "To request a ban or revocation")
		adminResolvePath := "/admin/reports/" + strconv.FormatInt(otherReport.ID, 10) + "/resolve"
		if rec := admin.postFormWithoutToken(adminResolvePath, url.Values{"action": {"resolve"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("admin resolve without CSRF status = %d, want 403", rec.Code)
		}
		adminResolve := admin.postForm(adminResolvePath, url.Values{"action": {"resolve"}})
		if adminResolve.Code != http.StatusSeeOther || adminResolve.Header().Get("Location") != "/admin/reports" {
			t.Fatalf("admin resolve response = %d %q body=%s", adminResolve.Code, adminResolve.Header().Get("Location"), adminResolve.Body.String())
		}
		resolvedOther, err := fx.store.GetReportByID(ctx, otherReport.ID)
		if err != nil || resolvedOther.Status != store.ReportStatusResolved {
			t.Fatalf("admin resolved other report = %+v, %v", resolvedOther, err)
		}
		// Unauthorized viewers cannot distinguish closed reports from open ones.
		closedUnauthorized := bob.postForm("/mod/reports/"+strconv.FormatInt(otherReport.ID, 10)+"/resolve", url.Values{"action": {"dismiss"}})
		if closedUnauthorized.Code != http.StatusForbidden {
			t.Fatalf("unauthorized closed report status = %d, want 403", closedUnauthorized.Code)
		}
		memberClosed := wf.alice.postForm("/mod/reports/"+strconv.FormatInt(generalReport.ID, 10)+"/resolve", url.Values{"action": {"resolve"}})
		if memberClosed.Code != http.StatusForbidden {
			t.Fatalf("member closed report status = %d, want 403", memberClosed.Code)
		}

		// Multi-page queues preserve the active status filter in pagination links.
		svc := forum.NewService(fx.store)
		aliceViewer := wf.board.Users["alice"].Viewer()
		for i := 0; i < 26; i++ {
			if _, err := svc.SubmitReport(ctx, aliceViewer, post.ID, "page report", ""); err != nil {
				t.Fatalf("SubmitReport paging %d: %v", i, err)
			}
		}
		pageOne := bob.get("/mod/reports?status=open")
		if pageOne.Code != http.StatusOK {
			t.Fatalf("queue page one status = %d", pageOne.Code)
		}
		mustContainAll(t, pageOne.Body.String(),
			"26 reports matching this view.",
			`href="/mod/reports?page=2"`,
		)
		pageTwo := bob.get("/mod/reports?status=open&page=2")
		if pageTwo.Code != http.StatusOK {
			t.Fatalf("queue page two status = %d", pageTwo.Code)
		}
		mustContainAll(t, pageTwo.Body.String(),
			`aria-label="Pagination"`,
			`href="/mod/reports"`,
		)
		if rec := bob.get("/mod/reports?status=open&page=3"); rec.Code != http.StatusNotFound {
			t.Fatalf("queue page three status = %d, want 404", rec.Code)
		}
		allOne := bob.get("/mod/reports?status=all")
		if allOne.Code != http.StatusOK {
			t.Fatalf("all queue page one status = %d", allOne.Code)
		}
		mustContainAll(t, allOne.Body.String(),
			"28 reports matching this view.",
			`href="/mod/reports?page=2&amp;status=all"`,
		)
		allTwo := bob.get("/mod/reports?status=all&page=2")
		if allTwo.Code != http.StatusOK {
			t.Fatalf("all queue page two status = %d", allTwo.Code)
		}
		mustContainAll(t, allTwo.Body.String(),
			`aria-label="Pagination"`,
			`href="/mod/reports?status=all"`,
		)

		// Removing moderator membership revokes queue access immediately.
		if err := fx.store.DeleteUserGroup(ctx, wf.bobID, wf.board.Groups["moderators"].ID); err != nil {
			t.Fatal(err)
		}
		revokedQueue := bob.get("/mod/reports")
		if revokedQueue.Code != http.StatusForbidden {
			t.Fatalf("revoked moderator GET /mod/reports status = %d, want 403", revokedQueue.Code)
		}

		// Audit entries exist for both moderator and admin actions.
		adminID := wf.board.Users["admin"].ID
		auditResolve, resolveTotal, err := fx.store.ListAuditPage(ctx, store.AuditFilter{
			Action: forum.ActionReportResolve, ViewerUserID: adminID, Limit: 10,
		})
		if err != nil || resolveTotal != 2 || len(auditResolve) != 2 {
			t.Fatalf("resolve audit entries = %+v/%d, %v", auditResolve, resolveTotal, err)
		}
		auditDismiss, dismissTotal, err := fx.store.ListAuditPage(ctx, store.AuditFilter{
			Action: forum.ActionReportDismiss, ViewerUserID: adminID, Limit: 10,
		})
		if err != nil || dismissTotal != 1 || len(auditDismiss) != 1 {
			t.Fatalf("dismiss audit entries = %+v/%d, %v", auditDismiss, dismissTotal, err)
		}
		_ = topic
	})
}

func TestReportResolutionDialogsAndDatastarHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		board := wf.board.Forums["general"]
		_, post := createHTTPTopic(t, wf, board, "Dialog report topic", "Dialog report body")
		grantHTTPModerator(t, wf, "bob", board)
		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)

		if rec := wf.alice.postForm(fmt.Sprintf("/posts/%d/report", post.ID), url.Values{
			"reason": {"spam"}, "details": {"Needs moderator attention"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("submit report status = %d, body = %s", rec.Code, rec.Body.String())
		}
		reports, _, err := fx.store.ListReportsPage(ctx, store.ReportFilter{
			Status: store.ReportStatusOpen, ViewerUserID: wf.board.Users["admin"].ID, Limit: 10,
		})
		if err != nil || len(reports) != 1 {
			t.Fatalf("open reports = %+v, %v", reports, err)
		}
		report := reports[0].Report
		reportID := strconv.FormatInt(report.ID, 10)
		resolvePath := "/mod/reports/" + reportID + "/resolve"

		queue := bob.get("/mod/reports")
		if queue.Code != http.StatusOK {
			t.Fatalf("queue status = %d, body = %s", queue.Code, queue.Body.String())
		}
		mustContainAll(t, queue.Body.String(),
			`id="report-queue"`,
			`id="report-resolve-`+reportID+`"`,
			`id="report-dismiss-`+reportID+`"`,
			`data-templ-controls="report-resolve-`+reportID+`"`,
			`data-templ-controls="report-dismiss-`+reportID+`"`,
			`aria-haspopup="dialog"`,
			`role="dialog"`,
			`data-on:submit="@post(&#39;`+resolvePath+`&#39;, {contentType: &#39;form&#39;, retry: &#39;never&#39;})"`,
			`name="return_status" value="open"`,
			`name="return_page" value="1"`,
			`<noscript>`,
		)
		mustContainNone(t, queue.Body.String(), "data-templ-open=\"true\"", "data-templ-default-open")

		bob.ensureCSRF()
		postDatastar := func(values url.Values) *httptest.ResponseRecorder {
			t.Helper()
			values.Set("csrf_token", bob.csrfToken)
			req := httptest.NewRequest(http.MethodPost, resolvePath, strings.NewReader(values.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Datastar-Request", "true")
			return bob.serve(req)
		}
		patch := postDatastar(url.Values{
			"action": {"resolve"}, "return_status": {"open"}, "return_page": {"1"},
		})
		if patch.Code != http.StatusOK {
			t.Fatalf("Datastar resolve status = %d, body = %s", patch.Code, patch.Body.String())
		}
		if got := patch.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
			t.Fatalf("Datastar resolve Content-Type = %q", got)
		}
		mustContainAll(t, patch.Body.String(),
			"datastar-patch-elements",
			"selector #report-queue",
			`id="report-queue"`,
			"Report resolved.",
			"No reports match this filter.",
			`role="status"`,
		)
		mustContainNone(t, patch.Body.String(), "<!DOCTYPE", "<html")
		resolved, err := fx.store.GetReportByID(ctx, report.ID)
		if err != nil || resolved.Status != store.ReportStatusResolved || resolved.ResolvedBy == nil || *resolved.ResolvedBy != wf.bobID {
			t.Fatalf("resolved report = %+v, %v", resolved, err)
		}

		// A stale dialog resolving an already-closed report patches the refreshed
		// queue with a notice instead of returning an unapplied status page.
		stale := postDatastar(url.Values{
			"action": {"resolve"}, "return_status": {"open"}, "return_page": {"1"},
		})
		if stale.Code != http.StatusOK || !strings.Contains(stale.Body.String(), "datastar-patch-elements") {
			t.Fatalf("stale Datastar resolve = %d %s", stale.Code, stale.Body.String())
		}
		mustContainAll(t, stale.Body.String(), "This report has already been resolved or dismissed.")

		// Dismissing another report through Datastar patches the queue again.
		second, err := forum.NewService(fx.store).SubmitReport(ctx, wf.board.Users["alice"].Viewer(), post.ID, "duplicate", "")
		if err != nil {
			t.Fatal(err)
		}
		resolvePath = "/mod/reports/" + strconv.FormatInt(second.ID, 10) + "/resolve"
		dismissedPatch := postDatastar(url.Values{
			"action": {"dismiss"}, "return_status": {"open"}, "return_page": {"1"},
		})
		if dismissedPatch.Code != http.StatusOK {
			t.Fatalf("Datastar dismiss status = %d, body = %s", dismissedPatch.Code, dismissedPatch.Body.String())
		}
		mustContainAll(t, dismissedPatch.Body.String(), "Report dismissed.", "datastar-patch-elements")
		dismissed, err := fx.store.GetReportByID(ctx, second.ID)
		if err != nil || dismissed.Status != store.ReportStatusDismissed {
			t.Fatalf("dismissed report = %+v, %v", dismissed, err)
		}
	})
}
