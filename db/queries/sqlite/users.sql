-- name: ListUsersByIDs :many
SELECT id, username
FROM users
WHERE id IN (sqlc.slice('user_ids'));

-- name: ListUserCardsByIDs :many
SELECT u.id,
       u.username,
       u.created_at AS joined_at,
       COALESCE(p.post_count, 0) AS post_count,
       COALESCE(p.signature_md, '') AS signature_md,
       COALESCE(p.signature_html, '') AS signature_html,
       p.avatar_key AS avatar_key,
       p.avatar_updated_at AS avatar_updated_at
FROM users u
LEFT JOIN user_profiles p ON p.user_id = u.id
WHERE u.id IN (sqlc.slice('user_ids'));

-- name: GetUserByUsername :one
SELECT id, username
FROM users
WHERE LOWER(username) = LOWER(?)
LIMIT 1;
