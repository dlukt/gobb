-- name: LockPostSearchForRebuild :exec
LOCK TABLE post_search IN EXCLUSIVE MODE;

-- name: UpsertPostSearch :exec
INSERT INTO post_search (post_id, topic_id, forum_id, title, body)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (post_id) DO UPDATE
SET topic_id = EXCLUDED.topic_id,
    forum_id = EXCLUDED.forum_id,
    title = EXCLUDED.title,
    body = EXCLUDED.body;

-- name: DeletePostSearch :exec
DELETE FROM post_search
WHERE post_id = $1;

-- name: ClearPostSearch :exec
DELETE FROM post_search;

-- name: UpdatePostSearchForumByTopic :exec
UPDATE post_search
SET forum_id = sqlc.arg(forum_id)::bigint
WHERE topic_id = sqlc.arg(topic_id)::bigint;

-- name: UpdatePostSearchTitleByTopic :exec
UPDATE post_search
SET title = sqlc.arg(title)
WHERE topic_id = sqlc.arg(topic_id)::bigint;

-- name: ListPostSearchSources :many
SELECT p.id AS post_id, p.topic_id, p.forum_id, t.title, p.body_md
FROM posts p
JOIN topics t ON t.id = p.topic_id
WHERE p.deleted_at IS NULL
ORDER BY p.id;

-- name: SearchPostsRelevance :many
SELECT p.id AS post_id, p.topic_id, p.forum_id, p.author_user_id, p.post_number,
       p.created_at, p.body_md,
       t.title AS topic_title, t.slug AS topic_slug,
       f.title AS forum_title, f.slug AS forum_slug,
       c.id AS category_id, c.title AS category_title, c.slug AS category_slug,
       ts_rank_cd(s.tsv, query.expression) AS search_rank
FROM post_search s
JOIN posts p ON p.id = s.post_id
JOIN topics t ON t.id = p.topic_id
JOIN forums f ON f.id = p.forum_id
JOIN categories c ON c.id = f.category_id
CROSS JOIN (SELECT to_tsquery('english', sqlc.arg(query)::text) AS expression) query
-- querytree is empty or 'T' when no indexable positive operand remains.
WHERE querytree(query.expression) NOT IN ('', 'T')
  AND s.tsv @@ query.expression
  AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND p.forum_id = ANY(sqlc.arg(forum_ids)::bigint[])
  AND (sqlc.narg(author_user_id)::uuid IS NULL OR p.author_user_id = sqlc.narg(author_user_id)::uuid)
ORDER BY search_rank DESC, p.created_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: SearchPostsRecent :many
SELECT p.id AS post_id, p.topic_id, p.forum_id, p.author_user_id, p.post_number,
       p.created_at, p.body_md,
       t.title AS topic_title, t.slug AS topic_slug,
       f.title AS forum_title, f.slug AS forum_slug,
       c.id AS category_id, c.title AS category_title, c.slug AS category_slug,
       ts_rank_cd(s.tsv, query.expression) AS search_rank
FROM post_search s
JOIN posts p ON p.id = s.post_id
JOIN topics t ON t.id = p.topic_id
JOIN forums f ON f.id = p.forum_id
JOIN categories c ON c.id = f.category_id
CROSS JOIN (SELECT to_tsquery('english', sqlc.arg(query)::text) AS expression) query
-- querytree is empty or 'T' when no indexable positive operand remains.
WHERE querytree(query.expression) NOT IN ('', 'T')
  AND s.tsv @@ query.expression
  AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND p.forum_id = ANY(sqlc.arg(forum_ids)::bigint[])
  AND (sqlc.narg(author_user_id)::uuid IS NULL OR p.author_user_id = sqlc.narg(author_user_id)::uuid)
ORDER BY p.created_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;

-- name: CountSearchPosts :one
SELECT COUNT(*)
FROM post_search s
JOIN posts p ON p.id = s.post_id
JOIN topics t ON t.id = p.topic_id
CROSS JOIN (SELECT to_tsquery('english', sqlc.arg(query)::text) AS expression) query
-- querytree is empty or 'T' when no indexable positive operand remains.
WHERE querytree(query.expression) NOT IN ('', 'T')
  AND s.tsv @@ query.expression
  AND p.deleted_at IS NULL
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND p.forum_id = ANY(sqlc.arg(forum_ids)::bigint[])
  AND (sqlc.narg(author_user_id)::uuid IS NULL OR p.author_user_id = sqlc.narg(author_user_id)::uuid);
