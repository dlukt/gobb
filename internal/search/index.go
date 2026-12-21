package search

import (
	"context"

	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
)

// SyncPost updates the transaction-bound search index for one post. Deleted
// posts are removed from the index; live posts are indexed with plain text
// converted from Markdown.
func SyncPost(ctx context.Context, tx store.Store, post store.Post, topicTitle string) error {
	if post.DeletedAt != nil {
		return tx.DeletePostSearch(ctx, post.ID)
	}
	return tx.UpsertPostSearch(ctx, store.PostSearchDocument{
		PostID:  post.ID,
		TopicID: post.TopicID,
		ForumID: post.ForumID,
		Title:   topicTitle,
		Body:    markdown.PlainText(post.BodyMD),
	})
}

// RebuildIndex replaces the entire search index from all non-deleted posts
// using the transaction-bound store.
func RebuildIndex(ctx context.Context, tx store.Store) (int64, error) {
	if err := tx.LockPostSearchForRebuild(ctx); err != nil {
		return 0, err
	}
	sources, err := tx.ListPostSearchSources(ctx)
	if err != nil {
		return 0, err
	}
	if err := tx.ClearPostSearch(ctx); err != nil {
		return 0, err
	}
	var count int64
	for _, source := range sources {
		if err := tx.UpsertPostSearch(ctx, store.PostSearchDocument{
			PostID:  source.PostID,
			TopicID: source.TopicID,
			ForumID: source.ForumID,
			Title:   source.Title,
			Body:    markdown.PlainText(source.BodyMD),
		}); err != nil {
			return 0, err
		}
		count++
	}
	return count, nil
}
