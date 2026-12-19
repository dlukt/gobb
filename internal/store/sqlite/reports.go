package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) CreateReport(ctx context.Context, report store.Report) (store.Report, error) {
	status := report.Status
	if status == "" {
		status = store.ReportStatusOpen
	}
	if status != store.ReportStatusOpen {
		return store.Report{}, errors.New("reports must be created open")
	}
	if report.ResolvedBy != nil || report.ResolvedAt != nil {
		return store.Report{}, errors.New("open reports cannot include resolution metadata")
	}
	targetType := report.TargetType
	if targetType == "" {
		targetType = store.ReportTargetPost
	}
	if targetType != store.ReportTargetPost {
		return store.Report{}, errors.New("unsupported report target type")
	}
	createdAt := report.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreateReport(ctx, dbgen.CreateReportParams{
		ReporterUserID: report.ReporterUserID,
		TargetType:     targetType,
		TargetID:       report.TargetID,
		Reason:         report.Reason,
		Details:        report.Details,
		Status:         status,
		ResolvedBy:     nullString(report.ResolvedBy),
		ResolvedAt:     nullTime(report.ResolvedAt),
		CreatedAt:      createdAt,
	})
	if err != nil {
		return store.Report{}, err
	}
	return convertReport(row), nil
}

func (s *Store) GetReportByID(ctx context.Context, id int64) (store.Report, error) {
	row, err := s.q.GetReportByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Report{}, store.ErrNotFound
	}
	if err != nil {
		return store.Report{}, err
	}
	return convertReport(row), nil
}

func (s *Store) LockReportByID(ctx context.Context, id int64) (store.Report, error) {
	row, err := s.q.LockReportByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Report{}, store.ErrNotFound
	}
	if err != nil {
		return store.Report{}, err
	}
	return convertReport(row), nil
}

func (s *Store) ResolveReport(ctx context.Context, id int64, status, resolvedBy string, resolvedAt time.Time) (store.Report, error) {
	if status != store.ReportStatusResolved && status != store.ReportStatusDismissed {
		return store.Report{}, errors.New("invalid report resolution status")
	}
	if resolvedBy == "" {
		return store.Report{}, errors.New("report resolver is required")
	}
	if resolvedAt.IsZero() {
		resolvedAt = time.Now().UTC()
	}
	row, err := s.q.ResolveReport(ctx, dbgen.ResolveReportParams{
		Status:     status,
		ResolvedBy: sql.NullString{String: resolvedBy, Valid: resolvedBy != ""},
		ResolvedAt: sql.NullTime{Time: resolvedAt.UTC(), Valid: true},
		ID:         id,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Report{}, store.ErrNotFound
	}
	if err != nil {
		return store.Report{}, err
	}
	return convertReport(row), nil
}

func (s *Store) withReadQueries(ctx context.Context, fn func(q *dbgen.Queries) error) error {
	if s.db == nil {
		return fn(s.q)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ListReportsPage(ctx context.Context, filter store.ReportFilter) ([]store.ReportListing, int64, error) {
	var listings []store.ReportListing
	var total int64
	err := s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		count, err := q.CountReportsFiltered(ctx, dbgen.CountReportsFilteredParams{
			Status: filter.Status,
			UserID: filter.ViewerUserID,
		})
		if err != nil {
			return err
		}
		rows, err := q.ListReportsFiltered(ctx, dbgen.ListReportsFilteredParams{
			Status:      filter.Status,
			UserID:      filter.ViewerUserID,
			OffsetCount: filter.Offset,
			LimitCount:  filter.Limit,
		})
		if err != nil {
			return err
		}
		total = count
		listings = make([]store.ReportListing, 0, len(rows))
		for _, row := range rows {
			listings = append(listings, convertReportListing(row))
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return listings, total, nil
}

func convertReport(row dbgen.Report) store.Report {
	return store.Report{
		ID:             row.ID,
		ReporterUserID: row.ReporterUserID,
		TargetType:     row.TargetType,
		TargetID:       row.TargetID,
		Reason:         row.Reason,
		Details:        row.Details,
		Status:         row.Status,
		ResolvedBy:     stringPtr(row.ResolvedBy),
		ResolvedAt:     timePtr(row.ResolvedAt),
		CreatedAt:      row.CreatedAt,
	}
}

func convertReportListing(row dbgen.ListReportsFilteredRow) store.ReportListing {
	return store.ReportListing{
		Report: store.Report{
			ID:             row.ID,
			ReporterUserID: row.ReporterUserID,
			TargetType:     row.TargetType,
			TargetID:       row.TargetID,
			Reason:         row.Reason,
			Details:        row.Details,
			Status:         row.Status,
			ResolvedBy:     stringPtr(row.ResolvedBy),
			ResolvedAt:     timePtr(row.ResolvedAt),
			CreatedAt:      row.CreatedAt,
		},
		PostID:           row.PostID,
		PostTopicID:      row.PostTopicID,
		PostForumID:      row.PostForumID,
		PostAuthorUserID: row.PostAuthorUserID,
		PostNumber:       row.PostNumber,
		PostBodyMD:       row.PostBodyMd,
		PostDeleted:      row.PostDeletedAt.Valid,
		TopicID:          row.TopicID,
		TopicTitle:       row.TopicTitle,
		TopicSlug:        row.TopicSlug,
		TopicDeleted:     row.TopicDeletedAt.Valid,
		ForumID:          row.ForumID,
		ForumTitle:       row.ForumTitle,
		ForumSlug:        row.ForumSlug,
	}
}

func auditFilterValues(filter store.AuditFilter) (actor, action, targetType, targetID string) {
	return strings.TrimSpace(filter.Actor), strings.TrimSpace(filter.Action), strings.TrimSpace(filter.TargetType), strings.TrimSpace(filter.TargetID)
}

func (s *Store) ListAuditPage(ctx context.Context, filter store.AuditFilter) ([]store.AuditEntry, int64, error) {
	actor, action, targetType, targetID := auditFilterValues(filter)
	params := dbgen.CountAuditEntriesParams{
		LOWER:   actor,
		LOWER_2: actor,
		LOWER_3: actor,
		LOWER_4: action,
		LOWER_5: targetType,
		LOWER_6: targetID,
		Column7: filter.ViewerUserID,
	}
	var entries []store.AuditEntry
	var total int64
	err := s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		count, err := q.CountAuditEntries(ctx, params)
		if err != nil {
			return err
		}
		rows, err := q.ListAuditEntries(ctx, dbgen.ListAuditEntriesParams{
			LOWER:   params.LOWER,
			LOWER_2: params.LOWER_2,
			LOWER_3: params.LOWER_3,
			LOWER_4: params.LOWER_4,
			LOWER_5: params.LOWER_5,
			LOWER_6: params.LOWER_6,
			Column7: filter.ViewerUserID,
			Limit:   filter.Limit,
			Offset:  filter.Offset,
		})
		if err != nil {
			return err
		}
		total = count
		entries = make([]store.AuditEntry, 0, len(rows))
		for _, row := range rows {
			entries = append(entries, convertAudit(row))
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}
