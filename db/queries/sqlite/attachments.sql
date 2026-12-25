-- name: CreateAttachment :one
INSERT INTO attachments (
    uploader_user_id, post_id, original_name, storage_key, mime_type,
    size_bytes, width, height, checksum_sha256, created_at, deleted_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: GetAttachmentByID :one
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE id = ?;

-- name: ListAttachmentsByPost :many
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE post_id = ? AND deleted_at IS NULL
ORDER BY id;

-- name: CountAttachmentsByPost :one
SELECT COUNT(*)
FROM attachments
WHERE post_id = ? AND deleted_at IS NULL;

-- name: BindAttachmentToPost :one
UPDATE attachments
SET post_id = sqlc.arg(post_id)
WHERE id = sqlc.arg(id)
  AND uploader_user_id = sqlc.arg(uploader_user_id)
  AND post_id IS NULL
  AND deleted_at IS NULL
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: ListPendingAttachmentsBefore :many
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE post_id IS NULL AND deleted_at IS NULL AND created_at < sqlc.arg(created_before)
ORDER BY id
LIMIT sqlc.arg(row_limit);

-- name: MarkPendingAttachmentRemoved :one
UPDATE attachments
SET deleted_at = sqlc.arg(removed_at)
WHERE id = sqlc.arg(id) AND uploader_user_id = sqlc.arg(uploader_user_id)
  AND post_id IS NULL AND deleted_at IS NULL
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: MarkPublishedAttachmentRemoved :one
UPDATE attachments
SET deleted_at = sqlc.arg(removed_at)
WHERE id = sqlc.arg(id) AND post_id = sqlc.arg(post_id) AND deleted_at IS NULL
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: ListRemovedAttachments :many
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE id > sqlc.arg(after_id) AND deleted_at IS NOT NULL
ORDER BY id
LIMIT sqlc.arg(row_limit);

-- name: PurgeRemovedAttachment :execrows
DELETE FROM attachments
WHERE id = ? AND deleted_at IS NOT NULL;

-- name: LockAttachmentStorageKey :exec
-- Acquire SQLite's write reservation before checking for an attachment row.
UPDATE attachments SET storage_key = storage_key WHERE 0;

-- name: AttachmentStorageKeyExists :one
SELECT EXISTS(SELECT 1 FROM attachments WHERE storage_key = ?);
