-- name: ListMergeTargets :many
SELECT sqlc.embed(t), CAST(COUNT(*) OVER () AS BIGINT) AS total_matches
FROM topics t
JOIN forums f ON f.id = t.forum_id
WHERE t.forum_id IN (SELECT value FROM json_each(CAST(sqlc.arg(forum_ids) AS TEXT)))
  AND t.id <> sqlc.arg(source_topic_id)
  AND t.deleted_at IS NULL
  AND t.merged_into_topic_id IS NULL
  AND NOT f.is_archived
  AND instr(gobb_unicode_lower(t.title), CAST(sqlc.arg(title_query) AS TEXT)) > 0
ORDER BY COALESCE(t.last_post_at, t.created_at) DESC, t.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);
