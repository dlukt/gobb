-- name: ListPostSearchSources :many
SELECT p.id AS post_id, p.topic_id, p.forum_id, t.title, p.body_md
FROM posts p
JOIN topics t ON t.id = p.topic_id
WHERE p.deleted_at IS NULL
ORDER BY p.id;
