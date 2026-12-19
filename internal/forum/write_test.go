package forum_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func runWriteDBTests(t *testing.T, fn func(t *testing.T, fx *testboard.Fixture)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) {
		h := testdb.NewSQLite(t)
		fn(t, testboard.New(t, h))
	})
	t.Run("postgres", func(t *testing.T) {
		h := testdb.NewPostgres(t)
		fn(t, testboard.New(t, h))
	})
}

func addWriteForum(t *testing.T, fx *testboard.Fixture, title, slug string, archived bool) store.Forum {
	t.Helper()
	ctx := context.Background()
	board, err := fx.Store.CreateForum(ctx, store.Forum{
		CategoryID: fx.Categories["general"].ID,
		Title:      title,
		Slug:       slug,
		IsArchived: archived,
	})
	if err != nil {
		t.Fatalf("CreateForum(%q): %v", slug, err)
	}
	registered := fx.Groups["registered"]
	for _, permission := range []forum.Permission{
		forum.PermissionView, forum.PermissionPostTopic, forum.PermissionReply, forum.PermissionAttach,
	} {
		if err := fx.Store.EnsureForumPermission(ctx, board.ID, registered.ID, string(permission)); err != nil {
			t.Fatalf("grant %s on %s: %v", permission, slug, err)
		}
	}
	return board
}

func TestWriteFlowCountersPointersAndSlugs(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Write Tests", "write-tests", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		first, err := svc.CreateTopic(ctx, alice, board.ID, "Hello, World!", "First **post** <script>alert(1)</script>")
		if err != nil {
			t.Fatalf("CreateTopic first: %v", err)
		}
		if first.Topic.Slug != "hello-world" || first.Topic.Title != "Hello, World!" {
			t.Fatalf("first topic = %+v", first.Topic)
		}
		if first.Post.PostNumber != 1 || first.Post.BodyMD != "First **post** <script>alert(1)</script>" {
			t.Fatalf("first post = %+v", first.Post)
		}
		if !strings.Contains(first.Post.BodyHTML, "<strong>post</strong>") ||
			strings.Contains(first.Post.BodyHTML, "<script") {
			t.Fatalf("first post sanitized HTML = %q", first.Post.BodyHTML)
		}
		if first.Topic.ReplyCount != 0 || first.Topic.NextPostNumber != 2 ||
			first.Topic.LastPostID == nil || *first.Topic.LastPostID != first.Post.ID ||
			first.Topic.LastPostAt == nil || first.Topic.LastPosterUserID == nil ||
			*first.Topic.LastPosterUserID != aliceID {
			t.Fatalf("first topic counters/pointers = %+v", first.Topic)
		}
		assertForumStats(t, fx.Store, board.ID, 1, 1, first.Topic.ID, first.Post.ID, aliceID)
		assertProfileStats(t, fx.Store, aliceID, 1, 1)

		second, err := svc.CreateTopic(ctx, bob, board.ID, "Hello, World!", "Second topic body")
		if err != nil {
			t.Fatalf("CreateTopic second: %v", err)
		}
		if second.Topic.Slug != "hello-world-2" {
			t.Fatalf("second topic slug = %q, want hello-world-2", second.Topic.Slug)
		}
		assertForumStats(t, fx.Store, board.ID, 2, 2, second.Topic.ID, second.Post.ID, bobID)
		assertProfileStats(t, fx.Store, bobID, 1, 1)

		quoteID := first.Post.ID
		reply, err := svc.CreateReply(ctx, bob, first.Topic.ID, "Reply **two**", &quoteID)
		if err != nil {
			t.Fatalf("CreateReply: %v", err)
		}
		if reply.Post.PostNumber != 2 || reply.Post.ReplyToPostID == nil || *reply.Post.ReplyToPostID != quoteID {
			t.Fatalf("reply post = %+v", reply.Post)
		}
		if !strings.Contains(reply.Post.BodyHTML, "<strong>two</strong>") {
			t.Fatalf("reply HTML = %q", reply.Post.BodyHTML)
		}
		if reply.Topic.ReplyCount != 1 || reply.Topic.NextPostNumber != 3 ||
			reply.Topic.LastPostID == nil || *reply.Topic.LastPostID != reply.Post.ID ||
			reply.Topic.LastPosterUserID == nil || *reply.Topic.LastPosterUserID != bobID {
			t.Fatalf("topic after reply = %+v", reply.Topic)
		}
		assertForumStats(t, fx.Store, board.ID, 2, 3, first.Topic.ID, reply.Post.ID, bobID)
		assertProfileStats(t, fx.Store, bobID, 2, 1)
		assertProfileStats(t, fx.Store, aliceID, 1, 1)

		// Over-long inputs and empty values are rejected without writing.
		for name, tc := range map[string]struct {
			title string
			body  string
		}{
			"empty_title": {title: "   ", body: "Body"},
			"empty_body":  {title: "Title", body: "   "},
			"long_title":  {title: strings.Repeat("t", forum.MaxTopicTitleRunes+1), body: "Body"},
			"long_body":   {title: "Title", body: strings.Repeat("b", forum.MaxPostBodyRunes+1)},
			"control":     {title: "Title", body: "bad\x00body"},
		} {
			t.Run(name, func(t *testing.T) {
				if _, err := svc.CreateTopic(ctx, alice, board.ID, tc.title, tc.body); !errors.Is(err, forum.ErrValidation) {
					t.Fatalf("CreateTopic error = %v, want ErrValidation", err)
				}
			})
		}
		if _, err := svc.CreateReply(ctx, bob, first.Topic.ID, " ", nil); !errors.Is(err, forum.ErrValidation) {
			t.Fatalf("empty reply error = %v, want ErrValidation", err)
		}
		assertForumStats(t, fx.Store, board.ID, 2, 3, first.Topic.ID, reply.Post.ID, bobID)
	})
}

func TestWritePermissionsArchivedLockedAndQuotes(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID

		if _, err := svc.CreateTopic(ctx, nil, fx.Forums["general"].ID, "Guest topic", "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest CreateTopic error = %v, want ErrForbidden", err)
		}
		if _, err := svc.CreateTopic(ctx, alice, fx.Forums["announcements"].ID, "No permission", "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("permissionless CreateTopic error = %v, want ErrForbidden", err)
		}
		if _, err := svc.CreateReply(ctx, alice, fx.Topics["private"].ID, "No permission", nil); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("permissionless CreateReply error = %v, want ErrForbidden", err)
		}

		archived := addWriteForum(t, fx, "Archived", "archived-forum", true)
		if _, err := svc.CreateTopic(ctx, alice, archived.ID, "Archived topic", "Body"); !errors.Is(err, forum.ErrForumArchived) {
			t.Fatalf("archived CreateTopic error = %v, want ErrForumArchived", err)
		}
		archivedTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID:      archived.ID,
			AuthorUserID: aliceID,
			Title:        "Locked archived",
			Slug:         "locked-archived",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, alice, archivedTopic.ID, "Body", nil); !errors.Is(err, forum.ErrForumArchived) {
			t.Fatalf("archived CreateReply error = %v, want ErrForumArchived", err)
		}

		writeBoard := addWriteForum(t, fx, "Locked Tests", "locked-tests", false)
		locked, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID:        writeBoard.ID,
			AuthorUserID:   aliceID,
			Title:          "Locked",
			Slug:           "locked",
			IsLocked:       true,
			NextPostNumber: 2,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, alice, locked.ID, "Body", nil); !errors.Is(err, forum.ErrTopicLocked) {
			t.Fatalf("locked CreateReply error = %v, want ErrTopicLocked", err)
		}
		reloaded, err := fx.Store.GetTopicByID(ctx, locked.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.NextPostNumber != 2 {
			t.Fatalf("locked topic next_post_number = %d, want 2", reloaded.NextPostNumber)
		}

		created, err := svc.CreateTopic(ctx, alice, writeBoard.ID, "Quote target", "Original body")
		if err != nil {
			t.Fatal(err)
		}
		other, err := svc.CreateTopic(ctx, alice, writeBoard.ID, "Other topic", "Other body")
		if err != nil {
			t.Fatal(err)
		}
		badQuote := other.Post.ID
		if _, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Wrong topic quote", &badQuote); !errors.Is(err, forum.ErrInvalidQuote) {
			t.Fatalf("cross-topic quote error = %v, want ErrInvalidQuote", err)
		}
		zero := int64(0)
		if _, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Zero quote", &zero); !errors.Is(err, forum.ErrInvalidQuote) {
			t.Fatalf("zero quote error = %v, want ErrInvalidQuote", err)
		}
		deletedAt := fx.BaseTime
		deletedPost, err := fx.Store.CreatePost(ctx, store.Post{
			TopicID:      created.Topic.ID,
			ForumID:      writeBoard.ID,
			AuthorUserID: aliceID,
			PostNumber:   2,
			BodyMD:       "Deleted",
			BodyHTML:     "<p>Deleted</p>",
			DeletedAt:    &deletedAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, bob, created.Topic.ID, "Deleted quote", &deletedPost.ID); !errors.Is(err, forum.ErrInvalidQuote) {
			t.Fatalf("deleted quote error = %v, want ErrInvalidQuote", err)
		}
		afterInvalidQuote, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterInvalidQuote.NextPostNumber != created.Topic.NextPostNumber {
			t.Fatalf("invalid quote changed next_post_number = %d, want %d", afterInvalidQuote.NextPostNumber, created.Topic.NextPostNumber)
		}
		if got := forum.FormatQuoteMarkdown("alice", "Line one\nLine two"); !strings.Contains(got, "> **alice wrote:**") ||
			!strings.Contains(got, "> Line one") || !strings.Contains(got, "> Line two") {
			t.Fatalf("FormatQuoteMarkdown = %q", got)
		}
	})
}

func TestCreateReplyConcurrentPostNumbers(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		board := addWriteForum(t, fx, "Concurrent", "concurrent", false)
		alice := fx.Users["alice"].Viewer()
		bob := fx.Users["bob"].Viewer()
		aliceID := fx.Users["alice"].ID
		bobID := fx.Users["bob"].ID

		created, err := svc.CreateTopic(ctx, alice, board.ID, "Concurrent topic", "First post")
		if err != nil {
			t.Fatal(err)
		}
		const replies = 8
		start := make(chan struct{})
		errs := make(chan error, replies)
		var wg sync.WaitGroup
		for i := 0; i < replies; i++ {
			wg.Add(1)
			viewer := alice
			if i%2 == 1 {
				viewer = bob
			}
			go func(index int, v *auth.Viewer) {
				defer wg.Done()
				<-start
				_, err := svc.CreateReply(ctx, v, created.Topic.ID, fmt.Sprintf("Concurrent reply %d", index), nil)
				errs <- err
			}(i, viewer)
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent CreateReply: %v", err)
			}
		}

		posts, err := fx.Store.ListPostsByTopic(ctx, created.Topic.ID, 100, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(posts) != replies+1 {
			t.Fatalf("post count = %d, want %d", len(posts), replies+1)
		}
		authorCounts := map[string]int64{}
		var lastPost store.Post
		for i, post := range posts {
			if post.PostNumber != int64(i+1) {
				t.Fatalf("post[%d].PostNumber = %d, want %d", i, post.PostNumber, i+1)
			}
			authorCounts[post.AuthorUserID]++
			lastPost = post
		}
		topic, err := fx.Store.GetTopicByID(ctx, created.Topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if topic.ReplyCount != replies || topic.NextPostNumber != replies+2 ||
			topic.LastPostID == nil || *topic.LastPostID != lastPost.ID ||
			topic.LastPosterUserID == nil || *topic.LastPosterUserID != lastPost.AuthorUserID {
			t.Fatalf("topic after concurrent replies = %+v", topic)
		}
		assertForumStats(t, fx.Store, board.ID, 1, replies+1, topic.ID, lastPost.ID, lastPost.AuthorUserID)
		assertProfileStats(t, fx.Store, aliceID, authorCounts[aliceID], 1)
		assertProfileStats(t, fx.Store, bobID, authorCounts[bobID], 0)
		if authorCounts[aliceID] != 5 || authorCounts[bobID] != 4 {
			t.Fatalf("author counts = %+v, want alice=5 bob=4", authorCounts)
		}
	})
}

func assertForumStats(t *testing.T, st store.Store, forumID, topics, posts int64, lastTopicID, lastPostID int64, lastPoster string) {
	t.Helper()
	board, err := st.GetForumByID(context.Background(), forumID)
	if err != nil {
		t.Fatalf("GetForumByID: %v", err)
	}
	if board.TopicCount != topics || board.PostCount != posts {
		t.Fatalf("forum counts = topics %d posts %d, want %d/%d", board.TopicCount, board.PostCount, topics, posts)
	}
	if board.LastTopicID == nil || *board.LastTopicID != lastTopicID {
		t.Fatalf("forum last_topic_id = %v, want %d", board.LastTopicID, lastTopicID)
	}
	if board.LastPostID == nil || *board.LastPostID != lastPostID {
		t.Fatalf("forum last_post_id = %v, want %d", board.LastPostID, lastPostID)
	}
	if board.LastPostAt == nil {
		t.Fatal("forum last_post_at is nil")
	}
	if board.LastPosterUserID == nil || *board.LastPosterUserID != lastPoster {
		t.Fatalf("forum last_poster_user_id = %v, want %q", board.LastPosterUserID, lastPoster)
	}
}

func assertProfileStats(t *testing.T, st store.Store, userID string, posts, topics int64) {
	t.Helper()
	profile, err := st.GetUserProfile(context.Background(), userID)
	if err != nil {
		t.Fatalf("GetUserProfile(%s): %v", userID, err)
	}
	if profile.PostCount != posts || profile.TopicCount != topics {
		t.Fatalf("profile(%s) counts = posts %d topics %d, want %d/%d", userID, profile.PostCount, profile.TopicCount, posts, topics)
	}
	if profile.LastActiveAt == nil {
		t.Fatalf("profile(%s) last_active_at is nil", userID)
	}
}

type forumLockHookStore struct {
	store.Store
	hook      func() error
	triggered bool
}

func (s *forumLockHookStore) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		return fn(&forumLockHookTxStore{Store: tx, parent: s})
	})
}

type forumLockHookTxStore struct {
	store.Store
	parent *forumLockHookStore
}

func (s *forumLockHookTxStore) GetCategoryByID(ctx context.Context, id int64) (store.Category, error) {
	if !s.parent.triggered && s.parent.hook != nil {
		s.parent.triggered = true
		if err := s.parent.hook(); err != nil {
			return store.Category{}, err
		}
	}
	return s.Store.GetCategoryByID(ctx, id)
}

func TestWriteRevalidatesArchiveAndVisibilityPostgres(t *testing.T) {
	h := testdb.NewPostgres(t)
	fx := testboard.New(t, h)
	ctx := context.Background()
	alice := fx.Users["alice"].Viewer()

	board := addWriteForum(t, fx, "Race Archive", "race-archive", false)
	created, err := forum.NewService(fx.Store).CreateTopic(ctx, alice, board.ID, "Race topic", "First")
	if err != nil {
		t.Fatal(err)
	}
	archiveHook := func(target int64) func() error {
		return func() error {
			return fx.Store.WithTx(ctx, func(tx store.Store) error {
				locked, err := tx.LockForumByID(ctx, target)
				if err != nil {
					return err
				}
				locked.IsArchived = true
				locked.UpdatedAt = time.Now().UTC()
				_, err = tx.UpdateForum(ctx, locked)
				return err
			})
		}
	}
	replyStore := &forumLockHookStore{Store: fx.Store, hook: archiveHook(board.ID)}
	if _, err := forum.NewService(replyStore).CreateReply(ctx, alice, created.Topic.ID, "Late reply", nil); !errors.Is(err, forum.ErrForumArchived) {
		t.Fatalf("concurrent archive reply error = %v, want ErrForumArchived", err)
	}
	posts, err := fx.Store.ListPostsByTopic(ctx, created.Topic.ID, 10, 0)
	if err != nil || len(posts) != 1 {
		t.Fatalf("posts after rejected reply = %d, %v, want 1", len(posts), err)
	}

	topicBoard := addWriteForum(t, fx, "Race Topic", "race-topic", false)
	topicStore := &forumLockHookStore{Store: fx.Store, hook: archiveHook(topicBoard.ID)}
	if _, err := forum.NewService(topicStore).CreateTopic(ctx, alice, topicBoard.ID, "Late topic", "Body"); !errors.Is(err, forum.ErrForumArchived) {
		t.Fatalf("concurrent archive topic error = %v, want ErrForumArchived", err)
	}
	if _, err := fx.Store.GetTopicBySlug(ctx, topicBoard.ID, "late-topic"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("late topic lookup error = %v, want ErrNotFound", err)
	}

	category, err := fx.Store.CreateCategory(ctx, store.Category{Title: "Race Hidden", Slug: "race-hidden", IsVisible: true})
	if err != nil {
		t.Fatal(err)
	}
	hiddenBoard, err := fx.Store.CreateForum(ctx, store.Forum{
		CategoryID: category.ID, Title: "Hidden race", Slug: "hidden-race",
	})
	if err != nil {
		t.Fatal(err)
	}
	registered := fx.Groups["registered"]
	for _, permission := range []forum.Permission{
		forum.PermissionView, forum.PermissionPostTopic, forum.PermissionReply, forum.PermissionAttach,
	} {
		if err := fx.Store.EnsureForumPermission(ctx, hiddenBoard.ID, registered.ID, string(permission)); err != nil {
			t.Fatal(err)
		}
	}
	hideStore := &forumLockHookStore{Store: fx.Store, hook: func() error {
		current, err := fx.Store.GetCategoryByID(ctx, category.ID)
		if err != nil {
			return err
		}
		current.IsVisible = false
		current.UpdatedAt = time.Now().UTC()
		_, err = fx.Store.UpdateCategory(ctx, current)
		return err
	}}
	if _, err := forum.NewService(hideStore).CreateTopic(ctx, alice, hiddenBoard.ID, "Hidden race topic", "Body"); !errors.Is(err, forum.ErrForbidden) {
		t.Fatalf("concurrent hide topic error = %v, want ErrForbidden", err)
	}
	if _, err := fx.Store.GetTopicBySlug(ctx, hiddenBoard.ID, "hidden-race-topic"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("hidden topic lookup error = %v, want ErrNotFound", err)
	}
}

func TestWriteRevalidatesStaleAdminRole(t *testing.T) {
	runWriteDBTests(t, func(t *testing.T, fx *testboard.Fixture) {
		ctx := context.Background()
		svc := forum.NewService(fx.Store)
		bob := fx.Users["bob"]
		staleAdmin := &auth.Viewer{User: &core.UserPublic{
			ID:         core.ID(bob.ID),
			Username:   bob.Username,
			Role:       core.RoleAdmin,
			IsVerified: true,
		}}
		// A forum with no grants for bob's actual registered role.
		private, err := fx.Store.CreateForum(ctx, store.Forum{
			CategoryID: fx.Categories["general"].ID,
			Title:      "Stale admin forum",
			Slug:       "stale-admin-forum",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateTopic(ctx, staleAdmin, private.ID, "Stale topic", "Body"); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("stale admin CreateTopic error = %v, want ErrForbidden", err)
		}
		if count, err := fx.Store.CountTopicsByForum(ctx, private.ID); err != nil || count != 0 {
			t.Fatalf("stale admin topic count = %d, %v, want 0", count, err)
		}
		topic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID:      private.ID,
			AuthorUserID: fx.Users["alice"].ID,
			Title:        "Existing",
			Slug:         "existing",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.CreateReply(ctx, staleAdmin, topic.ID, "Stale reply", nil); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("stale admin CreateReply error = %v, want ErrForbidden", err)
		}
		if count, err := fx.Store.CountPostsByTopic(ctx, topic.ID); err != nil || count != 0 {
			t.Fatalf("stale admin post count = %d, %v, want 0", count, err)
		}
	})
}
