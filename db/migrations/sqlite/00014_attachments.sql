-- +goose Up
CREATE TABLE attachments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    uploader_user_id TEXT NOT NULL REFERENCES users(id),
    post_id INTEGER REFERENCES posts(id) ON DELETE SET NULL,
    original_name TEXT NOT NULL,
    storage_key TEXT NOT NULL UNIQUE,
    mime_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    width INTEGER,
    height INTEGER,
    checksum_sha256 TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL,
    deleted_at TIMESTAMP
);

CREATE INDEX idx_attachments_post_id ON attachments (post_id);
CREATE INDEX idx_attachments_uploader_user_id ON attachments (uploader_user_id);
CREATE INDEX idx_attachments_created_at ON attachments (created_at);

-- +goose Down
DROP INDEX idx_attachments_created_at;
DROP INDEX idx_attachments_uploader_user_id;
DROP INDEX idx_attachments_post_id;
DROP TABLE attachments;
