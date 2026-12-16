package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestHandlerAuthorizationGuards(t *testing.T) {
	ctx := context.Background()
	harness := testdb.NewSQLite(t)
	st := sqlitestore.New(harness.DB.SQLite)
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatal(err)
	}
	registeredGroup, err := st.GetGroupBySlug(ctx, "registered")
	if err != nil {
		t.Fatal(err)
	}
	guestsGroup, err := st.GetGroupBySlug(ctx, "guests")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureUserGroup(ctx, harness.UserID, registeredGroup.ID); err != nil {
		t.Fatal(err)
	}

	visibleCategory, err := st.CreateCategory(ctx, store.Category{
		Title: "General", Slug: "general", IsVisible: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	hiddenCategory, err := st.CreateCategory(ctx, store.Category{
		Title: "Hidden", Slug: "hidden", IsVisible: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	publicForum, err := st.CreateForum(ctx, store.Forum{
		CategoryID: visibleCategory.ID, Title: "Public", Slug: "public",
	})
	if err != nil {
		t.Fatal(err)
	}
	privateForum, err := st.CreateForum(ctx, store.Forum{
		CategoryID: visibleCategory.ID, Title: "Private", Slug: "private",
	})
	if err != nil {
		t.Fatal(err)
	}
	hiddenForum, err := st.CreateForum(ctx, store.Forum{
		CategoryID: hiddenCategory.ID, Title: "Hidden", Slug: "hidden",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureForumPermission(ctx, publicForum.ID, guestsGroup.ID, string(forum.PermissionView)); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureForumPermission(ctx, publicForum.ID, registeredGroup.ID, string(forum.PermissionView)); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureForumPermission(ctx, publicForum.ID, registeredGroup.ID, string(forum.PermissionReply)); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureForumPermission(ctx, privateForum.ID, registeredGroup.ID, string(forum.PermissionView)); err != nil {
		t.Fatal(err)
	}

	publicTopic, err := st.CreateTopic(ctx, store.Topic{
		ForumID: publicForum.ID, AuthorUserID: harness.UserID,
		Title: "Public topic", Slug: "public-topic",
	})
	if err != nil {
		t.Fatal(err)
	}
	privateTopic, err := st.CreateTopic(ctx, store.Topic{
		ForumID: privateForum.ID, AuthorUserID: harness.UserID,
		Title: "Private topic", Slug: "private-topic",
	})
	if err != nil {
		t.Fatal(err)
	}
	publicPost, err := st.CreatePost(ctx, store.Post{
		TopicID: publicTopic.ID, ForumID: publicForum.ID,
		AuthorUserID: harness.UserID, PostNumber: 1,
		BodyMD: "Hello", BodyHTML: "<p>Hello</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	privatePost, err := st.CreatePost(ctx, store.Post{
		TopicID: privateTopic.ID, ForumID: privateForum.ID,
		AuthorUserID: harness.UserID, PostNumber: 1,
		BodyMD: "Secret", BodyHTML: "<p>Secret</p>",
	})
	if err != nil {
		t.Fatal(err)
	}

	h, err := newHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Store:   st,
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	guest := &appauth.Viewer{}
	registered := &appauth.Viewer{User: &core.UserPublic{
		ID: core.ID(harness.UserID), Username: "member", Role: core.RoleUser,
	}}
	admin := &appauth.Viewer{User: &core.UserPublic{
		ID: core.ID(harness.UserID), Username: "admin", Role: core.RoleAdmin,
	}}

	call := func(viewer *appauth.Viewer, fn func(http.ResponseWriter, *http.Request) bool) (*httptest.ResponseRecorder, bool) {
		req := httptest.NewRequest(http.MethodGet, "/f/1", nil)
		req = req.WithContext(appauth.WithViewer(req.Context(), viewer))
		rec := httptest.NewRecorder()
		return rec, fn(rec, req)
	}

	t.Run("category_guard", func(t *testing.T) {
		rec, ok := call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireVisibleCategory(w, r, hiddenCategory.ID)
			return ok
		})
		if ok || rec.Code != http.StatusNotFound {
			t.Fatalf("guest hidden category = ok %t, status %d", ok, rec.Code)
		}
		rec, ok = call(admin, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireVisibleCategory(w, r, hiddenCategory.ID)
			return ok
		})
		if !ok || rec.Body.Len() != 0 {
			t.Fatalf("admin hidden category = ok %t, body %q", ok, rec.Body.String())
		}
	})

	t.Run("forum_guard", func(t *testing.T) {
		rec, ok := call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			f, ok := h.requireVisibleForum(w, r, privateForum.ID)
			return ok && f.ID == privateForum.ID
		})
		if ok || rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "Page not found") {
			t.Fatalf("guest private forum = ok %t, status %d, body %q", ok, rec.Code, rec.Body.String())
		}
		rec, ok = call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			f, ok := h.requireVisibleForum(w, r, hiddenForum.ID)
			return ok && f.ID == hiddenForum.ID
		})
		if ok || rec.Code != http.StatusNotFound {
			t.Fatalf("guest hidden category forum = ok %t, status %d", ok, rec.Code)
		}
		rec, ok = call(registered, func(w http.ResponseWriter, r *http.Request) bool {
			f, ok := h.requireVisibleForum(w, r, privateForum.ID)
			return ok && f.ID == privateForum.ID
		})
		if !ok || rec.Body.Len() != 0 {
			t.Fatalf("registered private forum = ok %t, body %q", ok, rec.Body.String())
		}
		rec, ok = call(admin, func(w http.ResponseWriter, r *http.Request) bool {
			f, ok := h.requireVisibleForum(w, r, hiddenForum.ID)
			return ok && f.ID == hiddenForum.ID
		})
		if !ok || rec.Body.Len() != 0 {
			t.Fatalf("admin hidden forum = ok %t, body %q", ok, rec.Body.String())
		}
	})

	t.Run("topic_and_post_guards", func(t *testing.T) {
		rec, ok := call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireVisibleTopic(w, r, privateTopic.ID)
			return ok
		})
		if ok || rec.Code != http.StatusNotFound {
			t.Fatalf("guest private topic = ok %t, status %d", ok, rec.Code)
		}
		rec, ok = call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireVisiblePost(w, r, privatePost.ID)
			return ok
		})
		if ok || rec.Code != http.StatusNotFound {
			t.Fatalf("guest private post = ok %t, status %d", ok, rec.Code)
		}
		rec, ok = call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			topic, ok := h.requireVisibleTopic(w, r, publicTopic.ID)
			return ok && topic.ID == publicTopic.ID
		})
		if !ok || rec.Body.Len() != 0 {
			t.Fatalf("guest public topic = ok %t, body %q", ok, rec.Body.String())
		}
		rec, ok = call(registered, func(w http.ResponseWriter, r *http.Request) bool {
			post, ok := h.requireVisiblePost(w, r, publicPost.ID)
			return ok && post.ID == publicPost.ID
		})
		if !ok || rec.Body.Len() != 0 {
			t.Fatalf("registered public post = ok %t, body %q", ok, rec.Body.String())
		}
	})

	t.Run("permission_guard", func(t *testing.T) {
		rec, ok := call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireForumPermission(w, r, publicForum.ID, forum.PermissionReply)
			return ok
		})
		if ok || rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Permission denied") {
			t.Fatalf("guest reply public = ok %t, status %d, body %q", ok, rec.Code, rec.Body.String())
		}
		rec, ok = call(guest, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireForumPermission(w, r, privateForum.ID, forum.PermissionView)
			return ok
		})
		if ok || rec.Code != http.StatusNotFound {
			t.Fatalf("guest view private = ok %t, status %d", ok, rec.Code)
		}
		rec, ok = call(registered, func(w http.ResponseWriter, r *http.Request) bool {
			f, ok := h.requireForumPermission(w, r, publicForum.ID, forum.PermissionReply)
			return ok && f.ID == publicForum.ID
		})
		if !ok || rec.Body.Len() != 0 {
			t.Fatalf("registered reply public = ok %t, body %q", ok, rec.Body.String())
		}
		rec, ok = call(registered, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireForumPermission(w, r, publicForum.ID, forum.PermissionModerate)
			return ok
		})
		if ok || rec.Code != http.StatusForbidden {
			t.Fatalf("registered moderate public = ok %t, status %d", ok, rec.Code)
		}
		rec, ok = call(admin, func(w http.ResponseWriter, r *http.Request) bool {
			_, ok := h.requireForumPermission(w, r, privateForum.ID, forum.PermissionModerate)
			return ok
		})
		if !ok || rec.Body.Len() != 0 {
			t.Fatalf("admin moderate private = ok %t, body %q", ok, rec.Body.String())
		}
	})
}

func TestHandlerAuthorizationGuardWithoutStore(t *testing.T) {
	h, err := newHandler(Config{
		BaseURL: "http://127.0.0.1:8080",
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/f/1", nil)
	rec := httptest.NewRecorder()
	if _, ok := h.requireVisibleForum(rec, req, 1); ok {
		t.Fatal("forum guard succeeded without a store")
	}
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "not configured") {
		t.Fatalf("status = %d, body = %q", rec.Code, rec.Body.String())
	}
}
