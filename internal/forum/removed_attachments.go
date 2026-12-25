package forum

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
)

const removedAttachmentBatchSize = 100

func markPublishedAttachmentsRemoved(ctx context.Context, tx store.Store, postID int64, ids []int64, now time.Time) ([]store.Attachment, error) {
	var removed []store.Attachment
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		attachment, err := tx.MarkPublishedAttachmentRemoved(ctx, postID, id, now)
		if errors.Is(err, store.ErrNotFound) {
			return nil, mediaValidationError("attachments", "One or more selected attachments are no longer available on this post.")
		}
		if err != nil {
			return nil, err
		}
		removed = append(removed, attachment)
	}
	return removed, nil
}

func cleanupRemovedAttachment(ctx context.Context, st store.Store, media storage.Store, attachment store.Attachment) (bool, error) {
	if media == nil {
		return false, ErrMediaUnavailable
	}
	if err := media.Delete(ctx, storage.BucketUploads, attachment.StorageKey); err != nil && !errors.Is(err, storage.ErrNotFound) {
		return false, fmt.Errorf("delete removed attachment %d: %w", attachment.ID, err)
	}
	return st.PurgeRemovedAttachment(ctx, attachment.ID)
}

// CleanupRemovedAttachments retries deleting files for committed removal
// records. The record remains until storage confirms the bytes are gone.
func CleanupRemovedAttachments(ctx context.Context, st store.Store, media storage.Store) (int64, error) {
	if st == nil || media == nil {
		return 0, ErrMediaUnavailable
	}
	var afterID, removed int64
	var cleanupErr error
	for {
		rows, err := st.ListRemovedAttachments(ctx, afterID, removedAttachmentBatchSize)
		if err != nil {
			return removed, errors.Join(cleanupErr, err)
		}
		for _, attachment := range rows {
			afterID = attachment.ID
			purged, err := cleanupRemovedAttachment(ctx, st, media, attachment)
			if err != nil {
				cleanupErr = errors.Join(cleanupErr, err)
			}
			if purged {
				removed++
			}
		}
		if len(rows) < removedAttachmentBatchSize {
			return removed, cleanupErr
		}
	}
}
