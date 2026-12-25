package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalStoreAtomicOperationsAndValidation(t *testing.T) {
	root := t.TempDir()
	local, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{BucketUploads, BucketAvatars} {
		info, err := os.Stat(filepath.Join(root, dir))
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
			t.Fatalf("%s dir = %+v, %v", dir, info, err)
		}
	}
	ctx := context.Background()
	key, err := NewKey()
	if err != nil || len(key) != 32 {
		t.Fatalf("NewKey = %q, %v", key, err)
	}
	if key2, err := NewKey(); err != nil || key2 == key {
		t.Fatalf("second NewKey = %q, %v", key2, err)
	}
	data := []byte("hello attachment")
	if err := local.Put(ctx, BucketUploads, key, data); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(root, BucketUploads, key))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stored file = %+v, %v", info, err)
	}
	obj, err := local.Open(ctx, BucketUploads, key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(obj.Reader)
	if err := obj.Reader.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) || obj.Size != int64(len(data)) || obj.ModTime.IsZero() {
		t.Fatalf("opened object = %+v data=%q", obj, got)
	}
	if err := local.Put(ctx, BucketAvatars, key, data); err != nil {
		t.Fatal(err)
	}
	if _, err := local.Open(ctx, "public", key); err == nil {
		t.Fatal("invalid bucket accepted")
	}
	for _, badKey := range []string{"", "../secret", strings.Repeat("g", 32), strings.Repeat("a", 31), "ABCDEF0123456789abcdef0123456789", key + "/x"} {
		if err := local.Put(ctx, BucketUploads, badKey, data); err == nil {
			t.Errorf("invalid key %q accepted", badKey)
		}
		if _, err := local.Open(ctx, BucketUploads, badKey); err == nil {
			t.Errorf("Open invalid key %q accepted", badKey)
		}
	}
	if err := local.Delete(ctx, BucketUploads, key); err != nil {
		t.Fatal(err)
	}
	if _, err := local.Open(ctx, BucketUploads, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Open deleted error = %v, want ErrNotFound", err)
	}
	if err := local.Delete(ctx, BucketUploads, key); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Delete missing error = %v, want ErrNotFound", err)
	}
	if _, err := local.Open(ctx, BucketAvatars, key); err != nil {
		t.Fatalf("avatar bucket copy missing: %v", err)
	}
}

func TestLocalStoreCleansTemporaryFilesOnStartup(t *testing.T) {
	root := t.TempDir()
	uploads := filepath.Join(root, BucketUploads)
	avatars := filepath.Join(root, BucketAvatars)
	for _, dir := range []string{uploads, avatars} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	tempUpload := filepath.Join(uploads, ".tmp-leftover")
	tempAvatar := filepath.Join(avatars, ".tmp-leftover")
	keep := filepath.Join(uploads, "0123456789abcdef0123456789abcdef")
	for _, path := range []string{tempUpload, tempAvatar, keep} {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := NewLocal(root); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{tempUpload, tempAvatar} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temporary file %s was not removed: %v", path, err)
		}
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatalf("non-temporary file was removed: %v", err)
	}
}

func TestLocalStartupSkipsTemporaryFilesWhileWriterIsActive(t *testing.T) {
	root := t.TempDir()
	local, err := NewLocal(root)
	if err != nil {
		t.Fatal(err)
	}
	uploads := filepath.Join(root, BucketUploads)
	writerLock := bucketWriteLock(uploads)
	if err := writerLock.RLock(); err != nil {
		t.Fatal(err)
	}
	defer writerLock.Close()
	temp := filepath.Join(uploads, ".tmp-active")
	if err := os.WriteFile(temp, []byte("in flight"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewLocal(root); err != nil {
		t.Fatalf("second startup: %v", err)
	}
	if _, err := os.Stat(temp); err != nil {
		t.Fatalf("active temporary file after startup: %v", err)
	}
	if err := writerLock.Close(); err != nil {
		t.Fatal(err)
	}
	if count, err := local.CleanupTemp(context.Background()); err != nil || count != 1 {
		t.Fatalf("temporary cleanup after writer stopped = %d, %v", count, err)
	}
}
