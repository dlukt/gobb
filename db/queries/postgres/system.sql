-- name: GetSetting :one
SELECT value
FROM site_settings
WHERE key = $1
FOR SHARE;

-- name: SetSetting :exec
INSERT INTO site_settings (key, value, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (key) DO UPDATE
SET value = EXCLUDED.value,
    updated_at = EXCLUDED.updated_at;

-- name: ListSettings :many
SELECT key, value
FROM site_settings
ORDER BY key;

-- name: CreateStarterAuthor :exec
INSERT INTO users (id, username, email, password_hash, role, created_at, updated_at)
VALUES (sqlc.arg(id), sqlc.arg(username), '', '!', 'user', sqlc.arg(at), sqlc.arg(at));

-- name: EnsureGroup :one
INSERT INTO groups (name, slug, description, is_system, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (slug) DO UPDATE
SET slug = EXCLUDED.slug
RETURNING id, name, slug, description, is_system, created_at, updated_at;

-- name: GetGroupBySlug :one
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
WHERE slug = $1;

-- name: ListGroups :many
SELECT id, name, slug, description, is_system, created_at, updated_at
FROM groups
ORDER BY id;

-- name: EnsureGlobalPermission :exec
INSERT INTO global_permissions (group_id, permission)
VALUES ($1, $2)
ON CONFLICT (group_id, permission) DO NOTHING;

-- name: ListGlobalPermissions :many
SELECT permission
FROM global_permissions
WHERE group_id = $1
ORDER BY permission;

-- name: EnsureUserGroup :exec
INSERT INTO user_groups (user_id, group_id, created_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, group_id) DO NOTHING;

-- name: ListUserGroups :many
SELECT g.id, g.name, g.slug, g.description, g.is_system, g.created_at, g.updated_at
FROM user_groups ug
JOIN groups g ON g.id = ug.group_id
WHERE ug.user_id = $1
ORDER BY g.id
FOR SHARE OF ug;

-- name: InsertAudit :one
INSERT INTO audit_log (
    actor_user_id, action, target_type, target_id, forum_id, metadata, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, actor_user_id, action, target_type, target_id, forum_id, metadata, created_at;
