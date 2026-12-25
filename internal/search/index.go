package search

import (
	"context"
	"errors"
	"fmt"

	"github.com/dlukt/gobb/internal/markdown"
	"github.com/dlukt/gobb/internal/store"
)

const backfilledSettingKey = "_migration.search_index_backfilled"

// BackfillIndex indexes posts from installations that predate automatic search
// indexing. The completion marker is written in the same transaction so a
// failed startup can retry the backfill.
func BackfillIndex(ctx context.Context, st store.Store) error {
	return st.WithTx(ctx, func(tx store.Store) error {
		// Serialize startup attempts before reading the completion marker.
		if err := tx.LockSettingsGate(ctx); err != nil {
			return fmt.Errorf("lock settings: %w", err)
		}
		_, err := tx.GetSetting(ctx, backfilledSettingKey)
		switch {
		case err == nil:
			return nil
		case !errors.Is(err, store.ErrNotFound):
			return fmt.Errorf("read search backfill marker: %w", err)
		}
		if _, err := RebuildIndex(ctx, tx); err != nil {
			return err
		}
		if err := tx.SetSetting(ctx, backfilledSettingKey, "true"); err != nil {
			return fmt.Errorf("write search backfill marker: %w", err)
		}
		return nil
	})
}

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
