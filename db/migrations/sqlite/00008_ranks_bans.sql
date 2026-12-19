-- +goose Up
CREATE TABLE ranks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL,
    min_posts INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_ranks_min_posts ON ranks (min_posts, id);

CREATE TABLE admin_locks (
    name TEXT PRIMARY KEY
);

INSERT INTO admin_locks (name) VALUES ('bans');

-- Bans keep their account reference; revoke/delete bans before deleting a user.
CREATE TABLE bans (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id TEXT REFERENCES users(id) ON DELETE RESTRICT,
    email TEXT,
    ip TEXT,
    reason TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMP,
    created_by TEXT NOT NULL REFERENCES users(id),
    revoked_at TIMESTAMP,
    revoked_by TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMP NOT NULL,
    CHECK (user_id IS NOT NULL OR email IS NOT NULL OR ip IS NOT NULL)
);

CREATE INDEX idx_bans_user_id ON bans (user_id);
CREATE INDEX idx_bans_email ON bans (email);
CREATE INDEX idx_bans_ip ON bans (ip);
CREATE INDEX idx_bans_revoked_expires ON bans (revoked_at, expires_at);

-- +goose Down
DROP TABLE bans;
DROP TABLE ranks;
DROP TABLE admin_locks;
