-- name: CountVisibleUnreadNotifications :one
SELECT COUNT(*)
FROM notification_targets target
WHERE target.user_id = sqlc.arg(user_id)
  AND (CAST(sqlc.arg(is_admin) AS BOOLEAN) OR target.recipient_can_view)
  AND target.read_at IS NULL;

-- name: CountVisibleNotifications :one
SELECT COUNT(*) AS total, COUNT(target.read_at) AS read_count
FROM notification_targets target
WHERE target.user_id = sqlc.arg(user_id)
  AND (CAST(sqlc.arg(is_admin) AS BOOLEAN) OR target.recipient_can_view);

-- name: ListVisibleNotifications :many
SELECT sqlc.embed(n), actor.username AS actor_username,
       target.target_topic_id, target.target_topic_title, target.target_topic_slug,
       target.target_topic_deleted_at, target.target_forum_title,
       target.target_post_id, target.target_post_deleted_at
FROM notification_targets target
JOIN notifications n ON n.id = target.notification_id
LEFT JOIN users actor ON actor.id = n.actor_user_id
WHERE target.user_id = sqlc.arg(user_id)
  AND (CAST(sqlc.arg(is_admin) AS BOOLEAN) OR target.recipient_can_view)
ORDER BY target.created_at DESC, target.notification_id DESC
LIMIT sqlc.arg(page_size)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: MarkVisibleNotificationRead :execrows
UPDATE notifications
SET read_at = COALESCE(read_at, sqlc.arg(read_at))
WHERE id = sqlc.arg(notification_id) AND id IN (
    SELECT target.notification_id
    FROM notification_targets target
    WHERE target.user_id = sqlc.arg(user_id)
      AND (CAST(sqlc.arg(is_admin) AS BOOLEAN) OR target.recipient_can_view)
      AND target.notification_id = sqlc.arg(notification_id)
);

-- name: MarkAllVisibleNotificationsRead :execrows
UPDATE notifications
SET read_at = sqlc.arg(read_at)
WHERE notifications.user_id = sqlc.arg(user_id) AND notifications.read_at IS NULL AND notifications.id IN (
    SELECT target.notification_id
    FROM notification_targets target
    WHERE target.user_id = sqlc.arg(user_id)
      AND (CAST(sqlc.arg(is_admin) AS BOOLEAN) OR target.recipient_can_view)
      AND target.read_at IS NULL
);

-- name: DeleteStaleNotifications :exec
DELETE FROM notifications
WHERE notifications.user_id = sqlc.arg(user_id)
  AND NOT EXISTS (
      SELECT 1
      FROM notification_targets target
      WHERE target.notification_id = notifications.id
  );
