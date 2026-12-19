package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
)

func runReports(t *testing.T, factory Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("reports", func(t *testing.T) {
		s, userID := factory(t)
		now := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)
		category, err := s.CreateCategory(ctx, store.Category{Title: "Reports", Slug: "reports", IsVisible: true})
		if err != nil {
			t.Fatal(err)
		}
		board, err := s.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: "Reported forum", Slug: "reported-forum"})
		if err != nil {
			t.Fatal(err)
		}
		topic, err := s.CreateTopic(ctx, store.Topic{ForumID: board.ID, AuthorUserID: userID, Title: "Reported topic", Slug: "reported-topic"})
		if err != nil {
			t.Fatal(err)
		}
		post, err := s.CreatePost(ctx, store.Post{
			TopicID:      topic.ID,
			ForumID:      board.ID,
			AuthorUserID: userID,
			PostNumber:   1,
			BodyMD:       "**reported** body",
			BodyHTML:     "<p><strong>reported</strong> body</p>",
			CreatedAt:    now,
			UpdatedAt:    now,
		})
		if err != nil {
			t.Fatal(err)
		}
		first, err := s.CreateReport(ctx, store.Report{
			ReporterUserID: userID,
			TargetType:     store.ReportTargetPost,
			TargetID:       post.ID,
			Reason:         "spam",
			Details:        "unsolicited",
			CreatedAt:      now,
		})
		if err != nil {
			t.Fatal(err)
		}
		if first.ID == 0 || first.Status != store.ReportStatusOpen || first.ReporterUserID != userID ||
			first.TargetID != post.ID || first.Reason != "spam" || first.Details != "unsolicited" ||
			first.ResolvedBy != nil || first.ResolvedAt != nil || !first.CreatedAt.Equal(now) {
			t.Fatalf("CreateReport = %+v", first)
		}
		got, err := s.GetReportByID(ctx, first.ID)
		if err != nil || got.ID != first.ID || got.Status != store.ReportStatusOpen {
			t.Fatalf("GetReportByID = %+v, %v", got, err)
		}
		locked, err := s.LockReportByID(ctx, first.ID)
		if err != nil || locked.ID != first.ID {
			t.Fatalf("LockReportByID = %+v, %v", locked, err)
		}
		if _, err := s.GetReportByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetReportByID missing error = %v, want ErrNotFound", err)
		}
		if _, err := s.LockReportByID(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("LockReportByID missing error = %v, want ErrNotFound", err)
		}
		if _, err := s.CreateReport(ctx, store.Report{
			ReporterUserID: userID, TargetType: "topic", TargetID: post.ID, Reason: "bad",
		}); err == nil {
			t.Fatal("CreateReport accepted a non-post target type")
		}
		if _, err := s.CreateReport(ctx, store.Report{
			ReporterUserID: userID, TargetType: store.ReportTargetPost, TargetID: post.ID,
			Reason: "bad", Status: store.ReportStatusResolved,
		}); err == nil {
			t.Fatal("CreateReport accepted a resolved initial status")
		}
		resolvedBy := userID
		if _, err := s.CreateReport(ctx, store.Report{
			ReporterUserID: userID, TargetType: store.ReportTargetPost, TargetID: post.ID,
			Reason: "bad", ResolvedBy: &resolvedBy,
		}); err == nil {
			t.Fatal("CreateReport accepted resolution metadata on an open report")
		}
		if _, err := s.CreateReport(ctx, store.Report{
			ReporterUserID: userID, TargetType: store.ReportTargetPost, TargetID: 999999, Reason: "bad",
		}); err == nil {
			t.Fatal("CreateReport accepted a missing target post")
		}

		// Reports are permission-filtered in the query itself; the factory user
		// has no moderator group grants yet.
		permissionFilter := store.ReportFilter{Status: store.ReportStatusOpen, ViewerUserID: userID, Limit: 10}
		if got, total, err := s.ListReportsPage(ctx, permissionFilter); err != nil || len(got) != 0 || total != 0 {
			t.Fatalf("permission-filtered ListReportsPage without groups = %+v/%d, %v", got, total, err)
		}
		mods, err := s.EnsureGroup(ctx, store.GroupSeed{Name: "Report mods", Slug: "report-mods"})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureUserGroup(ctx, userID, mods.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.EnsureForumPermission(ctx, board.ID, mods.ID, "view"); err != nil {
			t.Fatal(err)
		}
		if got, total, err := s.ListReportsPage(ctx, permissionFilter); err != nil || len(got) != 0 || total != 0 {
			t.Fatalf("view-only ListReportsPage = %+v/%d, %v", got, total, err)
		}
		if err := s.EnsureForumPermission(ctx, board.ID, mods.ID, "moderate"); err != nil {
			t.Fatal(err)
		}

		allFilter := store.ReportFilter{ViewerUserID: userID, Limit: 10}
		if err := s.WithTx(ctx, func(tx store.Store) error {
			rows, total, err := tx.ListReportsPage(ctx, allFilter)
			if err != nil {
				return err
			}
			if total != 1 || len(rows) != 1 {
				t.Fatalf("transaction-bound ListReportsPage = %+v/%d, want 1", rows, total)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		all, total, err := s.ListReportsPage(ctx, allFilter)
		if err != nil || total != 1 || len(all) != 1 {
			t.Fatalf("ListReportsPage all = %+v/%d, %v", all, total, err)
		}
		listing := all[0]
		if listing.Report.ID != first.ID || listing.PostID != post.ID || listing.TopicID != topic.ID ||
			listing.ForumID != board.ID || listing.TopicTitle != "Reported topic" || listing.ForumTitle != "Reported forum" ||
			listing.PostNumber != 1 || listing.PostBodyMD != "**reported** body" || listing.PostDeleted || listing.TopicDeleted {
			t.Fatalf("ListReportsPage listing = %+v", listing)
		}
		open, openTotal, err := s.ListReportsPage(ctx, permissionFilter)
		if err != nil || openTotal != 1 || len(open) != 1 || open[0].Report.ID != first.ID {
			t.Fatalf("ListReportsPage open = %+v/%d, %v", open, openTotal, err)
		}
		resolvedFilter := store.ReportFilter{Status: store.ReportStatusResolved, ViewerUserID: userID, Limit: 10}
		if got, total, err := s.ListReportsPage(ctx, resolvedFilter); err != nil || total != 0 || len(got) != 0 {
			t.Fatalf("ListReportsPage resolved before resolve = %+v/%d, %v", got, total, err)
		}
		category.IsVisible = false
		if _, err := s.UpdateCategory(ctx, category); err != nil {
			t.Fatal(err)
		}
		if got, total, err := s.ListReportsPage(ctx, permissionFilter); err != nil || total != 0 || len(got) != 0 {
			t.Fatalf("hidden category ListReportsPage = %+v/%d, %v", got, total, err)
		}
		category.IsVisible = true
		if _, err := s.UpdateCategory(ctx, category); err != nil {
			t.Fatal(err)
		}

		resolvedAt := now.Add(time.Hour)
		if _, err := s.ResolveReport(ctx, first.ID, store.ReportStatusOpen, userID, resolvedAt); err == nil {
			t.Fatal("ResolveReport accepted open as a resolution status")
		}
		if _, err := s.ResolveReport(ctx, first.ID, store.ReportStatusResolved, "", resolvedAt); err == nil {
			t.Fatal("ResolveReport accepted an empty resolver")
		}
		resolved, err := s.ResolveReport(ctx, first.ID, store.ReportStatusResolved, userID, resolvedAt)
		if err != nil {
			t.Fatal(err)
		}
		if resolved.Status != store.ReportStatusResolved || resolved.ResolvedBy == nil || *resolved.ResolvedBy != userID ||
			resolved.ResolvedAt == nil || !resolved.ResolvedAt.Equal(resolvedAt) {
			t.Fatalf("ResolveReport = %+v", resolved)
		}
		if _, err := s.ResolveReport(ctx, first.ID, store.ReportStatusDismissed, userID, resolvedAt.Add(time.Hour)); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second ResolveReport error = %v, want ErrNotFound", err)
		}

		// Reports remain visible with deleted target markers.
		if _, err := s.SoftDeletePost(ctx, post.ID, userID, now.Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if _, err := s.SoftDeleteTopic(ctx, topic.ID, userID, now.Add(2*time.Hour)); err != nil {
			t.Fatal(err)
		}
		deleted, deletedTotal, err := s.ListReportsPage(ctx, resolvedFilter)
		if err != nil || deletedTotal != 1 || len(deleted) != 1 || !deleted[0].PostDeleted || !deleted[0].TopicDeleted {
			t.Fatalf("ListReportsPage deleted target = %+v/%d, %v", deleted, deletedTotal, err)
		}
		second, err := s.CreateReport(ctx, store.Report{
			ReporterUserID: userID,
			TargetType:     store.ReportTargetPost,
			TargetID:       post.ID,
			Reason:         "duplicate",
			CreatedAt:      now.Add(3 * time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		dismissed, err := s.ResolveReport(ctx, second.ID, store.ReportStatusDismissed, userID, now.Add(4*time.Hour))
		if err != nil || dismissed.Status != store.ReportStatusDismissed {
			t.Fatalf("dismiss report = %+v, %v", dismissed, err)
		}
		ordered, orderedTotal, err := s.ListReportsPage(ctx, allFilter)
		if err != nil || orderedTotal != 2 || len(ordered) != 2 || ordered[0].Report.ID != second.ID || ordered[1].Report.ID != first.ID {
			t.Fatalf("ListReportsPage ordering = %+v/%d, %v", ordered, orderedTotal, err)
		}
		paged, pagedTotal, err := s.ListReportsPage(ctx, store.ReportFilter{ViewerUserID: userID, Limit: 1, Offset: 1})
		if err != nil || pagedTotal != 2 || len(paged) != 1 || paged[0].Report.ID != first.ID {
			t.Fatalf("ListReportsPage pagination = %+v/%d, %v", paged, pagedTotal, err)
		}
	})

	t.Run("audit_role_gate", func(t *testing.T) {
		s, userID := factory(t)
		base := time.Date(2026, 7, 8, 9, 10, 11, 0, time.UTC)
		if _, err := s.InsertAudit(ctx, store.AuditEntry{
			ActorUserID: userID, Action: "topic.pin", TargetType: "topic", TargetID: "42", CreatedAt: base,
		}); err != nil {
			t.Fatal(err)
		}
		entries, total, err := s.ListAuditPage(ctx, store.AuditFilter{ViewerUserID: userID, Limit: 10})
		if err != nil || total != 0 || len(entries) != 0 {
			t.Fatalf("non-admin ListAuditPage = %+v/%d, %v", entries, total, err)
		}
		if err := s.WithTx(ctx, func(tx store.Store) error {
			rows, total, err := tx.ListAuditPage(ctx, store.AuditFilter{ViewerUserID: userID, Limit: 10})
			if err != nil {
				return err
			}
			if total != 0 || len(rows) != 0 {
				t.Fatalf("transaction-bound ListAuditPage = %+v/%d, want none", rows, total)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})
}
