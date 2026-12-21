-- name: EnsureTopicSubscription :exec
INSERT INTO topic_subscriptions (user_id, topic_id, notify_mode, created_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, topic_id) DO NOTHING;

-- name: GetTopicSubscription :one
SELECT user_id, topic_id, notify_mode, created_at
FROM topic_subscriptions
WHERE user_id = $1 AND topic_id = $2;

-- name: DeleteTopicSubscription :execrows
DELETE FROM topic_subscriptions
WHERE user_id = $1 AND topic_id = $2;

-- name: ListTopicSubscriptionsByUser :many
SELECT user_id, topic_id, notify_mode, created_at
FROM topic_subscriptions
WHERE user_id = $1
ORDER BY created_at DESC, topic_id DESC;

-- name: ListTopicSubscriberIDs :many
SELECT user_id
FROM topic_subscriptions
WHERE topic_id = $1
ORDER BY user_id;

-- name: EnsureForumSubscription :exec
INSERT INTO forum_subscriptions (user_id, forum_id, created_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, forum_id) DO NOTHING;

-- name: GetForumSubscription :one
SELECT user_id, forum_id, created_at
FROM forum_subscriptions
WHERE user_id = $1 AND forum_id = $2;

-- name: DeleteForumSubscription :execrows
DELETE FROM forum_subscriptions
WHERE user_id = $1 AND forum_id = $2;

-- name: ListForumSubscriptionsByUser :many
SELECT user_id, forum_id, created_at
FROM forum_subscriptions
WHERE user_id = $1
ORDER BY created_at DESC, forum_id DESC;

-- name: ListForumSubscriberIDs :many
SELECT user_id
FROM forum_subscriptions
WHERE forum_id = $1
ORDER BY user_id;

-- name: EnsureBookmark :exec
INSERT INTO bookmarks (user_id, topic_id, created_at)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, topic_id) DO NOTHING;

-- name: GetBookmark :one
SELECT user_id, topic_id, created_at
FROM bookmarks
WHERE user_id = $1 AND topic_id = $2;

-- name: DeleteBookmark :execrows
DELETE FROM bookmarks
WHERE user_id = $1 AND topic_id = $2;

-- name: ListBookmarkUserIDs :many
SELECT user_id
FROM bookmarks
WHERE topic_id = $1
ORDER BY user_id;

-- name: ListBookmarksByUser :many
SELECT user_id, topic_id, created_at
FROM bookmarks
WHERE user_id = $1
ORDER BY created_at DESC, topic_id DESC;

-- name: CreateNotification :one
INSERT INTO notifications (
    user_id, kind, actor_user_id, topic_id, post_id, conversation_id,
    payload, read_at, created_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, user_id, kind, actor_user_id, topic_id, post_id, conversation_id,
          payload, read_at, created_at;

-- name: GetNotificationByID :one
SELECT id, user_id, kind, actor_user_id, topic_id, post_id, conversation_id,
       payload, read_at, created_at
FROM notifications
WHERE id = $1;

-- name: GetNotificationForEvent :one
SELECT id, user_id, kind, actor_user_id, topic_id, post_id, conversation_id,
       payload, read_at, created_at
FROM notifications
WHERE user_id = $1 AND post_id = $2 AND kind = $3
ORDER BY id
LIMIT 1;

-- name: ListNotificationsByUser :many
SELECT id, user_id, kind, actor_user_id, topic_id, post_id, conversation_id,
       payload, read_at, created_at
FROM notifications
WHERE user_id = $1
ORDER BY created_at DESC, id DESC;

-- name: MarkNotificationRead :one
UPDATE notifications
SET read_at = COALESCE(read_at, $1)
WHERE id = $2 AND user_id = $3
RETURNING id, user_id, kind, actor_user_id, topic_id, post_id, conversation_id,
          payload, read_at, created_at;

-- name: MarkAllNotificationsRead :execrows
UPDATE notifications
SET read_at = $1
WHERE user_id = $2 AND read_at IS NULL;

-- name: DeleteNotification :execrows
DELETE FROM notifications
WHERE id = $1 AND user_id = $2;
