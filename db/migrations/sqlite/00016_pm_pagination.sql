-- +goose Up
-- Existing timestamp-only read marks use NULL to include every message at that timestamp.
ALTER TABLE pm_participants ADD COLUMN last_read_message_id INTEGER;
CREATE INDEX idx_pm_messages_conversation_sender ON pm_messages (conversation_id, sender_user_id);

-- +goose Down
DROP INDEX idx_pm_messages_conversation_sender;
ALTER TABLE pm_participants DROP COLUMN last_read_message_id;
