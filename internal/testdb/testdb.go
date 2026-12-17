// Package testdb provides shared database setup for integration tests.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	"github.com/deicod/auth/email"
	internalauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/database"
	"github.com/jackc/pgx/v5"
)

// Harness holds a migrated database, initialized auth service, and a registered
// test user ID.
type Harness struct {
	Config config.Config
	DB     *database.DB
	Auth   authpkg.ManagementService
	UserID string
}

// NewSQLite creates an isolated SQLite harness in a temporary directory.
func NewSQLite(t *testing.T) *Harness {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Addr:           "127.0.0.1:0",
		BaseURL:        "http://127.0.0.1:8080",
		DatabaseDriver: "sqlite",
		DatabaseURL:    "file:" + filepath.Join(dir, "gobb.db"),
		DataDir:        dir,
	}
	return open(t, cfg)
}

// NewSQLiteWithMailer creates an isolated SQLite harness using mailer and no
// pre-registered test user. It is intended for authentication flow tests that
// need to capture verification and reset tokens.
func NewSQLiteWithMailer(t *testing.T, mailer email.Sender) *Harness {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Addr:           "127.0.0.1:0",
		BaseURL:        "http://127.0.0.1:8080",
		DatabaseDriver: "sqlite",
		DatabaseURL:    "file:" + filepath.Join(dir, "gobb.db"),
		DataDir:        dir,
	}
	return openWith(t, cfg, mailer, false)
}

// NewPostgres creates an isolated schema in the database at TEST_POSTGRES_URL.
// The test is skipped when TEST_POSTGRES_URL is not set.
func NewPostgres(t *testing.T) *Harness {
	t.Helper()
	cfg := newPostgresConfig(t)
	return open(t, cfg)
}

// NewPostgresWithMailer creates an isolated PostgreSQL schema using mailer and
// no pre-registered test user. The test is skipped when TEST_POSTGRES_URL is
// not set.
func NewPostgresWithMailer(t *testing.T, mailer email.Sender) *Harness {
	t.Helper()
	cfg := newPostgresConfig(t)
	return openWith(t, cfg, mailer, false)
}

func newPostgresConfig(t *testing.T) config.Config {
	t.Helper()
	baseDSN := strings.TrimSpace(os.Getenv("TEST_POSTGRES_URL"))
	if baseDSN == "" {
		t.Skip("TEST_POSTGRES_URL is not set")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, baseDSN)
	if err != nil {
		t.Fatalf("connect TEST_POSTGRES_URL: %v", err)
	}
	schema := "gobb_test_" + randomHex(t)
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, _ = admin.Exec(cleanupCtx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
		_ = admin.Close(cleanupCtx)
	})

	schemaDSN, err := dsnWithSearchPath(baseDSN, schema)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return config.Config{
		Addr:           "127.0.0.1:0",
		BaseURL:        "http://127.0.0.1:8080",
		DatabaseDriver: "postgres",
		DatabaseURL:    schemaDSN,
		DataDir:        dir,
	}
}

func open(t *testing.T, cfg config.Config) *Harness {
	t.Helper()
	return openWith(t, cfg, nil, true)
}

func openWith(t *testing.T, cfg config.Config, mailer email.Sender, register bool) *Harness {
	t.Helper()
	ctx := context.Background()
	var (
		authSvc authpkg.ManagementService
		err     error
	)
	if mailer != nil {
		authSvc, err = internalauth.OpenServiceWithMailer(ctx, cfg, mailer)
	} else {
		authSvc, err = internalauth.OpenService(ctx, cfg)
	}
	if err != nil {
		t.Fatalf("open auth service: %v", err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authSvc.Close(closeCtx)
	})
	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.MigrateForum(ctx); err != nil {
		t.Fatalf("migrate forum database: %v", err)
	}

	harness := &Harness{
		Config: cfg,
		DB:     db,
		Auth:   authSvc,
	}
	if !register {
		return harness
	}
	suffix := randomHex(t)
	result, err := authSvc.Register(ctx, core.RegisterCommand{
		Email:    "test-" + suffix + "@example.com",
		Username: "user_" + suffix,
		Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatalf("register test user: %v", err)
	}
	harness.UserID = string(result.User.ID)
	return harness
}

func randomHex(t *testing.T) string {
	t.Helper()
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buf)
}

func dsnWithSearchPath(dsn, schema string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", fmt.Errorf("parse TEST_POSTGRES_URL: %w", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}
