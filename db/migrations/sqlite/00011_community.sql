-- +goose Up
CREATE TABLE topic_subscriptions (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    notify_mode TEXT NOT NULL DEFAULT 'in_app' CHECK (notify_mode = 'in_app'),
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, topic_id)
);

CREATE INDEX idx_topic_subscriptions_topic_id ON topic_subscriptions (topic_id);

CREATE TABLE forum_subscriptions (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    forum_id INTEGER NOT NULL REFERENCES forums(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, forum_id)
);

CREATE INDEX idx_forum_subscriptions_forum_id ON forum_subscriptions (forum_id);

CREATE TABLE bookmarks (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, topic_id)
);

CREATE INDEX idx_bookmarks_topic_id ON bookmarks (topic_id);

CREATE TABLE notifications (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('reply', 'quote', 'mention', 'pm', 'moderation')),
    actor_user_id TEXT REFERENCES users(id) ON DELETE SET NULL,
    topic_id INTEGER REFERENCES topics(id) ON DELETE CASCADE,
    post_id INTEGER REFERENCES posts(id) ON DELETE CASCADE,
    conversation_id INTEGER,
    payload TEXT NOT NULL DEFAULT '{}',
    read_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_notifications_user_unread ON notifications (user_id, read_at, created_at);
CREATE INDEX idx_notifications_post_id ON notifications (post_id);
CREATE INDEX idx_notifications_topic_id ON notifications (topic_id);

-- +goose Down
DROP TABLE notifications;
DROP TABLE bookmarks;
DROP TABLE forum_subscriptions;
DROP TABLE topic_subscriptions;
