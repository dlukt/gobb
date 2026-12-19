-- name: GetGroupByID :one
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
WHERE id = ?;

-- name: LockGroupByID :one
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
WHERE id = ?;

-- name: CreateGroup :one
INSERT INTO groups (name, slug, description, is_system, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING id, name, slug, description, is_system, created_at, updated_at;

-- name: UpdateGroup :one
UPDATE groups
SET name = ?, slug = ?, description = ?, updated_at = ?
WHERE id = ?
RETURNING id, name, slug, description, is_system, created_at, updated_at;

-- name: DeleteGroup :one
DELETE FROM groups
WHERE id = ?
RETURNING id;

-- name: DeleteGlobalPermissionsByGroup :exec
DELETE FROM global_permissions
WHERE group_id = ?;

-- name: DeleteForumPermissionsByGroup :exec
DELETE FROM forum_permissions
WHERE group_id = ?;

-- name: DeleteUserGroup :execrows
DELETE FROM user_groups
WHERE user_id = ? AND group_id = ?;

-- name: ListGroupMembers :many
SELECT u.id, u.username, u.email, u.role, u.is_verified
FROM user_groups ug
JOIN users u ON u.id = ug.user_id
WHERE ug.group_id = ?
ORDER BY u.username, u.id;

-- name: GetUserAccountByID :one
SELECT id, username, email, role, is_verified
FROM users
WHERE id = ?;

-- name: GetUserAccountByIdentifier :one
SELECT id, username, email, role, is_verified
FROM users
WHERE username = ? COLLATE NOCASE OR LOWER(email) = LOWER(?)
LIMIT 1;

-- name: HasUserGroup :one
SELECT 1
FROM user_groups
WHERE user_id = ? AND group_id = ?
LIMIT 1;
