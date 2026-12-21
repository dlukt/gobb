package admin

import (
	"context"
	"errors"

	appauth "github.com/dlukt/gobb/internal/auth"
	appsearch "github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/store"
)

// ActionMaintenanceRebuildSearch is the audit action recorded when the search
// index is rebuilt from maintenance.
const ActionMaintenanceRebuildSearch = "admin.maintenance.rebuild_search"

// MaintenanceService runs administrative maintenance actions.
type MaintenanceService struct {
	Store store.Store
}

// NewMaintenanceService returns a maintenance service backed by st.
func NewMaintenanceService(st store.Store) *MaintenanceService {
	return &MaintenanceService{Store: st}
}

func (s *MaintenanceService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin maintenance service requires a store")
	}
	return nil
}

// RebuildSearchIndex replaces the full-text search index from all non-deleted
// posts and records an audit entry in the same transaction.
func (s *MaintenanceService) RebuildSearchIndex(ctx context.Context, viewer *appauth.Viewer) (int64, error) {
	if err := RequireAdmin(viewer); err != nil {
		return 0, err
	}
	if err := s.requireReady(); err != nil {
		return 0, err
	}
	var indexed int64
	err := s.Store.WithTx(ctx, func(tx store.Store) error {
		if err := requireAdminState(ctx, tx, viewer); err != nil {
			return err
		}
		count, err := appsearch.RebuildIndex(ctx, tx)
		if err != nil {
			return err
		}
		indexed = count
		_, err = RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionMaintenanceRebuildSearch,
			TargetType: "system",
			Metadata:   map[string]any{"indexed_posts": count},
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	return indexed, nil
}
