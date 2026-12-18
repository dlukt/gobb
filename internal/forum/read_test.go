package forum_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
)

func TestReadStateServiceSQLite(t *testing.T) {
	testReadStateService(t, testdb.NewSQLite(t))
}

func TestReadStateServicePostgres(t *testing.T) {
	testReadStateService(t, testdb.NewPostgres(t))
}

func testReadStateService(t *testing.T, h *testdb.Harness) {
	t.Helper()
	ctx := context.Background()
	fx := testboard.New(t, h)
	svc := forum.NewService(fx.Store)
	alice := fx.Viewers["alice"]
	bob := fx.Viewers["bob"]
	admin := fx.Viewers["admin"]
	guest := fx.Viewers["guest"]
	base := fx.BaseTime

	findForumListing := func(groups []forum.CategoryGroup, forumID int64) (forum.ForumListing, bool) {
		for _, group := range groups {
			for _, listing := range group.Forums {
				if listing.Forum.ID == forumID {
					return listing, true
				}
			}
		}
		return forum.ForumListing{}, false
	}

	t.Run("unread_indicators_and_topic_reads", func(t *testing.T) {
		guestGroups, err := svc.ListCategoryGroups(ctx, guest)
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range guestGroups {
			for _, listing := range group.Forums {
				if listing.Unread {
					t.Fatalf("guest listing %s unexpectedly unread", listing.Forum.Slug)
				}
			}
		}
		guestPage, err := svc.GetForumTopicsPage(ctx, guest, fx.Forums["general"].ID, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, listing := range guestPage.Topics {
			if listing.Unread {
				t.Fatalf("guest topic %s unexpectedly unread", listing.Topic.Slug)
			}
		}

		aliceGroups, err := svc.ListCategoryGroups(ctx, alice)
		if err != nil {
			t.Fatal(err)
		}
		generalListing, ok := findForumListing(aliceGroups, fx.Forums["general"].ID)
		if !ok || !generalListing.Unread {
			t.Fatalf("alice general forum listing = %+v, ok=%t; want unread", generalListing, ok)
		}
		emptyListing, ok := findForumListing(aliceGroups, fx.Forums["empty"].ID)
		if !ok || emptyListing.Unread {
			t.Fatalf("alice empty forum listing = %+v, ok=%t; want read", emptyListing, ok)
		}
		privateListing, ok := findForumListing(aliceGroups, fx.Forums["private"].ID)
		if !ok || !privateListing.Unread {
			t.Fatalf("alice private forum listing = %+v, ok=%t; want unread", privateListing, ok)
		}
		if _, ok := findForumListing(aliceGroups, fx.Forums["hidden"].ID); ok {
			t.Fatal("alice saw hidden forum listing")
		}

		page, err := svc.GetForumTopicsPage(ctx, alice, fx.Forums["general"].ID, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, listing := range page.Topics {
			if !listing.Unread {
				t.Fatalf("alice initial topic %s = unread false, want true", listing.Topic.Slug)
			}
		}

		pinned := fx.Topics["pinned"]
		pinnedPost := fx.Posts["pinned-1"]
		readAt := base.Add(4 * time.Hour)
		if err := svc.MarkTopicRead(ctx, alice, pinned.ID, &pinnedPost.ID, &pinnedPost.PostNumber, readAt); err != nil {
			t.Fatalf("MarkTopicRead: %v", err)
		}
		read, err := fx.Store.GetTopicRead(ctx, fx.Users["alice"].ID, pinned.ID)
		if err != nil {
			t.Fatal(err)
		}
		if read.LastReadPostID == nil || *read.LastReadPostID != pinnedPost.ID ||
			read.LastReadPostNumber == nil || *read.LastReadPostNumber != pinnedPost.PostNumber ||
			!read.LastReadAt.Equal(readAt) {
			t.Fatalf("stored topic read = %+v", read)
		}
		page, err = svc.GetForumTopicsPage(ctx, alice, fx.Forums["general"].ID, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, listing := range page.Topics {
			wantUnread := listing.Topic.ID != pinned.ID
			if listing.Unread != wantUnread {
				t.Errorf("topic %s unread = %t, want %t", listing.Topic.Slug, listing.Unread, wantUnread)
			}
		}
		aliceGroups, err = svc.ListCategoryGroups(ctx, alice)
		if err != nil {
			t.Fatal(err)
		}
		if listing, _ := findForumListing(aliceGroups, fx.Forums["general"].ID); !listing.Unread {
			t.Fatal("general forum should remain unread while other topics are unread")
		}

		// Reading every topic clears the forum indicator without a forum mark.
		for _, key := range []string{"recent", "middle", "old"} {
			topic := fx.Topics[key]
			post := fx.Posts[key+"-1"]
			if err := svc.MarkTopicRead(ctx, alice, topic.ID, &post.ID, &post.PostNumber, readAt); err != nil {
				t.Fatalf("MarkTopicRead(%s): %v", key, err)
			}
		}
		aliceGroups, err = svc.ListCategoryGroups(ctx, alice)
		if err != nil {
			t.Fatal(err)
		}
		if listing, _ := findForumListing(aliceGroups, fx.Forums["general"].ID); listing.Unread {
			t.Fatal("general forum still unread after all topics read")
		}
		if listing, _ := findForumListing(aliceGroups, fx.Forums["private"].ID); !listing.Unread {
			t.Fatal("private forum should still be unread")
		}

		if err := svc.MarkTopicRead(ctx, guest, pinned.ID, &pinnedPost.ID, &pinnedPost.PostNumber, readAt); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest MarkTopicRead = %v, want ErrForbidden", err)
		}
		if err := svc.MarkTopicRead(ctx, alice, fx.Topics["hidden"].ID, &pinnedPost.ID, &pinnedPost.PostNumber, readAt); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("MarkTopicRead hidden = %v, want ErrNotFound", err)
		}
		if err := svc.MarkTopicRead(ctx, alice, 999999, nil, nil, readAt); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("MarkTopicRead missing = %v, want ErrNotFound", err)
		}
	})

	t.Run("forum_and_all_read_marks", func(t *testing.T) {
		generalID := fx.Forums["general"].ID
		markAt := base.Add(4 * time.Hour)
		if err := svc.MarkForumRead(ctx, alice, generalID, markAt); err != nil {
			t.Fatalf("MarkForumRead: %v", err)
		}
		stored, err := fx.Store.GetForumRead(ctx, fx.Users["alice"].ID, generalID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.ForumID != generalID || !stored.LastReadAt.Equal(markAt) {
			t.Fatalf("stored forum read = %+v", stored)
		}
		page, err := svc.GetForumTopicsPage(ctx, alice, generalID, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, listing := range page.Topics {
			if listing.Unread {
				t.Errorf("topic %s unread after forum mark", listing.Topic.Slug)
			}
		}
		aliceGroups, err := svc.ListCategoryGroups(ctx, alice)
		if err != nil {
			t.Fatal(err)
		}
		if listing, _ := findForumListing(aliceGroups, generalID); listing.Unread {
			t.Fatal("general forum unread after forum mark")
		}

		// An older topic read mark must not override a newer forum mark.
		pinned := fx.Topics["pinned"]
		pinnedPost := fx.Posts["pinned-1"]
		if err := svc.MarkTopicRead(ctx, alice, pinned.ID, &pinnedPost.ID, &pinnedPost.PostNumber, base.Add(3*time.Hour)); err != nil {
			t.Fatal(err)
		}
		page, err = svc.GetForumTopicsPage(ctx, alice, generalID, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		for _, listing := range page.Topics {
			if listing.Topic.ID == pinned.ID && listing.Unread {
				t.Fatal("older topic mark made topic unread despite newer forum mark")
			}
		}

		// Activity between an older topic mark and the newer forum mark must be
		// treated as read only if the forum mark is part of the effective mark.
		betweenAt := base.Add(3*time.Hour + 30*time.Minute)
		betweenTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID:        generalID,
			AuthorUserID:   fx.Users["alice"].ID,
			Title:          "Between marks",
			Slug:           "between-marks",
			NextPostNumber: 2,
			LastPostAt:     &betweenAt,
			CreatedAt:      betweenAt,
			UpdatedAt:      betweenAt,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := svc.MarkTopicRead(ctx, alice, betweenTopic.ID, nil, nil, base.Add(3*time.Hour)); err != nil {
			t.Fatal(err)
		}
		page, err = svc.GetForumTopicsPage(ctx, alice, generalID, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		foundBetween := false
		for _, listing := range page.Topics {
			if listing.Topic.ID == betweenTopic.ID {
				foundBetween = true
				if listing.Unread {
					t.Fatal("forum mark did not override older topic mark for activity between marks")
				}
			}
		}
		if !foundBetween {
			t.Fatal("between-marks topic missing from page")
		}

		// New activity after the mark makes the topic and forum unread again.
		newActivity := base.Add(5 * time.Hour)
		newTopic, err := fx.Store.CreateTopic(ctx, store.Topic{
			ForumID:        generalID,
			AuthorUserID:   fx.Users["alice"].ID,
			Title:          "After mark",
			Slug:           "after-mark",
			NextPostNumber: 2,
			LastPostAt:     &newActivity,
			CreatedAt:      newActivity,
			UpdatedAt:      newActivity,
		})
		if err != nil {
			t.Fatal(err)
		}
		page, err = svc.GetForumTopicsPage(ctx, alice, generalID, 1, 10)
		if err != nil {
			t.Fatal(err)
		}
		foundUnread := false
		for _, listing := range page.Topics {
			if listing.Topic.ID == newTopic.ID {
				foundUnread = listing.Unread
			}
		}
		if !foundUnread {
			t.Fatal("new topic after forum mark was not unread")
		}
		aliceGroups, err = svc.ListCategoryGroups(ctx, alice)
		if err != nil {
			t.Fatal(err)
		}
		if listing, _ := findForumListing(aliceGroups, generalID); !listing.Unread {
			t.Fatal("general forum not unread after new topic")
		}

		// Reading the new topic clears it; marking the forum again clears a
		// second, later topic.
		if err := svc.MarkTopicRead(ctx, alice, newTopic.ID, nil, nil, base.Add(6*time.Hour)); err != nil {
			t.Fatal(err)
		}
		aliceGroups, err = svc.ListCategoryGroups(ctx, alice)
		if err != nil {
			t.Fatal(err)
		}
		if listing, _ := findForumListing(aliceGroups, generalID); listing.Unread {
			t.Fatal("general forum still unread after reading new topic")
		}

		afterAll := base.Add(7 * time.Hour)
		if err := svc.MarkAllRead(ctx, alice, afterAll); err != nil {
			t.Fatalf("MarkAllRead: %v", err)
		}
		unreadIDs, err := fx.Store.ListUnreadForumIDs(ctx, fx.Users["alice"].ID)
		if err != nil || len(unreadIDs) != 1 || unreadIDs[0] != fx.Forums["hidden"].ID {
			t.Fatalf("alice unread forums after mark all = %v, %v; want only hidden forum", unreadIDs, err)
		}
		aliceGroups, err = svc.ListCategoryGroups(ctx, alice)
		if err != nil {
			t.Fatal(err)
		}
		for _, group := range aliceGroups {
			for _, listing := range group.Forums {
				if listing.Unread {
					t.Fatalf("alice visible forum %s unread after mark all", listing.Forum.Slug)
				}
			}
		}
		if _, err := fx.Store.GetForumRead(ctx, fx.Users["alice"].ID, fx.Forums["hidden"].ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("alice hidden forum mark = %v, want ErrNotFound", err)
		}
		if _, err := fx.Store.GetForumRead(ctx, fx.Users["alice"].ID, fx.Forums["private"].ID); err != nil {
			t.Fatalf("alice private forum mark missing: %v", err)
		}

		// Marks are per-user.
		bobUnread, err := fx.Store.ListUnreadForumIDs(ctx, fx.Users["bob"].ID)
		if err != nil || len(bobUnread) == 0 {
			t.Fatalf("bob unread forums = %v, %v; want some", bobUnread, err)
		}

		if err := svc.MarkForumRead(ctx, guest, generalID, afterAll); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest MarkForumRead = %v, want ErrForbidden", err)
		}
		if err := svc.MarkAllRead(ctx, guest, afterAll); !errors.Is(err, forum.ErrForbidden) {
			t.Fatalf("guest MarkAllRead = %v, want ErrForbidden", err)
		}
		if err := svc.MarkForumRead(ctx, alice, fx.Forums["hidden"].ID, afterAll); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("alice MarkForumRead hidden = %v, want ErrNotFound", err)
		}
		if err := svc.MarkForumRead(ctx, alice, 999999, afterAll); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("alice MarkForumRead missing = %v, want ErrNotFound", err)
		}

		// Administrators mark all visible forums including hidden categories.
		if err := svc.MarkAllRead(ctx, admin, base.Add(8*time.Hour)); err != nil {
			t.Fatalf("admin MarkAllRead: %v", err)
		}
		if _, err := fx.Store.GetForumRead(ctx, fx.Users["admin"].ID, fx.Forums["hidden"].ID); err != nil {
			t.Fatalf("admin hidden forum mark missing: %v", err)
		}
		adminUnread, err := fx.Store.ListUnreadForumIDs(ctx, fx.Users["admin"].ID)
		if err != nil || len(adminUnread) != 0 {
			t.Fatalf("admin unread forums after mark all = %v, %v", adminUnread, err)
		}
	})

	t.Run("record_topic_view_debounce", func(t *testing.T) {
		topic := fx.Topics["old"]
		before, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		start := base.Add(24 * time.Hour)
		incremented, err := svc.RecordTopicView(ctx, "user:alice", topic.ID, start)
		if err != nil || !incremented {
			t.Fatalf("first RecordTopicView = %t, %v; want true, nil", incremented, err)
		}
		afterFirst, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil || afterFirst.ViewCount != before.ViewCount+1 {
			t.Fatalf("view count after first view = %d, want %d (err %v)", afterFirst.ViewCount, before.ViewCount+1, err)
		}
		incremented, err = svc.RecordTopicView(ctx, "user:alice", topic.ID, start.Add(5*time.Minute))
		if err != nil || incremented {
			t.Fatalf("debounced RecordTopicView = %t, %v; want false, nil", incremented, err)
		}
		afterDebounced, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil || afterDebounced.ViewCount != afterFirst.ViewCount {
			t.Fatalf("view count changed while debounced: %d -> %d (err %v)", afterFirst.ViewCount, afterDebounced.ViewCount, err)
		}
		incremented, err = svc.RecordTopicView(ctx, "user:alice", topic.ID, start.Add(forum.ViewCountDebounceWindow))
		if err != nil || !incremented {
			t.Fatalf("window-edge RecordTopicView = %t, %v; want true, nil", incremented, err)
		}
		incremented, err = svc.RecordTopicView(ctx, "user:bob", topic.ID, start.Add(forum.ViewCountDebounceWindow))
		if err != nil || !incremented {
			t.Fatalf("other viewer RecordTopicView = %t, %v; want true, nil", incremented, err)
		}
		afterOther, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil || afterOther.ViewCount != before.ViewCount+3 {
			t.Fatalf("view count after three increments = %d, want %d (err %v)", afterOther.ViewCount, before.ViewCount+3, err)
		}
	})

	t.Run("record_topic_view_concurrent_and_missing", func(t *testing.T) {
		topic := fx.Topics["middle"]
		before, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		at := base.Add(48 * time.Hour)
		const workers = 8
		results := make(chan bool, workers)
		errs := make(chan error, workers)
		var wg sync.WaitGroup
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ok, err := svc.RecordTopicView(ctx, "user:alice", topic.ID, at)
				results <- ok
				errs <- err
			}()
		}
		wg.Wait()
		close(results)
		close(errs)
		increments := 0
		for ok := range results {
			if ok {
				increments++
			}
		}
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent RecordTopicView error: %v", err)
			}
		}
		if increments != 1 {
			t.Fatalf("concurrent RecordTopicView increments = %d, want 1", increments)
		}
		after, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil || after.ViewCount != before.ViewCount+1 {
			t.Fatalf("view count after concurrent views = %d, want %d (err %v)", after.ViewCount, before.ViewCount+1, err)
		}

		if _, err := svc.RecordTopicView(ctx, "user:alice", 999999, base.Add(72*time.Hour)); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("RecordTopicView missing = %v, want ErrNotFound", err)
		}
		// A failed increment must not poison the debounce entry for that topic.
		if _, err := svc.RecordTopicView(ctx, "user:alice", 999999, base.Add(72*time.Hour)); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second RecordTopicView missing = %v, want ErrNotFound", err)
		}
	})

	t.Run("record_topic_view_waiter_retries_after_failure", func(t *testing.T) {
		topic := fx.Topics["pinned"]
		before, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		wrapped := &failOnceIncrementStore{
			Store:     fx.Store,
			entered:   make(chan struct{}),
			release:   make(chan struct{}),
			failFirst: true,
		}
		svc2 := forum.NewService(wrapped)
		at := base.Add(96 * time.Hour)
		type result struct {
			ok  bool
			err error
		}
		leader := make(chan result, 1)
		go func() {
			ok, err := svc2.RecordTopicView(ctx, "user:retry", topic.ID, at)
			leader <- result{ok: ok, err: err}
		}()
		select {
		case <-wrapped.entered:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for in-flight view increment")
		}
		waiter := make(chan result, 1)
		go func() {
			ok, err := svc2.RecordTopicView(ctx, "user:retry", topic.ID, at)
			waiter <- result{ok: ok, err: err}
		}()
		time.Sleep(20 * time.Millisecond)
		close(wrapped.release)
		leaderResult := <-leader
		waiterResult := <-waiter
		if leaderResult.err == nil || leaderResult.ok {
			t.Fatalf("leader result = %+v, want injected error", leaderResult)
		}
		if waiterResult.err != nil || !waiterResult.ok {
			t.Fatalf("waiter result = %+v, want successful retry", waiterResult)
		}
		if calls := wrapped.callCount(); calls != 2 {
			t.Fatalf("increment calls = %d, want 2", calls)
		}
		after, err := fx.Store.GetTopicByID(ctx, topic.ID)
		if err != nil || after.ViewCount != before.ViewCount+1 {
			t.Fatalf("view count after retry = %d, want %d (err %v)", after.ViewCount, before.ViewCount+1, err)
		}
		if ok, err := svc2.RecordTopicView(ctx, "user:retry", topic.ID, at); err != nil || ok {
			t.Fatalf("post-retry debounce = %t, %v; want false, nil", ok, err)
		}
	})

	t.Run("mark_all_read_rolls_back_on_failure", func(t *testing.T) {
		wrapped := &failForumReadStore{Store: fx.Store, failAt: 2}
		svc2 := forum.NewService(wrapped)
		err := svc2.MarkAllRead(ctx, bob, base.Add(120*time.Hour))
		if err == nil || !strings.Contains(err.Error(), "injected forum read failure") {
			t.Fatalf("MarkAllRead error = %v, want injected failure", err)
		}
		for _, key := range []string{"announcements", "general", "private", "empty"} {
			if _, err := fx.Store.GetForumRead(ctx, fx.Users["bob"].ID, fx.Forums[key].ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("bob forum read %s survived rollback: %v", key, err)
			}
		}
	})
}

type failOnceIncrementStore struct {
	store.Store
	mu        sync.Mutex
	calls     int
	entered   chan struct{}
	release   chan struct{}
	failFirst bool
}

func (s *failOnceIncrementStore) IncrementTopicViewCount(ctx context.Context, topicID int64) error {
	s.mu.Lock()
	s.calls++
	first := s.calls == 1
	s.mu.Unlock()
	if first && s.failFirst {
		close(s.entered)
		<-s.release
		return errors.New("injected view increment failure")
	}
	return s.Store.IncrementTopicViewCount(ctx, topicID)
}

func (s *failOnceIncrementStore) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type failForumReadStore struct {
	store.Store
	mu     sync.Mutex
	calls  int
	failAt int
}

func (s *failForumReadStore) WithTx(ctx context.Context, fn func(tx store.Store) error) error {
	return s.Store.WithTx(ctx, func(tx store.Store) error {
		return fn(&failForumReadTx{Store: tx, parent: s})
	})
}

type failForumReadTx struct {
	store.Store
	parent *failForumReadStore
}

func (s *failForumReadTx) UpsertForumRead(ctx context.Context, read store.ForumRead) error {
	s.parent.mu.Lock()
	s.parent.calls++
	fail := s.parent.calls == s.parent.failAt
	s.parent.mu.Unlock()
	if fail {
		return errors.New("injected forum read failure")
	}
	return s.Store.UpsertForumRead(ctx, read)
}
