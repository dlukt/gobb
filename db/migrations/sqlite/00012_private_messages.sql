-- +goose Up
CREATE TABLE pm_conversations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    subject TEXT NOT NULL,
    created_by_user_id TEXT NOT NULL REFERENCES users(id),
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    last_message_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_pm_conversations_last_message ON pm_conversations (last_message_at, id);
CREATE INDEX idx_pm_conversations_created_by ON pm_conversations (created_by_user_id);

CREATE TABLE pm_participants (
    conversation_id INTEGER NOT NULL REFERENCES pm_conversations(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    joined_at TIMESTAMP NOT NULL,
    last_read_at TIMESTAMP,
    left_at TIMESTAMP,
    PRIMARY KEY (conversation_id, user_id)
);

CREATE INDEX idx_pm_participants_user ON pm_participants (user_id, conversation_id);

CREATE TABLE pm_messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id INTEGER NOT NULL REFERENCES pm_conversations(id) ON DELETE CASCADE,
    sender_user_id TEXT NOT NULL REFERENCES users(id),
    body_md TEXT NOT NULL,
    body_html TEXT NOT NULL,
    deleted_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_pm_messages_conversation ON pm_messages (conversation_id, created_at, id);
CREATE INDEX idx_pm_messages_sender ON pm_messages (sender_user_id);
CREATE INDEX idx_notifications_conversation_id ON notifications (conversation_id);

-- +goose Down
DROP INDEX idx_notifications_conversation_id;
DROP INDEX idx_pm_messages_sender;
DROP INDEX idx_pm_messages_conversation;
DROP TABLE pm_messages;
DROP INDEX idx_pm_participants_user;
DROP TABLE pm_participants;
DROP INDEX idx_pm_conversations_created_by;
DROP INDEX idx_pm_conversations_last_message;
DROP TABLE pm_conversations;
