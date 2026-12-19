-- name: CreateReport :one
INSERT INTO reports (
    reporter_user_id, target_type, target_id, reason, details, status,
    resolved_by, resolved_at, created_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, reporter_user_id, target_type, target_id, reason, details, status, resolved_by, resolved_at, created_at;

-- name: GetReportByID :one
SELECT id, reporter_user_id, target_type, target_id, reason, details, status, resolved_by, resolved_at, created_at
FROM reports
WHERE id = ?;

-- name: LockReportByID :one
SELECT id, reporter_user_id, target_type, target_id, reason, details, status, resolved_by, resolved_at, created_at
FROM reports
WHERE id = ?;

-- name: ResolveReport :one
UPDATE reports
SET status = ?, resolved_by = ?, resolved_at = ?
WHERE id = ? AND status = 'open'
RETURNING id, reporter_user_id, target_type, target_id, reason, details, status, resolved_by, resolved_at, created_at;

-- name: ListReportsFiltered :many
SELECT
    r.id,
    r.reporter_user_id,
    r.target_type,
    r.target_id,
    r.reason,
    r.details,
    r.status,
    r.resolved_by,
    r.resolved_at,
    r.created_at,
    p.id AS post_id,
    p.topic_id AS post_topic_id,
    p.forum_id AS post_forum_id,
    p.author_user_id AS post_author_user_id,
    p.post_number AS post_number,
    p.body_md AS post_body_md,
    p.deleted_at AS post_deleted_at,
    t.id AS topic_id,
    t.title AS topic_title,
    t.slug AS topic_slug,
    t.deleted_at AS topic_deleted_at,
    f.id AS forum_id,
    f.title AS forum_title,
    f.slug AS forum_slug
FROM reports r
JOIN posts p ON p.id = r.target_id
JOIN topics t ON t.id = p.topic_id
JOIN forums f ON f.id = p.forum_id
WHERE (CAST(sqlc.arg(status) AS TEXT) = '' OR r.status = CAST(sqlc.arg(status) AS TEXT))
  AND (
    EXISTS (
      SELECT 1
      FROM users viewer
      WHERE viewer.id = CAST(sqlc.arg(user_id) AS TEXT)
        AND viewer.role = 'admin'
    )
    OR (
      EXISTS (
        SELECT 1
        FROM forum_permissions fp
        JOIN user_groups ug ON ug.group_id = fp.group_id
        WHERE fp.forum_id = p.forum_id
          AND fp.permission = 'view'
          AND ug.user_id = CAST(sqlc.arg(user_id) AS TEXT)
      )
      AND EXISTS (
        SELECT 1
        FROM forum_permissions fp
        JOIN user_groups ug ON ug.group_id = fp.group_id
        WHERE fp.forum_id = p.forum_id
          AND fp.permission = 'moderate'
          AND ug.user_id = CAST(sqlc.arg(user_id) AS TEXT)
      )
      AND EXISTS (
        SELECT 1
        FROM categories c
        WHERE c.id = f.category_id AND c.is_visible = 1
      )
    )
  )
ORDER BY r.created_at DESC, r.id DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);

-- name: CountReportsFiltered :one
SELECT COUNT(*)
FROM reports r
JOIN posts p ON p.id = r.target_id
JOIN topics t ON t.id = p.topic_id
JOIN forums f ON f.id = p.forum_id
WHERE (CAST(sqlc.arg(status) AS TEXT) = '' OR r.status = CAST(sqlc.arg(status) AS TEXT))
  AND (
    EXISTS (
      SELECT 1
      FROM users viewer
      WHERE viewer.id = CAST(sqlc.arg(user_id) AS TEXT)
        AND viewer.role = 'admin'
    )
    OR (
      EXISTS (
        SELECT 1
        FROM forum_permissions fp
        JOIN user_groups ug ON ug.group_id = fp.group_id
        WHERE fp.forum_id = p.forum_id
          AND fp.permission = 'view'
          AND ug.user_id = CAST(sqlc.arg(user_id) AS TEXT)
      )
      AND EXISTS (
        SELECT 1
        FROM forum_permissions fp
        JOIN user_groups ug ON ug.group_id = fp.group_id
        WHERE fp.forum_id = p.forum_id
          AND fp.permission = 'moderate'
          AND ug.user_id = CAST(sqlc.arg(user_id) AS TEXT)
      )
      AND EXISTS (
        SELECT 1
        FROM categories c
        WHERE c.id = f.category_id AND c.is_visible = 1
      )
    )
  );
