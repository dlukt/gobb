package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func postDatastarForm(c *accountClient, path string, values url.Values) *httptest.ResponseRecorder {
	c.ensureCSRF()
	clone := cloneValues(values)
	if clone.Get("csrf_token") == "" {
		clone.Set("csrf_token", c.csrfToken)
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(clone.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Datastar-Request", "true")
	return c.serve(req)
}

func TestCommunityTogglesListsAndUnverifiedHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		board := wf.board.Forums["general"]
		topic := wf.board.Topics["recent"]
		topicPath := topicHref(topic)
		forumPath := forumHref(board)
		bookmarkPath := "/topics/" + strconv.FormatInt(topic.ID, 10) + "/bookmark"
		subscribePath := "/topics/" + strconv.FormatInt(topic.ID, 10) + "/subscribe"
		forumSubscribePath := "/forums/" + strconv.FormatInt(board.ID, 10) + "/subscribe"
		hiddenTopic := wf.board.Topics["hidden"]

		guest := newAccountClient(fx)
		for _, path := range []string{"/bookmarks", "/subscriptions", "/notifications"} {
			rec := guest.get(path)
			if rec.Code != http.StatusSeeOther || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
				t.Fatalf("guest GET %s status=%d location=%q, want login redirect", path, rec.Code, rec.Header().Get("Location"))
			}
		}
		guest.ensureCSRF()
		for _, path := range []string{bookmarkPath, subscribePath, forumSubscribePath, "/notifications/1/read", "/notifications/read-all"} {
			rec := guest.postForm(path, nil)
			if rec.Code != http.StatusForbidden {
				t.Errorf("guest POST %s status = %d, want 403", path, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}

		if rec := wf.alice.postFormWithoutToken(bookmarkPath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("bookmark without CSRF status = %d, want 403", rec.Code)
		}
		if _, err := fx.store.GetBookmark(ctx, wf.aliceID, topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("CSRF-rejected bookmark stored state: %v", err)
		}

		topicPage := wf.alice.get(topicPath)
		if topicPage.Code != http.StatusOK {
			t.Fatalf("topic page status = %d, body = %s", topicPage.Code, topicPage.Body.String())
		}
		assertDocumentNonce(t, topicPage)
		mustContainAll(t, topicPage.Body.String(),
			`id="topic-actions"`,
			`action="`+bookmarkPath+`"`,
			`action="`+subscribePath+`"`,
			`data-on:submit="@post(&#39;`+bookmarkPath+`&#39;, {contentType: &#39;form&#39;, retry: &#39;never&#39;})"`,
			"Bookmark",
			"Subscribe",
		)
		mustContainNone(t, topicPage.Body.String(), "Remove bookmark", "Unsubscribe")

		forumPage := wf.alice.get(forumPath)
		if forumPage.Code != http.StatusOK {
			t.Fatalf("forum page status = %d, body = %s", forumPage.Code, forumPage.Body.String())
		}
		mustContainAll(t, forumPage.Body.String(),
			`id="forum-subscribe"`,
			`action="`+forumSubscribePath+`"`,
			"Subscribe",
		)

		bookmarkRec := wf.alice.postForm(bookmarkPath, nil)
		if bookmarkRec.Code != http.StatusSeeOther || bookmarkRec.Header().Get("Location") != topicPath {
			t.Fatalf("bookmark response = %d %q", bookmarkRec.Code, bookmarkRec.Header().Get("Location"))
		}
		if _, err := fx.store.GetBookmark(ctx, wf.aliceID, topic.ID); err != nil {
			t.Fatalf("bookmark not stored: %v", err)
		}
		mustContainAll(t, wf.alice.get(topicPath).Body.String(), "Remove bookmark", "Topic bookmarked.")
		subscriptionsRec := wf.alice.postForm(subscribePath, nil)
		if subscriptionsRec.Code != http.StatusSeeOther || subscriptionsRec.Header().Get("Location") != topicPath {
			t.Fatalf("subscribe response = %d %q", subscriptionsRec.Code, subscriptionsRec.Header().Get("Location"))
		}
		if _, err := fx.store.GetTopicSubscription(ctx, wf.aliceID, topic.ID); err != nil {
			t.Fatalf("topic subscription not stored: %v", err)
		}
		mustContainAll(t, wf.alice.get(topicPath).Body.String(), "Unsubscribe", "Subscribed to topic.")

		forumSubRec := wf.alice.postForm(forumSubscribePath, nil)
		if forumSubRec.Code != http.StatusSeeOther || forumSubRec.Header().Get("Location") != forumPath {
			t.Fatalf("forum subscribe response = %d %q", forumSubRec.Code, forumSubRec.Header().Get("Location"))
		}
		if _, err := fx.store.GetForumSubscription(ctx, wf.aliceID, board.ID); err != nil {
			t.Fatalf("forum subscription not stored: %v", err)
		}
		mustContainAll(t, wf.alice.get(forumPath).Body.String(), "Unsubscribe", "Subscribed to forum.")

		bookmarksPage := wf.alice.get("/bookmarks")
		if bookmarksPage.Code != http.StatusOK {
			t.Fatalf("bookmarks page status = %d, body = %s", bookmarksPage.Code, bookmarksPage.Body.String())
		}
		if got := bookmarksPage.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("bookmarks Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		mustContainAll(t, bookmarksPage.Body.String(),
			"<h1>Bookmarks</h1>",
			topic.Title,
			`href="`+topicPath+`"`,
			`href="`+forumPath+`"`,
			board.Title,
		)
		subscriptionsPage := wf.alice.get("/subscriptions")
		if subscriptionsPage.Code != http.StatusOK {
			t.Fatalf("subscriptions page status = %d, body = %s", subscriptionsPage.Code, subscriptionsPage.Body.String())
		}
		mustContainAll(t, subscriptionsPage.Body.String(),
			"<h1>Subscriptions</h1>",
			topic.Title,
			board.Title,
			`href="`+topicPath+`"`,
			`href="`+forumPath+`"`,
		)

		// Toggling again removes the bookmark and subscription.
		if rec := wf.alice.postForm(bookmarkPath, nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("remove bookmark status = %d", rec.Code)
		}
		if _, err := fx.store.GetBookmark(ctx, wf.aliceID, topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("bookmark after removal = %v, want ErrNotFound", err)
		}
		if rec := wf.alice.postForm(subscribePath, nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("unsubscribe topic status = %d", rec.Code)
		}
		if _, err := fx.store.GetTopicSubscription(ctx, wf.aliceID, topic.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("topic subscription after removal = %v, want ErrNotFound", err)
		}
		if rec := wf.alice.postForm(forumSubscribePath, nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("unsubscribe forum status = %d", rec.Code)
		}
		emptySubscriptions := wf.alice.get("/subscriptions")
		mustContainAll(t, emptySubscriptions.Body.String(), "No subscribed topics yet.", "No subscribed forums yet.")

		// Datastar toggles patch the action fragments without redirecting.
		datastarSub := postDatastarForm(wf.alice, subscribePath, nil)
		if datastarSub.Code != http.StatusOK {
			t.Fatalf("Datastar subscribe status = %d, body = %s", datastarSub.Code, datastarSub.Body.String())
		}
		if got := datastarSub.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
			t.Fatalf("Datastar subscribe Content-Type = %q", got)
		}
		mustContainAll(t, datastarSub.Body.String(),
			"datastar-patch-elements",
			`id="topic-actions"`,
			"Subscribed to topic.",
			"Unsubscribe",
		)
		if _, err := fx.store.GetTopicSubscription(ctx, wf.aliceID, topic.ID); err != nil {
			t.Fatalf("Datastar subscribe did not store state: %v", err)
		}
		datastarForum := postDatastarForm(wf.alice, forumSubscribePath, nil)
		if datastarForum.Code != http.StatusOK {
			t.Fatalf("Datastar forum subscribe status = %d, body = %s", datastarForum.Code, datastarForum.Body.String())
		}
		mustContainAll(t, datastarForum.Body.String(),
			"datastar-patch-elements",
			`id="forum-subscribe"`,
			"Subscribed to forum.",
			"Unsubscribe",
		)

		// Missing, hidden, and malformed resources do not create state.
		for _, path := range []string{
			"/topics/999999/bookmark",
			"/topics/999999/subscribe",
			"/forums/999999/subscribe",
			"/topics/" + strconv.FormatInt(hiddenTopic.ID, 10) + "/bookmark",
			"/topics/" + strconv.FormatInt(hiddenTopic.ID, 10) + "/subscribe",
			"/forums/" + strconv.FormatInt(wf.board.Forums["hidden"].ID, 10) + "/subscribe",
		} {
			if rec := wf.alice.postForm(path, nil); rec.Code != http.StatusNotFound {
				t.Errorf("POST %s status = %d, want 404", path, rec.Code)
			}
		}
		for _, path := range []string{"/topics/abc/bookmark", "/topics/0/subscribe", "/forums/abc/subscribe"} {
			if rec := wf.alice.postForm(path, nil); rec.Code != http.StatusNotFound {
				t.Errorf("POST %s status = %d, want 404", path, rec.Code)
			}
		}

		// Unverified members may still bookmark and subscribe.
		fx.registerUser(t, "unverified-community@example.com", "unverifiedcommunity", testboard.TestPassword, false)
		unverified := loginAccountClient(t, fx, "unverified-community@example.com", testboard.TestPassword)
		if rec := unverified.postForm(bookmarkPath, nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("unverified bookmark status = %d, body = %s", rec.Code, rec.Body.String())
		}
		unverifiedID := fx.userIDByUsername(t, "unverifiedcommunity")
		if _, err := fx.store.GetBookmark(ctx, unverifiedID, topic.ID); err != nil {
			t.Fatalf("unverified bookmark not stored: %v", err)
		}
		if rec := unverified.postForm(subscribePath, nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("unverified subscribe status = %d", rec.Code)
		}
		if _, err := fx.store.GetTopicSubscription(ctx, unverifiedID, topic.ID); err != nil {
			t.Fatalf("unverified subscription not stored: %v", err)
		}
	})
}

func TestNotificationsHTTPBadgeAndReadActions(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		board := wf.board.Forums["general"]
		topic, _ := createHTTPTopic(t, wf, board, "HTTP notification topic", "First")
		topicPath := topicHref(topic)
		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)

		mentionRec := bob.postForm("/t/"+strconv.FormatInt(topic.ID, 10)+"/replies", url.Values{
			"body": {"@alice hello there"},
		})
		if mentionRec.Code != http.StatusSeeOther {
			t.Fatalf("mention reply status = %d, body = %s", mentionRec.Code, mentionRec.Body.String())
		}
		replyRec := bob.postForm("/t/"+strconv.FormatInt(topic.ID, 10)+"/replies", url.Values{
			"body": {"plain reply"},
		})
		if replyRec.Code != http.StatusSeeOther {
			t.Fatalf("plain reply status = %d, body = %s", replyRec.Code, replyRec.Body.String())
		}
		mentionPostID := postIDFromLocation(t, mentionRec.Header().Get("Location"))
		replyPostID := postIDFromLocation(t, replyRec.Header().Get("Location"))

		notifications, err := fx.store.ListNotificationsByUser(ctx, wf.aliceID)
		if err != nil || len(notifications) != 2 {
			t.Fatalf("alice notifications = %+v, %v", notifications, err)
		}
		byKind := make(map[string]store.Notification, len(notifications))
		for _, item := range notifications {
			byKind[item.Kind] = item
		}
		mentionNotice, ok := byKind[store.NotificationKindMention]
		if !ok {
			t.Fatalf("missing mention notification: %+v", notifications)
		}
		replyNotice, ok := byKind[store.NotificationKindReply]
		if !ok {
			t.Fatalf("missing reply notification: %+v", notifications)
		}

		home := wf.alice.get("/")
		if home.Code != http.StatusOK {
			t.Fatalf("alice home status = %d, body = %s", home.Code, home.Body.String())
		}
		assertDocumentNonce(t, home)
		mustContainAll(t, home.Body.String(),
			`id="notification-badge"`,
			`aria-label="2 unread notifications"`,
			`href="/notifications"`,
		)

		page := wf.alice.get("/notifications")
		if page.Code != http.StatusOK {
			t.Fatalf("notifications page status = %d, body = %s", page.Code, page.Body.String())
		}
		if got := page.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("notifications Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, page)
		mustContainAll(t, page.Body.String(),
			"<h1>Notifications</h1>",
			"2 notifications",
			"2 unread",
			"bob mentioned you in HTTP notification topic.",
			"bob replied to HTTP notification topic.",
			"Mention",
			"Reply",
			"Unread",
			"Mark read",
			"Mark all read",
			`action="/notifications/`+strconv.FormatInt(mentionNotice.ID, 10)+`/read"`,
			`action="/notifications/`+strconv.FormatInt(replyNotice.ID, 10)+`/read"`,
			`action="/notifications/read-all"`,
			`href="/p/`+strconv.FormatInt(mentionPostID, 10)+`"`,
			`href="/p/`+strconv.FormatInt(replyPostID, 10)+`"`,
		)
		_ = topicPath

		readPath := "/notifications/" + strconv.FormatInt(mentionNotice.ID, 10) + "/read"
		if rec := wf.alice.postFormWithoutToken(readPath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("mark read without CSRF status = %d, want 403", rec.Code)
		}
		if got, err := fx.store.GetNotificationByID(ctx, mentionNotice.ID); err != nil || got.ReadAt != nil {
			t.Fatalf("CSRF-rejected mark read stored state: %+v, %v", got, err)
		}
		if rec := bob.postForm(readPath, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("foreign mark read status = %d, want 404", rec.Code)
		}
		if rec := wf.alice.postForm("/notifications/999999/read", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("missing notification status = %d, want 404", rec.Code)
		}
		if rec := wf.alice.postForm("/notifications/abc/read", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("malformed notification status = %d, want 404", rec.Code)
		}

		readRec := wf.alice.postForm(readPath, nil)
		if readRec.Code != http.StatusSeeOther || readRec.Header().Get("Location") != "/notifications" {
			t.Fatalf("mark read response = %d %q", readRec.Code, readRec.Header().Get("Location"))
		}
		if got, err := fx.store.GetNotificationByID(ctx, mentionNotice.ID); err != nil || got.ReadAt == nil {
			t.Fatalf("mark read did not persist: %+v, %v", got, err)
		}
		afterOne := wf.alice.get("/notifications")
		mustContainAll(t, afterOne.Body.String(), "Notification marked as read.", "1 unread")
		if strings.Count(afterOne.Body.String(), `aria-label="Unread notification"`) != 1 {
			t.Fatalf("unread badge count after one read = %d", strings.Count(afterOne.Body.String(), `aria-label="Unread notification"`))
		}

		// Mark the remaining notification read through Datastar; the panel and
		// navigation badge patch together.
		datastarReadPath := "/notifications/" + strconv.FormatInt(replyNotice.ID, 10) + "/read"
		datastarRead := postDatastarForm(wf.alice, datastarReadPath, url.Values{"return_page": {"1"}})
		if datastarRead.Code != http.StatusOK {
			t.Fatalf("Datastar mark read status = %d, body = %s", datastarRead.Code, datastarRead.Body.String())
		}
		if got := datastarRead.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/event-stream") {
			t.Fatalf("Datastar mark read Content-Type = %q", got)
		}
		mustContainAll(t, datastarRead.Body.String(),
			"datastar-patch-elements",
			"Notification marked as read.",
			`id="notifications-panel"`,
			`id="notification-badge"`,
			"0 unread",
			`aria-label="No unread notifications"`,
		)
		if got, err := fx.store.GetNotificationByID(ctx, replyNotice.ID); err != nil || got.ReadAt == nil {
			t.Fatalf("Datastar mark read did not persist: %+v, %v", got, err)
		}
		allReadHome := wf.alice.get("/")
		mustContainAll(t, allReadHome.Body.String(), `aria-label="No unread notifications"`)
		mustContainNone(t, allReadHome.Body.String(), `aria-label="2 unread notifications"`)

		// A new notification raises the badge; mark-all-read patches it back down.
		thirdRec := bob.postForm("/t/"+strconv.FormatInt(topic.ID, 10)+"/replies", url.Values{
			"body": {"another reply"},
		})
		if thirdRec.Code != http.StatusSeeOther {
			t.Fatalf("third reply status = %d", thirdRec.Code)
		}
		mustContainAll(t, wf.alice.get("/").Body.String(), `aria-label="1 unread notifications"`)
		markAll := postDatastarForm(wf.alice, "/notifications/read-all", url.Values{"return_page": {"1"}})
		if markAll.Code != http.StatusOK {
			t.Fatalf("Datastar mark all status = %d, body = %s", markAll.Code, markAll.Body.String())
		}
		mustContainAll(t, markAll.Body.String(),
			"datastar-patch-elements",
			"All notifications marked as read.",
			`aria-label="No unread notifications"`,
		)
		remaining, err := fx.store.ListNotificationsByUser(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range remaining {
			if item.ReadAt == nil {
				t.Fatalf("mark all left unread notification: %+v", item)
			}
		}
		if rec := wf.alice.get("/notifications?page=999"); rec.Code != http.StatusNotFound {
			t.Fatalf("out-of-range notifications page status = %d, want 404", rec.Code)
		}
	})
}

func TestMarkdownPreviewMentionsHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		bobID := wf.bobID
		rec := wf.alice.postForm("/markdown/preview", url.Values{
			"body": {"Hello @bob and @missing and `@bob`"},
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("preview status = %d, body = %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		want := `<a href="/u/` + bobID + `-bob">@bob</a>`
		if strings.Count(body, want) != 1 {
			t.Fatalf("preview mention link count != 1: %s", body)
		}
		for _, wantText := range []string{"@missing", "<code>@bob</code>"} {
			if !strings.Contains(body, wantText) {
				t.Fatalf("preview missing %q: %s", wantText, body)
			}
		}
	})
}

type failingNotificationBadgeStore struct {
	store.Store
	countCalls int
}

func (s *failingNotificationBadgeStore) CountVisibleUnreadNotifications(context.Context, store.NotificationScope) (int64, error) {
	s.countCalls++
	return 0, errors.New("notification count unavailable")
}

func TestUnreadBadgeFailureKeepsSignedInPageAvailable(t *testing.T) {
	fx := newBoardFixture(t)
	st := &failingNotificationBadgeStore{Store: fx.store}
	handler, err := NewHandler(Config{BaseURL: testBaseURL, Store: st, Logger: discardTestLogger()})
	if err != nil {
		t.Fatal(err)
	}
	fx.handler = handler
	page := fx.get(fx.registeredViewer(), "/")
	if page.Code != http.StatusOK || st.countCalls != 1 {
		t.Fatalf("signed-in home status = %d and unread queries = %d, want 200 and 1", page.Code, st.countCalls)
	}
	mustContainAll(t, page.Body.String(), `href="/notifications"`, `aria-label="No unread notifications"`)
}
