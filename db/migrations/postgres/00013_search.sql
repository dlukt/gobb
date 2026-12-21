-- +goose Up
CREATE TABLE post_search (
    post_id BIGINT PRIMARY KEY REFERENCES posts(id) ON DELETE CASCADE,
    topic_id BIGINT NOT NULL,
    forum_id BIGINT NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    tsv tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', COALESCE(title, '')), 'A') ||
        setweight(to_tsvector('english', COALESCE(body, '')), 'B')
    ) STORED
);

CREATE INDEX idx_post_search_tsv ON post_search USING GIN (tsv);
CREATE INDEX idx_post_search_topic_id ON post_search (topic_id);
CREATE INDEX idx_post_search_forum_id ON post_search (forum_id);

-- +goose Down
DROP TABLE post_search;
