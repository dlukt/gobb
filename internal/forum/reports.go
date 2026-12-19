package forum

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

const (
	// Moderation audit action names for report handling.
	ActionReportResolve = "report.resolve"
	ActionReportDismiss = "report.dismiss"

	// MaxReportReasonRunes bounds the report reason field.
	MaxReportReasonRunes = 100
	// MaxReportDetailsRunes bounds optional report details.
	MaxReportDetailsRunes = 2000
	// DefaultReportsPerPage is the report queue page size.
	DefaultReportsPerPage = 25
)

var (
	// ErrReportNotOpen indicates a report was already resolved or dismissed.
	ErrReportNotOpen = errors.New("report is not open")
)

// ReportQueue is one page of reports visible to a moderator.
type ReportQueue struct {
	Reports    []store.ReportListing
	Total      int64
	Page       int64
	PerPage    int64
	TotalPages int64
}

// ValidateReportReason trims and validates a required single-line report reason.
func ValidateReportReason(raw string) (string, error) {
	reason := strings.TrimSpace(raw)
	if reason == "" {
		return "", &ValidationError{Field: "reason", Message: "Enter a reason for the report."}
	}
	if !validUserText(reason) {
		return "", &ValidationError{Field: "reason", Message: "Report reason contains characters that are not allowed."}
	}
	if strings.ContainsAny(reason, "\r\n\t") {
		return "", &ValidationError{Field: "reason", Message: "Report reason must be a single line."}
	}
	if utf8.RuneCountInString(reason) > MaxReportReasonRunes {
		return "", &ValidationError{
			Field:   "reason",
			Message: fmt.Sprintf("Report reason must be at most %d characters.", MaxReportReasonRunes),
		}
	}
	return reason, nil
}

// ValidateReportDetails trims and validates optional report details.
func ValidateReportDetails(raw string) (string, error) {
	details := strings.TrimSpace(raw)
	if !validUserText(details) {
		return "", &ValidationError{Field: "details", Message: "Report details contain characters that are not allowed."}
	}
	if utf8.RuneCountInString(details) > MaxReportDetailsRunes {
		return "", &ValidationError{
			Field:   "details",
			Message: fmt.Sprintf("Report details must be at most %d characters.", MaxReportDetailsRunes),
		}
	}
	return details, nil
}

// SubmitReport records an open report against a live post the viewer can see.
func (s *Service) SubmitReport(ctx context.Context, viewer *auth.Viewer, postID int64, rawReason, rawDetails string) (store.Report, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return store.Report{}, ErrForbidden
	}
	if postID <= 0 {
		return store.Report{}, store.ErrNotFound
	}
	reason, err := ValidateReportReason(rawReason)
	if err != nil {
		return store.Report{}, err
	}
	details, err := ValidateReportDetails(rawDetails)
	if err != nil {
		return store.Report{}, err
	}
	var created store.Report
	err = s.withModerationTx(ctx, false, func(tx store.Store) error {
		created = store.Report{}
		post, topic, forum, err := lockModerationPost(ctx, tx, postID)
		if err != nil {
			return err
		}
		if post.DeletedAt != nil || topic.DeletedAt != nil {
			return store.ErrNotFound
		}
		effective, err := revalidateViewer(ctx, tx, viewer)
		if err != nil {
			return err
		}
		permissions, err := NewAuthorizer(tx).forumPermissions(ctx, effective, forum)
		if err != nil {
			return err
		}
		if !permissions.Has(PermissionView) {
			return ErrForbidden
		}
		now := time.Now().UTC()
		created, err = tx.CreateReport(ctx, store.Report{
			ReporterUserID: string(effective.User.ID),
			TargetType:     store.ReportTargetPost,
			TargetID:       post.ID,
			Reason:         reason,
			Details:        details,
			Status:         store.ReportStatusOpen,
			CreatedAt:      now,
		})
		if err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return store.Report{}, err
	}
	return created, nil
}

func resolveReportOutcome(raw string) (status, action string, err error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "resolve", "resolved":
		return store.ReportStatusResolved, ActionReportResolve, nil
	case "dismiss", "dismissed":
		return store.ReportStatusDismissed, ActionReportDismiss, nil
	default:
		return "", "", &ValidationError{Field: "action", Message: "Choose resolve or dismiss."}
	}
}

// ResolveReport marks an open report resolved or dismissed after revalidating
// the moderator's permissions on the target post's current forum.
func (s *Service) ResolveReport(ctx context.Context, viewer *auth.Viewer, reportID int64, rawAction string) (store.Report, error) {
	if !viewer.IsAuthenticated() || !viewer.CanWrite() {
		return store.Report{}, ErrForbidden
	}
	status, action, err := resolveReportOutcome(rawAction)
	if err != nil {
		return store.Report{}, err
	}
	var updated store.Report
	err = s.withModerationTx(ctx, false, func(tx store.Store) error {
		updated = store.Report{}
		report, err := tx.LockReportByID(ctx, reportID)
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		if report.TargetType != store.ReportTargetPost {
			return store.ErrNotFound
		}
		_, topic, forum, err := lockModerationPost(ctx, tx, report.TargetID)
		if err != nil {
			return err
		}
		effective, err := requireModeration(ctx, tx, viewer, forum)
		if err != nil {
			return err
		}
		if report.Status != store.ReportStatusOpen {
			return ErrReportNotOpen
		}
		actorID := string(effective.User.ID)
		now := time.Now().UTC()
		updated, err = tx.ResolveReport(ctx, report.ID, status, actorID, now)
		if errors.Is(err, store.ErrNotFound) {
			return ErrReportNotOpen
		}
		if err != nil {
			return err
		}
		if err := insertModerationAuditEntry(ctx, tx, actorID, action, "report", report.ID, forum.ID, map[string]any{
			"report_id":        report.ID,
			"post_id":          report.TargetID,
			"topic_id":         topic.ID,
			"reporter_user_id": report.ReporterUserID,
			"reason":           report.Reason,
			"status":           status,
		}); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return store.Report{}, err
	}
	return updated, nil
}

func normalizeReportQueueStatus(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", store.ReportStatusOpen:
		return store.ReportStatusOpen, nil
	case store.ReportStatusResolved, store.ReportStatusDismissed:
		return strings.ToLower(strings.TrimSpace(raw)), nil
	case "all":
		return "", nil
	default:
		return "", &ValidationError{Field: "status", Message: "Choose a valid report status."}
	}
}

// ListReports returns one page of reports in forums the viewer can both view
// and moderate. Administrators see reports from every forum.
func (s *Service) ListReports(ctx context.Context, viewer *auth.Viewer, rawStatus string, page, perPage int64) (ReportQueue, error) {
	if !viewer.IsAuthenticated() {
		return ReportQueue{}, ErrForbidden
	}
	status, err := normalizeReportQueueStatus(rawStatus)
	if err != nil {
		return ReportQueue{}, err
	}
	if perPage <= 0 {
		return ReportQueue{}, store.ErrInvalidPagination
	}
	state, err := s.store.GetUserAuthState(ctx, string(viewer.User.ID))
	if errors.Is(err, store.ErrNotFound) {
		return ReportQueue{}, ErrForbidden
	}
	if err != nil {
		return ReportQueue{}, err
	}
	effective := *viewer
	copiedUser := *viewer.User
	copiedUser.Role = core.Role(state.Role)
	effective.User = &copiedUser
	if !effective.IsAdmin() {
		forums, err := s.store.ListForums(ctx)
		if err != nil {
			return ReportQueue{}, err
		}
		allowed := false
		for _, board := range forums {
			permissions, err := s.access.forumPermissions(ctx, &effective, board)
			if err != nil {
				return ReportQueue{}, err
			}
			if permissions.Has(PermissionView) && permissions.Has(PermissionModerate) {
				allowed = true
				break
			}
		}
		if !allowed {
			return ReportQueue{}, ErrForbidden
		}
	}
	if page < 1 {
		page = 1
	}
	offset := int64(0)
	if page > 1 {
		if page-1 > math.MaxInt64/perPage {
			return ReportQueue{}, ErrPageOutOfRange
		}
		offset = (page - 1) * perPage
	}
	filter := store.ReportFilter{
		Status:       status,
		ViewerUserID: string(effective.User.ID),
		Limit:        perPage,
		Offset:       offset,
	}
	reports, total, err := s.store.ListReportsPage(ctx, filter)
	if err != nil {
		return ReportQueue{}, err
	}
	totalPages := int64(0)
	if total > 0 {
		totalPages = (total-1)/perPage + 1
	}
	if page > totalPages && !(page == 1 && totalPages == 0) {
		return ReportQueue{}, ErrPageOutOfRange
	}
	return ReportQueue{
		Reports:    reports,
		Total:      total,
		Page:       page,
		PerPage:    perPage,
		TotalPages: totalPages,
	}, nil
}
