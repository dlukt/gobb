-- name: EnsureUserProfile :exec
INSERT INTO user_profiles (user_id, created_at, updated_at)
VALUES (?, ?, ?)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetUserProfile :one
SELECT user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
       last_active_at, post_count, topic_count, created_at, updated_at
FROM user_profiles
WHERE user_id = ?;

-- name: EnsureUserSettings :exec
INSERT INTO user_settings (user_id, updated_at)
VALUES (?, ?)
ON CONFLICT (user_id) DO NOTHING;

-- name: GetUserSettings :one
SELECT user_id, timezone, theme, posts_per_page, auto_subscribe_own,
       notify_reply, notify_quote, notify_mention, notify_pm, updated_at
FROM user_settings
WHERE user_id = ?;

-- name: CreateCategory :one
INSERT INTO categories (title, slug, description, position, is_visible, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
RETURNING id, title, slug, description, position, is_visible, created_at, updated_at;

-- name: GetCategoryByID :one
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
WHERE id = ?;

-- name: GetCategoryBySlug :one
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
WHERE slug = ?;

-- name: ListCategories :many
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
ORDER BY position, id;

-- name: LockCategoryByID :one
SELECT id, title, slug, description, position, is_visible, created_at, updated_at
FROM categories
WHERE id = ?;

-- name: UpdateCategory :one
UPDATE categories
SET title = ?, slug = ?, description = ?, position = ?, is_visible = ?, updated_at = ?
WHERE id = ?
RETURNING id, title, slug, description, position, is_visible, created_at, updated_at;

-- name: DeleteCategory :one
DELETE FROM categories
WHERE id = ?
RETURNING id;

-- name: CreateForum :one
INSERT INTO forums (
    category_id, parent_forum_id, title, slug, description, position, is_archived,
    topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
    created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: GetForumByID :one
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE id = ?;

-- name: GetForumByCategoryAndSlug :one
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE category_id = ? AND slug = ?;

-- name: ListForumsByCategory :many
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE category_id = ?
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
SET category_id = ?, parent_forum_id = ?, title = ?, slug = ?, description = ?,
    position = ?, is_archived = ?, updated_at = ?
WHERE id = ?
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: DeleteForum :one
DELETE FROM forums
WHERE id = ?
RETURNING id;

-- name: CountForumsByCategory :one
SELECT COUNT(*)
FROM forums
WHERE category_id = ?;

-- name: CountChildForums :one
SELECT COUNT(*)
FROM forums
WHERE parent_forum_id = ?;

-- name: EnsureForumPermission :exec
INSERT INTO forum_permissions (forum_id, group_id, permission)
VALUES (?, ?, ?)
ON CONFLICT (forum_id, group_id, permission) DO NOTHING;

-- name: HasForumPermission :one
SELECT 1
FROM forum_permissions
WHERE forum_id = ? AND group_id = ? AND permission = ?
LIMIT 1;

-- name: ListForumPermissions :many
SELECT forum_id, group_id, permission
FROM forum_permissions
WHERE forum_id = ?
ORDER BY group_id, permission;

-- name: ListForumPermissionsByGroup :many
SELECT forum_id, group_id, permission
FROM forum_permissions
WHERE group_id = ?
ORDER BY forum_id, permission;

-- name: CreateTopic :one
INSERT INTO topics (
    forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
    merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
    last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: GetTopicByID :one
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE id = ?;

-- name: GetTopicBySlug :one
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE forum_id = ? AND slug = ?;

-- name: ListTopicsByForum :many
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE forum_id = ? AND deleted_at IS NULL AND merged_into_topic_id IS NULL
ORDER BY is_pinned DESC, COALESCE(last_post_at, created_at) DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountTopicsByForum :one
SELECT COUNT(*)
FROM topics
WHERE forum_id = ? AND deleted_at IS NULL AND merged_into_topic_id IS NULL;

-- name: CountAllTopicsByForum :one
SELECT COUNT(*)
FROM topics
WHERE forum_id = ?;

-- name: CreatePost :one
INSERT INTO posts (
    topic_id, forum_id, author_user_id, post_number, body_md, body_html,
    reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: GetPostByID :one
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE id = ?;

-- name: ListPostsByTopic :many
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = ? AND deleted_at IS NULL
ORDER BY post_number, id
LIMIT ? OFFSET ?;

-- name: CountPostsByTopic :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = ? AND deleted_at IS NULL;

-- name: CountVisiblePostsBefore :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = sqlc.arg(topic_id)
  AND deleted_at IS NULL
  AND (post_number < sqlc.arg(post_number)
       OR (post_number = sqlc.arg(post_number) AND id < sqlc.arg(post_id)));

-- name: InsertPostRevision :one
INSERT INTO post_revisions (post_id, editor_user_id, body_md, title, edit_reason, created_at)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING id, post_id, editor_user_id, body_md, title, edit_reason, created_at;

-- name: AllocateTopicPostNumber :one
UPDATE topics
SET next_post_number = next_post_number + 1
WHERE id = sqlc.arg(topic_id)
  AND forum_id = sqlc.arg(forum_id)
  AND is_locked = 0
  AND deleted_at IS NULL
  AND merged_into_topic_id IS NULL
RETURNING next_post_number - 1;

-- name: SetTopicFirstPost :one
UPDATE topics
SET last_post_id = sqlc.arg(post_id),
    last_post_at = sqlc.arg(post_at),
    last_poster_user_id = sqlc.arg(poster_user_id),
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(topic_id)
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RecordTopicReply :one
UPDATE topics
SET reply_count = reply_count + 1,
    last_post_id = sqlc.arg(post_id),
    last_post_at = sqlc.arg(post_at),
    last_poster_user_id = sqlc.arg(poster_user_id),
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(topic_id)
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RecordForumNewTopic :one
UPDATE forums
SET topic_count = topic_count + 1,
    post_count = post_count + 1,
    last_topic_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                              OR last_post_at < sqlc.arg(post_at)
                              OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                         THEN sqlc.arg(topic_id) ELSE last_topic_id END,
    last_post_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)
                             OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                        THEN sqlc.arg(post_id) ELSE last_post_id END,
    last_post_at = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)
                             OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                        THEN sqlc.arg(post_at) ELSE last_post_at END,
    last_poster_user_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                                    OR last_post_at < sqlc.arg(post_at)
                                    OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                               THEN sqlc.arg(poster_user_id) ELSE last_poster_user_id END,
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(forum_id)
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: RecordForumReply :one
UPDATE forums
SET post_count = post_count + 1,
    last_topic_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                              OR last_post_at < sqlc.arg(post_at)
                              OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                         THEN sqlc.arg(topic_id) ELSE last_topic_id END,
    last_post_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)
                             OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                        THEN sqlc.arg(post_id) ELSE last_post_id END,
    last_post_at = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                             OR last_post_at < sqlc.arg(post_at)
                             OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                        THEN sqlc.arg(post_at) ELSE last_post_at END,
    last_poster_user_id = CASE WHEN last_post_id IS NULL OR last_post_at IS NULL
                                    OR last_post_at < sqlc.arg(post_at)
                                    OR (last_post_at = sqlc.arg(post_at) AND last_post_id <= sqlc.arg(post_id))
                               THEN sqlc.arg(poster_user_id) ELSE last_poster_user_id END,
    updated_at = sqlc.arg(updated_at)
WHERE id = sqlc.arg(forum_id)
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: IncrementUserPostStats :one
UPDATE user_profiles
SET post_count = CASE WHEN post_count + sqlc.arg(post_delta) < 0 THEN 0 ELSE post_count + sqlc.arg(post_delta) END,
    topic_count = CASE WHEN topic_count + sqlc.arg(topic_delta) < 0 THEN 0 ELSE topic_count + sqlc.arg(topic_delta) END,
    last_active_at = sqlc.arg(last_active_at),
    updated_at = sqlc.arg(updated_at)
WHERE user_id = sqlc.arg(user_id)
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
          last_active_at, post_count, topic_count, created_at, updated_at;

-- name: GetUserAuthState :one
SELECT role, is_verified, email
FROM users
WHERE id = ?;

-- name: AdjustUserPostStats :one
UPDATE user_profiles
SET post_count = CASE WHEN post_count + sqlc.arg(post_delta) < 0 THEN 0 ELSE post_count + sqlc.arg(post_delta) END,
    topic_count = CASE WHEN topic_count + sqlc.arg(topic_delta) < 0 THEN 0 ELSE topic_count + sqlc.arg(topic_delta) END,
    updated_at = sqlc.arg(updated_at)
WHERE user_id = sqlc.arg(user_id)
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
          last_active_at, post_count, topic_count, created_at, updated_at;

-- name: LockForumByID :one
SELECT id, category_id, parent_forum_id, title, slug, description, position, is_archived,
       topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
       created_at, updated_at
FROM forums
WHERE id = ?;

-- name: LockTopicByID :one
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE id = ?;

-- name: LockPostByID :one
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE id = ?;

-- name: UpdatePostEdit :one
UPDATE posts
SET body_md = ?,
    body_html = ?,
    edited_at = ?,
    edit_count = edit_count + 1,
    updated_at = ?
WHERE id = ? AND deleted_at IS NULL
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: SoftDeletePost :one
UPDATE posts
SET deleted_at = ?,
    deleted_by = ?,
    updated_at = ?
WHERE id = ? AND deleted_at IS NULL
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: SoftDeleteTopic :one
UPDATE topics
SET deleted_at = ?,
    deleted_by = ?,
    updated_at = ?
WHERE id = ? AND deleted_at IS NULL
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: ListPostRevisionsByPost :many
SELECT id, post_id, editor_user_id, body_md, title, edit_reason, created_at
FROM post_revisions
WHERE post_id = ?
ORDER BY created_at, id;

-- name: ListRecentPostRevisionsByPost :many
SELECT id, post_id, editor_user_id, body_md, title, edit_reason, created_at
FROM post_revisions
WHERE post_id = ?
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(page_limit);

-- name: CountTopicReplies :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = ? AND deleted_at IS NULL AND post_number > 1;

-- name: GetLastVisiblePostByTopic :one
SELECT id, author_user_id, created_at
FROM posts
WHERE topic_id = ? AND deleted_at IS NULL
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: UpdateTopicPostState :one
UPDATE topics
SET reply_count = ?,
    last_post_id = ?,
    last_post_at = ?,
    last_poster_user_id = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: ListTopicPostAuthorCounts :many
SELECT author_user_id, COUNT(*) AS post_count
FROM posts
WHERE topic_id = ? AND deleted_at IS NULL
GROUP BY author_user_id;

-- name: CountVisiblePostsByForum :one
SELECT COUNT(*)
FROM posts p
JOIN topics t ON t.id = p.topic_id
WHERE p.forum_id = ? AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL AND t.merged_into_topic_id IS NULL;

-- name: GetLastVisiblePostByForum :one
SELECT p.id, p.topic_id, p.author_user_id, p.created_at
FROM posts p
JOIN topics t ON t.id = p.topic_id
WHERE p.forum_id = ? AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL AND t.merged_into_topic_id IS NULL
ORDER BY p.created_at DESC, p.id DESC
LIMIT 1;

-- name: UpdateForumPostState :one
UPDATE forums
SET topic_count = ?,
    post_count = ?,
    last_topic_id = ?,
    last_post_id = ?,
    last_post_at = ?,
    last_poster_user_id = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, category_id, parent_forum_id, title, slug, description, position, is_archived,
          topic_count, post_count, last_topic_id, last_post_id, last_post_at, last_poster_user_id,
          created_at, updated_at;

-- name: ListTopicsByForumForModeration :many
SELECT id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
       merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
       last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at
FROM topics
WHERE forum_id = ? AND merged_into_topic_id IS NULL
ORDER BY is_pinned DESC, COALESCE(last_post_at, created_at) DESC, id DESC
LIMIT ? OFFSET ?;

-- name: CountTopicsByForumForModeration :one
SELECT COUNT(*)
FROM topics
WHERE forum_id = ? AND merged_into_topic_id IS NULL;

-- name: ListPostsByTopicForModeration :many
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = ?
ORDER BY post_number, id
LIMIT ? OFFSET ?;

-- name: CountPostsByTopicForModeration :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = ?;

-- name: CountAllPostsBefore :one
SELECT COUNT(*)
FROM posts
WHERE topic_id = sqlc.arg(topic_id)
  AND (post_number < sqlc.arg(post_number)
       OR (post_number = sqlc.arg(post_number) AND id < sqlc.arg(post_id)));

-- name: ListAllPostsByTopic :many
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = ?
ORDER BY post_number, id;

-- name: GetFirstPostByTopic :one
SELECT id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
       reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at
FROM posts
WHERE topic_id = ?
ORDER BY post_number, id
LIMIT 1;

-- name: SetTopicPinned :one
UPDATE topics
SET is_pinned = ?,
    pinned_at = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: SetTopicLocked :one
UPDATE topics
SET is_locked = ?,
    locked_at = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: MoveTopic :one
UPDATE topics
SET forum_id = ?,
    slug = ?,
    moved_from_forum_id = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: UpdateTopicNextPostNumber :one
UPDATE topics
SET next_post_number = ?,
    updated_at = ?
WHERE id = ?
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RenameTopic :one
UPDATE topics
SET title = ?, slug = ?, updated_at = ?
WHERE id = ?
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: MarkTopicMerged :one
UPDATE topics
SET merged_into_topic_id = ?,
    reply_count = 0,
    last_post_id = NULL,
    last_post_at = NULL,
    last_poster_user_id = NULL,
    next_post_number = 2,
    updated_at = ?
WHERE id = ?
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: RestorePost :one
UPDATE posts
SET deleted_at = NULL,
    deleted_by = NULL,
    updated_at = ?
WHERE id = ? AND deleted_at IS NOT NULL
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;

-- name: RestoreTopic :one
UPDATE topics
SET deleted_at = NULL,
    deleted_by = NULL,
    updated_at = ?
WHERE id = ? AND deleted_at IS NOT NULL
RETURNING id, forum_id, author_user_id, title, slug, is_pinned, pinned_at, is_locked, locked_at,
          merged_into_topic_id, moved_from_forum_id, reply_count, view_count, next_post_number,
          last_post_id, last_post_at, last_poster_user_id, deleted_at, deleted_by, created_at, updated_at;

-- name: UpdatePostsForumByTopic :exec
UPDATE posts
SET forum_id = ?
WHERE topic_id = ?;

-- name: UpdatePostPlacement :one
UPDATE posts
SET topic_id = ?,
    forum_id = ?,
    post_number = ?
WHERE id = ?
RETURNING id, topic_id, forum_id, author_user_id, post_number, body_md, body_html,
          reply_to_post_id, edited_at, edit_count, deleted_at, deleted_by, created_at, updated_at;
