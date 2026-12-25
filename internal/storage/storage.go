// Package storage provides local-disk storage for uploaded attachments and
// avatars. Keys are opaque, randomly generated identifiers; callers never
// choose filesystem paths.
package storage

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

const (
	// BucketUploads stores post attachments.
	BucketUploads = "uploads"
	// BucketAvatars stores processed avatar images.
	BucketAvatars = "avatars"

	keyBytes   = 16
	keyHexLen  = keyBytes * 2
	tempPrefix = ".tmp-"
	writeLock  = ".write.lock"
)

// ErrNotFound indicates a stored object does not exist.
var ErrNotFound = errors.New("stored object not found")

// Object is an opened stored file suitable for serving with http.ServeContent.
type Object struct {
	Reader  io.ReadSeekCloser
	ModTime time.Time
	Size    int64
}

// Store is the media storage boundary. Implementations must reject invalid
// bucket names and keys and must write objects atomically.
type Store interface {
	Put(ctx context.Context, bucket, key string, data []byte) error
	Open(ctx context.Context, bucket, key string) (Object, error)
	Delete(ctx context.Context, bucket, key string) error
	// ListUploadsBefore returns final attachment keys older than cutoff.
	ListUploadsBefore(ctx context.Context, cutoff time.Time) ([]string, error)
}

// NewKey returns a random opaque storage key.
func NewKey() (string, error) {
	buf := make([]byte, keyBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate storage key: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// Local stores objects under DATA_DIR/{uploads,avatars}.
type Local struct {
	root string
}

var _ Store = (*Local)(nil)

// NewLocal prepares the bucket directories under root and removes leftover
// temporary files from interrupted writes.
func NewLocal(root string) (*Local, error) {
	if strings.TrimSpace(root) == "" {
		return nil, errors.New("storage root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	local := &Local{root: abs}
	for _, bucket := range []string{BucketUploads, BucketAvatars} {
		dir := filepath.Join(abs, bucket)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create %s storage directory: %w", bucket, err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, fmt.Errorf("restrict %s storage directory: %w", bucket, err)
		}
	}
	if _, err := local.CleanupTemp(context.Background()); err != nil {
		return nil, err
	}
	return local, nil
}

// Root returns the local storage root directory.
func (l *Local) Root() string {
	if l == nil {
		return ""
	}
	return l.root
}

// Put atomically writes data to bucket/key using a temporary file and rename.
func (l *Local) Put(ctx context.Context, bucket, key string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := l.bucketDir(bucket)
	if err != nil {
		return err
	}
	if err := validateKey(key); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("prepare %s storage directory: %w", bucket, err)
	}
	lock := bucketWriteLock(dir)
	if _, err := lock.TryRLockContext(ctx, 10*time.Millisecond); err != nil {
		return fmt.Errorf("lock %s storage directory: %w", bucket, err)
	}
	defer lock.Close()
	tmp, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return fmt.Errorf("create temporary upload: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("restrict temporary upload: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temporary upload: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temporary upload: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temporary upload: %w", err)
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	target := filepath.Join(dir, key)
	if err := os.Rename(tmpName, target); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("commit upload: %w", err)
	}
	if err := os.Chmod(target, 0o600); err != nil {
		return fmt.Errorf("restrict upload: %w", err)
	}
	return nil
}

// Open opens a stored object for reading.
func (l *Local) Open(ctx context.Context, bucket, key string) (Object, error) {
	if err := ctx.Err(); err != nil {
		return Object{}, err
	}
	dir, err := l.bucketDir(bucket)
	if err != nil {
		return Object{}, err
	}
	if err := validateKey(key); err != nil {
		return Object{}, err
	}
	path := filepath.Join(dir, key)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Object{}, ErrNotFound
	}
	if err != nil {
		return Object{}, err
	}
	if !info.Mode().IsRegular() {
		return Object{}, ErrNotFound
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Object{}, ErrNotFound
	}
	if err != nil {
		return Object{}, err
	}
	return Object{Reader: file, ModTime: info.ModTime().UTC(), Size: info.Size()}, nil
}

// Delete removes a stored object. Missing objects return ErrNotFound.
func (l *Local) Delete(ctx context.Context, bucket, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := l.bucketDir(bucket)
	if err != nil {
		return err
	}
	if err := validateKey(key); err != nil {
		return err
	}
	err = os.Remove(filepath.Join(dir, key))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	return err
}

// ListUploadsBefore lists old regular files with valid final attachment keys.
func (l *Local) ListUploadsBefore(ctx context.Context, cutoff time.Time) ([]string, error) {
	dir, err := l.bucketDir(BucketUploads)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if validateKey(entry.Name()) != nil || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode().IsRegular() && info.ModTime().Before(cutoff) {
			keys = append(keys, entry.Name())
		}
	}
	return keys, nil
}

// CleanupTemp removes unfinished temporary files left by crashed writes.
// A bucket with an active writer is skipped until a later cleanup.
func (l *Local) CleanupTemp(ctx context.Context) (int, error) {
	if l == nil {
		return 0, errors.New("storage is not configured")
	}
	removed := 0
	for _, bucket := range []string{BucketUploads, BucketAvatars} {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		dir, err := l.bucketDir(bucket)
		if err != nil {
			return removed, err
		}
		count, err := cleanupBucketTemp(dir)
		removed += count
		if err != nil {
			return removed, fmt.Errorf("clean temporary files in %s: %w", bucket, err)
		}
	}
	return removed, nil
}

func bucketWriteLock(dir string) *flock.Flock {
	return flock.New(filepath.Join(dir, writeLock), flock.SetPermissions(0o600))
}

func cleanupBucketTemp(dir string) (int, error) {
	lock := bucketWriteLock(dir)
	acquired, err := lock.TryLock()
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil || !acquired {
		return 0, err
	}
	defer lock.Close()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), tempPrefix) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

func (l *Local) bucketDir(bucket string) (string, error) {
	if l == nil || l.root == "" {
		return "", errors.New("storage is not configured")
	}
	switch bucket {
	case BucketUploads, BucketAvatars:
		return filepath.Join(l.root, bucket), nil
	default:
		return "", fmt.Errorf("invalid storage bucket %q", bucket)
	}
}

func validateKey(key string) error {
	if len(key) != keyHexLen {
		return fmt.Errorf("invalid storage key")
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return fmt.Errorf("invalid storage key")
		}
	}
	return nil
}
