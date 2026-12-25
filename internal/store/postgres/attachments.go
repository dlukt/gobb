package postgres

import (
	"context"
	"errors"
	"time"

	dbgen "github.com/dlukt/gobb/internal/db/postgres"
	"github.com/dlukt/gobb/internal/store"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (s *Store) CreateAttachment(ctx context.Context, attachment store.Attachment) (store.Attachment, error) {
	uploaderID, err := uuid.Parse(attachment.UploaderUserID)
	if err != nil {
		return store.Attachment{}, err
	}
	createdAt := attachment.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	row, err := s.q.CreateAttachment(ctx, dbgen.CreateAttachmentParams{
		UploaderUserID: uploaderID,
		PostID:         pgInt8(attachment.PostID),
		OriginalName:   attachment.OriginalName,
		StorageKey:     attachment.StorageKey,
		MimeType:       attachment.MIMEType,
		SizeBytes:      attachment.SizeBytes,
		Width:          pgInt8(attachment.Width),
		Height:         pgInt8(attachment.Height),
		ChecksumSha256: attachment.ChecksumSHA256,
		CreatedAt:      createdAt.UTC(),
		DeletedAt:      pgTime(attachment.DeletedAt),
	})
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) GetAttachmentByID(ctx context.Context, id int64) (store.Attachment, error) {
	row, err := s.q.GetAttachmentByID(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Attachment{}, store.ErrNotFound
	}
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) ListAttachmentsByPost(ctx context.Context, postID int64) ([]store.Attachment, error) {
	rows, err := s.q.ListAttachmentsByPost(ctx, pgtype.Int8{Int64: postID, Valid: true})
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
	return s.q.CountAttachmentsByPost(ctx, pgtype.Int8{Int64: postID, Valid: true})
}

func (s *Store) BindAttachmentToPost(ctx context.Context, attachmentID int64, uploaderUserID string, postID int64) (store.Attachment, error) {
	uploaderID, err := uuid.Parse(uploaderUserID)
	if err != nil {
		return store.Attachment{}, store.ErrNotFound
	}
	row, err := s.q.BindAttachmentToPost(ctx, dbgen.BindAttachmentToPostParams{
		PostID:         postID,
		ID:             attachmentID,
		UploaderUserID: uploaderID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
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
	uploaderID, err := uuid.Parse(uploaderUserID)
	if err != nil {
		return store.Attachment{}, store.ErrNotFound
	}
	row, err := s.q.MarkPendingAttachmentRemoved(ctx, dbgen.MarkPendingAttachmentRemovedParams{
		RemovedAt:      removedAt.UTC(),
		ID:             id,
		UploaderUserID: uploaderID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return store.Attachment{}, store.ErrNotFound
	}
	if err != nil {
		return store.Attachment{}, err
	}
	return convertAttachment(row), nil
}

func (s *Store) LockAttachmentStorageKey(ctx context.Context, key string) error {
	return s.q.LockAttachmentStorageKey(ctx, key)
}

func (s *Store) AttachmentStorageKeyExists(ctx context.Context, key string) (bool, error) {
	return s.q.AttachmentStorageKeyExists(ctx, key)
}

func (s *Store) MarkPublishedAttachmentRemoved(ctx context.Context, postID, id int64, removedAt time.Time) (store.Attachment, error) {
	row, err := s.q.MarkPublishedAttachmentRemoved(ctx, dbgen.MarkPublishedAttachmentRemovedParams{
		RemovedAt: removedAt.UTC(),
		ID:        id,
		PostID:    postID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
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
	uid, err := uuid.Parse(userID)
	if err != nil {
		return store.UserProfile{}, store.ErrNotFound
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	row, err := s.q.UpdateUserAvatar(ctx, dbgen.UpdateUserAvatarParams{
		AvatarKey:       avatarKey,
		AvatarUpdatedAt: updatedAt.UTC(),
		UpdatedAt:       updatedAt.UTC(),
		UserID:          uid,
	})
	if errors.Is(err, pgx.ErrNoRows) {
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
		UploaderUserID: row.UploaderUserID.String(),
		PostID:         pgInt8Ptr(row.PostID),
		OriginalName:   row.OriginalName,
		StorageKey:     row.StorageKey,
		MIMEType:       row.MimeType,
		SizeBytes:      row.SizeBytes,
		Width:          pgInt8Ptr(row.Width),
		Height:         pgInt8Ptr(row.Height),
		ChecksumSHA256: row.ChecksumSha256,
		CreatedAt:      row.CreatedAt,
		DeletedAt:      pgTimePtr(row.DeletedAt),
	}
}
