package testboard_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestFixtureSQLite(t *testing.T) {
	testFixture(t, testdb.NewSQLite(t))
}

func TestFixturePostgres(t *testing.T) {
	testFixture(t, testdb.NewPostgres(t))
}

func testFixture(t *testing.T, h *testdb.Harness) {
	t.Helper()
	fx := testboard.New(t, h)
	ctx := context.Background()

	if len(fx.Users) != 3 || len(fx.Categories) != 3 || len(fx.Forums) != 5 || len(fx.Topics) != 6 || len(fx.Posts) != 7 {
		t.Fatalf("unexpected fixture sizes: users=%d categories=%d forums=%d topics=%d posts=%d",
			len(fx.Users), len(fx.Categories), len(fx.Forums), len(fx.Topics), len(fx.Posts))
	}
	for _, key := range []string{"alice", "bob", "admin"} {
		if fx.Users[key].ID == "" || fx.Viewers[key] == nil {
			t.Fatalf("user %q was not populated", key)
		}
	}
	if fx.Viewers["guest"] == nil || fx.Viewers["guest"].IsAuthenticated() {
		t.Fatal("guest viewer should be anonymous")
	}
	if !fx.Viewers["admin"].IsAdmin() || fx.Viewers["alice"].IsAdmin() {
		t.Fatal("fixture admin role was not applied")
	}

	if got, err := fx.Store.GetSetting(ctx, "pagination.topics_per_page"); err != nil || got != "2" {
		t.Fatalf("pagination.topics_per_page = %q, %v, want 2", got, err)
	}

	general, err := fx.Store.GetForumByID(ctx, fx.Forums["general"].ID)
	if err != nil {
		t.Fatal(err)
	}
	assertForumStats(t, general, 4, 5, fx.Topics["recent"].ID,
		fx.Posts["recent-2"].ID, fx.BaseTime.Add(3*time.Hour), fx.Users["bob"].ID)

	private, err := fx.Store.GetForumByID(ctx, fx.Forums["private"].ID)
	if err != nil {
		t.Fatal(err)
	}
	assertForumStats(t, private, 1, 1, fx.Topics["private"].ID,
		fx.Posts["private-1"].ID, fx.BaseTime.Add(30*time.Minute), fx.Users["alice"].ID)

	hidden, err := fx.Store.GetForumByID(ctx, fx.Forums["hidden"].ID)
	if err != nil {
		t.Fatal(err)
	}
	assertForumStats(t, hidden, 1, 1, fx.Topics["hidden"].ID,
		fx.Posts["hidden-1"].ID, fx.BaseTime.Add(30*time.Minute), fx.Users["alice"].ID)

	empty, err := fx.Store.GetForumByID(ctx, fx.Forums["empty"].ID)
	if err != nil {
		t.Fatal(err)
	}
	assertForumStats(t, empty, 0, 0, 0, 0, time.Time{}, "")

	recentTopic, err := fx.Store.GetTopicByID(ctx, fx.Topics["recent"].ID)
	if err != nil {
		t.Fatal(err)
	}
	if recentTopic.ReplyCount != 1 || recentTopic.NextPostNumber != 3 {
		t.Fatalf("recent topic counters = replies %d next %d, want 1 and 3",
			recentTopic.ReplyCount, recentTopic.NextPostNumber)
	}
	if recentTopic.LastPostID == nil || *recentTopic.LastPostID != fx.Posts["recent-2"].ID {
		t.Fatalf("recent topic last post = %v, want %d", recentTopic.LastPostID, fx.Posts["recent-2"].ID)
	}
	if recentTopic.LastPostAt == nil || !recentTopic.LastPostAt.Equal(fx.BaseTime.Add(3*time.Hour)) {
		t.Fatalf("recent topic last post at = %v, want %v", recentTopic.LastPostAt, fx.BaseTime.Add(3*time.Hour))
	}
	if recentTopic.LastPosterUserID == nil || *recentTopic.LastPosterUserID != fx.Users["bob"].ID {
		t.Fatalf("recent topic last poster = %v, want bob", recentTopic.LastPosterUserID)
	}
	if posts, err := fx.Store.CountPostsByTopic(ctx, recentTopic.ID); err != nil || posts != 2 {
		t.Fatalf("recent topic post count = %d, %v, want 2", posts, err)
	}

	topics, err := fx.Store.ListTopicsByForum(ctx, fx.Forums["general"].ID, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(topics) != 4 {
		t.Fatalf("general topics = %d, want 4", len(topics))
	}
	if topics[0].ID != fx.Topics["pinned"].ID || topics[1].ID != fx.Topics["recent"].ID ||
		topics[2].ID != fx.Topics["middle"].ID || topics[3].ID != fx.Topics["old"].ID {
		t.Fatalf("unexpected general topic order: %+v", []int64{topics[0].ID, topics[1].ID, topics[2].ID, topics[3].ID})
	}

	authorizer := forum.NewAuthorizer(fx.Store)
	service := forum.NewService(fx.Store)
	cases := []struct {
		viewer  string
		forum   forum.Permission
		forumID int64
		want    bool
	}{
		{"guest", forum.PermissionView, fx.Forums["general"].ID, true},
		{"guest", forum.PermissionView, fx.Forums["private"].ID, false},
		{"alice", forum.PermissionView, fx.Forums["private"].ID, true},
		{"alice", forum.PermissionReply, fx.Forums["general"].ID, true},
		{"admin", forum.PermissionView, fx.Forums["hidden"].ID, true},
	}
	for _, tc := range cases {
		got, err := authorizer.Can(ctx, fx.Viewers[tc.viewer], tc.forumID, tc.forum)
		if err != nil {
			t.Fatalf("Can(%s, %d, %s): %v", tc.viewer, tc.forumID, tc.forum, err)
		}
		if got != tc.want {
			t.Errorf("Can(%s, %d, %s) = %t, want %t", tc.viewer, tc.forumID, tc.forum, got, tc.want)
		}
	}
	if _, err := service.GetCategory(ctx, fx.Viewers["guest"], fx.Categories["hidden"].ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("guest GetCategory(hidden) = %v, want ErrNotFound", err)
	}
	if _, err := service.GetCategory(ctx, fx.Viewers["admin"], fx.Categories["hidden"].ID); err != nil {
		t.Fatalf("admin GetCategory(hidden): %v", err)
	}
}

func assertForumStats(t *testing.T, board store.Forum, topics, posts int64, lastTopicID, lastPostID int64, lastAt time.Time, lastPosterID string) {
	t.Helper()
	if board.TopicCount != topics || board.PostCount != posts {
		t.Fatalf("forum %q counters = %d topics/%d posts, want %d/%d",
			board.Slug, board.TopicCount, board.PostCount, topics, posts)
	}
	if lastTopicID == 0 {
		if board.LastTopicID != nil || board.LastPostID != nil || board.LastPostAt != nil || board.LastPosterUserID != nil {
			t.Fatalf("empty forum %q has last-post pointers: %+v", board.Slug, board)
		}
		return
	}
	if board.LastTopicID == nil || *board.LastTopicID != lastTopicID {
		t.Fatalf("forum %q last topic = %v, want %d", board.Slug, board.LastTopicID, lastTopicID)
	}
	if board.LastPostID == nil || *board.LastPostID != lastPostID {
		t.Fatalf("forum %q last post = %v, want %d", board.Slug, board.LastPostID, lastPostID)
	}
	if board.LastPostAt == nil || !board.LastPostAt.Equal(lastAt) {
		t.Fatalf("forum %q last post at = %v, want %v", board.Slug, board.LastPostAt, lastAt)
	}
	if board.LastPosterUserID == nil || *board.LastPosterUserID != lastPosterID {
		t.Fatalf("forum %q last poster = %v, want %q", board.Slug, board.LastPosterUserID, lastPosterID)
	}
}
