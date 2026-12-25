-- name: ListRanks :many
SELECT id, title, min_posts, created_at, updated_at
FROM ranks
ORDER BY min_posts, id;

-- name: GetRankByID :one
SELECT id, title, min_posts, created_at, updated_at
FROM ranks
WHERE id = $1;

-- name: LockRankByID :one
SELECT id, title, min_posts, created_at, updated_at
FROM ranks
WHERE id = $1
FOR UPDATE;

-- name: CreateRank :one
INSERT INTO ranks (title, min_posts, created_at, updated_at)
VALUES ($1, $2, $3, $4)
RETURNING id, title, min_posts, created_at, updated_at;

-- name: UpdateRank :one
UPDATE ranks
SET title = $1, min_posts = $2, updated_at = $3
WHERE id = $4
RETURNING id, title, min_posts, created_at, updated_at;

-- name: DeleteRank :one
DELETE FROM ranks
WHERE id = $1
RETURNING id;

-- name: CountAdminUsers :one
SELECT COUNT(*)
FROM users
WHERE sqlc.arg(search)::text = ''
   OR strpos(lower(username), lower(sqlc.arg(search)::text)) > 0
   OR strpos(lower(email), lower(sqlc.arg(search)::text)) > 0;

-- name: ListAdminUsersPage :many
SELECT id, username, email, role, is_verified, created_at, updated_at, verified_at, last_login_at
FROM users
WHERE sqlc.arg(search)::text = ''
   OR strpos(lower(username), lower(sqlc.arg(search)::text)) > 0
   OR strpos(lower(email), lower(sqlc.arg(search)::text)) > 0
ORDER BY LOWER(username), id
LIMIT sqlc.arg(limit_count)::bigint OFFSET sqlc.arg(offset_count)::bigint;

-- name: LockAdminUserByID :one
SELECT id, username, email, role, is_verified, created_at, updated_at, verified_at, last_login_at
FROM users
WHERE id = $1
FOR UPDATE;

-- name: GetAdminUserByID :one
SELECT id, username, email, role, is_verified, created_at, updated_at, verified_at, last_login_at
FROM users
WHERE id = $1;

-- name: CreateBan :one
INSERT INTO bans (user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at;

-- name: GetBanByID :one
SELECT id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at
FROM bans
WHERE id = $1;

-- name: ListBans :many
SELECT id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at
FROM bans
ORDER BY id DESC;

-- name: RevokeBan :one
UPDATE bans
SET revoked_at = $1, revoked_by = $2
WHERE id = $3 AND revoked_at IS NULL
RETURNING id, user_id, email, ip, reason, expires_at, created_by, revoked_at, revoked_by, created_at;

-- name: HasActiveBan :one
SELECT EXISTS (
    SELECT 1
    FROM bans
    WHERE revoked_at IS NULL
      AND (expires_at IS NULL OR expires_at > $1)
      AND (
          user_id = $2
          OR (email IS NOT NULL AND LOWER(email) = LOWER($3))
          OR (ip IS NOT NULL AND ip = $4)
      )
) AS active;

-- name: HasActiveBanForLogin :one
SELECT EXISTS (
    SELECT 1
    FROM bans b
    WHERE b.revoked_at IS NULL
      AND (b.expires_at IS NULL OR b.expires_at > $1)
      AND (
          (b.email IS NOT NULL AND LOWER(b.email) = LOWER($2))
          OR (b.user_id IS NOT NULL AND b.user_id IN (SELECT id FROM users WHERE LOWER(email) = LOWER($3)))
          OR (b.ip IS NOT NULL AND b.ip = $4)
      )
) AS active;

-- name: HasUsableAdministrator :one
SELECT EXISTS (
    SELECT 1
    FROM users u
    WHERE u.role = 'admin'
      AND NOT EXISTS (
          SELECT 1
          FROM bans b
          WHERE b.revoked_at IS NULL
            AND (b.expires_at IS NULL OR b.expires_at > sqlc.arg(now))
            AND (b.user_id = u.id OR LOWER(b.email) = LOWER(u.email))
      )
) AS usable;

-- name: LockBanGate :exec
UPDATE admin_locks SET name = 'bans' WHERE name = 'bans';

-- name: LockSettingsGate :exec
UPDATE admin_locks SET name = 'settings' WHERE name = 'settings';

-- name: ListAllTopics :many
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
ORDER BY id;

-- name: ListUserProfileIDs :many
SELECT user_id
FROM user_profiles
ORDER BY user_id;

-- name: GetUserPostCounts :one
SELECT
    (SELECT COUNT(*)
     FROM posts p
     JOIN topics t ON t.id = p.topic_id
     WHERE p.author_user_id = sqlc.arg(user_id)::uuid
       AND p.deleted_at IS NULL
       AND t.deleted_at IS NULL
       AND t.merged_into_topic_id IS NULL) AS post_count,
    (SELECT COUNT(*)
     FROM topics t
     WHERE t.author_user_id = sqlc.arg(user_id)::uuid
       AND t.deleted_at IS NULL
       AND t.merged_into_topic_id IS NULL) AS topic_count;

-- name: UpdateUserPostCounts :one
UPDATE user_profiles
SET post_count = sqlc.arg(post_count)::bigint,
    topic_count = sqlc.arg(topic_count)::bigint,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE user_id = sqlc.arg(user_id)::uuid
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
          last_active_at, post_count, topic_count, created_at, updated_at;
