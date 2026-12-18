package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestReadStateAndUnreadHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		board := wf.board
		general := board.Forums["general"]
		generalPath := forumHref(general)
		recent := board.Topics["recent"]
		recentPath := topicHref(recent)
		markReadPath := "/forums/" + strconv.FormatInt(general.ID, 10) + "/mark-read"

		// Guests see no unread indicators or read-state controls and cannot
		// perform read-state actions.
		guest := newAccountClient(fx)
		guestHome := guest.get("/")
		if guestHome.Code != http.StatusOK {
			t.Fatalf("guest home status = %d", guestHome.Code)
		}
		mustContainNone(t, guestHome.Body.String(),
			`aria-label="Unread forum"`,
			`aria-label="Unread topic"`,
			`action="/forums/mark-all-read"`,
			`action="`+markReadPath+`"`,
		)
		guestForum := guest.get(generalPath)
		if guestForum.Code != http.StatusOK {
			t.Fatalf("guest forum status = %d", guestForum.Code)
		}
		mustContainNone(t, guestForum.Body.String(),
			`aria-label="Unread forum"`,
			`aria-label="Unread topic"`,
			`action="/forums/mark-all-read"`,
			`action="`+markReadPath+`"`,
		)
		guest.ensureCSRF()
		if rec := guest.postForm(markReadPath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST mark-read status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}
		if rec := guest.postForm("/forums/mark-all-read", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST mark-all-read status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}

		// Missing CSRF tokens are rejected before read state changes.
		if rec := wf.alice.postFormWithoutToken(markReadPath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("mark-read without CSRF status = %d, want 403", rec.Code)
		}
		if rec := wf.alice.postFormWithoutToken("/forums/mark-all-read", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("mark-all-read without CSRF status = %d, want 403", rec.Code)
		}
		if _, err := fx.store.GetForumRead(ctx, wf.aliceID, general.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("rejected mark-read stored forum read: %v", err)
		}

		// Signed-in users see unread indicators and mark-read controls.
		aliceHome := wf.alice.get("/")
		if aliceHome.Code != http.StatusOK {
			t.Fatalf("alice home status = %d", aliceHome.Code)
		}
		mustContainAll(t, aliceHome.Body.String(),
			`action="/forums/mark-all-read"`,
			`name="csrf_token"`,
			"Mark all read",
			`aria-label="Unread forum"`,
			"General discussion",
		)
		mustContainNone(t, aliceHome.Body.String(), "Staff area", "Secret forum")

		aliceCategory := wf.alice.get(categoryHref(board.Categories["general"]))
		if aliceCategory.Code != http.StatusOK {
			t.Fatalf("alice category status = %d", aliceCategory.Code)
		}
		mustContainAll(t, aliceCategory.Body.String(), `aria-label="Unread forum"`, "General discussion")

		aliceForum := wf.alice.get(generalPath)
		if aliceForum.Code != http.StatusOK {
			t.Fatalf("alice forum status = %d", aliceForum.Code)
		}
		aliceForumBody := aliceForum.Body.String()
		mustContainAll(t, aliceForumBody,
			`action="`+markReadPath+`"`,
			`name="csrf_token"`,
			"Mark forum read",
			`aria-label="Unread topic"`,
		)
		if got := strings.Count(aliceForumBody, `aria-label="Unread topic"`); got != 2 {
			t.Fatalf("alice forum page 1 unread topic badges = %d, want 2", got)
		}

		// HEAD requests must not count as views or mark the topic read.
		beforeView, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		headReq := httptest.NewRequest(http.MethodHead, recentPath, nil)
		if rec := wf.alice.serve(headReq); rec.Code != http.StatusOK {
			t.Fatalf("alice HEAD recent topic status = %d", rec.Code)
		}
		afterHead, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterHead.ViewCount != beforeView.ViewCount {
			t.Fatalf("HEAD changed view count = %d, want %d", afterHead.ViewCount, beforeView.ViewCount)
		}
		if _, err := fx.store.GetTopicRead(ctx, wf.aliceID, recent.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("HEAD stored topic read: %v", err)
		}

		// Viewing a topic records the last-read post/time and increments the
		// view count once per viewer within the debounce window.
		if rec := wf.alice.get(recentPath); rec.Code != http.StatusOK {
			t.Fatalf("alice recent topic status = %d, body = %s", rec.Code, rec.Body.String())
		}
		afterView, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterView.ViewCount != beforeView.ViewCount+1 {
			t.Fatalf("view count after alice view = %d, want %d", afterView.ViewCount, beforeView.ViewCount+1)
		}
		topicRead, err := fx.store.GetTopicRead(ctx, wf.aliceID, recent.ID)
		if err != nil {
			t.Fatalf("topic read after view: %v", err)
		}
		lastPost := board.Posts["recent-2"]
		if topicRead.LastReadPostID == nil || *topicRead.LastReadPostID != lastPost.ID ||
			topicRead.LastReadPostNumber == nil || *topicRead.LastReadPostNumber != lastPost.PostNumber ||
			topicRead.LastReadAt.IsZero() {
			t.Fatalf("topic read after view = %+v", topicRead)
		}

		if rec := wf.alice.get(recentPath); rec.Code != http.StatusOK {
			t.Fatalf("second alice recent topic status = %d", rec.Code)
		}
		afterSecondView, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterSecondView.ViewCount != afterView.ViewCount {
			t.Fatalf("debounced view count = %d, want %d", afterSecondView.ViewCount, afterView.ViewCount)
		}
		if rec := guest.get(recentPath); rec.Code != http.StatusOK {
			t.Fatalf("guest recent topic status = %d", rec.Code)
		}
		guestCookie := guest.cookie(guestViewCookieName)
		if guestCookie == nil || guestCookie.Value == "" || !guestCookie.HttpOnly ||
			guestCookie.SameSite != http.SameSiteLaxMode || guestCookie.Secure || guestCookie.Path != "/" {
			t.Fatalf("guest view cookie = %+v", guestCookie)
		}
		afterGuestView, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterGuestView.ViewCount != afterSecondView.ViewCount+1 {
			t.Fatalf("guest view count = %d, want %d", afterGuestView.ViewCount, afterSecondView.ViewCount+1)
		}
		if rec := guest.get(recentPath); rec.Code != http.StatusOK {
			t.Fatalf("second guest recent topic status = %d", rec.Code)
		}
		afterGuestSecond, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterGuestSecond.ViewCount != afterGuestView.ViewCount {
			t.Fatalf("debounced guest view count = %d, want %d", afterGuestSecond.ViewCount, afterGuestView.ViewCount)
		}
		otherGuest := newAccountClient(fx)
		if rec := otherGuest.get(recentPath); rec.Code != http.StatusOK {
			t.Fatalf("other guest recent topic status = %d", rec.Code)
		}
		afterOtherGuest, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterOtherGuest.ViewCount != afterGuestSecond.ViewCount+1 {
			t.Fatalf("other guest view count = %d, want %d", afterOtherGuest.ViewCount, afterGuestSecond.ViewCount+1)
		}

		// Reading the recent topic removes only its unread indicator.
		aliceForum = wf.alice.get(generalPath)
		if aliceForum.Code != http.StatusOK {
			t.Fatalf("alice forum after topic view status = %d", aliceForum.Code)
		}
		if got := strings.Count(aliceForum.Body.String(), `aria-label="Unread topic"`); got != 1 {
			t.Fatalf("alice forum page 1 unread topic badges after view = %d, want 1", got)
		}

		// Mark forum read clears the forum and its topics.
		markResponse := wf.alice.postForm(markReadPath, nil)
		if markResponse.Code != http.StatusSeeOther || markResponse.Header().Get("Location") != generalPath {
			t.Fatalf("mark-read status=%d location=%q, want 303 %s", markResponse.Code, markResponse.Header().Get("Location"), generalPath)
		}
		forumRead, err := fx.store.GetForumRead(ctx, wf.aliceID, general.ID)
		if err != nil {
			t.Fatalf("forum read after mark-read: %v", err)
		}
		if forumRead.ForumID != general.ID || forumRead.LastReadAt.IsZero() {
			t.Fatalf("forum read after mark-read = %+v", forumRead)
		}
		markedForum := wf.alice.get(generalPath)
		if markedForum.Code != http.StatusOK {
			t.Fatalf("forum after mark-read status = %d", markedForum.Code)
		}
		mustContainAll(t, markedForum.Body.String(), "Forum marked as read.")
		mustContainNone(t, markedForum.Body.String(), `aria-label="Unread topic"`)

		unreadIDs, err := fx.store.ListUnreadForumIDs(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(unreadIDs, general.ID) {
			t.Fatalf("general forum still unread after mark-read: %v", unreadIDs)
		}
		if !slices.Contains(unreadIDs, board.Forums["private"].ID) {
			t.Fatalf("private forum unexpectedly read after general mark-read: %v", unreadIDs)
		}

		// Mark all read clears every visible forum for the user.
		markAllResponse := wf.alice.postForm("/forums/mark-all-read", nil)
		if markAllResponse.Code != http.StatusSeeOther || markAllResponse.Header().Get("Location") != "/" {
			t.Fatalf("mark-all-read status=%d location=%q, want 303 /", markAllResponse.Code, markAllResponse.Header().Get("Location"))
		}
		allReadHome := wf.alice.get("/")
		if allReadHome.Code != http.StatusOK {
			t.Fatalf("home after mark-all-read status = %d", allReadHome.Code)
		}
		mustContainAll(t, allReadHome.Body.String(), "All forums marked as read.")
		mustContainNone(t, allReadHome.Body.String(),
			`aria-label="Unread forum"`,
			`aria-label="Unread topic"`,
			"Staff area",
		)
		if _, err := fx.store.GetForumRead(ctx, wf.aliceID, board.Forums["private"].ID); err != nil {
			t.Fatalf("private forum mark after mark-all-read: %v", err)
		}
		if _, err := fx.store.GetForumRead(ctx, wf.aliceID, board.Forums["hidden"].ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("hidden forum mark after mark-all-read = %v, want ErrNotFound", err)
		}

		// Read state is per-user: another signed-in member still has their own
		// unread markers after alice marked everything read.
		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		bobHome := bob.get("/")
		if bobHome.Code != http.StatusOK {
			t.Fatalf("bob home status = %d", bobHome.Code)
		}
		mustContainAll(t, bobHome.Body.String(), `aria-label="Unread forum"`)

		// New activity after mark-all-read becomes unread again.
		time.Sleep(10 * time.Millisecond)
		reply := wf.alice.postForm("/t/"+strconv.FormatInt(recent.ID, 10)+"/replies", url.Values{"body": {"New reply after mark"}})
		if reply.Code != http.StatusSeeOther {
			t.Fatalf("reply after mark status = %d, body = %s", reply.Code, reply.Body.String())
		}
		unreadForum := wf.alice.get(generalPath)
		if unreadForum.Code != http.StatusOK {
			t.Fatalf("forum after new reply status = %d", unreadForum.Code)
		}
		mustContainAll(t, unreadForum.Body.String(), `aria-label="Unread topic"`, "Recent discussion")
		unreadHome := wf.alice.get("/")
		if unreadHome.Code != http.StatusOK {
			t.Fatalf("home after new reply status = %d", unreadHome.Code)
		}
		mustContainAll(t, unreadHome.Body.String(), `aria-label="Unread forum"`)

		// Hidden/missing forums and malformed ids are not markable.
		for _, path := range []string{
			"/forums/" + strconv.FormatInt(board.Forums["hidden"].ID, 10) + "/mark-read",
			"/forums/999999/mark-read",
			"/forums/abc/mark-read",
		} {
			rec := wf.alice.postForm(path, nil)
			if rec.Code != http.StatusNotFound {
				t.Errorf("POST %s status = %d, want 404", path, rec.Code)
			}
		}
	})
}

func TestUnverifiedUserCanMarkReadHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		fixture := testboard.New(t, fx.harness)
		fx.registerUser(t, "unverified-read@example.com", "unverifiedread", "TestPassword123!", false)
		client := loginAccountClient(t, fx, "unverified-read@example.com", "TestPassword123!")
		userID := fx.userIDByUsername(t, "unverifiedread")
		general := fixture.Forums["general"]

		home := client.get("/")
		if home.Code != http.StatusOK {
			t.Fatalf("unverified home status = %d, body = %s", home.Code, home.Body.String())
		}
		mustContainAll(t, home.Body.String(),
			`action="/forums/mark-all-read"`,
			"Mark all read",
			`aria-label="Unread forum"`,
		)
		forumPath := forumHref(general)
		forumPage := client.get(forumPath)
		if forumPage.Code != http.StatusOK {
			t.Fatalf("unverified forum status = %d, body = %s", forumPage.Code, forumPage.Body.String())
		}
		mustContainAll(t, forumPage.Body.String(), "Mark forum read", `aria-label="Unread topic"`)

		markPath := "/forums/" + strconv.FormatInt(general.ID, 10) + "/mark-read"
		if rec := client.postForm(markPath, nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != forumPath {
			t.Fatalf("unverified mark-read status=%d location=%q, want 303 %s", rec.Code, rec.Header().Get("Location"), forumPath)
		}
		if _, err := fx.store.GetForumRead(ctx, userID, general.ID); err != nil {
			t.Fatalf("unverified mark-read did not store forum read: %v", err)
		}
		if rec := client.postForm("/forums/mark-all-read", nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("unverified mark-all-read status=%d location=%q, want 303 /", rec.Code, rec.Header().Get("Location"))
		}
		for _, forum := range fixture.Forums {
			if forum.Slug == "secret-forum" {
				if _, err := fx.store.GetForumRead(ctx, userID, forum.ID); !errors.Is(err, store.ErrNotFound) {
					t.Fatalf("unverified mark-all-read marked hidden forum: %v", err)
				}
				continue
			}
			if _, err := fx.store.GetForumRead(ctx, userID, forum.ID); err != nil {
				t.Fatalf("unverified mark-all-read lookup %s: %v", forum.Slug, err)
			}
		}
	})
}

func TestTopicReadMarkBoundsObservedActivity(t *testing.T) {
	base := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	created := base
	topicLast := base.Add(3 * time.Hour)
	post1 := store.Post{ID: 1, PostNumber: 1, CreatedAt: base.Add(10 * time.Minute), UpdatedAt: base.Add(2 * time.Hour)}
	post2 := store.Post{ID: 2, PostNumber: 2, CreatedAt: base.Add(2 * time.Hour), UpdatedAt: base.Add(3 * time.Hour)}

	singlePage := forum.TopicViewPage{
		Topic:      store.Topic{CreatedAt: created, LastPostAt: &topicLast},
		Page:       1,
		TotalPages: 1,
		Posts:      []forum.PostListing{{Post: post1}, {Post: post2}},
	}
	if got := topicReadMark(singlePage); !got.Equal(topicLast) {
		t.Fatalf("single-page read mark = %v, want %v", got, topicLast)
	}

	firstOfThree := forum.TopicViewPage{
		Topic:      store.Topic{CreatedAt: created, LastPostAt: &topicLast},
		Page:       1,
		TotalPages: 3,
		Posts:      []forum.PostListing{{Post: post1}, {Post: post2}},
	}
	if got := topicReadMark(firstOfThree); !got.Equal(post2.CreatedAt) {
		t.Fatalf("partial-page read mark = %v, want %v", got, post2.CreatedAt)
	}
	concurrentReplyAt := topicLast.Add(time.Minute)
	if !concurrentReplyAt.After(topicReadMark(firstOfThree)) {
		t.Fatal("partial-page read mark would swallow a later reply")
	}

	emptyTopic := forum.TopicViewPage{
		Topic:      store.Topic{CreatedAt: created},
		Page:       1,
		TotalPages: 0,
	}
	if got := topicReadMark(emptyTopic); !got.Equal(created) {
		t.Fatalf("empty topic read mark = %v, want %v", got, created)
	}
	emptyWithActivity := forum.TopicViewPage{
		Topic:      store.Topic{CreatedAt: created, LastPostAt: &topicLast},
		Page:       1,
		TotalPages: 0,
	}
	if got := topicReadMark(emptyWithActivity); !got.Equal(topicLast) {
		t.Fatalf("empty topic with activity read mark = %v, want %v", got, topicLast)
	}
}
