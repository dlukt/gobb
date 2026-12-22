-- name: UpdateUserProfile :one
UPDATE user_profiles
SET bio = $1,
    location = $2,
    website = $3,
    signature_md = $4,
    signature_html = $5,
    updated_at = $6
WHERE user_id = $7
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
          last_active_at, post_count, topic_count, created_at, updated_at;

-- name: UpdateUserSettings :one
UPDATE user_settings
SET timezone = $1,
    theme = $2,
    posts_per_page = $3,
    auto_subscribe_own = $4,
    notify_reply = $5,
    notify_quote = $6,
    notify_mention = $7,
    notify_pm = $8,
    updated_at = $9
WHERE user_id = $10
RETURNING user_id, timezone, theme, posts_per_page, auto_subscribe_own,
          notify_reply, notify_quote, notify_mention, notify_pm, updated_at;

-- name: ListRecentTopicsByAuthor :many
SELECT t.id, t.forum_id, t.author_user_id, t.title, t.slug, t.is_pinned, t.pinned_at,
       t.is_locked, t.locked_at, t.merged_into_topic_id, t.moved_from_forum_id,
       t.reply_count, t.view_count, t.next_post_number, t.last_post_id, t.last_post_at,
       t.last_poster_user_id, t.deleted_at, t.deleted_by, t.created_at, t.updated_at,
       f.title AS forum_title, f.slug AS forum_slug
FROM topics t
JOIN forums f ON f.id = t.forum_id
WHERE t.author_user_id = sqlc.arg(author_user_id)::uuid
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND t.forum_id = ANY(sqlc.arg(forum_ids)::bigint[])
ORDER BY t.created_at DESC, t.id DESC
LIMIT sqlc.arg(page_limit)::bigint;

-- name: ListRecentPostsByAuthor :many
SELECT p.id, p.topic_id, p.forum_id, p.author_user_id, p.post_number, p.body_md, p.body_html,
       p.reply_to_post_id, p.edited_at, p.edit_count, p.deleted_at, p.deleted_by,
       p.created_at, p.updated_at,
       t.title AS topic_title, t.slug AS topic_slug,
       f.title AS forum_title, f.slug AS forum_slug
FROM posts p
JOIN topics t ON t.id = p.topic_id
JOIN forums f ON f.id = p.forum_id
WHERE p.author_user_id = sqlc.arg(author_user_id)::uuid
  AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND p.forum_id = ANY(sqlc.arg(forum_ids)::bigint[])
ORDER BY p.created_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit)::bigint;

-- name: GetUserDefaultsInitialized :one
SELECT defaults_initialized
FROM user_profiles
WHERE user_id = $1;

-- name: MarkUserDefaultsInitialized :execrows
UPDATE user_profiles
SET defaults_initialized = TRUE
WHERE user_id = $1;

-- name: UpdateUserAvatar :one
UPDATE user_profiles
SET avatar_key = sqlc.arg(avatar_key)::text,
    avatar_updated_at = sqlc.arg(avatar_updated_at)::timestamptz,
    updated_at = sqlc.arg(updated_at)::timestamptz
WHERE user_id = sqlc.arg(user_id)::uuid
RETURNING user_id, avatar_key, avatar_updated_at, bio, location, website, signature_md, signature_html, defaults_initialized,
          last_active_at, post_count, topic_count, created_at, updated_at;
