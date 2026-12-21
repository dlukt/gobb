-- +goose Up
CREATE VIRTUAL TABLE post_search USING fts5(
    topic_id UNINDEXED,
    forum_id UNINDEXED,
    title,
    body,
    tokenize = 'unicode61'
);

-- +goose Down
DROP TABLE post_search;
