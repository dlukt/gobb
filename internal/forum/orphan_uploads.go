package forum

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
)

const (
	pendingAttachmentMaxAge    = 24 * time.Hour
	pendingAttachmentBatchSize = 100
)

// CleanupOrphanUploads removes expired uploads and retries recorded removals.
func (s *Service) CleanupOrphanUploads(ctx context.Context, now time.Time) (int64, error) {
	if err := s.requireMedia(); err != nil {
		return 0, err
	}
	return CleanupOrphanUploads(ctx, s.store, s.media, now)
}

// CleanupOrphanUploads removes expired pending uploads, retries unfinished
// removals, and deletes final files older than 24 hours that lack a database
// reference.
func CleanupOrphanUploads(ctx context.Context, st store.Store, media storage.Store, now time.Time) (int64, error) {
	if st == nil || media == nil {
		return 0, ErrMediaUnavailable
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	cutoff := now.UTC().Add(-pendingAttachmentMaxAge)
	expireErr := expirePendingAttachments(ctx, st, now, cutoff)
	removed, removedErr := CleanupRemovedAttachments(ctx, st, media)
	untracked, untrackedErr := cleanupUntrackedUploads(ctx, st, media, cutoff)
	return removed + untracked, errors.Join(expireErr, removedErr, untrackedErr)
}

func expirePendingAttachments(ctx context.Context, st store.Store, now, cutoff time.Time) error {
	for {
		rows, err := st.ListPendingAttachmentsBefore(ctx, cutoff, pendingAttachmentBatchSize)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if _, err := st.MarkPendingAttachmentRemoved(ctx, row.ID, row.UploaderUserID, now); err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
		}
		if len(rows) < pendingAttachmentBatchSize {
			return nil
		}
	}
}

func cleanupUntrackedUploads(ctx context.Context, st store.Store, media storage.Store, cutoff time.Time) (int64, error) {
	keys, err := media.ListUploadsBefore(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("list old upload files: %w", err)
	}
	var removed int64
	var cleanupErr error
	for _, key := range keys {
		purged, err := cleanupUntrackedUpload(ctx, st, media, key, cutoff)
		if err != nil {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("check orphan upload %s: %w", key, err))
		}
		if purged {
			removed++
		}
	}
	return removed, cleanupErr
}

func cleanupUntrackedUpload(ctx context.Context, st store.Store, media storage.Store, key string, cutoff time.Time) (bool, error) {
	var purged bool
	err := st.WithTx(ctx, func(tx store.Store) error {
		if err := tx.LockAttachmentStorageKey(ctx, key); err != nil {
			return err
		}
		referenced, err := tx.AttachmentStorageKeyExists(ctx, key)
		if err != nil || referenced {
			return err
		}
		object, err := media.Open(ctx, storage.BucketUploads, key)
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := object.Reader.Close(); err != nil {
			return err
		}
		if !object.ModTime.Before(cutoff) {
			return nil
		}
		err = media.Delete(ctx, storage.BucketUploads, key)
		if errors.Is(err, storage.ErrNotFound) {
			return nil
		}
		purged = err == nil
		return err
	})
	return purged && err == nil, err
}
