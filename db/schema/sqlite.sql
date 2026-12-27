-- Auth-owned table (managed by deicod/auth); defined here for board lookups
-- and the one-time starter post attribution.
CREATE TABLE users (
    id TEXT PRIMARY KEY,
    email TEXT NOT NULL UNIQUE,
    username TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL,
    is_verified INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    verified_at TEXT,
    last_login_at TEXT
);

CREATE TABLE site_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE groups (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    slug TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    is_system INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE UNIQUE INDEX idx_groups_name_nocase ON groups (name COLLATE NOCASE);

CREATE TABLE global_permissions (
    group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    permission TEXT NOT NULL,
    PRIMARY KEY (group_id, permission)
);

CREATE TABLE user_groups (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, group_id)
);

CREATE INDEX idx_user_groups_group_id ON user_groups (group_id);

CREATE TABLE audit_log (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    actor_user_id TEXT NOT NULL REFERENCES users(id),
    action TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id TEXT,
    forum_id INTEGER,
    metadata TEXT NOT NULL DEFAULT '{}',
    created_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_audit_log_actor_user_id ON audit_log (actor_user_id);
CREATE INDEX idx_audit_log_created_at ON audit_log (created_at);

CREATE TABLE user_profiles (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    avatar_key TEXT,
    avatar_updated_at TIMESTAMP,
    bio TEXT NOT NULL DEFAULT '',
    location TEXT NOT NULL DEFAULT '',
    website TEXT NOT NULL DEFAULT '',
    signature_md TEXT NOT NULL DEFAULT '',
    signature_html TEXT NOT NULL DEFAULT '',
    defaults_initialized INTEGER NOT NULL DEFAULT 0,
    last_active_at TIMESTAMP,
    post_count INTEGER NOT NULL DEFAULT 0,
    topic_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE user_settings (
    user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    timezone TEXT NOT NULL DEFAULT 'UTC',
    theme TEXT NOT NULL DEFAULT 'system',
    posts_per_page INTEGER,
    auto_subscribe_own INTEGER NOT NULL DEFAULT 1,
    notify_reply INTEGER NOT NULL DEFAULT 1,
    notify_quote INTEGER NOT NULL DEFAULT 1,
    notify_mention INTEGER NOT NULL DEFAULT 1,
    notify_pm INTEGER NOT NULL DEFAULT 1,
    updated_at TIMESTAMP NOT NULL
);

CREATE TABLE categories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL,
    slug TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL DEFAULT 0,
    is_visible INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_categories_position ON categories (position, id);

CREATE TABLE forums (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    category_id INTEGER NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
    parent_forum_id INTEGER REFERENCES forums(id) ON DELETE RESTRICT,
    title TEXT NOT NULL,
    slug TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL DEFAULT 0,
    is_archived INTEGER NOT NULL DEFAULT 0,
    topic_count INTEGER NOT NULL DEFAULT 0,
    post_count INTEGER NOT NULL DEFAULT 0,
    last_topic_id INTEGER,
    last_post_id INTEGER,
    last_post_at TIMESTAMP,
    last_poster_user_id TEXT,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    UNIQUE (category_id, slug)
);

CREATE INDEX idx_forums_category_position ON forums (category_id, position, id);
CREATE INDEX idx_forums_parent_forum_id ON forums (parent_forum_id);

CREATE TABLE forum_permissions (
    forum_id INTEGER NOT NULL REFERENCES forums(id) ON DELETE CASCADE,
    group_id INTEGER NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    permission TEXT NOT NULL,
    PRIMARY KEY (forum_id, group_id, permission)
);

CREATE INDEX idx_forum_permissions_group_id ON forum_permissions (group_id);

CREATE TABLE topics (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    forum_id INTEGER NOT NULL REFERENCES forums(id) ON DELETE RESTRICT,
    author_user_id TEXT NOT NULL REFERENCES users(id),
    title TEXT NOT NULL,
    slug TEXT NOT NULL,
    is_pinned INTEGER NOT NULL DEFAULT 0,
    pinned_at TIMESTAMP,
    is_locked INTEGER NOT NULL DEFAULT 0,
    locked_at TIMESTAMP,
    merged_into_topic_id INTEGER REFERENCES topics(id) ON DELETE SET NULL,
    moved_from_forum_id INTEGER REFERENCES forums(id) ON DELETE SET NULL,
    reply_count INTEGER NOT NULL DEFAULT 0,
    view_count INTEGER NOT NULL DEFAULT 0,
    next_post_number INTEGER NOT NULL DEFAULT 2,
    last_post_id INTEGER,
    last_post_at TIMESTAMP,
    last_poster_user_id TEXT,
    deleted_at TIMESTAMP,
    deleted_by TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    UNIQUE (forum_id, slug)
);

CREATE INDEX idx_topics_forum_activity ON topics (forum_id, is_pinned DESC, COALESCE(last_post_at, created_at) DESC, id DESC);
CREATE INDEX idx_topics_author_user_id ON topics (author_user_id);
CREATE INDEX idx_topics_merged_into_topic_id ON topics (merged_into_topic_id);

CREATE TABLE posts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    forum_id INTEGER NOT NULL REFERENCES forums(id) ON DELETE RESTRICT,
    author_user_id TEXT NOT NULL REFERENCES users(id),
    post_number INTEGER NOT NULL,
    body_md TEXT NOT NULL,
    body_html TEXT NOT NULL,
    reply_to_post_id INTEGER REFERENCES posts(id) ON DELETE SET NULL,
    edited_at TIMESTAMP,
    edit_count INTEGER NOT NULL DEFAULT 0,
    deleted_at TIMESTAMP,
    deleted_by TEXT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    UNIQUE (topic_id, post_number)
);

CREATE INDEX idx_posts_forum_id ON posts (forum_id);
CREATE INDEX idx_posts_author_user_id ON posts (author_user_id);

CREATE TABLE post_revisions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    post_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    editor_user_id TEXT NOT NULL REFERENCES users(id),
    body_md TEXT NOT NULL,
    title TEXT,
    edit_reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL
);

CREATE INDEX idx_post_revisions_post_id ON post_revisions (post_id, created_at, id);

CREATE TABLE topic_reads (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    topic_id INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    last_read_post_id INTEGER REFERENCES posts(id) ON DELETE SET NULL,
    last_read_post_number INTEGER,
    last_read_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, topic_id)
);

CREATE INDEX idx_topic_reads_topic_id ON topic_reads (topic_id);

CREATE TABLE forum_reads (
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    forum_id INTEGER NOT NULL REFERENCES forums(id) ON DELETE CASCADE,
    last_read_at TIMESTAMP NOT NULL,
    updated_at TIMESTAMP NOT NULL,
    PRIMARY KEY (user_id, forum_id)
);

CREATE INDEX idx_forum_reads_forum_id ON forum_reads (forum_id);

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

CREATE TABLE reports (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    reporter_user_id TEXT NOT NULL REFERENCES users(id),
    target_type TEXT NOT NULL CHECK (target_type = 'post'),
    target_id INTEGER NOT NULL REFERENCES posts(id) ON DELETE CASCADE,
    reason TEXT NOT NULL,
    details TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'resolved', 'dismissed')),
    resolved_by TEXT REFERENCES users(id) ON DELETE RESTRICT,
    resolved_at TIMESTAMP,
    created_at TIMESTAMP NOT NULL,
    CHECK (
        (status = 'open' AND resolved_by IS NULL AND resolved_at IS NULL)
        OR (status IN ('resolved', 'dismissed') AND resolved_by IS NOT NULL AND resolved_at IS NOT NULL)
    )
);

CREATE INDEX idx_reports_status_created_at ON reports (status, created_at, id);
CREATE INDEX idx_reports_target ON reports (target_type, target_id);
CREATE INDEX idx_reports_reporter_user_id ON reports (reporter_user_id);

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
    last_read_message_id INTEGER,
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
CREATE INDEX idx_pm_messages_conversation_sender ON pm_messages (conversation_id, sender_user_id);
CREATE INDEX idx_notifications_conversation_id ON notifications (conversation_id);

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

CREATE VIRTUAL TABLE post_search USING fts5(
    topic_id UNINDEXED,
    forum_id UNINDEXED,
    title,
    body,
    tokenize = 'unicode61'
);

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
