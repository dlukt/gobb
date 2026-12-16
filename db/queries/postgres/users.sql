-- name: ListUsersByIDs :many
SELECT id, username
FROM users
WHERE id = ANY($1::uuid[]);
