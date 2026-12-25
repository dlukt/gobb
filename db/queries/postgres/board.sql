-- name: EnsureUserProfile :exec
INSERT INTO user_profiles (user_id, created_at, updated_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetUserProfile :one
SELECT user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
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
WHERE id = $1
FOR SHARE;

-- name: GetCategoryBySlug :one
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
WHERE slug = $1;

-- name: ListCategories :many
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
ORDER BY position, id;

-- name: LockCategoryByID :one
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
WHERE id = $1
FOR UPDATE;

-- name: UpdateCategory :one
UPDATE categories
SET title = $1, slug = $2, description = $3, position = $4, is_visible = $5, updated_at = $6
WHERE id = $7
RETURNING id, title, slug, description, position, is_visible, created_at, updated_at;

-- name: DeleteCategory :one
DELETE FROM categories
WHERE id = $1
RETURNING id;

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

-- name: UpdateForum :one
UPDATE forums
SET category_id = $1, parent_forum_id = $2, title = $3, slug = $4, description = $5,
    position = $6, is_archived = $7, updated_at = $8
WHERE id = $9
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: DeleteForum :one
DELETE FROM forums
WHERE id = $1
RETURNING id;

-- name: CountForumsByCategory :one
SELECT COUNT(*)
FROM forums
WHERE category_id = $1;

-- name: CountChildForums :one
SELECT COUNT(*)
FROM forums
WHERE parent_forum_id = $1;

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
ORDER BY group_id, permission
FOR SHARE;

-- name: ListForumPermissionsByGroup :many
SELECT forum_id, group_id, permission
FROM forum_permissions
WHERE group_id = $1
ORDER BY forum_id, permission
FOR SHARE;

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

-- name: CountAllTopicsByForum :one
SELECT COUNT(*)
FROM topics
WHERE forum_id = $1;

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
    last_topic_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                              OR last_post_at < sqlc.arg(post_at)::timestamptz
                              OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                         THEN sqlc.arg(topic_id)::bigint ELSE last_topic_id END,
    last_post_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)::timestamptz
                             OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                        THEN sqlc.arg(post_id)::bigint ELSE last_post_id END,
    last_post_at = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)::timestamptz
                             OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                        THEN sqlc.arg(post_at)::timestamptz ELSE last_post_at END,
    last_poster_user_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                                    OR last_post_at < sqlc.arg(post_at)::timestamptz
                                    OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                               THEN sqlc.arg(poster_user_id)::uuid ELSE last_poster_user_id END,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(forum_id)::bigint
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: RecordForumReply :one
UPDATE forums
SET post_count = post_count + 1,
    last_topic_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                              OR last_post_at < sqlc.arg(post_at)::timestamptz
                              OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                         THEN sqlc.arg(topic_id)::bigint ELSE last_topic_id END,
    last_post_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)::timestamptz
                             OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                        THEN sqlc.arg(post_id)::bigint ELSE last_post_id END,
    last_post_at = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)::timestamptz
                             OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                        THEN sqlc.arg(post_at)::timestamptz ELSE last_post_at END,
    last_poster_user_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                                    OR last_post_at < sqlc.arg(post_at)::timestamptz
                                    OR (last_post_at = sqlc.arg(post_at)::timestamptz AND last_post_id <= sqlc.arg(post_id)::bigint)
                               THEN sqlc.arg(poster_user_id)::uuid ELSE last_poster_user_id END,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(forum_id)::bigint
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: IncrementUserPostStats :one
UPDATE user_profiles
SET post_count = CASE WHEN post_count + sqlc.arg(post_delta)::bigint < 0 THEN 0 ELSE post_count + sqlc.arg(post_delta)::bigint END,
    topic_count = CASE WHEN topic_count + sqlc.arg(topic_delta)::bigint < 0 THEN 0 ELSE topic_count + sqlc.arg(topic_delta)::bigint END,
    last_active_at = sqlc.arg(last_active_at)::timestamptz,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE user_id = sqlc.arg(user_id)::uuid
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
          last_active_at, post_count, topic_count, created_at, updated_at;

-- name: GetUserAuthState :one
SELECT role, is_verified, email
FROM users
WHERE id = $1
FOR SHARE;

-- name: AdjustUserPostStats :one
UPDATE user_profiles
SET post_count = CASE WHEN post_count + sqlc.arg(post_delta)::bigint < 0 THEN 0 ELSE post_count + sqlc.arg(post_delta)::bigint END,
    topic_count = CASE WHEN topic_count + sqlc.arg(topic_delta)::bigint < 0 THEN 0 ELSE topic_count + sqlc.arg(topic_delta)::bigint END,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE user_id = sqlc.arg(user_id)::uuid
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
          last_active_at, post_count, topic_count, created_at, updated_at;

-- name: LockForumByID :one
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE id = $1
FOR UPDATE;

-- name: LockTopicByID :one
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE id = $1
FOR UPDATE;

-- name: LockPostByID :one
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE id = $1
FOR UPDATE;

-- name: UpdatePostEdit :one
UPDATE posts
SET body_md = sqlc.arg(body_md),
    body_html = sqlc.arg(body_html),
    edited_at = sqlc.arg(edited_at)::timestamptz,
    edit_count = edit_count + 1,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(post_id)::bigint AND deleted_at IS NULL
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: SoftDeletePost :one
UPDATE posts
SET deleted_at = sqlc.arg(deleted_at)::timestamptz,
    deleted_by = sqlc.arg(deleted_by)::uuid,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(post_id)::bigint AND deleted_at IS NULL
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: SoftDeleteTopic :one
UPDATE topics
SET deleted_at = sqlc.arg(deleted_at)::timestamptz,
    deleted_by = sqlc.arg(deleted_by)::uuid,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint AND deleted_at IS NULL
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: ListPostRevisionsByPost :many
SELECT id, post_id, editor_user_id, body_md, title, edit_reason, created_at
FROM post_revisions
WHERE post_id = $1
ORDER BY created_at, id;

-- name: ListRecentPostRevisionsByPost :many
SELECT id, post_id, editor_user_id, body_md, title, edit_reason, created_at
FROM post_revisions
WHERE post_id = $1
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit)::bigint;

-- name: CountTopicReplies :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = $1 AND deleted_at IS NULL AND post_number > 1;

-- name: GetLastVisiblePostByTopic :one
SELECT id, author_user_id, created_at
FROM posts
WHERE topic_id = $1 AND deleted_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: UpdateTopicPostState :one
UPDATE topics
SET reply_count = sqlc.arg(reply_count)::bigint,
    last_post_id = sqlc.narg(last_post_id)::bigint,
    last_post_at = sqlc.narg(last_post_at)::timestamptz,
    last_poster_user_id = sqlc.narg(last_poster_user_id)::uuid,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: ListTopicPostAuthorCounts :many
SELECT author_user_id, COUNT(*) AS post_count
FROM posts
WHERE topic_id = $1 AND deleted_at IS NULL
GROUP BY author_user_id;

-- name: CountVisiblePostsByForum :one
SELECT COUNT(*)
FROM posts p
JOIN topics t ON t.id = p.topic_id
WHERE p.forum_id = $1 AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL AND t.merged_into_topic_id IS NULL;

-- name: GetLastVisiblePostByForum :one
SELECT p.id, p.topic_id, p.author_user_id, p.created_at
FROM posts p
JOIN topics t ON t.id = p.topic_id
WHERE p.forum_id = $1 AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL AND t.merged_into_topic_id IS NULL
ORDER BY p.created_at DESC, p.id DESC
LIMIT 1;

-- name: UpdateForumPostState :one
UPDATE forums
SET topic_count = sqlc.arg(topic_count)::bigint,
    post_count = sqlc.arg(post_count)::bigint,
    last_topic_id = sqlc.narg(last_topic_id)::bigint,
    last_post_id = sqlc.narg(last_post_id)::bigint,
    last_post_at = sqlc.narg(last_post_at)::timestamptz,
    last_poster_user_id = sqlc.narg(last_poster_user_id)::uuid,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(forum_id)::bigint
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: ListTopicsByForumForModeration :many
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE forum_id = $1 AND merged_into_topic_id IS NULL
ORDER BY is_pinned DESC, COALESCE(last_post_at, created_at) DESC, id DESC
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: CountTopicsByForumForModeration :one
SELECT COUNT(*)
FROM topics
WHERE forum_id = $1 AND merged_into_topic_id IS NULL;

-- name: ListPostsByTopicForModeration :many
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = $1
ORDER BY post_number, id
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: CountPostsByTopicForModeration :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = $1;

-- name: CountAllPostsBefore :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = sqlc.arg(topic_id)::bigint
  AND (post_number < sqlc.arg(post_number)::bigint
       OR (post_number = sqlc.arg(post_number)::bigint AND id < sqlc.arg(post_id)::bigint));

-- name: ListAllPostsByTopic :many
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = $1
ORDER BY post_number, id;

-- name: GetFirstPostByTopic :one
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = $1
ORDER BY post_number, id
LIMIT 1;

-- name: SetTopicPinned :one
UPDATE topics
SET is_pinned = sqlc.arg(is_pinned)::boolean,
    pinned_at = sqlc.narg(pinned_at)::timestamptz,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: SetTopicLocked :one
UPDATE topics
SET is_locked = sqlc.arg(is_locked)::boolean,
    locked_at = sqlc.narg(locked_at)::timestamptz,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: MoveTopic :one
UPDATE topics
SET forum_id = sqlc.arg(forum_id)::bigint,
    slug = sqlc.arg(slug),
    moved_from_forum_id = sqlc.arg(moved_from_forum_id)::bigint,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: UpdateTopicNextPostNumber :one
UPDATE topics
SET next_post_number = sqlc.arg(next_post_number)::bigint,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RenameTopic :one
UPDATE topics
SET title = sqlc.arg(title), slug = sqlc.arg(slug), updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: MarkTopicMerged :one
UPDATE topics
SET merged_into_topic_id = sqlc.arg(merged_into_topic_id)::bigint,
    reply_count = 0,
    last_post_id = NULL,
    last_post_at = NULL,
    last_poster_user_id = NULL,
    next_post_number = 2,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RestorePost :one
UPDATE posts
SET deleted_at = NULL,
    deleted_by = NULL,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(post_id)::bigint AND deleted_at IS NOT NULL
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: RestoreTopic :one
UPDATE topics
SET deleted_at = NULL,
    deleted_by = NULL,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE id = sqlc.arg(topic_id)::bigint AND deleted_at IS NOT NULL
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: UpdatePostsForumByTopic :exec
UPDATE posts
SET forum_id = sqlc.arg(forum_id)::bigint
WHERE topic_id = sqlc.arg(topic_id)::bigint;

-- name: UpdatePostPlacement :one
UPDATE posts
SET topic_id = sqlc.arg(topic_id)::bigint,
    forum_id = sqlc.arg(forum_id)::bigint,
    post_number = sqlc.arg(post_number)::bigint
WHERE id = sqlc.arg(post_id)::bigint
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;
