-- name: CreatePMConversation :one
INSERT INTO pm_conversations (
    subject, created_by_user_id, created_at, updated_at, last_message_at
)
VALUES (?, ?, ?, ?, ?)
RETURNING id, subject, created_by_user_id, created_at, updated_at, last_message_at;

-- name: GetPMConversationForParticipant :one
SELECT c.id, c.subject, c.created_by_user_id, c.created_at, c.updated_at, c.last_message_at
FROM pm_conversations c
JOIN pm_participants p ON p.conversation_id = c.id
WHERE c.id = ? AND p.user_id = ? AND p.left_at IS NULL;

-- name: ListPMConversationsForParticipant :many
SELECT c.id, c.subject, c.created_by_user_id, c.created_at, c.updated_at, c.last_message_at
FROM pm_conversations c
JOIN pm_participants p ON p.conversation_id = c.id
WHERE p.user_id = ? AND p.left_at IS NULL
ORDER BY c.last_message_at DESC, c.id DESC;

-- name: ListPMSentConversationsForParticipant :many
SELECT c.id, c.subject, c.created_by_user_id, c.created_at, c.updated_at, c.last_message_at
FROM pm_conversations c
JOIN pm_participants p ON p.conversation_id = c.id
WHERE p.user_id = sqlc.arg(user_id) AND p.left_at IS NULL
  AND EXISTS (
      SELECT 1 FROM pm_messages m
      WHERE m.conversation_id = c.id AND m.sender_user_id = sqlc.arg(user_id)
  )
ORDER BY c.last_message_at DESC, c.id DESC;

-- name: UpdatePMConversationActivity :one
UPDATE pm_conversations
SET updated_at = CASE WHEN updated_at < sqlc.arg(updated_at) THEN sqlc.arg(updated_at) ELSE updated_at END,
    last_message_at = CASE WHEN last_message_at < sqlc.arg(last_message_at) THEN sqlc.arg(last_message_at) ELSE last_message_at END
WHERE id = sqlc.arg(id)
RETURNING id, subject, created_by_user_id, created_at, updated_at, last_message_at;

-- name: EnsurePMParticipant :exec
INSERT INTO pm_participants (
    conversation_id, user_id, joined_at, last_read_at, left_at
)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT (conversation_id, user_id) DO NOTHING;

-- name: GetPMParticipant :one
SELECT conversation_id, user_id, joined_at, last_read_at, left_at
FROM pm_participants
WHERE conversation_id = ? AND user_id = ?;

-- name: ListActivePMParticipants :many
SELECT conversation_id, user_id, joined_at, last_read_at, left_at
FROM pm_participants
WHERE conversation_id = ? AND left_at IS NULL
ORDER BY joined_at, user_id;

-- name: MarkPMParticipantRead :execrows
UPDATE pm_participants
SET last_read_at = sqlc.arg(last_read_at)
WHERE conversation_id = sqlc.arg(conversation_id)
  AND user_id = sqlc.arg(user_id)
  AND left_at IS NULL
  AND (last_read_at IS NULL OR last_read_at < sqlc.arg(last_read_at));

-- name: CreatePMMessage :one
INSERT INTO pm_messages (
    conversation_id, sender_user_id, body_md, body_html, deleted_at, created_at
)
VALUES (?, ?, ?, ?, ?, ?)
RETURNING id, conversation_id, sender_user_id, body_md, body_html, deleted_at, created_at;

-- name: GetPMMessageForParticipant :one
SELECT m.id, m.conversation_id, m.sender_user_id, m.body_md, m.body_html, m.deleted_at, m.created_at
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.id = ? AND p.user_id = ? AND p.left_at IS NULL;

-- name: ListPMMessagesForParticipant :many
SELECT m.id, m.conversation_id, m.sender_user_id, m.body_md, m.body_html, m.deleted_at, m.created_at
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.conversation_id = ? AND p.user_id = ? AND p.left_at IS NULL
ORDER BY m.created_at, m.id;

-- name: GetLastPMMessageForParticipant :one
SELECT m.id, m.conversation_id, m.sender_user_id, m.body_md, m.body_html, m.deleted_at, m.created_at
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.conversation_id = ? AND p.user_id = ? AND p.left_at IS NULL
ORDER BY m.created_at DESC, m.id DESC
LIMIT 1;

-- name: SoftDeletePMMessage :one
UPDATE pm_messages
SET deleted_at = ?
WHERE id = ? AND sender_user_id = ? AND deleted_at IS NULL
RETURNING id, conversation_id, sender_user_id, body_md, body_html, deleted_at, created_at;

-- name: CountUnreadPMMessages :one
SELECT COUNT(*)
FROM pm_messages m
JOIN pm_participants p ON p.conversation_id = m.conversation_id
WHERE m.conversation_id = ? AND p.user_id = ? AND p.left_at IS NULL
  AND m.deleted_at IS NULL
  AND m.sender_user_id <> p.user_id
  AND (p.last_read_at IS NULL OR m.created_at > p.last_read_at);
