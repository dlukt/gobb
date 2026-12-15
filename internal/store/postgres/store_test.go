package postgres_test

import (
	"testing"

	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	"github.com/dlukt/gobb/internal/store/storetest"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestPostgresStore(t *testing.T) {
	storetest.Run(t, func(t *testing.T) (store.Store, string) {
		h := testdb.NewPostgres(t)
		return postgresstore.New(h.DB.Postgres), h.UserID
	})
}
