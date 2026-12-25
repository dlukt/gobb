package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/sqlite"
	"github.com/dlukt/gobb/internal/store"
)

func (s *Store) CreateAttachment(ctx context.Context, attachment store.Attachment) (store.Attachment, error) {
	createdAt := attachment.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreateAttachment(ctx, dbgen.CreateAttachmentParams{
		UploaderUserID: attachment.UploaderUserID,
		PostID:         nullInt64(attachment.PostID),
		OriginalName:   attachment.OriginalName,
		StorageKey:     attachment.StorageKey,
		MimeType:       attachment.MIMEType,
		SizeBytes:      attachment.SizeBytes,
		Width:          nullInt64(attachment.Width),
		Height:         nullInt64(attachment.Height),
		ChecksumSha256: attachment.ChecksumSHA256,
		CreatedAt:      createdAt.UTC(),
		DeletedAt:      nullTime(attachment.DeletedAt),
	})
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) GetAttachmentByID(ctx context.Context, id int64) (store.Attachment, error) {
	row, err := s.q.GetAttachmentByID(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Attachment{}, store.ErrNotFound
	}
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) ListAttachmentsByPost(ctx context.Context, postID int64) ([]store.Attachment, error) {
	rows, err := s.q.ListAttachmentsByPost(ctx, sql.NullInt64{Int64: postID, Valid: true})
	if err != nil {
		return nil, err
	}
	attachments := make([]store.Attachment, 0, len(rows))
	for _, row := range rows {
		attachments = append(attachments, convertAttachment(row))
	}
	return attachments, nil
}

func (s *Store) CountAttachmentsByPost(ctx context.Context, postID int64) (int64, error) {
	return s.q.CountAttachmentsByPost(ctx, sql.NullInt64{Int64: postID, Valid: true})
}

func (s *Store) BindAttachmentToPost(ctx context.Context, attachmentID int64, uploaderUserID string, postID int64) (store.Attachment, error) {
	row, err := s.q.BindAttachmentToPost(ctx, dbgen.BindAttachmentToPostParams{
		PostID:         sql.NullInt64{Int64: postID, Valid: true},
		ID:             attachmentID,
		UploaderUserID: uploaderUserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Attachment{}, store.ErrNotFound
	}
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) ListPendingAttachmentsBefore(ctx context.Context, createdBefore time.Time, limit int64) ([]store.Attachment, error) {
	if limit < 0 {
		return nil, store.ErrInvalidPagination
	}
	rows, err := s.q.ListPendingAttachmentsBefore(ctx, dbgen.ListPendingAttachmentsBeforeParams{
		CreatedBefore: createdBefore.UTC(),
		RowLimit:      limit,
	})
	if err != nil {
		return nil, err
	}
	attachments := make([]store.Attachment, 0, len(rows))
	for _, row := range rows {
		attachments = append(attachments, convertAttachment(row))
	}
	return attachments, nil
}

func (s *Store) MarkPendingAttachmentRemoved(ctx context.Context, id int64, uploaderUserID string, removedAt time.Time) (store.Attachment, error) {
	row, err := s.q.MarkPendingAttachmentRemoved(ctx, dbgen.MarkPendingAttachmentRemovedParams{
		RemovedAt:      sql.NullTime{Time: removedAt.UTC(), Valid: true},
		ID:             id,
		UploaderUserID: uploaderUserID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Attachment{}, store.ErrNotFound
	}
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) LockAttachmentStorageKey(ctx context.Context, _ string) error {
	return s.q.LockAttachmentStorageKey(ctx)
}

func (s *Store) AttachmentStorageKeyExists(ctx context.Context, key string) (bool, error) {
	return s.q.AttachmentStorageKeyExists(ctx, key)
}

func (s *Store) MarkPublishedAttachmentRemoved(ctx context.Context, postID, id int64, removedAt time.Time) (store.Attachment, error) {
	row, err := s.q.MarkPublishedAttachmentRemoved(ctx, dbgen.MarkPublishedAttachmentRemovedParams{
		RemovedAt: sql.NullTime{Time: removedAt.UTC(), Valid: true},
		ID:        id,
		PostID:    sql.NullInt64{Int64: postID, Valid: true},
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.Attachment{}, store.ErrNotFound
	}
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) ListRemovedAttachments(ctx context.Context, afterID, limit int64) ([]store.Attachment, error) {
	if limit < 0 {
		return nil, store.ErrInvalidPagination
	}
	rows, err := s.q.ListRemovedAttachments(ctx, dbgen.ListRemovedAttachmentsParams{
		AfterID:  afterID,
		RowLimit: limit,
	})
	if err != nil {
		return nil, err
	}
	attachments := make([]store.Attachment, 0, len(rows))
	for _, row := range rows {
		attachments = append(attachments, convertAttachment(row))
	}
	return attachments, nil
}

func (s *Store) PurgeRemovedAttachment(ctx context.Context, id int64) (bool, error) {
	count, err := s.q.PurgeRemovedAttachment(ctx, id)
	return count > 0, err
}

func (s *Store) UpdateUserAvatar(ctx context.Context, userID, avatarKey string, updatedAt time.Time) (store.UserProfile, error) {
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateUserAvatar(ctx, dbgen.UpdateUserAvatarParams{
		AvatarKey:       sql.NullString{String: avatarKey, Valid: true},
		AvatarUpdatedAt: sql.NullTime{Time: updatedAt.UTC(), Valid: true},
		UpdatedAt:       updatedAt.UTC(),
		UserID:          userID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return store.UserProfile{}, store.ErrNotFound
	}
	if err != nil {
		return store.UserProfile{}, err
	}
	return convertUserProfile(row), nil
}

func convertAttachment(row dbgen.Attachment) store.Attachment {
	return store.Attachment{
		ID:             row.ID,
		UploaderUserID: row.UploaderUserID,
		PostID:         int64Ptr(row.PostID),
		OriginalName:   row.OriginalName,
		StorageKey:     row.StorageKey,
		MIMEType:       row.MimeType,
		SizeBytes:      row.SizeBytes,
		Width:          int64Ptr(row.Width),
		Height:         int64Ptr(row.Height),
		ChecksumSHA256: row.ChecksumSha256,
		CreatedAt:      row.CreatedAt,
		DeletedAt:      timePtr(row.DeletedAt),
	}
}
