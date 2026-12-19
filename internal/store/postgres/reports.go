package postgres

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) CreateReport(ctx context.Context, report store.Report) (store.Report, error) {
	reporterID, err := uuid.Parse(report.ReporterUserID)
	if err != nil {
		return store.Report{}, err
	}
	resolvedBy, err := pgUUID(report.ResolvedBy)
	if err != nil {
		return store.Report{}, err
	}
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
		ReporterUserID: reporterID,
		TargetType:     targetType,
		TargetID:       report.TargetID,
		Reason:         report.Reason,
		Details:        report.Details,
		Status:         status,
		ResolvedBy:     resolvedBy,
		ResolvedAt:     pgTime(report.ResolvedAt),
		CreatedAt:      createdAt,
	})
	if err != nil {
		return store.Report{}, err
	}
	return convertReport(row), nil
}

func (s *Store) GetReportByID(ctx context.Context, id int64) (store.Report, error) {
	row, err := s.q.GetReportByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Report{}, store.ErrNotFound
	}
	if err != nil {
		return store.Report{}, err
	}
	return convertReport(row), nil
}

func (s *Store) LockReportByID(ctx context.Context, id int64) (store.Report, error) {
	row, err := s.q.LockReportByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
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
	uid, err := uuid.Parse(resolvedBy)
	if err != nil {
		return store.Report{}, err
	}
	row, err := s.q.ResolveReport(ctx, dbgen.ResolveReportParams{
		Status:     status,
		ResolvedBy: pgtype.UUID{Bytes: uid, Valid: true},
		ResolvedAt: pgtype.Timestamptz{Time: resolvedAt.UTC(), Valid: true},
		ID:         id,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Report{}, store.ErrNotFound
	}
	if err != nil {
		return store.Report{}, err
	}
	return convertReport(row), nil
}

func (s *Store) withReadQueries(ctx context.Context, fn func(q *dbgen.Queries) error) error {
	if s.pool == nil {
		return fn(s.q)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = tx.Rollback(rollbackCtx)
	}()
	if err := fn(s.q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) ListReportsPage(ctx context.Context, filter store.ReportFilter) ([]store.ReportListing, int64, error) {
	viewerID, err := uuid.Parse(filter.ViewerUserID)
	if err != nil {
		return nil, 0, err
	}
	var listings []store.ReportListing
	var total int64
	err = s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		count, err := q.CountReportsFiltered(ctx, dbgen.CountReportsFilteredParams{
			Status: filter.Status,
			UserID: viewerID,
		})
		if err != nil {
			return err
		}
		rows, err := q.ListReportsFiltered(ctx, dbgen.ListReportsFilteredParams{
			Status:      filter.Status,
			UserID:      viewerID,
			OffsetCount: boundedInt32(filter.Offset),
			LimitCount:  boundedInt32(filter.Limit),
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
		ReporterUserID: row.ReporterUserID.String(),
		TargetType:     row.TargetType,
		TargetID:       row.TargetID,
		Reason:         row.Reason,
		Details:        row.Details,
		Status:         row.Status,
		ResolvedBy:     pgUUIDPtr(row.ResolvedBy),
		ResolvedAt:     pgTimePtr(row.ResolvedAt),
		CreatedAt:      row.CreatedAt,
	}
}

func convertReportListing(row dbgen.ListReportsFilteredRow) store.ReportListing {
	return store.ReportListing{
		Report: store.Report{
			ID:             row.ID,
			ReporterUserID: row.ReporterUserID.String(),
			TargetType:     row.TargetType,
			TargetID:       row.TargetID,
			Reason:         row.Reason,
			Details:        row.Details,
			Status:         row.Status,
			ResolvedBy:     pgUUIDPtr(row.ResolvedBy),
			ResolvedAt:     pgTimePtr(row.ResolvedAt),
			CreatedAt:      row.CreatedAt,
		},
		PostID:           row.PostID,
		PostTopicID:      row.PostTopicID,
		PostForumID:      row.PostForumID,
		PostAuthorUserID: row.PostAuthorUserID.String(),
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

func boundedInt32(value int64) int32 {
	switch {
	case value <= 0:
		return 0
	case value > math.MaxInt32:
		return math.MaxInt32
	default:
		return int32(value)
	}
}

func auditFilterValues(filter store.AuditFilter) (actor, action, targetType, targetID string) {
	return strings.TrimSpace(filter.Actor), strings.TrimSpace(filter.Action), strings.TrimSpace(filter.TargetType), strings.TrimSpace(filter.TargetID)
}

func (s *Store) ListAuditPage(ctx context.Context, filter store.AuditFilter) ([]store.AuditEntry, int64, error) {
	viewerID, err := uuid.Parse(filter.ViewerUserID)
	if err != nil {
		return nil, 0, err
	}
	actor, action, targetType, targetID := auditFilterValues(filter)
	var entries []store.AuditEntry
	var total int64
	err = s.withReadQueries(ctx, func(q *dbgen.Queries) error {
		count, err := q.CountAuditEntries(ctx, dbgen.CountAuditEntriesParams{
			Lower:        actor,
			Lower_2:      action,
			Lower_3:      targetType,
			Lower_4:      targetID,
			ViewerUserID: viewerID,
		})
		if err != nil {
			return err
		}
		rows, err := q.ListAuditEntries(ctx, dbgen.ListAuditEntriesParams{
			Lower:        actor,
			Lower_2:      action,
			Lower_3:      targetType,
			Lower_4:      targetID,
			Limit:        boundedInt32(filter.Limit),
			Offset:       boundedInt32(filter.Offset),
			ViewerUserID: viewerID,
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
