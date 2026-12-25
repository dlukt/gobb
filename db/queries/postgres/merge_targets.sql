-- name: ListMergeTargets :many
SELECT sqlc.embed(t), CAST(COUNT(*) OVER () AS BIGINT) AS total_matches
FROM topics t
JOIN forums f ON f.id = t.forum_id
WHERE t.forum_id = ANY(sqlc.arg(forum_ids)::bigint[])
  AND t.id <> sqlc.arg(source_topic_id)
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND NOT f.is_archived
  AND strpos(lower(t.title), lower(sqlc.arg(title_query)::text)) > 0
ORDER BY COALESCE(t.last_post_at, t.created_at) DESC, t.id DESC
LIMIT sqlc.arg(page_limit)::bigint OFFSET sqlc.arg(page_offset)::bigint;
