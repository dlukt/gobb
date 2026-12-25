package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/database"
	"github.com/dlukt/gobb/internal/forum"
	apphttp "github.com/dlukt/gobb/internal/http"
	"github.com/dlukt/gobb/internal/ratelimit"
	"github.com/dlukt/gobb/internal/search"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "create-admin":
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if err := runCreateAdmin(ctx, os.Args[2:], os.Getenv, os.Stdin, os.Stdout, os.Stderr); err != nil {
				fmt.Fprintf(os.Stderr, "create-admin: %v\n", err)
				os.Exit(1)
			}
			return
		case "help", "-h", "--help":
			fmt.Fprint(os.Stdout, "usage: server [create-admin [flags]]\n")
			return
		default:
			fmt.Fprintf(os.Stderr, "server: unknown command %q\nusage: server [create-admin [flags]]\n", os.Args[1])
			os.Exit(2)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "server: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string, ready io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(cfg.LogLevel, os.Stderr)
	authSvc, err := auth.OpenServiceWithLogger(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authSvc.Close(closeCtx)
	}()

	db, err := database.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	st, err := prepareForum(ctx, db, cfg.AutoMigrate)
	if err != nil {
		return err
	}

	mediaStore, err := storage.NewLocal(cfg.DataDir)
	if err != nil {
		return err
	}
	if _, err := forum.CleanupRemovedAttachments(ctx, st, mediaStore); err != nil {
		logger.Warn("removed attachment cleanup failed", "error", err)
	}
	if _, err := forum.CleanupOrphanUploads(ctx, st, mediaStore, time.Now().UTC()); err != nil {
		logger.Warn("orphan upload cleanup failed", "error", err)
	}
	authAdapter, err := auth.NewAdapter(auth.AdapterConfig{
		Service:           authSvc,
		BaseURL:           cfg.BaseURL,
		AppSecret:         cfg.AppSecret,
		TrustedProxies:    cfg.TrustedProxies,
		MaxMultipartBytes: multipartUploadBudget(st, cfg.MaxUploadBytes),
		Hooks: auth.Hooks{
			IsBanned:                 banCheckHook(st),
			RequireEmailVerification: requireEmailVerificationHook(st),
		},
		Logger: logger,
	})
	if err != nil {
		return err
	}
	handler, err := apphttp.NewHandler(apphttp.Config{
		BaseURL:        cfg.BaseURL,
		Auth:           authAdapter,
		Store:          st,
		Ping:           db.Ping,
		AppSecret:      cfg.AppSecret,
		TrustedProxies: cfg.TrustedProxies,
		RateLimiter:    ratelimit.New(),
		Logger:         logger,
		DataDir:        cfg.DataDir,
		MaxUploadBytes: cfg.MaxUploadBytes,
		Storage:        mediaStore,
	})
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(ready, "listening on %s\n", ln.Addr()); err != nil {
		_ = ln.Close()
		return err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// Streaming handlers added later must not reuse this write timeout.
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ln)
	}()

	select {
	case err := <-serveErr:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
			return fmt.Errorf("shutdown: %w", err)
		}
		if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func multipartUploadBudget(st store.Store, maxUploadBytes int64) int64 {
	if maxUploadBytes <= 0 {
		maxUploadBytes = config.DefaultMaxUploadBytes
	}
	attachments := int64(5)
	if raw, err := st.GetSetting(context.Background(), "uploads.max_attachments_per_post"); err == nil {
		if parsed, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); parseErr == nil && parsed > 0 {
			attachments = parsed
		}
	}
	if attachments > 100 {
		attachments = 100
	}
	// Include room for form fields, multipart framing, and an oversized file so
	// handlers can return a clear validation error.
	budget := maxUploadBytes*(attachments+1) + (1 << 20)
	if budget < 2<<20 {
		budget = 2 << 20
	}
	return budget
}

func prepareForum(ctx context.Context, db *database.DB, autoMigrate bool) (store.Store, error) {
	if autoMigrate {
		if err := db.MigrateForum(ctx); err != nil {
			return nil, err
		}
	}
	st, err := openStore(db)
	if err != nil {
		return nil, err
	}
	if err := seed.Apply(ctx, st); err != nil {
		return nil, err
	}
	if err := search.BackfillIndex(ctx, st); err != nil {
		return nil, fmt.Errorf("backfill search index: %w", err)
	}
	return st, nil
}

func openStore(db *database.DB) (store.Store, error) {
	switch db.Driver {
	case "sqlite":
		return sqlitestore.New(db.SQLite), nil
	case "postgres":
		return postgresstore.New(db.Postgres), nil
	default:
		return nil, fmt.Errorf("unsupported database driver %q", db.Driver)
	}
}

func newLogger(level string, w io.Writer) *slog.Logger {
	var slogLevel slog.Level
	switch strings.ToLower(level) {
	case "debug":
		slogLevel = slog.LevelDebug
	case "warn":
		slogLevel = slog.LevelWarn
	case "error":
		slogLevel = slog.LevelError
	default:
		slogLevel = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slogLevel}))
}

func banCheckHook(st store.Store) func(context.Context, core.UserPublic, string) (bool, error) {
	return func(ctx context.Context, user core.UserPublic, ip string) (bool, error) {
		return st.HasActiveBan(ctx, store.BanCheck{
			UserID: string(user.ID),
			Email:  user.Email,
			IP:     ip,
		}, time.Now().UTC())
	}
}

func requireEmailVerificationHook(st store.Store) func(context.Context) (bool, error) {
	return func(ctx context.Context) (bool, error) {
		raw, err := st.GetSetting(ctx, "verification.require_email")
		if errors.Is(err, store.ErrNotFound) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		required, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return false, fmt.Errorf("invalid verification.require_email setting: %w", err)
		}
		return required, nil
	}
}
