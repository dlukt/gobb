// Package auth wires the external auth service to gobb's configuration and
// provides its request-facing cookie, CSRF, mailer, and viewer adapter.
package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	authpkg "github.com/deicod/auth"
	authconfig "github.com/deicod/auth/config"
	"github.com/deicod/auth/core"
	"github.com/deicod/auth/email"
	authpgx "github.com/deicod/auth/pgx"
	authsqlite "github.com/deicod/auth/sqlite"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/database"
	"github.com/jackc/pgx/v5"
)

// OpenService creates the auth management service for the configured backend.
// Initialization applies the auth package's own embedded migrations, so this
// must run before forum migrations are applied.
func OpenService(ctx context.Context, cfg config.Config) (authpkg.ManagementService, error) {
	return OpenServiceWithLogger(ctx, cfg, slog.Default())
}

// OpenServiceWithLogger is OpenService with an explicit logger for the
// development mailer used when SMTP is not configured.
func OpenServiceWithLogger(ctx context.Context, cfg config.Config, logger *slog.Logger) (authpkg.ManagementService, error) {
	sender, err := NewSender(cfg, logger)
	if err != nil {
		return nil, err
	}
	return OpenServiceWithMailer(ctx, cfg, sender)
}

// OpenServiceWithMailer opens the auth management service with an explicit
// transactional mail sender. The sender must be safe for concurrent use. This is
// used by automation such as the create-admin CLI that needs to capture
// verification tokens without delivering email.
func OpenServiceWithMailer(ctx context.Context, cfg config.Config, mailer email.Sender) (authpkg.ManagementService, error) {
	authCfg, err := authConfig(cfg)
	if err != nil {
		return nil, err
	}
	return authpkg.NewManagementServiceWithMailer(ctx, authCfg, mailer)
}

// TxManagement exposes synchronous auth management operations bound to an
// active SQL transaction.
type TxManagement interface {
	VerifyPassword(ctx context.Context, userID core.ID, password string) error
	ChangePassword(ctx context.Context, cmd core.ChangePasswordCommand) (core.UserPublic, error)
	RevokeSessionsByUser(ctx context.Context, userID core.ID) error
	UpdateUsername(ctx context.Context, userID core.ID, username string) (core.UserPublic, error)
	UpdateRole(ctx context.Context, userID core.ID, role core.Role) (core.UserPublic, error)
}

// InTx runs fn inside the auth service's native SQL transaction. On SQLite tx
// is *sql.Tx; on PostgreSQL tx is pgx.Tx. Auth operations use bound, while
// callers can run forum store queries on the same native transaction. Errors
// roll back the whole unit of work.
func InTx(ctx context.Context, svc authpkg.ManagementService, fn func(tx any, bound TxManagement) error) error {
	if fn == nil {
		return errors.New("transaction callback is required")
	}
	switch s := svc.(type) {
	case *authsqlite.Service:
		return s.InTx(ctx, func(tx *sql.Tx, bound *authsqlite.Transaction) error {
			return fn(tx, bound)
		})
	case *authpgx.Service:
		return s.InTx(ctx, func(tx pgx.Tx, bound *authpgx.Transaction) error {
			return fn(tx, bound)
		})
	default:
		return fmt.Errorf("auth service %T does not support SQL transactions", svc)
	}
}

func openService(ctx context.Context, cfg config.Config, mailer email.Sender) (authpkg.ManagementService, error) {
	return OpenServiceWithMailer(ctx, cfg, mailer)
}

func authConfig(cfg config.Config) (authpkg.Config, error) {
	authCfg := authpkg.DefaultConfig()
	switch cfg.DatabaseDriver {
	case "sqlite":
		authCfg.Backend = authpkg.BackendSQLite
		authCfg.Sqlite.DSN = database.SQLiteDSN(cfg.DatabaseURL)
		authCfg.Sqlite.MaxOpenConns = 1
		authCfg.Sqlite.MaxIdleConns = 1
	case "postgres":
		authCfg.Backend = authpkg.BackendPostgres
		authCfg.Pgx.DSN = cfg.DatabaseURL
	default:
		return authpkg.Config{}, fmt.Errorf("unsupported auth backend %q", cfg.DatabaseDriver)
	}

	// Replace the auth package's default placeholder mail configuration with
	// gobb's settings. The custom sender renders templ templates and uses a
	// development logger when SMTP host is empty.
	authCfg.Email = authconfig.Mail{
		Host:             cfg.SMTP.Host,
		Port:             cfg.SMTP.Port,
		User:             cfg.SMTP.User,
		Pass:             cfg.SMTP.Pass,
		From:             cfg.SMTP.From,
		UseSSL:           cfg.SMTP.TLS,
		VerificationURL:  cfg.BaseURL + "/verify-email",
		PasswordResetURL: cfg.BaseURL + "/reset-password",
	}
	return authCfg, nil
}
