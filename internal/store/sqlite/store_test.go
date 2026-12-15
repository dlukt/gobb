package sqlite_test

import (
	"testing"

	"github.com/dlukt/gobb/internal/store"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/store/storetest"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestSQLiteStore(t *testing.T) {
	storetest.Run(t, func(t *testing.T) (store.Store, string) {
		h := testdb.NewSQLite(t)
		return sqlitestore.New(h.DB.SQLite), h.UserID
	})
}
