package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/database"
	apphttp "github.com/dlukt/gobb/internal/http"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
)

func main() {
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
	authSvc, err := auth.OpenService(ctx, cfg)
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
	if cfg.AutoMigrate {
		if err := db.MigrateForum(ctx); err != nil {
			return err
		}
	}
	st, err := openStore(db)
	if err != nil {
		return err
	}
	if err := seed.Apply(ctx, st); err != nil {
		return err
	}

	handler, err := apphttp.NewHandler(apphttp.Config{BaseURL: cfg.BaseURL})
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
