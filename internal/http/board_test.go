package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

type boardFixture struct {
	t          *testing.T
	harness    *testdb.Harness
	store      store.Store
	handler    http.Handler
	aliceID    string
	bobID      string
	adminID    string
	categories map[string]store.Category
	forums     map[string]store.Forum
	topics     map[string]store.Topic
	posts      map[string]store.Post
	base       time.Time
}

const testBaseURL = "http://127.0.0.1:8080"

func newBoardFixture(t *testing.T) *boardFixture {
	t.Helper()
	harness := testdb.NewSQLite(t)
	fixture := testboard.New(t, harness)
	handler, err := NewHandler(Config{
		BaseURL: testBaseURL,
		Store:   fixture.Store,
		Logger:  discardTestLogger(),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return &boardFixture{
		t:          t,
		harness:    harness,
		store:      fixture.Store,
		handler:    handler,
		aliceID:    fixture.Users["alice"].ID,
		bobID:      fixture.Users["bob"].ID,
		adminID:    fixture.Users["admin"].ID,
		categories: fixture.Categories,
		forums:     fixture.Forums,
		topics:     fixture.Topics,
		posts:      fixture.Posts,
		base:       fixture.BaseTime,
	}
}

func (fx *boardFixture) viewerFor(userID, username string, role core.Role) *appauth.Viewer {
	if userID == "" {
		return &appauth.Viewer{}
	}
	return &appauth.Viewer{User: &core.UserPublic{
		ID:       core.ID(userID),
		Username: username,
		Role:     role,
	}}
}

func (fx *boardFixture) registeredViewer() *appauth.Viewer {
	return fx.viewerFor(fx.aliceID, "alice", core.RoleUser)
}

func (fx *boardFixture) adminViewer() *appauth.Viewer {
	return fx.viewerFor(fx.aliceID, "admin", core.RoleAdmin)
}

func (fx *boardFixture) get(viewer *appauth.Viewer, path string) *httptest.ResponseRecorder {
	fx.t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if viewer != nil {
		req = req.WithContext(appauth.WithViewer(req.Context(), viewer))
	}
	rec := httptest.NewRecorder()
	fx.handler.ServeHTTP(rec, req)
	return rec
}

func mustContainAll(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("HTML missing %q\n%s", want, body)
		}
	}
}

func mustContainNone(t *testing.T, body string, unwanted ...string) {
	t.Helper()
	for _, value := range unwanted {
		if strings.Contains(body, value) {
			t.Errorf("HTML unexpectedly contains %q", value)
		}
	}
}

func TestBoardIndexVisibilityAndSummary(t *testing.T) {
	fx := newBoardFixture(t)
	generalCategoryHref := categoryHref(fx.categories["general"])
	generalForumHref := forumHref(fx.forums["general"])
	recentTopicHref := topicHref(fx.topics["recent"])

	guest := fx.get(nil, "/")
	if guest.Code != http.StatusOK {
		t.Fatalf("guest board index status = %d, body = %s", guest.Code, guest.Body.String())
	}
	guestBody := guest.Body.String()
	mustContainAll(t, guestBody,
		"<title>gobb</title>",
		"<h1>gobb</h1>",
		`aria-label="Breadcrumb"`,
		"General discussion",
		`href="`+generalCategoryHref+`"`,
		`href="`+generalForumHref+`"`,
		"4 topics",
		"5 posts",
		"Recent discussion",
		`href="`+recentTopicHref+`"`,
		"bob",
		`href="/u/`+fx.bobID+`-bob"`,
		"2026-01-02 06:04",
		`datetime="2026-01-02T06:04:05Z"`,
		`href="/p/`+strconv.FormatInt(fx.posts["recent-2"].ID, 10)+`"`,
		`action="/search"`,
		`<dt>Forums</dt><dd>3</dd>`,
		`<dt>Topics</dt><dd>4</dd>`,
		`<dt>Posts</dt><dd>5</dd>`,
		"No posts yet",
	)
	mustContainNone(t, guestBody,
		"Staff area",
		"secret-forum",
		"Secret forum",
		"Hidden topic",
		"Private lounge",
		"private-lounge",
		"Empty category",
		"empty-category",
	)

	registered := fx.get(fx.registeredViewer(), "/")
	if registered.Code != http.StatusOK {
		t.Fatalf("registered board index status = %d", registered.Code)
	}
	mustContainAll(t, registered.Body.String(),
		"Private lounge",
		`href="`+forumHref(fx.forums["private"])+`"`,
		"Private topic",
		`<dt>Forums</dt><dd>4</dd>`,
		`<dt>Topics</dt><dd>5</dd>`,
		`<dt>Posts</dt><dd>6</dd>`,
	)
	mustContainNone(t, registered.Body.String(),
		"Staff area",
		"Secret forum",
		"Hidden topic",
	)

	admin := fx.get(fx.adminViewer(), "/")
	if admin.Code != http.StatusOK {
		t.Fatalf("admin board index status = %d", admin.Code)
	}
	mustContainAll(t, admin.Body.String(),
		"Staff area",
		`href="`+categoryHref(fx.categories["hidden"])+`"`,
		"Secret forum",
		`href="`+forumHref(fx.forums["hidden"])+`"`,
		"Hidden topic",
		"Private lounge",
	)
}

func TestCategoryPageVisibilityAndEmptyState(t *testing.T) {
	fx := newBoardFixture(t)
	generalHref := categoryHref(fx.categories["general"])
	guest := fx.get(nil, generalHref)
	if guest.Code != http.StatusOK {
		t.Fatalf("guest category status = %d, body = %s", guest.Code, guest.Body.String())
	}
	body := guest.Body.String()
	mustContainAll(t, body,
		"<h1>General</h1>",
		"General discussion",
		`href="`+forumHref(fx.forums["announcements"])+`"`,
		`href="`+forumHref(fx.forums["general"])+`"`,
		`href="`+forumHref(fx.forums["empty"])+`"`,
		`<link rel="canonical" href="`+testBaseURL+generalHref+`">`,
		`aria-label="Breadcrumb"`,
		`href="/"`,
		`aria-current="page"`,
	)
	mustContainNone(t, body, "Private lounge", "Secret forum", "Hidden topic")

	registered := fx.get(fx.registeredViewer(), generalHref)
	if registered.Code != http.StatusOK {
		t.Fatalf("registered category status = %d", registered.Code)
	}
	mustContainAll(t, registered.Body.String(), "Private lounge", `href="`+forumHref(fx.forums["private"])+`"`)

	hiddenHref := categoryHref(fx.categories["hidden"])
	hiddenGuest := fx.get(nil, hiddenHref)
	if hiddenGuest.Code != http.StatusNotFound {
		t.Fatalf("guest hidden category status = %d, want 404", hiddenGuest.Code)
	}
	hiddenAdmin := fx.get(fx.adminViewer(), hiddenHref)
	if hiddenAdmin.Code != http.StatusOK {
		t.Fatalf("admin hidden category status = %d, want 200", hiddenAdmin.Code)
	}
	mustContainAll(t, hiddenAdmin.Body.String(), "Staff area", "Secret forum")

	emptyHref := categoryHref(fx.categories["empty"])
	empty := fx.get(nil, emptyHref)
	if empty.Code != http.StatusOK {
		t.Fatalf("guest empty category status = %d", empty.Code)
	}
	mustContainAll(t, empty.Body.String(), "Empty category", "No forums in this category yet")

	for _, path := range []string{"/c/999999-missing", "/c/0-zero", "/c/not-a-number"} {
		rec := fx.get(nil, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", path, rec.Code)
		}
	}
}

func TestCanonicalSlugRedirects(t *testing.T) {
	fx := newBoardFixture(t)
	generalCategory := fx.categories["general"]
	generalForum := fx.forums["general"]
	privateForum := fx.forums["private"]
	hiddenCategory := fx.categories["hidden"]
	recentTopic := fx.topics["recent"]
	privateTopic := fx.topics["private"]

	cases := []struct {
		name     string
		viewer   *appauth.Viewer
		path     string
		status   int
		location string
	}{
		{"category_missing_slug", nil, "/c/" + strconv.FormatInt(generalCategory.ID, 10), http.StatusMovedPermanently, categoryHref(generalCategory)},
		{"category_wrong_slug", nil, "/c/" + strconv.FormatInt(generalCategory.ID, 10) + "-wrong?x=1", http.StatusMovedPermanently, categoryHref(generalCategory) + "?x=1"},
		{"forum_missing_slug", nil, "/f/" + strconv.FormatInt(generalForum.ID, 10) + "?page=2", http.StatusMovedPermanently, forumHref(generalForum) + "?page=2"},
		{"forum_wrong_slug", nil, "/f/" + strconv.FormatInt(generalForum.ID, 10) + "-wrong?page=2", http.StatusMovedPermanently, forumHref(generalForum) + "?page=2"},
		{"topic_missing_slug", nil, "/t/" + strconv.FormatInt(recentTopic.ID, 10), http.StatusMovedPermanently, topicHref(recentTopic)},
		{"topic_wrong_slug", nil, "/t/" + strconv.FormatInt(recentTopic.ID, 10) + "-wrong?page=2", http.StatusMovedPermanently, topicHref(recentTopic) + "?page=2"},
		{"hidden_topic_guest", nil, "/t/" + strconv.FormatInt(privateTopic.ID, 10) + "-wrong", http.StatusNotFound, ""},
		{"hidden_topic_admin", fx.adminViewer(), "/t/" + strconv.FormatInt(privateTopic.ID, 10) + "-wrong", http.StatusMovedPermanently, topicHref(privateTopic)},
		{"hidden_forum_guest", nil, "/f/" + strconv.FormatInt(privateForum.ID, 10) + "-wrong", http.StatusNotFound, ""},
		{"hidden_forum_admin", fx.adminViewer(), "/f/" + strconv.FormatInt(privateForum.ID, 10) + "-wrong", http.StatusMovedPermanently, forumHref(privateForum)},
		{"hidden_category_guest", nil, "/c/" + strconv.FormatInt(hiddenCategory.ID, 10) + "-wrong", http.StatusNotFound, ""},
		{"canonical_category", nil, categoryHref(generalCategory), http.StatusOK, ""},
		{"canonical_forum", nil, forumHref(generalForum), http.StatusOK, ""},
		{"canonical_topic", nil, topicHref(recentTopic), http.StatusOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := fx.get(tc.viewer, tc.path)
			if rec.Code != tc.status {
				t.Fatalf("GET %s status = %d, want %d; body=%s", tc.path, rec.Code, tc.status, rec.Body.String())
			}
			if tc.location != "" {
				if got := rec.Header().Get("Location"); got != tc.location {
					t.Fatalf("GET %s Location = %q, want %q", tc.path, got, tc.location)
				}
			}
		})
	}
}

func TestForumTopicListOrderingAndPagination(t *testing.T) {
	fx := newBoardFixture(t)
	generalForum := fx.forums["general"]
	generalHref := forumHref(generalForum)
	pinned := fx.topics["pinned"]
	recent := fx.topics["recent"]
	middle := fx.topics["middle"]
	old := fx.topics["old"]

	page1 := fx.get(nil, generalHref)
	if page1.Code != http.StatusOK {
		t.Fatalf("guest forum status = %d, body = %s", page1.Code, page1.Body.String())
	}
	body := page1.Body.String()
	mustContainAll(t, body,
		"<h1>General discussion</h1>",
		"Talk about anything",
		`aria-label="Breadcrumb"`,
		`href="`+categoryHref(fx.categories["general"])+`"`,
		`<th scope="col" class="px-4 py-2.5 font-medium">Topic</th>`,
		`>Author</th>`,
		`>Replies</th>`,
		`>Views</th>`,
		`>Last post</th>`,
		"Pinned rules",
		"Recent discussion",
		"Pinned",
		`href="`+topicHref(pinned)+`"`,
		`href="`+topicHref(recent)+`"`,
		`href="/u/`+fx.aliceID+`-alice"`,
		`href="/u/`+fx.bobID+`-bob"`,
		"2026-01-02 06:04",
		"Page 1 of 2",
		`rel="next"`,
		`href="`+generalHref+`?page=2"`,
		`<link rel="canonical" href="`+testBaseURL+generalHref+`">`,
	)
	mustContainNone(t, body, "Middle topic", "Old topic")
	if strings.Index(body, "Pinned rules") > strings.Index(body, "Recent discussion") {
		t.Fatal("pinned topic did not render before recent topic")
	}

	page2 := fx.get(nil, generalHref+"?page=2")
	if page2.Code != http.StatusOK {
		t.Fatalf("page 2 status = %d, body = %s", page2.Code, page2.Body.String())
	}
	body2 := page2.Body.String()
	mustContainAll(t, body2,
		"Middle topic",
		"Old topic",
		`href="`+topicHref(middle)+`"`,
		`href="`+topicHref(old)+`"`,
		"Page 2 of 2",
		`rel="prev"`,
		`href="`+generalHref+`"`,
		`<link rel="canonical" href="`+testBaseURL+generalHref+`?page=2">`,
	)
	mustContainNone(t, body2, "Pinned rules", "Recent discussion")

	for _, path := range []string{generalHref + "?page=3", generalHref + "?page=999"} {
		rec := fx.get(nil, path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", path, rec.Code)
		}
	}
	for _, query := range []string{"?page=0", "?page=-2", "?page=abc", "?page="} {
		rec := fx.get(nil, generalHref+query)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", generalHref+query, rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Pinned rules", "Page 1 of 2")
	}

	emptyHref := forumHref(fx.forums["empty"])
	empty := fx.get(nil, emptyHref)
	if empty.Code != http.StatusOK {
		t.Fatalf("empty forum status = %d", empty.Code)
	}
	mustContainAll(t, empty.Body.String(), "Empty forum", "No topics yet", "This forum has no topics yet.")
	mustContainNone(t, empty.Body.String(), "<table", "Page 1 of")

	privateHref := forumHref(fx.forums["private"])
	if rec := fx.get(nil, privateHref); rec.Code != http.StatusNotFound {
		t.Fatalf("guest private forum status = %d, want 404", rec.Code)
	}
	if rec := fx.get(fx.registeredViewer(), privateHref); rec.Code != http.StatusOK {
		t.Fatalf("registered private forum status = %d, want 200", rec.Code)
	} else {
		mustContainAll(t, rec.Body.String(), "Private topic")
	}
	hiddenHref := forumHref(fx.forums["hidden"])
	if rec := fx.get(fx.adminViewer(), hiddenHref); rec.Code != http.StatusOK {
		t.Fatalf("admin hidden forum status = %d, want 200", rec.Code)
	} else {
		mustContainAll(t, rec.Body.String(), "Hidden topic")
	}
}

func TestBoardPagesEscapeUserContent(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	category, err := fx.store.CreateCategory(ctx, store.Category{
		Title:     `<script>alert(1)</script>`,
		Slug:      "xss-category",
		IsVisible: true,
		Position:  9,
	})
	if err != nil {
		t.Fatal(err)
	}
	board, err := fx.store.CreateForum(ctx, store.Forum{
		CategoryID:  category.ID,
		Title:       `<img src=x onerror=alert(2)>`,
		Slug:        "xss-forum",
		Description: `<b>description</b>`,
	})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := fx.store.CreateTopic(ctx, store.Topic{
		ForumID:          board.ID,
		AuthorUserID:     fx.aliceID,
		Title:            `<script>alert(3)</script>`,
		Slug:             "xss-topic",
		LastPostAt:       &fx.base,
		LastPosterUserID: &fx.aliceID,
		CreatedAt:        fx.base,
		UpdatedAt:        fx.base,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.store.CreatePost(ctx, store.Post{
		TopicID: topic.ID, ForumID: board.ID, AuthorUserID: fx.aliceID,
		PostNumber: 1, BodyMD: "body", BodyHTML: "<p>body</p>",
	}); err != nil {
		t.Fatal(err)
	}
	lastAt := fx.base
	_, err = fx.harness.DB.SQLite.ExecContext(ctx, `
		UPDATE forums SET topic_count = 1, post_count = 1, last_topic_id = ?, last_post_id = ?, last_post_at = ?, last_poster_user_id = ?
		WHERE id = ?`, topic.ID, nil, lastAt, fx.aliceID, board.ID)
	if err != nil {
		t.Fatal(err)
	}
	admin := fx.adminViewer()
	home := fx.get(admin, "/")
	if home.Code != http.StatusOK {
		t.Fatalf("home status = %d", home.Code)
	}
	homeBody := home.Body.String()
	mustContainAll(t, homeBody, "&lt;script&gt;alert(1)&lt;/script&gt;", "&lt;img src=x onerror=alert(2)&gt;", "&lt;b&gt;description&lt;/b&gt;")
	mustContainNone(t, homeBody, "<script>alert(1)</script>", "<img src=x onerror=alert(2)>", "<b>description</b>")
	forumPage := fx.get(admin, forumHref(board))
	if forumPage.Code != http.StatusOK {
		t.Fatalf("forum status = %d", forumPage.Code)
	}
	mustContainAll(t, forumPage.Body.String(), "&lt;script&gt;alert(3)&lt;/script&gt;")
	mustContainNone(t, forumPage.Body.String(), "<script>alert(3)</script>")
}
