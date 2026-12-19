package forum_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestReportsFlowPermissionsAndAudit(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Reported forum", "reported-forum", false)
		other := addWriteForum(t, fx, "Other forum", "other-forum", false)
		moderator := makeModerator(t, fx, "bob", board)
		alice := fx.Users["alice"].Viewer()
		admin := fx.Users["admin"].Viewer()
		guest := fx.Viewers["guest"]
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID
		adminID := fx.Users["admin"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Report target", "First body")
		if err != nil {
			t.Fatal(err)
		}
		replyBob, err := svc.CreateReply(ctx, fx.Users["bob"].Viewer(), created.Topic.ID, "Bob reply", nil)
		if err != nil {
			t.Fatal(err)
		}
		otherTopic, err := svc.CreateTopic(ctx, alice, other.ID, "Other report target", "Other body")
		if err != nil {
			t.Fatal(err)
		}
		noView := addPermissionlessForum(t, fx, "No view", "no-view")
		noViewTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID: noView.ID, AuthorUserID: aliceID, Title: "Hidden report target", Slug: "hidden-report-target",
		})
		if err != nil {
			t.Fatal(err)
		}
		noViewPost, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID: noViewTopic.ID, ForumID: noView.ID, AuthorUserID: aliceID,
			PostNumber: 1, BodyMD: "Hidden", BodyHTML: "<p>Hidden</p>",
		})
		if err != nil {
			t.Fatal(err)
		}

		// Validation and submission permissions.
		if _, err := svc.SubmitReport(ctx, guest, created.Post.ID, "spam", ""); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest SubmitReport error = %v, want ErrForbidden", err)
		}
		if _, err := svc.SubmitReport(ctx, alice, 999999, "spam", ""); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing post SubmitReport error = %v, want ErrNotFound", err)
		}
		if _, err := svc.SubmitReport(ctx, alice, noViewPost.ID, "spam", ""); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("hidden forum SubmitReport error = %v, want ErrForbidden", err)
		}
		for name, tc := range map[string]struct {
			reason  string
			details string
		}{
			"empty_reason":    {reason: "   "},
			"long_reason":     {reason: strings.Repeat("r", forum.MaxReportReasonRunes+1)},
			"newline_reason":  {reason: "bad\nreason"},
			"control_reason":  {reason: "bad\x00reason"},
			"long_details":    {reason: "spam", details: strings.Repeat("d", forum.MaxReportDetailsRunes+1)},
			"control_details": {reason: "spam", details: "bad\x00details"},
		} {
			if _, err := svc.SubmitReport(ctx, alice, created.Post.ID, tc.reason, tc.details); !errors.Is(err, forum.ErrValidation) {
				t.Fatalf("%s SubmitReport error = %v, want ErrValidation", name, err)
			}
		}

		report, err := svc.SubmitReport(ctx, alice, created.Post.ID, "  spam  ", "  repeated **off-topic** posts  ")
		if err != nil {
			t.Fatalf("SubmitReport: %v", err)
		}
		if report.ID == 0 || report.ReporterUserID != aliceID || report.TargetType != store.ReportTargetPost ||
			report.TargetID != created.Post.ID || report.Reason != "spam" ||
			report.Details != "repeated **off-topic** posts" || report.Status != store.ReportStatusOpen ||
			report.ResolvedBy != nil || report.ResolvedAt != nil || report.CreatedAt.IsZero() {
			t.Fatalf("submitted report = %+v", report)
		}

		// Reporting a deleted post is hidden.
		if _, err := svc.ModerateDeletePost(ctx, moderator, replyBob.Post.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SubmitReport(ctx, alice, replyBob.Post.ID, "spam", ""); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("deleted post SubmitReport error = %v, want ErrNotFound", err)
		}

		otherReport, err := svc.SubmitReport(ctx, alice, otherTopic.Post.ID, "harassment", "other forum")
		if err != nil {
			t.Fatalf("SubmitReport other forum: %v", err)
		}

		// Queue visibility follows moderator permissions, while admins see all.
		for name, viewer := range map[string]*auth.Viewer{"guest": guest, "member": alice} {
			if _, err := svc.ListReports(ctx, viewer, "open", 1, 25); !errors.Is(err, forum.ErrForbidden) {
				t.Fatalf("%s ListReports error = %v, want ErrForbidden", name, err)
			}
		}
		modQueue, err := svc.ListReports(ctx, moderator, "open", 1, 25)
		if err != nil {
			t.Fatalf("moderator ListReports: %v", err)
		}
		if modQueue.Total != 1 || len(modQueue.Reports) != 1 || modQueue.Reports[0].Report.ID != report.ID ||
			modQueue.Reports[0].PostID != created.Post.ID || modQueue.Reports[0].TopicTitle != "Report target" {
			t.Fatalf("moderator queue = %+v", modQueue)
		}
		adminQueue, err := svc.ListReports(ctx, admin, "open", 1, 25)
		if err != nil {
			t.Fatalf("admin ListReports: %v", err)
		}
		if adminQueue.Total != 2 || len(adminQueue.Reports) != 2 {
			t.Fatalf("admin queue = %+v", adminQueue)
		}
		if _, err := svc.ListReports(ctx, admin, "bogus", 1, 25); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("invalid status ListReports error = %v, want ErrValidation", err)
		}
		pageOne, err := svc.ListReports(ctx, admin, "open", 1, 1)
		if err != nil || pageOne.Total != 2 || pageOne.TotalPages != 2 || len(pageOne.Reports) != 1 {
			t.Fatalf("page one = %+v, %v", pageOne, err)
		}
		pageTwo, err := svc.ListReports(ctx, admin, "open", 2, 1)
		if err != nil || len(pageTwo.Reports) != 1 || pageTwo.Reports[0].Report.ID != report.ID {
			t.Fatalf("page two = %+v, %v", pageTwo, err)
		}
		if _, err := svc.ListReports(ctx, admin, "open", 3, 1); !errors.Is(err, forum.ErrPageOutOfRange) {
			t.Fatalf("out-of-range ListReports error = %v, want ErrPageOutOfRange", err)
		}
		resolvedQueue, err := svc.ListReports(ctx, admin, "resolved", 1, 25)
		if err != nil || resolvedQueue.Total != 0 {
			t.Fatalf("resolved queue before handling = %+v, %v", resolvedQueue, err)
		}

		// Resolving requires moderation permission on the target post's forum.
		if _, err := svc.ResolveReport(ctx, guest, report.ID, "resolve"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest ResolveReport error = %v, want ErrForbidden", err)
		}
		if _, err := svc.ResolveReport(ctx, alice, report.ID, "resolve"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("member ResolveReport error = %v, want ErrForbidden", err)
		}
		if _, err := svc.ResolveReport(ctx, moderator, report.ID, "bogus"); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("invalid action ResolveReport error = %v, want ErrValidation", err)
		}
		if _, err := svc.ResolveReport(ctx, moderator, otherReport.ID, "resolve"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("other forum ResolveReport error = %v, want ErrForbidden", err)
		}
		if _, err := svc.ResolveReport(ctx, moderator, 999999, "resolve"); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing report ResolveReport error = %v, want ErrNotFound", err)
		}

		resolved, err := svc.ResolveReport(ctx, moderator, report.ID, "resolve")
		if err != nil {
			t.Fatalf("ResolveReport: %v", err)
		}
		if resolved.Status != store.ReportStatusResolved || resolved.ResolvedBy == nil || *resolved.ResolvedBy != bobID ||
			resolved.ResolvedAt == nil || resolved.ResolvedAt.IsZero() {
			t.Fatalf("resolved report = %+v", resolved)
		}
		if _, err := svc.ResolveReport(ctx, moderator, report.ID, "dismiss"); !errors.Is(err, forum.ErrReportNotOpen) {
			t.Fatalf("second ResolveReport error = %v, want ErrReportNotOpen", err)
		}
		rows := loadAuditRows(t, fx, forum.ActionReportResolve)
		if len(rows) != 1 || rows[0].ActorUserID != bobID || rows[0].TargetType != "report" ||
			rows[0].TargetID != fmt.Sprint(report.ID) || rows[0].ForumID != board.ID ||
			!metadataHas(t, rows[0].Metadata, "post_id", fmt.Sprint(created.Post.ID)) ||
			!metadataHas(t, rows[0].Metadata, "topic_id", fmt.Sprint(created.Topic.ID)) ||
			!metadataHas(t, rows[0].Metadata, "reporter_user_id", aliceID) ||
			!metadataHas(t, rows[0].Metadata, "status", store.ReportStatusResolved) ||
			!metadataHas(t, rows[0].Metadata, "reason", "spam") {
			t.Fatalf("resolve audit rows = %+v", rows)
		}

		// Dismissing is audited distinctly and admins can dismiss reports in
		// forums where they are not an explicit moderator.
		dismissed, err := svc.ResolveReport(ctx, admin, otherReport.ID, "dismiss")
		if err != nil {
			t.Fatalf("admin dismiss: %v", err)
		}
		if dismissed.Status != store.ReportStatusDismissed || dismissed.ResolvedBy == nil || *dismissed.ResolvedBy != adminID {
			t.Fatalf("dismissed report = %+v", dismissed)
		}
		dismissRows := loadAuditRows(t, fx, forum.ActionReportDismiss)
		if len(dismissRows) != 1 || dismissRows[0].ActorUserID != adminID ||
			dismissRows[0].TargetID != fmt.Sprint(otherReport.ID) || dismissRows[0].ForumID != other.ID ||
			!metadataHas(t, dismissRows[0].Metadata, "status", store.ReportStatusDismissed) {
			t.Fatalf("dismiss audit rows = %+v", dismissRows)
		}

		// Deleting the reported post keeps the report resolvable.
		lateReport, err := svc.SubmitReport(ctx, alice, replyBob2Post(t, fx, board, created.Topic.ID), "late", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ModerateDeletePost(ctx, moderator, lateReport.TargetID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ResolveReport(ctx, moderator, lateReport.ID, "resolve"); err != nil {
			t.Fatalf("ResolveReport deleted target: %v", err)
		}

		// Moving a reported topic to an unmoderated forum hides it from the
		// moderator queue and blocks resolution.
		moveReport, err := svc.SubmitReport(ctx, alice, created.Post.ID, "move test", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.MoveTopic(ctx, admin, created.Topic.ID, other.ID); err != nil {
			t.Fatal(err)
		}
		modAfterMove, err := svc.ListReports(ctx, moderator, "open", 1, 25)
		if err != nil {
			t.Fatalf("moderator queue after move: %v", err)
		}
		for _, listing := range modAfterMove.Reports {
			if listing.Report.ID == moveReport.ID {
				t.Fatalf("moved report remained in moderator queue: %+v", listing)
			}
		}
		if _, err := svc.ResolveReport(ctx, moderator, moveReport.ID, "resolve"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("moved report ResolveReport error = %v, want ErrForbidden", err)
		}
		adminResolved, err := svc.ResolveReport(ctx, admin, moveReport.ID, "resolve")
		if err != nil || adminResolved.Status != store.ReportStatusResolved {
			t.Fatalf("admin resolve moved report = %+v, %v", adminResolved, err)
		}
	})
}

func replyBob2Post(t *testing.T, fx *testboard.Fixture, board store.Forum, topicID int64) int64 {
	t.Helper()
	ctx := context.Background()
	svc := forum.NewService(fx.Store)
	reply, err := svc.CreateReply(ctx, fx.Users["bob"].Viewer(), topicID, "Another reply", nil)
	if err != nil {
		t.Fatalf("CreateReply: %v", err)
	}
	return reply.Post.ID
}

func TestResolveReportConcurrentUnauthorizedAndRollback(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Concurrent reports", "concurrent-reports", false)
		moderator := makeModerator(t, fx, "bob", board)
		alice := fx.Users["alice"].Viewer()
		guest := fx.Viewers["guest"]
		created, err := svc.CreateTopic(ctx, alice, board.ID, "Concurrent report target", "Body")
		if err != nil {
			t.Fatal(err)
		}
		report, err := svc.SubmitReport(ctx, alice, created.Post.ID, "spam", "")
		if err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := svc.ResolveReport(ctx, moderator, report.ID, "resolve")
				errs <- err
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		success, notOpen := 0, 0
		for err := range errs {
			switch {
			case err == nil:
				success++
			case errors.Is(err, forum.ErrReportNotOpen):
				notOpen++
			default:
				t.Fatalf("concurrent ResolveReport error = %v", err)
			}
		}
		if success != 1 || notOpen != 1 {
			t.Fatalf("concurrent resolutions = %d succeeded, %d not open; want 1/1", success, notOpen)
		}

		// Closed reports must not reveal their status to unauthorized viewers.
		for name, viewer := range map[string]*auth.Viewer{"guest": guest, "member": alice} {
			if _, err := svc.ResolveReport(ctx, viewer, report.ID, "resolve"); !errors.Is(err, forum.ErrForbidden) {
				t.Fatalf("%s ResolveReport closed report error = %v, want ErrForbidden", name, err)
			}
		}

		// An audit insertion failure must roll back the status transition.
		rollbackReport, err := svc.SubmitReport(ctx, alice, created.Post.ID, "rollback", "")
		if err != nil {
			t.Fatal(err)
		}
		installReportAuditTrigger(t, fx)
		if _, err := svc.ResolveReport(ctx, moderator, rollbackReport.ID, "resolve"); err == nil || !strings.Contains(err.Error(), "audit failure injected") {
			t.Fatalf("ResolveReport with failing audit error = %v", err)
		}
		reloaded, err := fx.Store.GetReportByID(ctx, rollbackReport.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.Status != store.ReportStatusOpen || reloaded.ResolvedBy != nil || reloaded.ResolvedAt != nil {
			t.Fatalf("failed audit resolve persisted = %+v", reloaded)
		}
		if rows := loadAuditRows(t, fx, forum.ActionReportResolve); len(rows) != 1 {
			t.Fatalf("resolve audit rows after rollback = %+v", rows)
		}
	})
}

func installReportAuditTrigger(t *testing.T, fx *testboard.Fixture) {
	t.Helper()
	ctx := context.Background()
	switch fx.Harness.Config.DatabaseDriver {
	case "sqlite":
		if _, err := fx.Harness.DB.SQLite.ExecContext(ctx, `
			CREATE TRIGGER fail_audit
			BEFORE INSERT ON audit_log
			BEGIN
				SELECT RAISE(ABORT, 'audit failure injected');
			END`); err != nil {
			t.Fatalf("create sqlite audit trigger: %v", err)
		}
	case "postgres":
		if _, err := fx.Harness.DB.Postgres.Exec(ctx, `
			CREATE FUNCTION fail_audit_insert() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN
				RAISE EXCEPTION 'audit failure injected';
			END $$`); err != nil {
			t.Fatalf("create postgres audit function: %v", err)
		}
		if _, err := fx.Harness.DB.Postgres.Exec(ctx, `
			CREATE TRIGGER fail_audit
			BEFORE INSERT ON audit_log
			FOR EACH ROW EXECUTE FUNCTION fail_audit_insert()`); err != nil {
			t.Fatalf("create postgres audit trigger: %v", err)
		}
	default:
		t.Fatalf("unexpected driver %q", fx.Harness.Config.DatabaseDriver)
	}
}

type reportPermissionHookStore struct {
	store.Store
	hook      func() error
	triggered bool
}

func (s *reportPermissionHookStore) ListReportsPage(ctx context.Context, filter store.ReportFilter) ([]store.ReportListing, int64, error) {
	if !s.triggered && s.hook != nil {
		s.triggered = true
		if err := s.hook(); err != nil {
			return nil, 0, err
		}
	}
	return s.Store.ListReportsPage(ctx, filter)
}

func TestReportQueueRevalidatesPermissionsDuringRead(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		board := addWriteForum(t, fx, "Permission race", "permission-race", false)
		moderator := makeModerator(t, fx, "bob", board)
		alice := fx.Users["alice"].Viewer()
		bobID := fx.Users["bob"].ID
		created, err := forum.NewService(fx.Store).CreateTopic(ctx, alice, board.ID, "Permission race target", "Body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := forum.NewService(fx.Store).SubmitReport(ctx, alice, created.Post.ID, "spam", ""); err != nil {
			t.Fatal(err)
		}
		moderators := fx.Groups["moderators"]
		hooked := &reportPermissionHookStore{Store: fx.Store, hook: func() error {
			return fx.Store.DeleteUserGroup(ctx, bobID, moderators.ID)
		}}
		queue, err := forum.NewService(hooked).ListReports(ctx, moderator, "open", 1, 25)
		if err != nil {
			t.Fatalf("ListReports during permission revocation: %v", err)
		}
		if queue.Total != 0 || len(queue.Reports) != 0 {
			t.Fatalf("revoked moderator received reports = %+v", queue)
		}
		if _, err := forum.NewService(fx.Store).ListReports(ctx, moderator, "open", 1, 25); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("ListReports after revocation error = %v, want ErrForbidden", err)
		}
	})
}

type reportDemotionStore struct {
	store.Store
	demote    func() error
	triggered bool
}

func (s *reportDemotionStore) ListReportsPage(ctx context.Context, filter store.ReportFilter) ([]store.ReportListing, int64, error) {
	if !s.triggered && s.demote != nil {
		s.triggered = true
		if err := s.demote(); err != nil {
			return nil, 0, err
		}
	}
	return s.Store.ListReportsPage(ctx, filter)
}

func TestReportQueueRevalidatesAdminRole(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Admin role race", "admin-role-race", false)
		alice := fx.Users["alice"].Viewer()
		aliceID := fx.Users["alice"].ID
		admin := fx.Users["admin"].Viewer()
		adminID := fx.Users["admin"].ID
		created, err := svc.CreateTopic(ctx, alice, board.ID, "Admin role target", "Body")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.SubmitReport(ctx, alice, created.Post.ID, "spam", ""); err != nil {
			t.Fatal(err)
		}
		staleAdmin := &auth.Viewer{User: &core.UserPublic{
			ID: core.ID(aliceID), Username: "alice", Role: core.RoleAdmin, IsVerified: true,
		}}
		if _, err := svc.ListReports(ctx, staleAdmin, "open", 1, 25); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("stale admin claim ListReports error = %v, want ErrForbidden", err)
		}
		hooked := &reportDemotionStore{Store: fx.Store, demote: func() error {
			_, err := fx.Harness.Auth.UpdateRole(ctx, core.ID(adminID), core.RoleUser)
			return err
		}}
		queue, err := forum.NewService(hooked).ListReports(ctx, admin, "open", 1, 25)
		if err != nil {
			t.Fatalf("ListReports during admin demotion: %v", err)
		}
		if queue.Total != 0 || len(queue.Reports) != 0 {
			t.Fatalf("demoted admin received reports = %+v", queue)
		}
		if _, err := svc.ListReports(ctx, admin, "open", 1, 25); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("ListReports after admin demotion error = %v, want ErrForbidden", err)
		}
	})
}
