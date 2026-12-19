-- name: GetGroupByID :one
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
WHERE id = $1;

-- name: LockGroupByID :one
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
WHERE id = $1
FOR UPDATE;

-- name: CreateGroup :one
INSERT INTO groups (name, slug, description, is_system, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, name, slug, description, is_system, created_at, updated_at;

-- name: UpdateGroup :one
UPDATE groups
SET name = $1, slug = $2, description = $3, updated_at = $4
WHERE id = $5
RETURNING id, name, slug, description, is_system, created_at, updated_at;

-- name: DeleteGroup :one
DELETE FROM groups
WHERE id = $1
RETURNING id;

-- name: DeleteGlobalPermissionsByGroup :exec
DELETE FROM global_permissions
WHERE group_id = $1;

-- name: DeleteForumPermissionsByGroup :exec
DELETE FROM forum_permissions
WHERE group_id = $1;

-- name: DeleteUserGroup :execrows
DELETE FROM user_groups
WHERE user_id = $1 AND group_id = $2;

-- name: ListGroupMembers :many
SELECT u.id, u.username, u.email, u.role, u.is_verified
FROM user_groups ug
JOIN users u ON u.id = ug.user_id
WHERE ug.group_id = $1
ORDER BY u.username, u.id;

-- name: GetUserAccountByID :one
SELECT id, username, email, role, is_verified
FROM users
WHERE id = $1;

-- name: GetUserAccountByIdentifier :one
SELECT id, username, email, role, is_verified
FROM users
WHERE LOWER(username COLLATE "C") = LOWER($1 COLLATE "C") OR LOWER(email) = LOWER($2)
LIMIT 1;

-- name: HasUserGroup :one
SELECT 1
FROM user_groups
WHERE user_id = $1 AND group_id = $2
LIMIT 1;
