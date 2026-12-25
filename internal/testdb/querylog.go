package testdb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"slices"
	"sync"
	"testing"

	"github.com/dlukt/gobb/internal/database"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// QueryLog records statements sent by an instrumented store to the database.
type QueryLog struct {
	mu         sync.Mutex
	statements []string
}

// Statements returns the statements recorded so far.
func (l *QueryLog) Statements() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.statements)
}

func (l *QueryLog) record(statement string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.statements = append(l.statements, statement)
}

// OpenTracedStore opens an instrumented store in the harness's test database.
func OpenTracedStore(t *testing.T, h *Harness) (store.Store, *QueryLog) {
	t.Helper()
	ctx := context.Background()
	log := &QueryLog{}
	switch h.Config.DatabaseDriver {
	case "sqlite":
		db := sql.OpenDB(sqliteLogConnector{dsn: database.SQLiteDSN(h.Config.DatabaseURL), log: log, driver: h.DB.SQLite.Driver()})
		db.SetMaxOpenConns(1)
		db.SetMaxIdleConns(1)
		t.Cleanup(func() { _ = db.Close() })
		return sqlitestore.New(db), log
	case "postgres":
		config, err := pgxpool.ParseConfig(h.Config.DatabaseURL)
		if err != nil {
			t.Fatalf("parse test postgres config: %v", err)
		}
		config.ConnConfig.Tracer = postgresLogTracer{log: log}
		pool, err := pgxpool.NewWithConfig(ctx, config)
		if err != nil {
			t.Fatalf("open traced test postgres pool: %v", err)
		}
		t.Cleanup(pool.Close)
		return postgresstore.New(pool), log
	default:
		t.Fatalf("unsupported test database driver %q", h.Config.DatabaseDriver)
		return nil, nil
	}
}

type sqliteLogConnector struct {
	dsn    string
	log    *QueryLog
	driver driver.Driver
}

func (c sqliteLogConnector) Driver() driver.Driver { return c.driver }

func (c sqliteLogConnector) Connect(context.Context) (driver.Conn, error) {
	conn, err := c.Driver().Open(c.dsn)
	if err != nil {
		return nil, err
	}
	return sqliteLogConn{
		Conn: conn, QueryerContext: conn.(driver.QueryerContext), ExecerContext: conn.(driver.ExecerContext), log: c.log,
	}, nil
}

type sqliteLogConn struct {
	driver.Conn
	driver.QueryerContext
	driver.ExecerContext
	log *QueryLog
}

func (c sqliteLogConn) QueryContext(ctx context.Context, statement string, args []driver.NamedValue) (driver.Rows, error) {
	c.log.record(statement)
	return c.QueryerContext.QueryContext(ctx, statement, args)
}

func (c sqliteLogConn) ExecContext(ctx context.Context, statement string, args []driver.NamedValue) (driver.Result, error) {
	c.log.record(statement)
	return c.ExecerContext.ExecContext(ctx, statement, args)
}

type postgresLogTracer struct{ log *QueryLog }

func (t postgresLogTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	t.log.record(data.SQL)
	return ctx
}

func (postgresLogTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
