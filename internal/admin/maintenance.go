package admin

import (
	"context"
	"errors"
	"time"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	appsearch "github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
)

// Audit actions recorded by administrative maintenance operations.
const (
	ActionMaintenanceRebuildSearch   = "admin.maintenance.rebuild_search"
	ActionMaintenanceRecountCounters = "admin.maintenance.recount_counters"
	ActionMaintenanceCleanupUploads  = "admin.maintenance.cleanup_uploads"
)

const (
	maintenanceCleanupBatchSize = 100
	orphanUploadMaxAge          = 24 * time.Hour
	maintenanceMaxAttempts      = 5
)

// CounterRecountResult summarizes the rows reconciled by RecountCounters.
type CounterRecountResult struct {
	Forums int64
	Topics int64
	Users  int64
}

// MaintenanceService runs administrative maintenance actions.
type MaintenanceService struct {
	Store store.Store

	media storage.Store
}

// NewMaintenanceService returns a maintenance service backed by st.
func NewMaintenanceService(st store.Store) *MaintenanceService {
	return &MaintenanceService{Store: st}
}

// ConfigureMedia installs the storage backend used by upload cleanup.
func (s *MaintenanceService) ConfigureMedia(media storage.Store) {
	if s == nil {
		return
	}
	s.media = media
}

func (s *MaintenanceService) requireReady() error {
	if s == nil || s.Store == nil {
		return errors.New("admin maintenance service requires a store")
	}
	return nil
}

func (s *MaintenanceService) requireMedia() error {
	if s == nil || s.media == nil {
		return forum.ErrMediaUnavailable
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

// RecountCounters reconciles forum topic/post counters and last-post pointers,
// topic reply counts and last-post pointers, and user post/topic counters from
// live content. The work and its audit entry commit in one transaction.
func (s *MaintenanceService) RecountCounters(ctx context.Context, viewer *appauth.Viewer) (CounterRecountResult, error) {
	if err := RequireAdmin(viewer); err != nil {
		return CounterRecountResult{}, err
	}
	if err := s.requireReady(); err != nil {
		return CounterRecountResult{}, err
	}
	var (
		result  CounterRecountResult
		lastErr error
	)
	for attempt := 0; attempt < maintenanceMaxAttempts; attempt++ {
		result = CounterRecountResult{}
		lastErr = s.Store.WithTx(ctx, func(tx store.Store) error {
			// Lock all categories in the shared lock order so recounts serialize
			// with post/moderation writes that hold category share locks.
			categories, err := lockAllCategories(ctx, tx)
			if err != nil {
				return err
			}
			lockedCategories := make(map[int64]bool, len(categories))
			for _, category := range categories {
				lockedCategories[category.ID] = true
			}
			if err := requireAdminState(ctx, tx, viewer); err != nil {
				return err
			}
			now := time.Now().UTC()
			forums, err := tx.ListForums(ctx)
			if err != nil {
				return err
			}
			for _, board := range forums {
				// A category/forum created after the initial category list may
				// already be visible here; retry so every recounted forum's
				// category lock was held.
				if !lockedCategories[board.CategoryID] {
					return errBoardStructureChanged
				}
				if _, err := forum.RecountForum(ctx, tx, board.ID, now); err != nil {
					return err
				}
				result.Forums++
			}
			topics, err := tx.ListAllTopics(ctx)
			if err != nil {
				return err
			}
			for _, topic := range topics {
				if _, err := forum.RecountTopic(ctx, tx, topic.ID, now); err != nil {
					return err
				}
				result.Topics++
			}
			userIDs, err := tx.ListUserProfileIDs(ctx)
			if err != nil {
				return err
			}
			for _, userID := range userIDs {
				if _, err := forum.RecountUserPostCounts(ctx, tx, userID, now); err != nil {
					return err
				}
				result.Users++
			}
			_, err = RecordAudit(ctx, tx, viewer, AuditAction{
				Action:     ActionMaintenanceRecountCounters,
				TargetType: "system",
				Metadata: map[string]any{
					"forums": result.Forums,
					"topics": result.Topics,
					"users":  result.Users,
				},
			})
			return err
		})
		if errors.Is(lastErr, errBoardStructureChanged) {
			continue
		}
		break
	}
	if lastErr != nil {
		return CounterRecountResult{}, lastErr
	}
	return result, nil
}

// CleanupOrphanUploads deletes pending attachment rows and their stored files
// older than 24 hours, records an audit entry, and leaves bound uploads intact.
func (s *MaintenanceService) CleanupOrphanUploads(ctx context.Context, viewer *appauth.Viewer) (int64, error) {
	if err := RequireAdmin(viewer); err != nil {
		return 0, err
	}
	if err := s.requireReady(); err != nil {
		return 0, err
	}
	if err := s.requireMedia(); err != nil {
		return 0, err
	}
	cutoff := time.Now().UTC().Add(-orphanUploadMaxAge)
	var removed int64
	err := s.Store.WithTx(ctx, func(tx store.Store) error {
		removed = 0
		if err := requireAdminState(ctx, tx, viewer); err != nil {
			return err
		}
		for {
			rows, err := tx.ListPendingAttachmentsBefore(ctx, cutoff, maintenanceCleanupBatchSize)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			for _, row := range rows {
				deleted, err := tx.DeletePendingAttachment(ctx, row.ID)
				if errors.Is(err, store.ErrNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				// Delete the file before committing the row deletion so a file
				// deletion failure rolls the row back for a later retry instead
				// of leaving an unreferenced file behind.
				if err := s.media.Delete(ctx, storage.BucketUploads, deleted.StorageKey); err != nil && !errors.Is(err, storage.ErrNotFound) {
					return err
				}
				removed++
			}
			if len(rows) < maintenanceCleanupBatchSize {
				break
			}
		}
		_, err := RecordAudit(ctx, tx, viewer, AuditAction{
			Action:     ActionMaintenanceCleanupUploads,
			TargetType: "system",
			Metadata:   map[string]any{"removed_uploads": removed},
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	return removed, nil
}
