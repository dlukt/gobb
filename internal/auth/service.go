// Package auth wires the external auth service to gobb's configuration.
package auth

import (
	"context"
	"fmt"

	authpkg "github.com/deicod/auth"
	authconfig "github.com/deicod/auth/config"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/database"
)

// OpenService creates the auth management service for the configured backend.
// Initialization applies the auth package's own embedded migrations, so this
// must run before forum migrations are applied.
func OpenService(ctx context.Context, cfg config.Config) (authpkg.ManagementService, error) {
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
		return nil, fmt.Errorf("unsupported auth backend %q", cfg.DatabaseDriver)
	}

	// Replace the auth package's default placeholder mail configuration with
	// gobb's settings. An empty host selects the package's NopSender.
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

	return authpkg.NewManagementServiceWithMailer(ctx, authCfg, nil)
}
