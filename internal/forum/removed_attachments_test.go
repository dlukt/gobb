package forum_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

type attachmentDeleteFailure struct {
	storage.Store
	err error
}

func (s attachmentDeleteFailure) Delete(context.Context, string, string) error {
	return s.err
}

func TestPublishedAttachmentCleanupRetry(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		media, err := storage.NewLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		svc := forum.NewService(fx.Store)
		svc.ConfigureMedia(media, 0)
		author := fx.Viewers["alice"]
		old, err := svc.UploadAttachment(ctx, author, "old.txt", strings.NewReader("old contents"))
		if err != nil {
			t.Fatal(err)
		}
		const originalBody = "Published attachment."
		topic, err := svc.CreateTopic(ctx, author, fx.Forums["general"].ID, "Retry published cleanup", originalBody, old.ID)
		if err != nil {
			t.Fatal(err)
		}

		// If binding a replacement fails, roll back the removal and body edit.
		_, err = svc.EditPostWithAttachments(ctx, author, topic.Post.ID, "Attempted edit", "", []int64{0}, []int64{old.ID})
		if !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("invalid replacement error = %v", err)
		}
		if _, err := svc.GetAttachmentForDownload(ctx, author, old.ID); err != nil {
			t.Fatalf("original attachment after rollback: %v", err)
		}
		post, err := fx.Store.GetPostByID(ctx, topic.Post.ID)
		if err != nil || post.BodyMD != originalBody {
			t.Fatalf("post after rollback = %+v, %v", post, err)
		}

		diskErr := errors.New("injected disk deletion failure")
		failing := attachmentDeleteFailure{Store: media, err: diskErr}
		svc.ConfigureMedia(failing, 0)
		result, err := svc.EditPostWithAttachments(ctx, author, post.ID, originalBody, "", nil, []int64{old.ID})
		if err != nil || !errors.Is(result.AttachmentCleanupError, diskErr) {
			t.Fatalf("edit error = %v, cleanup error = %v", err, result.AttachmentCleanupError)
		}
		if result.Post.ID != post.ID || result.Post.BodyMD != originalBody {
			t.Fatalf("edited post = %+v", result.Post)
		}
		tombstone, err := fx.Store.GetAttachmentByID(ctx, old.ID)
		if err != nil || tombstone.DeletedAt == nil || tombstone.StorageKey != old.StorageKey {
			t.Fatalf("retained removal record = %+v, %v", tombstone, err)
		}
		for _, viewer := range []*appauth.Viewer{fx.Viewers["guest"], author, fx.Viewers["admin"]} {
			if _, err := svc.GetAttachmentForDownload(ctx, viewer, old.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("download lookup after logical removal error = %v", err)
			}
		}
		object, err := media.Open(ctx, storage.BucketUploads, old.StorageKey)
		if err != nil {
			t.Fatalf("old bytes should still exist after the injected error: %v", err)
		}
		_ = object.Reader.Close()
		if count, err := forum.CleanupRemovedAttachments(ctx, fx.Store, failing); count != 0 || !errors.Is(err, diskErr) {
			t.Fatalf("startup cleanup with failing storage = %d, %v", count, err)
		}

		type cleanupResult struct {
			count int64
			err   error
		}
		retries := make(chan cleanupResult, 2)
		for range 2 {
			go func() {
				count, err := forum.CleanupRemovedAttachments(ctx, fx.Store, media)
				retries <- cleanupResult{count: count, err: err}
			}()
		}
		var removed int64
		for range 2 {
			result := <-retries
			if result.err != nil {
				t.Fatalf("retrying cleanup: %v", result.err)
			}
			removed += result.count
		}
		if removed != 1 {
			t.Fatalf("concurrent cleanups removed %d rows, want 1", removed)
		}
		if _, err := fx.Store.GetAttachmentByID(ctx, old.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("removal record lookup after cleanup = %v", err)
		}
		if _, err := media.Open(ctx, storage.BucketUploads, old.StorageKey); !errors.Is(err, storage.ErrNotFound) {
			t.Fatalf("old file lookup after cleanup = %v", err)
		}
	})
}
