-- name: CreateAttachment :one
INSERT INTO attachments (
    uploader_user_id, post_id, original_name, storage_key, mime_type,
    size_bytes, width, height, checksum_sha256, created_at, deleted_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: GetAttachmentByID :one
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE id = $1;

-- name: ListAttachmentsByPost :many
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE post_id = $1 AND deleted_at IS NULL
ORDER BY id;

-- name: CountAttachmentsByPost :one
SELECT COUNT(*)
FROM attachments
WHERE post_id = $1 AND deleted_at IS NULL;

-- name: BindAttachmentToPost :one
UPDATE attachments
SET post_id = sqlc.arg(post_id)::bigint
WHERE id = sqlc.arg(id)::bigint
  AND uploader_user_id = sqlc.arg(uploader_user_id)::uuid
  AND post_id IS NULL
  AND deleted_at IS NULL
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: ListPendingAttachmentsBefore :many
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE post_id IS NULL
  AND deleted_at IS NULL
  AND created_at < sqlc.arg(created_before)::timestamptz
ORDER BY id
LIMIT sqlc.arg(row_limit)::bigint;

-- name: MarkPendingAttachmentRemoved :one
UPDATE attachments
SET deleted_at = sqlc.arg(removed_at)::timestamptz
WHERE id = sqlc.arg(id)::bigint AND uploader_user_id = sqlc.arg(uploader_user_id)::uuid
  AND post_id IS NULL AND deleted_at IS NULL
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: MarkPublishedAttachmentRemoved :one
UPDATE attachments
SET deleted_at = sqlc.arg(removed_at)::timestamptz
WHERE id = sqlc.arg(id)::bigint AND post_id = sqlc.arg(post_id)::bigint AND deleted_at IS NULL
RETURNING id, uploader_user_id, post_id, original_name, storage_key, mime_type,
          size_bytes, width, height, checksum_sha256, created_at, deleted_at;

-- name: ListRemovedAttachments :many
SELECT id, uploader_user_id, post_id, original_name, storage_key, mime_type,
       size_bytes, width, height, checksum_sha256, created_at, deleted_at
FROM attachments
WHERE id > sqlc.arg(after_id)::bigint AND deleted_at IS NOT NULL
ORDER BY id
LIMIT sqlc.arg(row_limit)::bigint;

-- name: PurgeRemovedAttachment :execrows
DELETE FROM attachments
WHERE id = $1 AND deleted_at IS NOT NULL;

-- name: LockAttachmentStorageKey :exec
SELECT pg_advisory_xact_lock(hashtextextended(current_schema() || ':gobb.attachments:' || sqlc.arg(storage_key)::text, 0));

-- name: AttachmentStorageKeyExists :one
SELECT EXISTS(SELECT 1 FROM attachments WHERE storage_key = $1);
