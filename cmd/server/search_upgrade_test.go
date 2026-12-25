package main

import (
	"context"
	"io/fs"
	"slices"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/db"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/database"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testdb"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func TestForumStartupBackfillsSearch(t *testing.T) {
	for _, backend := range []struct {
		name string
		open func(*testing.T) *testdb.Harness
	}{
		{"SQLite", testdb.NewSQLite},
		{"Postgres", testdb.NewPostgres},
	} {
		t.Run(backend.name, func(t *testing.T) {
			t.Run("schema12", func(t *testing.T) {
				h := backend.open(t)
				rewindForumSchema(t, h.DB, 12)
				testSearchUpgrade(t, h, true)
			})
			t.Run("already_migrated", func(t *testing.T) {
				testSearchUpgrade(t, backend.open(t), false)
			})
		})
	}
}

func testSearchUpgrade(t *testing.T, h *testdb.Harness, autoMigrate bool) {
	t.Helper()
	ctx := context.Background()
	st, err := openStore(h.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatal(err)
	}
	guests, err := st.GetGroupBySlug(ctx, "guests")
	if err != nil {
		t.Fatal(err)
	}
	category, err := st.CreateCategory(ctx, store.Category{Title: "Archive", Slug: "archive", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}

	createLegacyPost := func(title, slug string, public bool) store.Post {
		t.Helper()
		f, err := st.CreateForum(ctx, store.Forum{CategoryID: category.ID, Title: title, Slug: slug})
		if err != nil {
			t.Fatal(err)
		}
		if public {
			if err := st.EnsureForumPermission(ctx, f.ID, guests.ID, "view"); err != nil {
				t.Fatal(err)
			}
		}
		topic, err := st.CreateTopic(ctx, store.Topic{ForumID: f.ID, AuthorUserID: h.UserID, Title: title, Slug: slug})
		if err != nil {
			t.Fatal(err)
		}
		// Bypass search indexing to simulate posts written before schema 13.
		post, err := st.CreatePost(ctx, store.Post{
			TopicID: topic.ID, ForumID: f.ID, AuthorUserID: h.UserID, PostNumber: 1,
			BodyMD: "**pre&#104;istoric**", BodyHTML: "<p><strong>prehistoric</strong></p>",
		})
		if err != nil {
			t.Fatal(err)
		}
		return post
	}
	public := createLegacyPost("Public fossils", "fossils", true)
	private := createLegacyPost("Private discoveries", "discoveries", false)
	deletedAt := time.Now().UTC()
	if _, err := st.CreatePost(ctx, store.Post{
		TopicID: public.TopicID, ForumID: public.ForumID, AuthorUserID: h.UserID, PostNumber: 2,
		BodyMD: "prehistoric", DeletedAt: &deletedAt,
	}); err != nil {
		t.Fatal(err)
	}

	setIndexedBody := func(post store.Post, title, body string) {
		t.Helper()
		if err := st.UpsertPostSearch(ctx, store.PostSearchDocument{
			PostID: post.ID, TopicID: post.TopicID, ForumID: post.ForumID, Title: title, Body: body,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if !autoMigrate {
		// A partially populated index can exist if users posted after migration 13.
		setIndexedBody(private, "Private discoveries", "prehistoric")
	}

	if _, err := prepareForum(ctx, h.DB, autoMigrate); err != nil {
		t.Fatal(err)
	}
	service := forum.NewService(st)
	admin := &auth.Viewer{User: &core.UserPublic{ID: core.ID(h.UserID), Role: core.RoleAdmin}}
	assertSearch := func(viewer *auth.Viewer, query string, want ...int64) {
		t.Helper()
		page, err := service.Search(ctx, viewer, forum.SearchInput{Query: query})
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, result := range page.Results {
			ids = append(ids, result.PostID)
		}
		slices.Sort(ids)
		slices.Sort(want)
		if page.Total != int64(len(want)) || !slices.Equal(ids, want) {
			t.Fatalf("search %q (admin=%t) found %v (total %d), want %v", query, viewer.IsAdmin(), ids, page.Total, want)
		}
	}
	// The search term only appears as a contiguous word after Markdown conversion.
	assertSearch(nil, "prehistoric", public.ID)
	assertSearch(admin, "prehistoric", public.ID, private.ID)
	assertSearch(nil, "fossils", public.ID)

	// A subsequent startup leaves the existing index alone.
	setIndexedBody(public, "Public fossils", "restartmarker")
	if _, err := prepareForum(ctx, h.DB, autoMigrate); err != nil {
		t.Fatal(err)
	}
	assertSearch(nil, "restartmarker", public.ID)
}

func rewindForumSchema(t *testing.T, d *database.DB, version int64) {
	t.Helper()
	ctx := context.Background()
	migrations, err := fs.Sub(db.Migrations, "migrations/"+d.Driver)
	if err != nil {
		t.Fatal(err)
	}
	dialect, sqldb := goose.DialectSQLite3, d.SQLite
	if d.Driver == "postgres" {
		dialect, sqldb = goose.DialectPostgres, stdlib.OpenDBFromPool(d.Postgres)
		defer sqldb.Close()
	}
	provider, err := goose.NewProvider(dialect, sqldb, migrations, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, version); err != nil {
		t.Fatal(err)
	}
}
