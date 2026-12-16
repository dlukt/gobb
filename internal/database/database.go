// Package database opens database connections and applies gobb's migrations.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/dlukt/gobb/db"
	"github.com/dlukt/gobb/internal/config"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

// DB holds the active application database connection. Only the field for
// Driver is populated.
type DB struct {
	Driver   string
	SQLite   *sql.DB
	Postgres *pgxpool.Pool
}

// Open connects to the configured database.
func Open(ctx context.Context, cfg config.Config) (*DB, error) {
	switch cfg.DatabaseDriver {
	case "sqlite":
		sqldb, err := OpenSQLite(ctx, cfg.DatabaseURL)
		if err != nil {
			return nil, err
		}
		return &DB{Driver: "sqlite", SQLite: sqldb}, nil
	case "postgres":
		pool, err := OpenPostgres(ctx, cfg.DatabaseURL)
		if err != nil {
			return nil, err
		}
		return &DB{Driver: "postgres", Postgres: pool}, nil
	default:
		return nil, fmt.Errorf("unsupported database driver %q", cfg.DatabaseDriver)
	}
}

// SQLiteDSN adds the pragmas required on every SQLite connection.
func SQLiteDSN(dsn string) string {
	separator := "?"
	if strings.Contains(dsn, "?") {
		separator = "&"
	}
	const pragmas = "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	if separator == "?" {
		return dsn + "?" + pragmas
	}
	return dsn + "&" + pragmas
}

// OpenSQLite opens a SQLite database using modernc.org/sqlite with WAL,
// foreign keys, a busy timeout, and a single connection.
func OpenSQLite(ctx context.Context, dsn string) (*sql.DB, error) {
	sqldb, err := sql.Open("sqlite", SQLiteDSN(dsn))
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}
	sqldb.SetMaxOpenConns(1)
	sqldb.SetMaxIdleConns(1)
	if err := sqldb.PingContext(ctx); err != nil {
		_ = sqldb.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}
	return sqldb, nil
}

// OpenPostgres opens a pgx connection pool and verifies connectivity.
func OpenPostgres(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("open postgres database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres database: %w", err)
	}
	return pool, nil
}

// Ping verifies that the active database connection is reachable.
func (d *DB) Ping(ctx context.Context) error {
	if d == nil {
		return errors.New("database is nil")
	}
	switch d.Driver {
	case "sqlite":
		if d.SQLite == nil {
			return errors.New("sqlite database is not open")
		}
		return d.SQLite.PingContext(ctx)
	case "postgres":
		if d.Postgres == nil {
			return errors.New("postgres database is not open")
		}
		return d.Postgres.Ping(ctx)
	default:
		return fmt.Errorf("unsupported database driver %q", d.Driver)
	}
}

// Close closes the active connection.
func (d *DB) Close() error {
	if d == nil {
		return nil
	}
	if d.SQLite != nil {
		return d.SQLite.Close()
	}
	if d.Postgres != nil {
		d.Postgres.Close()
	}
	return nil
}

// MigrateForum applies embedded goose migrations for the active dialect.
func (d *DB) MigrateForum(ctx context.Context) error {
	if d == nil {
		return errors.New("database is nil")
	}
	sub, err := fs.Sub(db.Migrations, "migrations/"+d.Driver)
	if err != nil {
		return fmt.Errorf("load %s migrations: %w", d.Driver, err)
	}

	var (
		dialect goose.Dialect
		sqldb   *sql.DB
		closeDB bool
	)
	switch d.Driver {
	case "sqlite":
		dialect = goose.DialectSQLite3
		sqldb = d.SQLite
	case "postgres":
		dialect = goose.DialectPostgres
		sqldb = stdlib.OpenDBFromPool(d.Postgres)
		closeDB = true
	default:
		return fmt.Errorf("unsupported database driver %q", d.Driver)
	}
	if sqldb == nil {
		return fmt.Errorf("%s database is not open", d.Driver)
	}
	if closeDB {
		defer sqldb.Close()
	}

	provider, err := goose.NewProvider(dialect, sqldb, sub, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return fmt.Errorf("create migration provider: %w", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("apply %s migrations: %w", d.Driver, err)
	}
	return nil
}
