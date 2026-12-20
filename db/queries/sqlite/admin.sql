-- name: ListRanks :many
SELECT id, title, min_posts, created_at, updated_at
FROM ranks
ORDER BY min_posts, id;

-- name: GetRankByID :one
SELECT id, title, min_posts, created_at, updated_at
FROM ranks
WHERE id = ?;

-- name: LockRankByID :one
SELECT id, title, min_posts, created_at, updated_at
FROM ranks
WHERE id = ?;

-- name: CreateRank :one
INSERT INTO ranks (title, min_posts, created_at, updated_at)
VALUES (?, ?, ?, ?)
RETURNING id, title, min_posts, created_at, updated_at;

-- name: UpdateRank :one
UPDATE ranks
SET title = ?, min_posts = ?, updated_at = ?
WHERE id = ?
RETURNING id, title, min_posts, created_at, updated_at;

-- name: DeleteRank :one
DELETE FROM ranks
WHERE id = ?
RETURNING id;

-- name: ListAdminUsers :many
SELECT id, username, email, role, is_verified, created_at, updated_at, verified_at, last_login_at
FROM users
ORDER BY username COLLATE NOCASE, id
LIMIT 200;

-- name: SearchAdminUsers :many
SELECT id, username, email, role, is_verified, created_at, updated_at, verified_at, last_login_at
FROM users
WHERE instr(lower(username), lower(?)) > 0
   OR instr(lower(email), lower(?)) > 0
ORDER BY username COLLATE NOCASE, id
LIMIT 200;

-- name: LockAdminUserByID :one
SELECT id, username, email, role, is_verified, created_at, updated_at, verified_at, last_login_at
FROM users
WHERE id = ?;

-- name: GetAdminUserByID :one
SELECT id, username, email, role, is_verified, created_at, updated_at, verified_at, last_login_at
FROM users
WHERE id = ?;

-- name: CreateBan :one
INSERT INTO bans (user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at;

-- name: GetBanByID :one
SELECT id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at
FROM bans
WHERE id = ?;

-- name: ListBans :many
SELECT id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at
FROM bans
ORDER BY id DESC;

-- name: RevokeBan :one
UPDATE bans
SET revoked_at = ?, revoked_by = ?
WHERE id = ? AND revoked_at IS NULL
RETURNING id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at;

-- name: HasActiveBan :one
SELECT EXISTS (
    SELECT 1
    FROM bans
    WHERE revoked_at IS NULL
      AND (expires_at IS NULL OR expires_at > ?)
      AND (
          user_id = ?
          OR (email IS NOT NULL AND LOWER(email) = LOWER(?))
          OR (ip IS NOT NULL AND ip = ?)
      )
) AS active;

-- name: HasActiveBanForLogin :one
SELECT EXISTS (
    SELECT 1
    FROM bans b
    WHERE b.revoked_at IS NULL
      AND (b.expires_at IS NULL OR b.expires_at > ?)
      AND (
          (b.email IS NOT NULL AND LOWER(b.email) = LOWER(?))
          OR (b.user_id IS NOT NULL AND b.user_id IN (SELECT id FROM users WHERE LOWER(email) = LOWER(?)))
          OR (b.ip IS NOT NULL AND b.ip = ?)
      )
) AS active;

-- name: LockBanGate :exec
UPDATE admin_locks SET name = 'bans' WHERE name = 'bans';

-- name: LockSettingsGate :exec
UPDATE admin_locks SET name = 'settings' WHERE name = 'settings';
