package seed_test

import (
	"context"
	"testing"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestStarterBoard(t *testing.T) {
	for _, backend := range []struct {
		name string
		open func(*testing.T) store.Store
	}{
		{"SQLite", func(t *testing.T) store.Store { return sqlitestore.New(testdb.NewSQLite(t).DB.SQLite) }},
		{"Postgres", func(t *testing.T) store.Store { return postgresstore.New(testdb.NewPostgres(t).DB.Postgres) }},
	} {
		t.Run(backend.name, func(t *testing.T) {
			ctx := context.Background()
			t.Run("first startup and restart", func(t *testing.T) {
				st := backend.open(t)
				if err := seed.ApplyInstallation(ctx, st); err != nil {
					t.Fatal(err)
				}
				groups, err := forum.NewService(st).ListCategoryGroups(ctx, nil)
				if err != nil || len(groups) != 1 || len(groups[0].Forums) != 1 {
					t.Fatalf("public starter board = %+v, %v; want one category and one forum", groups, err)
				}
				listing := groups[0].Forums[0]
				if listing.Forum.TopicCount != 1 || listing.Forum.PostCount != 1 || listing.LastPost == nil || listing.LastPost.PostID == nil {
					t.Fatalf("starter forum counters or activity missing: %+v", listing)
				}
				topic, err := st.GetTopicByID(ctx, listing.LastPost.TopicID)
				if err != nil || !topic.IsPinned || topic.LastPostID == nil || *topic.LastPostID != *listing.LastPost.PostID || topic.NextPostNumber != 2 {
					t.Fatalf("welcome topic = %+v, %v", topic, err)
				}
				author, err := st.GetUserAccountByID(ctx, topic.AuthorUserID)
				if err != nil || author.Email != "" || author.Role != "user" || author.IsVerified {
					t.Fatalf("starter author = %+v, %v", author, err)
				}
				category := groups[0].Category
				category.Title = "Our community"
				if _, err := st.UpdateCategory(ctx, category); err != nil {
					t.Fatal(err)
				}
				if err := seed.ApplyInstallation(ctx, st); err != nil {
					t.Fatal(err)
				}
				categories, err := st.ListCategories(ctx)
				if err != nil || len(categories) != 1 || categories[0].Title != category.Title {
					t.Fatalf("categories after restart = %+v, %v", categories, err)
				}
			})
			t.Run("previously initialized empty board", func(t *testing.T) {
				st := backend.open(t)
				if err := seed.Apply(ctx, st); err != nil {
					t.Fatal(err)
				}
				if err := seed.ApplyInstallation(ctx, st); err != nil {
					t.Fatal(err)
				}
				categories, err := st.ListCategories(ctx)
				if err != nil || len(categories) != 0 {
					t.Fatalf("existing empty board categories = %+v, %v", categories, err)
				}
			})
		})
	}
}
