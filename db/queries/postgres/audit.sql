-- name: ListAuditEntries :many
SELECT
    a.id,
    a.actor_user_id,
    a.action,
    a.target_type,
    a.target_id,
    a.forum_id,
    a.metadata,
    a.created_at
FROM audit_log a
JOIN users u ON u.id = a.actor_user_id
WHERE (
        strpos(lower(u.username), lower($1)) > 0
        OR strpos(lower(u.email), lower($1)) > 0
        OR strpos(lower(a.actor_user_id::text), lower($1)) > 0
    )
  AND strpos(lower(a.action), lower($2)) > 0
  AND strpos(lower(COALESCE(a.target_type, '')), lower($3)) > 0
  AND strpos(lower(COALESCE(a.target_id, '')), lower($4)) > 0
  AND EXISTS (
      SELECT 1
      FROM users viewer
      WHERE viewer.id = sqlc.arg(viewer_user_id)
        AND viewer.role = 'admin'
  )
ORDER BY a.created_at DESC, a.id DESC
LIMIT $5 OFFSET $6;

-- name: CountAuditEntries :one
SELECT COUNT(*)
FROM audit_log a
JOIN users u ON u.id = a.actor_user_id
WHERE (
        strpos(lower(u.username), lower($1)) > 0
        OR strpos(lower(u.email), lower($1)) > 0
        OR strpos(lower(a.actor_user_id::text), lower($1)) > 0
    )
  AND strpos(lower(a.action), lower($2)) > 0
  AND strpos(lower(COALESCE(a.target_type, '')), lower($3)) > 0
  AND strpos(lower(COALESCE(a.target_id, '')), lower($4)) > 0
  AND EXISTS (
      SELECT 1
      FROM users viewer
      WHERE viewer.id = sqlc.arg(viewer_user_id)
        AND viewer.role = 'admin'
  );
