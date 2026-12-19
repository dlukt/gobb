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
        instr(lower(u.username), lower(?)) > 0
        OR instr(lower(u.email), lower(?)) > 0
        OR instr(lower(CAST(a.actor_user_id AS TEXT)), lower(?)) > 0
    )
  AND instr(lower(a.action), lower(?)) > 0
  AND instr(lower(COALESCE(a.target_type, '')), lower(?)) > 0
  AND instr(lower(COALESCE(a.target_id, '')), lower(?)) > 0
  AND EXISTS (
      SELECT 1
      FROM users viewer
      WHERE viewer.id = CAST(? AS TEXT)
        AND viewer.role = 'admin'
  )
ORDER BY a.created_at DESC, a.id DESC
LIMIT ? OFFSET ?;

-- name: CountAuditEntries :one
SELECT COUNT(*)
FROM audit_log a
JOIN users u ON u.id = a.actor_user_id
WHERE (
        instr(lower(u.username), lower(?)) > 0
        OR instr(lower(u.email), lower(?)) > 0
        OR instr(lower(CAST(a.actor_user_id AS TEXT)), lower(?)) > 0
    )
  AND instr(lower(a.action), lower(?)) > 0
  AND instr(lower(COALESCE(a.target_type, '')), lower(?)) > 0
  AND instr(lower(COALESCE(a.target_id, '')), lower(?)) > 0
  AND EXISTS (
      SELECT 1
      FROM users viewer
      WHERE viewer.id = CAST(? AS TEXT)
        AND viewer.role = 'admin'
  );
