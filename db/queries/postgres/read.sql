-- name: UpsertTopicRead :exec
INSERT INTO topic_reads (
    user_id, topic_id, last_read_post_id, last_read_post_number, last_read_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (user_id, topic_id) DO UPDATE SET
    last_read_post_id = EXCLUDED.last_read_post_id,
    last_read_post_number = EXCLUDED.last_read_post_number,
    last_read_at = EXCLUDED.last_read_at,
    updated_at = EXCLUDED.updated_at
WHERE EXCLUDED.last_read_at > topic_reads.last_read_at
   OR (EXCLUDED.last_read_at = topic_reads.last_read_at
       AND COALESCE(EXCLUDED.last_read_post_number, 0) >= COALESCE(topic_reads.last_read_post_number, 0));

-- name: GetTopicRead :one
SELECT user_id, topic_id, last_read_post_id, last_read_post_number, last_read_at, updated_at
FROM topic_reads
WHERE user_id = $1 AND topic_id = $2;

-- name: ListTopicReadsByUserForForum :many
SELECT tr.user_id, tr.topic_id, tr.last_read_post_id, tr.last_read_post_number,
       tr.last_read_at, tr.updated_at
FROM topic_reads tr
JOIN topics t ON t.id = tr.topic_id
WHERE tr.user_id = $1 AND t.forum_id = $2
ORDER BY tr.topic_id;

-- name: UpsertForumRead :exec
INSERT INTO forum_reads (user_id, forum_id, last_read_at, updated_at)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, forum_id) DO UPDATE SET
    last_read_at = EXCLUDED.last_read_at,
    updated_at = EXCLUDED.updated_at
WHERE EXCLUDED.last_read_at >= forum_reads.last_read_at;

-- name: GetForumRead :one
SELECT user_id, forum_id, last_read_at, updated_at
FROM forum_reads
WHERE user_id = $1 AND forum_id = $2;

-- name: ListUnreadForumIDs :many
SELECT DISTINCT t.forum_id
FROM topics t
LEFT JOIN topic_reads tr ON tr.topic_id = t.id AND tr.user_id = sqlc.arg(user_id)::uuid
LEFT JOIN forum_reads fr ON fr.forum_id = t.forum_id AND fr.user_id = sqlc.arg(user_id)::uuid
WHERE t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND (
    (tr.last_read_at IS NULL AND fr.last_read_at IS NULL)
    OR COALESCE(t.last_post_at, t.created_at) > (
      CASE
        WHEN tr.last_read_at IS NULL THEN fr.last_read_at
        WHEN fr.last_read_at IS NULL THEN tr.last_read_at
        WHEN tr.last_read_at > fr.last_read_at THEN tr.last_read_at
        ELSE fr.last_read_at
      END
    )
  )
ORDER BY t.forum_id;

-- name: IncrementTopicViewCount :execrows
UPDATE topics
SET view_count = view_count + 1
WHERE id = $1
  AND deleted_at IS NULL
  AND merged_into_topic_id IS NULL;
