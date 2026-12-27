-- name: GetSetting :one
SELECT value
FROM site_settings
WHERE key = ?;

-- name: SetSetting :exec
INSERT INTO site_settings (key, value, updated_at)
VALUES (?, ?, ?)
ON CONFLICT (key) DO UPDATE
SET value = excluded.value,
    updated_at = excluded.updated_at;

-- name: ListSettings :many
SELECT key, value
FROM site_settings
ORDER BY key;

-- name: CreateStarterAuthor :exec
INSERT INTO users (id, username, email, password_hash, role, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(username), '', '!', 'user', sqlc.arg(at), sqlc.arg(at));

-- name: EnsureGroup :one
INSERT INTO groups (name, slug, description, is_system, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT (slug) DO UPDATE
SET slug = excluded.slug
RETURNING id, name, slug, description, is_system, created_at, updated_at;

-- name: GetGroupBySlug :one
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
WHERE slug = ?;

-- name: ListGroups :many
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
ORDER BY id;

-- name: EnsureGlobalPermission :exec
INSERT INTO global_permissions (group_id, permission)
VALUES (?, ?)
ON CONFLICT (group_id, permission) DO NOTHING;

-- name: ListGlobalPermissions :many
SELECT permission
FROM global_permissions
WHERE group_id = ?
ORDER BY permission;

-- name: EnsureUserGroup :exec
INSERT INTO user_groups (user_id, group_id, created_at)
VALUES (?, ?, ?)
ON CONFLICT (user_id, group_id) DO NOTHING;

-- name: ListUserGroups :many
SELECT g.id, g.name, g.slug, g.description, g.is_system, g.created_at, g.updated_at
FROM user_groups ug
JOIN groups g ON g.id = ug.group_id
WHERE ug.user_id = ?
ORDER BY g.id;

-- name: InsertAudit :one
INSERT INTO audit_log (
    actor_user_id, action, target_type, target_id, forum_id, metadata, created_at
)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING id, actor_user_id, action, target_type, target_id, forum_id, metadata, created_at;
