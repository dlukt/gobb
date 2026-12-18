-- name: EnsureUserProfile :exec
INSERT INTO user_profiles (user_id, created_at, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetUserProfile :one
SELECT user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html,
       last_active_at, post_count, topic_count, created_at, updated_at
FROM user_profiles
WHERE user_id = $1;

-- name: EnsureUserSettings :exec
INSERT INTO user_settings (user_id, updated_at)
VALUES ($1, $2)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetUserSettings :one
SELECT user_id, timezone, theme, posts_per_page, auto_subscribe_own,
       notify_reply, notify_quote, notify_mention, notify_pm, updated_at
FROM user_settings
WHERE user_id = $1;

-- name: CreateCategory :one
INSERT INTO categories (title, slug, description, position, is_visible, created_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, title, slug, description, position, is_visible, created_at, updated_at;

-- name: GetCategoryByID :one
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
WHERE id = $1;

-- name: GetCategoryBySlug :one
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
WHERE slug = $1;

-- name: ListCategories :many
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
ORDER BY position, id;

-- name: CreateForum :one
INSERT INTO forums (
    category_id, parent_forum_id, title, slug, description, position, is_archived,
    topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
    created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: GetForumByID :one
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE id = $1;

-- name: GetForumByCategoryAndSlug :one
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE category_id = $1 AND slug = $2;

-- name: ListForumsByCategory :many
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE category_id = $1
ORDER BY position, id;

-- name: ListForums :many
SELECT forums.id, forums.category_id, forums.parent_forum_id, forums.title, forums.slug,
       forums.description, forums.position, forums.is_archived, forums.topic_count,
       forums.post_count, forums.last_topic_id, forums.last_post_id, forums.last_post_at,
       forums.last_poster_user_id, forums.created_at, forums.updated_at
FROM forums
JOIN categories ON categories.id = forums.category_id
ORDER BY categories.position, categories.id, forums.position, forums.id;

-- name: EnsureForumPermission :exec
INSERT INTO forum_permissions (forum_id, group_id, permission)
VALUES ($1, $2, $3)
ON CONFLICT (forum_id, group_id, permission) DO NOTHING;

-- name: HasForumPermission :one
SELECT 1
FROM forum_permissions
WHERE forum_id = $1 AND group_id = $2 AND permission = $3
LIMIT 1;

-- name: ListForumPermissions :many
SELECT forum_id, group_id, permission
FROM forum_permissions
WHERE forum_id = $1
ORDER BY group_id, permission;

-- name: ListForumPermissionsByGroup :many
SELECT forum_id, group_id, permission
FROM forum_permissions
WHERE group_id = $1
ORDER BY forum_id, permission;

-- name: CreateTopic :one
INSERT INTO topics (
    forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
    merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
    last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: GetTopicByID :one
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE id = $1;

-- name: GetTopicBySlug :one
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE forum_id = $1 AND slug = $2;

-- name: ListTopicsByForum :many
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE forum_id = $1 AND deleted_at IS NULL AND merged_into_topic_id IS NULL
ORDER BY is_pinned DESC, COALESCE(last_post_at, created_at) DESC, id DESC
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: CountTopicsByForum :one
SELECT COUNT(*)
FROM topics
WHERE forum_id = $1 AND deleted_at IS NULL AND merged_into_topic_id IS NULL;

-- name: CreatePost :one
INSERT INTO posts (
    topic_id, forum_id, author_user_id, post_number, body_md, body_html,
    reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: GetPostByID :one
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE id = $1;

-- name: ListPostsByTopic :many
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = $1 AND deleted_at IS NULL
ORDER BY post_number, id
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: CountPostsByTopic :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = $1 AND deleted_at IS NULL;

-- name: CountVisiblePostsBefore :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = sqlc.arg(topic_id)::bigint
  AND deleted_at IS NULL
  AND (post_number < sqlc.arg(post_number)::bigint
       OR (post_number = sqlc.arg(post_number)::bigint AND id < sqlc.arg(post_id)::bigint));

-- name: InsertPostRevision :one
INSERT INTO post_revisions (post_id, editor_user_id, body_md, title, edit_reason, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, post_id, editor_user_id, body_md, title, edit_reason, created_at;

-- name: AllocateTopicPostNumber :one
UPDATE topics
SET next_post_number = next_post_number + 1
WHERE id = sqlc.arg(topic_id)::bigint
  AND forum_id = sqlc.arg(forum_id)::bigint
  AND is_locked = FALSE
  AND deleted_at IS NULL
  AND merged_into_topic_id IS NULL
RETURNING (next_post_number - 1)::bigint;

-- name: SetTopicFirstPost :one
UPDATE topics
SET last_post_id = sqlc.arg(post_id)::bigint,
    last_post_at = sqlc.arg(post_at)::timestamptz,
    last_poster_user_id = sqlc.arg(poster_user_id)::uuid,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RecordTopicReply :one
UPDATE topics
SET reply_count = reply_count + 1,
    last_post_id = sqlc.arg(post_id)::bigint,
    last_post_at = sqlc.arg(post_at)::timestamptz,
    last_poster_user_id = sqlc.arg(poster_user_id)::uuid,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RecordForumNewTopic :one
UPDATE forums
SET topic_count = topic_count + 1,
    post_count = post_count + 1,
    last_topic_id = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                         THEN sqlc.arg(topic_id)::bigint ELSE last_topic_id END,
    last_post_id = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                        THEN sqlc.arg(post_id)::bigint ELSE last_post_id END,
    last_post_at = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                        THEN sqlc.arg(post_at)::timestamptz ELSE last_post_at END,
    last_poster_user_id = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                               THEN sqlc.arg(poster_user_id)::uuid ELSE last_poster_user_id END,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(forum_id)::bigint
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: RecordForumReply :one
UPDATE forums
SET post_count = post_count + 1,
    last_topic_id = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                         THEN sqlc.arg(topic_id)::bigint ELSE last_topic_id END,
    last_post_id = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                        THEN sqlc.arg(post_id)::bigint ELSE last_post_id END,
    last_post_at = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                        THEN sqlc.arg(post_at)::timestamptz ELSE last_post_at END,
    last_poster_user_id = CASE WHEN last_post_id IS NULL OR last_post_id <= sqlc.arg(post_id)::bigint
                               THEN sqlc.arg(poster_user_id)::uuid ELSE last_poster_user_id END,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(forum_id)::bigint
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: IncrementUserPostStats :one
UPDATE user_profiles
SET post_count = post_count + sqlc.arg(post_delta)::bigint,
    topic_count = topic_count + sqlc.arg(topic_delta)::bigint,
    last_active_at = sqlc.arg(last_active_at)::timestamptz,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE user_id = sqlc.arg(user_id)::uuid
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html,
          last_active_at, post_count, topic_count, created_at, updated_at;
