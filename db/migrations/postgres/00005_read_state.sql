-- +goose Up
CREATE TABLE topic_reads (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    topic_id BIGINT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    last_read_post_id BIGINT REFERENCES posts(id) ON DELETE SET NULL,
    last_read_post_number BIGINT,
    last_read_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, topic_id)
);

CREATE INDEX idx_topic_reads_topic_id ON topic_reads (topic_id);

CREATE TABLE forum_reads (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    forum_id BIGINT NOT NULL REFERENCES forums(id) ON DELETE CASCADE,
    last_read_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (user_id, forum_id)
);

CREATE INDEX idx_forum_reads_forum_id ON forum_reads (forum_id);

-- +goose Down
DROP TABLE forum_reads;
DROP TABLE topic_reads;
