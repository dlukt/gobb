package postgres_test

import (
	"context"
	"testing"

	"github.com/deicod/auth/core"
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

func TestPostgresPrivateMessageStore(t *testing.T) {
	storetest.RunPrivateMessages(t, func(t *testing.T) (store.Store, string, string) {
		h := testdb.NewPostgres(t)
		result, err := h.Auth.Register(context.Background(), core.RegisterCommand{
			Email: "second@example.com", Username: "second_user", Password: "TestPassword123!",
		})
		if err != nil {
			t.Fatal(err)
		}
		return postgresstore.New(h.DB.Postgres), h.UserID, string(result.User.ID)
	})
}

func TestPostgresSearchStore(t *testing.T) {
	storetest.RunSearch(t, func(t *testing.T) (store.Store, string, string) {
		h := testdb.NewPostgres(t)
		result, err := h.Auth.Register(context.Background(), core.RegisterCommand{
			Email: "search-second@example.com", Username: "search_second", Password: "TestPassword123!",
		})
		if err != nil {
			t.Fatal(err)
		}
		return postgresstore.New(h.DB.Postgres), h.UserID, string(result.User.ID)
	})
}
