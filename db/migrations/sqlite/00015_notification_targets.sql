-- +goose Up
CREATE INDEX idx_notifications_user_history ON notifications (user_id, created_at DESC, id DESC);

-- Resolve the current target using a post's placement before its saved topic ID.
-- For ordinary recipients, use the same group grants and category visibility
-- as the forum authorizer. Queries apply the auth administrator bypass separately.
CREATE VIEW notification_targets AS
SELECT n.id AS notification_id, n.user_id, n.kind, n.read_at, n.created_at,
       t.id AS target_topic_id, t.title AS target_topic_title, t.slug AS target_topic_slug,
       t.deleted_at AS target_topic_deleted_at,
       f.id AS target_forum_id, f.title AS target_forum_title,
       p.id AS target_post_id, p.deleted_at AS target_post_deleted_at,
       CASE WHEN n.kind = 'pm' THEN EXISTS (
           SELECT 1
           FROM user_groups membership
           JOIN global_permissions grant_row ON grant_row.group_id = membership.group_id
           WHERE membership.user_id = n.user_id AND grant_row.permission = 'use_pm'
       ) ELSE category.is_visible AND EXISTS (
           SELECT 1
           FROM user_groups membership
           JOIN forum_permissions grant_row ON grant_row.group_id = membership.group_id
           WHERE membership.user_id = n.user_id AND grant_row.forum_id = f.id AND grant_row.permission = 'view'
       ) END AS recipient_can_view
FROM notifications n
LEFT JOIN posts p ON n.kind <> 'pm' AND p.id = n.post_id
LEFT JOIN topics original_topic ON n.kind <> 'pm' AND original_topic.id = COALESCE(p.topic_id, n.topic_id)
LEFT JOIN topics t ON t.id = CASE
    WHEN p.id IS NULL THEN COALESCE(original_topic.merged_into_topic_id, original_topic.id)
    ELSE original_topic.id
END
LEFT JOIN forums f ON f.id = t.forum_id
LEFT JOIN categories category ON category.id = f.category_id
WHERE (
    n.kind = 'pm' AND n.conversation_id > 0 AND EXISTS (
        SELECT 1
        FROM pm_conversations c
        JOIN pm_participants participant ON participant.conversation_id = c.id
        WHERE c.id = n.conversation_id AND participant.user_id = n.user_id AND participant.left_at IS NULL
    )
) OR (
    n.kind <> 'pm' AND f.id IS NOT NULL AND t.merged_into_topic_id IS NULL
    AND (
        (p.id IS NULL AND (n.post_id IS NULL OR n.kind = 'moderation'))
        OR (p.topic_id = t.id AND p.forum_id = f.id)
    )
    AND (n.kind = 'moderation' OR (t.deleted_at IS NULL AND p.deleted_at IS NULL))
);

-- +goose Down
DROP VIEW notification_targets;
DROP INDEX idx_notifications_user_history;
