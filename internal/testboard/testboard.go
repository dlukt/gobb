// Package testboard builds deterministic seeded board content for tests and
// development helpers. Production startup never imports this package; the
// production seed package remains limited to system groups, permissions, and
// site settings.
package testboard

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

// TestPassword is the password used for all fixture accounts.
const TestPassword = "TestPassword123!"

var defaultBaseTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// User is a registered fixture account.
type User struct {
	ID       string
	Username string
	Email    string
	Role     core.Role
}

// Viewer returns a request viewer for the fixture user.
func (u User) Viewer() *appauth.Viewer {
	return &appauth.Viewer{User: &core.UserPublic{
		ID:         core.ID(u.ID),
		Email:      u.Email,
		Username:   u.Username,
		Role:       u.Role,
		IsVerified: true,
	}}
}

// Fixture contains the deterministic board content created by New.
type Fixture struct {
	Harness    *testdb.Harness
	Store      store.Store
	BaseTime   time.Time
	Groups     map[string]store.Group
	Users      map[string]User
	Viewers    map[string]*appauth.Viewer
	Categories map[string]store.Category
	Forums     map[string]store.Forum
	Topics     map[string]store.Topic
	Posts      map[string]store.Post
}

type postSpec struct {
	author    string
	bodyMD    string
	bodyHTML  string
	createdAt time.Time
	updatedAt time.Time
}

type topicSpec struct {
	key        string
	forumKey   string
	title      string
	slug       string
	author     string
	pinned     bool
	views      int64
	createdAt  time.Time
	lastPostAt time.Time
	lastPoster string
	posts      []postSpec
}

type forumStat struct {
	topics     int64
	posts      int64
	lastTopic  *int64
	lastPost   *int64
	lastPostAt *time.Time
	lastPoster *string
}

// New applies system seeds and populates the standard fixture board in h,
// failing the test on any setup error. It expects a fresh harness database.
func New(t *testing.T, h *testdb.Harness) *Fixture {
	t.Helper()
	ctx := context.Background()
	var st store.Store
	switch h.Config.DatabaseDriver {
	case "sqlite":
		st = sqlitestore.New(h.DB.SQLite)
	case "postgres":
		st = postgresstore.New(h.DB.Postgres)
	default:
		t.Fatalf("testboard: unexpected driver %q", h.Config.DatabaseDriver)
	}
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("testboard: seed.Apply: %v", err)
	}
	if err := st.SetSetting(ctx, "pagination.topics_per_page", "2"); err != nil {
		t.Fatalf("testboard: set pagination.topics_per_page: %v", err)
	}

	fx := &Fixture{
		Harness:    h,
		Store:      st,
		BaseTime:   defaultBaseTime,
		Groups:     make(map[string]store.Group),
		Users:      make(map[string]User),
		Viewers:    make(map[string]*appauth.Viewer),
		Categories: make(map[string]store.Category),
		Forums:     make(map[string]store.Forum),
		Topics:     make(map[string]store.Topic),
		Posts:      make(map[string]store.Post),
	}
	for _, slug := range []string{"guests", "registered", "moderators", "administrators"} {
		group, err := st.GetGroupBySlug(ctx, slug)
		if err != nil {
			t.Fatalf("testboard: get group %q: %v", slug, err)
		}
		fx.Groups[slug] = group
	}

	registerUser := func(username string, role core.Role, groupSlugs ...string) User {
		t.Helper()
		result, err := h.Auth.Register(ctx, core.RegisterCommand{
			Email:    username + "@example.com",
			Username: username,
			Password: TestPassword,
		})
		if err != nil {
			t.Fatalf("testboard: register %q: %v", username, err)
		}
		public := result.User
		if role != core.RoleUser {
			updated, err := h.Auth.UpdateRole(ctx, public.ID, role)
			if err != nil {
				t.Fatalf("testboard: update role for %q: %v", username, err)
			}
			public = updated
		}
		user := User{
			ID:       string(public.ID),
			Username: public.Username,
			Email:    public.Email,
			Role:     public.Role,
		}
		for _, slug := range groupSlugs {
			group, ok := fx.Groups[slug]
			if !ok {
				t.Fatalf("testboard: unknown group %q", slug)
			}
			if err := st.EnsureUserGroup(ctx, user.ID, group.ID); err != nil {
				t.Fatalf("testboard: add %q to group %q: %v", username, slug, err)
			}
		}
		markFixtureUserVerified(t, h, user.ID)
		fx.Users[username] = user
		fx.Viewers[username] = user.Viewer()
		return user
	}
	registerUser("alice", core.RoleUser, "registered")
	registerUser("bob", core.RoleUser, "registered")
	registerUser("admin", core.RoleAdmin, "administrators")
	fx.Viewers["guest"] = &appauth.Viewer{}

	mustUser := func(key string) User {
		t.Helper()
		user, ok := fx.Users[key]
		if !ok {
			t.Fatalf("testboard: unknown user %q", key)
		}
		return user
	}

	createCategory := func(key string, category store.Category) {
		t.Helper()
		created, err := st.CreateCategory(ctx, category)
		if err != nil {
			t.Fatalf("testboard: create category %q: %v", key, err)
		}
		fx.Categories[key] = created
	}
	createCategory("general", store.Category{
		Title: "General", Slug: "general", Description: "General discussion", IsVisible: true, Position: 0,
	})
	createCategory("hidden", store.Category{
		Title: "Staff area", Slug: "staff-area", Description: "Hidden category", IsVisible: false, Position: 1,
	})
	createCategory("empty", store.Category{
		Title: "Empty category", Slug: "empty-category", Description: "No forums here", IsVisible: true, Position: 2,
	})

	createForum := func(key string, board store.Forum) {
		t.Helper()
		created, err := st.CreateForum(ctx, board)
		if err != nil {
			t.Fatalf("testboard: create forum %q: %v", key, err)
		}
		fx.Forums[key] = created
	}
	createForum("announcements", store.Forum{
		CategoryID: fx.Categories["general"].ID, Title: "Announcements", Slug: "announcements",
		Description: "News and updates", Position: 0,
	})
	createForum("general", store.Forum{
		CategoryID: fx.Categories["general"].ID, Title: "General discussion", Slug: "general-discussion",
		Description: "Talk about anything", Position: 1,
	})
	createForum("private", store.Forum{
		CategoryID: fx.Categories["general"].ID, Title: "Private lounge", Slug: "private-lounge",
		Description: "Members only", Position: 2,
	})
	createForum("empty", store.Forum{
		CategoryID: fx.Categories["general"].ID, Title: "Empty forum", Slug: "empty-forum",
		Description: "Nothing here yet", Position: 3,
	})
	createForum("hidden", store.Forum{
		CategoryID: fx.Categories["hidden"].ID, Title: "Secret forum", Slug: "secret-forum",
		Description: "Hidden from guests", Position: 0,
	})

	allow := func(forumKey, groupSlug string, permissions ...forum.Permission) {
		t.Helper()
		group, ok := fx.Groups[groupSlug]
		if !ok {
			t.Fatalf("testboard: unknown group %q", groupSlug)
		}
		for _, permission := range permissions {
			if err := st.EnsureForumPermission(ctx, fx.Forums[forumKey].ID, group.ID, string(permission)); err != nil {
				t.Fatalf("testboard: grant %s on %s to %s: %v", permission, forumKey, groupSlug, err)
			}
		}
	}
	allow("announcements", "guests", forum.PermissionView)
	allow("announcements", "registered", forum.PermissionView)
	allow("general", "guests", forum.PermissionView)
	allow("general", "registered",
		forum.PermissionView, forum.PermissionPostTopic, forum.PermissionReply, forum.PermissionAttach)
	allow("private", "registered", forum.PermissionView)
	allow("empty", "guests", forum.PermissionView)
	allow("empty", "registered", forum.PermissionView)
	allow("hidden", "guests", forum.PermissionView)
	allow("hidden", "registered", forum.PermissionView)

	base := fx.BaseTime
	body := func(text string) (string, string) {
		return text, "<p>" + text + "</p>"
	}
	post := func(authorKey, text string, createdAt, updatedAt time.Time) postSpec {
		md, html := body(text)
		return postSpec{
			author: authorKey, bodyMD: md, bodyHTML: html,
			createdAt: createdAt, updatedAt: updatedAt,
		}
	}

	topics := []topicSpec{
		{
			key: "pinned", forumKey: "general", title: "Pinned rules", slug: "pinned-rules",
			author: "alice", pinned: true, views: 2,
			createdAt: base, lastPostAt: base.Add(time.Hour), lastPoster: "alice",
			posts: []postSpec{post("alice", "Body for Pinned rules", base, base.Add(time.Hour))},
		},
		{
			key: "recent", forumKey: "general", title: "Recent discussion", slug: "recent-discussion",
			author: "alice", views: 10,
			createdAt: base.Add(10 * time.Minute), lastPostAt: base.Add(3 * time.Hour), lastPoster: "bob",
			posts: []postSpec{
				post("alice", "Body for Recent discussion", base.Add(10*time.Minute), base.Add(3*time.Hour)),
				post("bob", "Reply", base.Add(2*time.Hour), base.Add(3*time.Hour)),
			},
		},
		{
			key: "middle", forumKey: "general", title: "Middle topic", slug: "middle-topic",
			author: "bob", views: 1,
			createdAt: base.Add(20 * time.Minute), lastPostAt: base.Add(2 * time.Hour), lastPoster: "bob",
			posts: []postSpec{post("bob", "Body for Middle topic", base.Add(20*time.Minute), base.Add(2*time.Hour))},
		},
		{
			key: "old", forumKey: "general", title: "Old topic", slug: "old-topic",
			author:    "alice",
			createdAt: base, lastPostAt: base.Add(10 * time.Minute), lastPoster: "alice",
			posts: []postSpec{post("alice", "Body for Old topic", base, base.Add(10*time.Minute))},
		},
		{
			key: "private", forumKey: "private", title: "Private topic", slug: "private-topic",
			author: "alice", views: 1,
			createdAt: base, lastPostAt: base.Add(30 * time.Minute), lastPoster: "alice",
			posts: []postSpec{post("alice", "Body for Private topic", base, base.Add(30*time.Minute))},
		},
		{
			key: "hidden", forumKey: "hidden", title: "Hidden topic", slug: "hidden-topic",
			author: "alice", views: 1,
			createdAt: base, lastPostAt: base.Add(30 * time.Minute), lastPoster: "alice",
			posts: []postSpec{post("alice", "Body for Hidden topic", base, base.Add(30*time.Minute))},
		},
	}

	stats := make(map[string]*forumStat, len(fx.Forums))
	for key := range fx.Forums {
		stats[key] = &forumStat{}
	}
	statFor := func(forumKey string) *forumStat {
		stat, ok := stats[forumKey]
		if !ok {
			t.Fatalf("testboard: unknown forum %q", forumKey)
		}
		return stat
	}
	createTopic := func(spec topicSpec) {
		t.Helper()
		if len(spec.posts) == 0 {
			t.Fatalf("testboard: topic %q has no posts", spec.key)
		}
		forumID := fx.Forums[spec.forumKey].ID
		author := mustUser(spec.author)
		lastPoster := mustUser(spec.lastPoster)
		lastPostAt := spec.lastPostAt
		topicInput := store.Topic{
			ForumID:          forumID,
			AuthorUserID:     author.ID,
			Title:            spec.title,
			Slug:             spec.slug,
			IsPinned:         spec.pinned,
			ReplyCount:       int64(len(spec.posts) - 1),
			ViewCount:        spec.views,
			NextPostNumber:   int64(len(spec.posts) + 1),
			LastPostAt:       &lastPostAt,
			LastPosterUserID: &lastPoster.ID,
			CreatedAt:        spec.createdAt,
			UpdatedAt:        spec.lastPostAt,
		}
		if spec.pinned {
			pinnedAt := spec.createdAt
			topicInput.PinnedAt = &pinnedAt
		}
		topic, err := st.CreateTopic(ctx, topicInput)
		if err != nil {
			t.Fatalf("testboard: create topic %q: %v", spec.key, err)
		}
		var lastPost store.Post
		for i, ps := range spec.posts {
			postAuthor := mustUser(ps.author)
			created, err := st.CreatePost(ctx, store.Post{
				TopicID:      topic.ID,
				ForumID:      forumID,
				AuthorUserID: postAuthor.ID,
				PostNumber:   int64(i + 1),
				BodyMD:       ps.bodyMD,
				BodyHTML:     ps.bodyHTML,
				CreatedAt:    ps.createdAt,
				UpdatedAt:    ps.updatedAt,
			})
			if err != nil {
				t.Fatalf("testboard: create post %q #%d: %v", spec.key, i+1, err)
			}
			lastPost = created
			fx.Posts[fmt.Sprintf("%s-%d", spec.key, i+1)] = created
		}
		setTopicLastPost(t, h, topic.ID, lastPost.ID)
		updated, err := st.GetTopicByID(ctx, topic.ID)
		if err != nil {
			t.Fatalf("testboard: reload topic %q: %v", spec.key, err)
		}
		fx.Topics[spec.key] = updated

		stat := statFor(spec.forumKey)
		stat.topics++
		stat.posts += int64(len(spec.posts))
		if stat.lastPostAt == nil || !spec.lastPostAt.Before(*stat.lastPostAt) {
			topicID := updated.ID
			postID := lastPost.ID
			postAt := spec.lastPostAt
			posterID := lastPoster.ID
			stat.lastTopic = &topicID
			stat.lastPost = &postID
			stat.lastPostAt = &postAt
			stat.lastPoster = &posterID
		}
	}
	for _, spec := range topics {
		createTopic(spec)
	}
	for key, board := range fx.Forums {
		stat := stats[key]
		setForumStats(t, h, board.ID, stat)
		updated, err := st.GetForumByID(ctx, board.ID)
		if err != nil {
			t.Fatalf("testboard: reload forum %q: %v", key, err)
		}
		fx.Forums[key] = updated
	}
	if _, err := forum.NewService(st).RebuildSearchIndex(ctx); err != nil {
		t.Fatalf("testboard: rebuild search index: %v", err)
	}
	return fx
}

func markFixtureUserVerified(t *testing.T, h *testdb.Harness, userID string) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch h.Config.DatabaseDriver {
	case "sqlite":
		_, err = h.DB.SQLite.ExecContext(ctx, `UPDATE users SET is_verified = 1 WHERE id = ?`, userID)
	case "postgres":
		_, err = h.DB.Postgres.Exec(ctx, `UPDATE users SET is_verified = TRUE WHERE id = $1::uuid`, userID)
	default:
		t.Fatalf("testboard: unexpected driver %q", h.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("testboard: mark user %s verified: %v", userID, err)
	}
}

func setTopicLastPost(t *testing.T, h *testdb.Harness, topicID, postID int64) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch h.Config.DatabaseDriver {
	case "sqlite":
		_, err = h.DB.SQLite.ExecContext(ctx, `UPDATE topics SET last_post_id = ? WHERE id = ?`, postID, topicID)
	case "postgres":
		_, err = h.DB.Postgres.Exec(ctx, `UPDATE topics SET last_post_id = $1 WHERE id = $2`, postID, topicID)
	default:
		t.Fatalf("testboard: unexpected driver %q", h.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("testboard: set last post for topic %d: %v", topicID, err)
	}
}

func setForumStats(t *testing.T, h *testdb.Harness, forumID int64, stat *forumStat) {
	t.Helper()
	ctx := context.Background()
	var err error
	switch h.Config.DatabaseDriver {
	case "sqlite":
		_, err = h.DB.SQLite.ExecContext(ctx, `
			UPDATE forums
			SET topic_count = ?, post_count = ?, last_topic_id = ?, last_post_id = ?,
			    last_post_at = ?, last_poster_user_id = ?
			WHERE id = ?`,
			stat.topics, stat.posts, anyValue(stat.lastTopic), anyValue(stat.lastPost),
			anyValue(stat.lastPostAt), anyValue(stat.lastPoster), forumID,
		)
	case "postgres":
		_, err = h.DB.Postgres.Exec(ctx, `
			UPDATE forums
			SET topic_count = $1, post_count = $2, last_topic_id = $3, last_post_id = $4,
			    last_post_at = $5, last_poster_user_id = $6::text::uuid
			WHERE id = $7`,
			stat.topics, stat.posts, anyValue(stat.lastTopic), anyValue(stat.lastPost),
			anyValue(stat.lastPostAt), anyValue(stat.lastPoster), forumID,
		)
	default:
		t.Fatalf("testboard: unexpected driver %q", h.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("testboard: set stats for forum %d: %v", forumID, err)
	}
}

func anyValue[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}
