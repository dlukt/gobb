-- name: CreatePMConversation :one
INSERT INTO pm_conversations (
    subject, created_by_user_id, created_at, updated_at, last_message_at
)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, subject, created_by_user_id, created_at, updated_at, last_message_at;

-- name: GetPMConversationForParticipant :one
SELECT c.id, c.subject, c.created_by_user_id, c.created_at, c.updated_at, c.last_message_at
FROM pm_conversations c
JOIN pm_participants p ON p.conversation_id = c.id
WHERE c.id = $1 AND p.user_id = $2 AND p.left_at IS NULL;

-- name: CountPMMailbox :one
SELECT COUNT(*) AS conversation_count,
    CAST(COALESCE(SUM((
        SELECT COUNT(*) FROM pm_messages m
        WHERE m.conversation_id = p.conversation_id
          AND m.deleted_at IS NULL
          AND m.sender_user_id <> p.user_id
          AND (p.last_read_at IS NULL OR (m.created_at, m.id) >
              (p.last_read_at, COALESCE(p.last_read_message_id, 9223372036854775807)))
    )), 0) AS BIGINT) AS unread_count
FROM pm_participants p
WHERE p.user_id = sqlc.arg(user_id)::uuid AND p.left_at IS NULL
  AND (NOT sqlc.arg(sent_only)::boolean OR EXISTS (
      SELECT 1 FROM pm_messages m
      WHERE m.conversation_id = p.conversation_id AND m.sender_user_id = p.user_id
  ));

-- name: ListPMMailbox :many
WITH mailbox_page AS (
    SELECT c.id
    FROM pm_conversations c
    JOIN pm_participants p ON p.conversation_id = c.id
    WHERE p.user_id = sqlc.arg(user_id)::uuid AND p.left_at IS NULL
      AND (NOT sqlc.arg(sent_only)::boolean OR EXISTS (
          SELECT 1 FROM pm_messages m
          WHERE m.conversation_id = p.conversation_id AND m.sender_user_id = p.user_id
      ))
    ORDER BY c.last_message_at DESC, c.id DESC
    LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint
)
SELECT sqlc.embed(c), COALESCE(latest.sender_user_id::text, '')::text AS last_sender_id,
    CASE WHEN latest.deleted_at IS NULL THEN COALESCE(latest.body_md, '') ELSE '' END AS last_body_md,
    (latest.deleted_at IS NOT NULL)::boolean AS last_deleted,
    (
        SELECT COUNT(*) FROM pm_messages m
        WHERE m.conversation_id = c.id
          AND m.deleted_at IS NULL
          AND m.sender_user_id <> p.user_id
          AND (p.last_read_at IS NULL OR (m.created_at, m.id) >
              (p.last_read_at, COALESCE(p.last_read_message_id, 9223372036854775807)))
    ) AS unread_count
FROM mailbox_page page
JOIN pm_conversations c ON c.id = page.id
JOIN pm_participants p ON p.conversation_id = c.id AND p.user_id = sqlc.arg(user_id)::uuid
LEFT JOIN pm_messages latest ON latest.id = (
    SELECT m.id FROM pm_messages m
    WHERE m.conversation_id = c.id
    ORDER BY m.created_at DESC, m.id DESC
    LIMIT 1
)
ORDER BY c.last_message_at DESC, c.id DESC;

-- name: UpdatePMConversationActivity :one
UPDATE pm_conversations
SET updated_at = GREATEST(updated_at, $1),
    last_message_at = GREATEST(last_message_at, $2)
WHERE id = $3
RETURNING id, subject, created_by_user_id, created_at, updated_at, last_message_at;

-- name: EnsurePMParticipant :exec
INSERT INTO pm_participants (
    conversation_id, user_id, joined_at, last_read_at, left_at, last_read_message_id
)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (conversation_id, user_id) DO NOTHING;

-- name: GetPMParticipant :one
SELECT conversation_id, user_id, joined_at, last_read_at, left_at, last_read_message_id
FROM pm_participants
WHERE conversation_id = $1 AND user_id = $2;

-- name: ListActivePMParticipants :many
SELECT conversation_id, user_id, joined_at, last_read_at, left_at, last_read_message_id
FROM pm_participants
WHERE conversation_id = $1 AND left_at IS NULL
ORDER BY joined_at, user_id;

-- name: ListPMMailboxParticipants :many
SELECT p.conversation_id, p.user_id, p.joined_at, p.last_read_at, p.left_at, p.last_read_message_id
FROM pm_participants p
JOIN pm_participants viewer ON viewer.conversation_id = p.conversation_id
  AND viewer.user_id = sqlc.arg(user_id)::uuid AND viewer.left_at IS NULL
WHERE p.conversation_id = ANY(sqlc.arg(conversation_ids)::bigint[]) AND p.left_at IS NULL
ORDER BY p.conversation_id, p.joined_at, p.user_id;

-- name: MarkPMParticipantRead :execrows
UPDATE pm_participants
SET last_read_at = sqlc.arg(last_read_at)::timestamptz,
    last_read_message_id = sqlc.narg(last_read_message_id)::bigint
WHERE conversation_id = sqlc.arg(conversation_id)
  AND user_id = sqlc.arg(user_id)::uuid
  AND left_at IS NULL
  AND (last_read_at IS NULL OR (last_read_at, COALESCE(last_read_message_id, 9223372036854775807)) <
      (sqlc.arg(last_read_at)::timestamptz, COALESCE(sqlc.narg(last_read_message_id)::bigint, 9223372036854775807)));

-- name: CreatePMMessage :one
INSERT INTO pm_messages (
    conversation_id, sender_user_id, body_md, body_html, deleted_at, created_at
)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, conversation_id, sender_user_id, body_md, body_html, deleted_at, created_at;

-- name: GetPMMessageForParticipant :one
SELECT m.id, m.conversation_id, m.sender_user_id, m.body_md, m.body_html, m.deleted_at, m.created_at
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.id = $1 AND p.user_id = $2 AND p.left_at IS NULL;

-- name: CountPMMessagesForParticipant :one
SELECT COUNT(*)
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.conversation_id = sqlc.arg(conversation_id) AND p.user_id = sqlc.arg(user_id)::uuid AND p.left_at IS NULL;

-- name: ListPMMessagesForParticipant :many
SELECT m.id, m.conversation_id, m.sender_user_id, m.body_md, m.body_html, m.deleted_at, m.created_at
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.conversation_id = sqlc.arg(conversation_id) AND p.user_id = sqlc.arg(user_id)::uuid AND p.left_at IS NULL
ORDER BY m.created_at DESC, m.id DESC
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: SoftDeletePMMessage :one
UPDATE pm_messages
SET deleted_at = $1
WHERE id = $2 AND sender_user_id = $3 AND deleted_at IS NULL
RETURNING id, conversation_id, sender_user_id, body_md, body_html, deleted_at, created_at;

-- name: CountUnreadPMMessages :one
SELECT COUNT(*)
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.conversation_id = $1 AND p.user_id = $2 AND p.left_at IS NULL
  AND m.deleted_at IS NULL
  AND m.sender_user_id <> p.user_id
  AND (p.last_read_at IS NULL OR (m.created_at, m.id) >
      (p.last_read_at, COALESCE(p.last_read_message_id, 9223372036854775807)));
