package forum_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/database"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestOrphanUploadCleanupRetriesAndFindsStaleFiles(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		media, err := storage.NewLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		old := now.Add(-25 * time.Hour)
		put := func(key string, modTime time.Time) string {
			t.Helper()
			if err := media.Put(ctx, storage.BucketUploads, key, []byte("contents")); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(media.Root(), storage.BucketUploads, key)
			if err := os.Chtimes(path, modTime, modTime); err != nil {
				t.Fatal(err)
			}
			return path
		}
		uploaderID := fx.Users["alice"].ID
		postID := fx.Posts["recent-1"].ID
		create := func(key string, createdAt time.Time, boundTo *int64) store.Attachment {
			t.Helper()
			put(key, old)
			upload, err := fx.Store.CreateAttachment(ctx, store.Attachment{
				UploaderUserID: uploaderID, PostID: boundTo, OriginalName: "file.txt",
				StorageKey: key, MIMEType: "text/plain", SizeBytes: 8, ChecksumSHA256: "checksum", CreatedAt: createdAt,
			})
			if err != nil {
				t.Fatal(err)
			}
			return upload
		}
		expired := create(strings.Repeat("a", 32), old, nil)
		pending := create(strings.Repeat("b", 32), now.Add(-time.Hour), nil)
		bound := create(strings.Repeat("c", 32), old, &postID)
		oldFile := put(strings.Repeat("d", 32), old)
		recentFile := put(strings.Repeat("e", 32), now.Add(-time.Hour))
		diskErr := errors.New("injected disk deletion failure")
		failing := attachmentDeleteFailure{Store: media, err: diskErr}
		count, err := forum.CleanupOrphanUploads(ctx, fx.Store, failing, now)
		if count != 0 || !errors.Is(err, diskErr) {
			t.Fatalf("cleanup with failed deletion = %d, %v", count, err)
		}
		if row, err := fx.Store.GetAttachmentByID(ctx, expired.ID); err != nil || row.DeletedAt == nil {
			t.Fatalf("retryable expired attachment = %+v, %v", row, err)
		}
		if _, err := fx.Store.BindAttachmentToPost(ctx, expired.ID, uploaderID, postID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bind expired removed attachment error = %v", err)
		}
		if _, err := os.Stat(oldFile); err != nil {
			t.Fatalf("old final file disappeared during failed cleanup: %v", err)
		}

		count, err = forum.CleanupOrphanUploads(ctx, fx.Store, media, now)
		if count != 2 || err != nil {
			t.Fatalf("retry cleanup = %d, %v; want one expired row and one old untracked file", count, err)
		}
		if _, err := fx.Store.GetAttachmentByID(ctx, expired.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("expired attachment row after retry = %v", err)
		}
		for _, path := range []string{oldFile, filepath.Join(media.Root(), storage.BucketUploads, expired.StorageKey)} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("removed file %s still exists: %v", path, err)
			}
		}
		for _, path := range []string{recentFile, filepath.Join(media.Root(), storage.BucketUploads, pending.StorageKey), filepath.Join(media.Root(), storage.BucketUploads, bound.StorageKey)} {
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("protected file %s: %v", path, err)
			}
		}
	})
}

type blockedUploadWrite struct {
	*storage.Local
	written chan string
	release chan struct{}
	modTime time.Time
}

func (s blockedUploadWrite) Put(ctx context.Context, bucket, key string, data []byte) error {
	if err := s.Local.Put(ctx, bucket, key, data); err != nil {
		return err
	}
	path := filepath.Join(s.Root(), bucket, key)
	if err := os.Chtimes(path, s.modTime, s.modTime); err != nil {
		return err
	}
	s.written <- key
	select {
	case <-s.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type observingUploadCleanup struct {
	store.Store
	locking chan struct{}
}

func (s observingUploadCleanup) WithTx(ctx context.Context, fn func(store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		return fn(observingUploadCleanup{Store: tx, locking: s.locking})
	})
}

func (s observingUploadCleanup) LockAttachmentStorageKey(ctx context.Context, key string) error {
	s.locking <- struct{}{}
	return s.Store.LockAttachmentStorageKey(ctx, key)
}

func TestOrphanUploadCleanupWaitsForInFlightUpload(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		media, err := storage.NewLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		// Use a second database connection or pool, as a second server would.
		db, err := database.Open(ctx, fx.Harness.Config)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var second store.Store
		if db.SQLite != nil {
			second = sqlitestore.New(db.SQLite)
		} else {
			second = postgresstore.New(db.Postgres)
		}
		observer := observingUploadCleanup{Store: second, locking: make(chan struct{}, 1)}
		now := time.Now().UTC()
		blocked := blockedUploadWrite{
			Local: media, written: make(chan string, 1), release: make(chan struct{}), modTime: now.Add(-25 * time.Hour),
		}
		svc := forum.NewService(fx.Store)
		svc.ConfigureMedia(blocked, 0)
		type uploadResult struct {
			attachment store.Attachment
			err        error
		}
		up := make(chan uploadResult, 1)
		go func() {
			attachment, err := svc.UploadAttachment(ctx, fx.Viewers["alice"], "in-flight.txt", strings.NewReader("in flight"))
			up <- uploadResult{attachment, err}
		}()
		var key string
		select {
		case key = <-blocked.written:
		case result := <-up:
			t.Fatalf("upload ended before writing: %v", result.err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		type cleanupResult struct {
			removed int64
			err     error
		}
		cleanup := make(chan cleanupResult, 1)
		go func() {
			removed, err := forum.CleanupOrphanUploads(ctx, observer, media, now)
			cleanup <- cleanupResult{removed, err}
		}()
		select {
		case <-observer.locking:
		case result := <-cleanup:
			t.Fatalf("cleanup didn't check the in-flight file: %+v", result)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		select {
		case result := <-cleanup:
			t.Fatalf("cleanup finished before the upload committed: %+v", result)
		case <-time.After(100 * time.Millisecond):
		}
		close(blocked.release)
		if result := <-up; result.err != nil || result.attachment.StorageKey != key {
			t.Fatalf("upload = %+v", result)
		}
		if result := <-cleanup; result.err != nil || result.removed != 0 {
			t.Fatalf("cleanup after commit = %+v", result)
		}
		object, err := media.Open(ctx, storage.BucketUploads, key)
		if err != nil {
			t.Fatalf("in-flight file after cleanup: %v", err)
		}
		_ = object.Reader.Close()
	})
}

type failedFinalWrite struct {
	storage.Store
	writeErr  error
	deleteErr error
}

func (s failedFinalWrite) Put(ctx context.Context, bucket, key string, data []byte) error {
	if err := s.Store.Put(ctx, bucket, key, data); err != nil {
		return err
	}
	return s.writeErr
}

func (s failedFinalWrite) Delete(context.Context, string, string) error {
	return s.deleteErr
}

type uncertainUploadCommit struct {
	store.Store
	err error
}

func (s uncertainUploadCommit) WithTx(ctx context.Context, fn func(store.Store) error) error {
	if err := s.Store.WithTx(ctx, fn); err != nil {
		return err
	}
	return s.err
}

func TestFailedOrUncertainUploadLeavesRecoverableState(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		media, err := storage.NewLocal(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		writeErr := errors.New("final upload write outcome unknown")
		deleteErr := errors.New("delete failed")
		svc := forum.NewService(fx.Store)
		svc.ConfigureMedia(failedFinalWrite{Store: media, writeErr: writeErr, deleteErr: deleteErr}, 0)
		author := fx.Viewers["alice"]
		if _, err := svc.UploadAttachment(ctx, author, "failed.txt", strings.NewReader("bytes")); !errors.Is(err, writeErr) || !errors.Is(err, deleteErr) {
			t.Fatalf("ambiguous write error = %v", err)
		}
		rows, err := fx.Store.ListRemovedAttachments(ctx, 0, 10)
		if err != nil || len(rows) != 1 || rows[0].DeletedAt == nil {
			t.Fatalf("removal records after write failure = %+v, %v", rows, err)
		}
		if count, err := forum.CleanupOrphanUploads(ctx, fx.Store, media, time.Now()); count != 1 || err != nil {
			t.Fatalf("cleanup after uncertain write = %d, %v", count, err)
		}

		commitErr := errors.New("database commit outcome unknown")
		svc = forum.NewService(uncertainUploadCommit{Store: fx.Store, err: commitErr})
		svc.ConfigureMedia(media, 0)
		if _, err := svc.UploadAttachment(ctx, author, "uncertain.txt", strings.NewReader("bytes")); !errors.Is(err, commitErr) {
			t.Fatalf("ambiguous commit error = %v", err)
		}
		rows, err = fx.Store.ListPendingAttachmentsBefore(ctx, time.Now().Add(time.Hour), 10)
		if err != nil || len(rows) != 1 {
			t.Fatalf("pending attachments after uncertain commit = %+v, %v", rows, err)
		}
		object, err := media.Open(ctx, storage.BucketUploads, rows[0].StorageKey)
		if err != nil {
			t.Fatalf("file still referenced after ambiguous commit: %v", err)
		}
		_ = object.Reader.Close()
	})
}
