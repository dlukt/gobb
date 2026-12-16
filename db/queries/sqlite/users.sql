-- name: ListUsersByIDs :many
SELECT id, username
FROM users
WHERE id IN (sqlc.slice('user_ids'));
