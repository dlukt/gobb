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
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

type writeFixture struct {
	t       *testing.T
	acct    *accountFixture
	board   *testboard.Fixture
	alice   *accountClient
	aliceID string
	bobID   string
}

func newWriteFixture(t *testing.T, fx *accountFixture) *writeFixture {
	t.Helper()
	board := testboard.New(t, fx.harness)
	ctx := context.Background()
	token := fx.mailer.waitToken(t, "verification", "alice@example.com", 1)
	if _, err := fx.harness.Auth.VerifyEmail(ctx, core.VerifyEmailCommand{Token: token}); err != nil {
		t.Fatalf("verify alice: %v", err)
	}
	client := newAccountClient(fx)
	rec := client.postForm("/login", url.Values{
		"email":    {"alice@example.com"},
		"password": {testboard.TestPassword},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("alice login status = %d, body = %s", rec.Code, rec.Body.String())
	}
	fx.limiter.reset()
	return &writeFixture{
		t:       t,
		acct:    fx,
		board:   board,
		alice:   client,
		aliceID: board.Users["alice"].ID,
		bobID:   board.Users["bob"].ID,
	}
}

func (wf *writeFixture) createForum(slug string, archived bool) store.Forum {
	wf.t.Helper()
	ctx := context.Background()
	board, err := wf.board.Store.CreateForum(ctx, store.Forum{
		CategoryID: wf.board.Categories["general"].ID,
		Title:      slug,
		Slug:       slug,
		IsArchived: archived,
	})
	if err != nil {
		wf.t.Fatalf("CreateForum(%s): %v", slug, err)
	}
	registered := wf.board.Groups["registered"]
	for _, permission := range []forum.Permission{
		forum.PermissionView, forum.PermissionPostTopic, forum.PermissionReply, forum.PermissionAttach,
	} {
		if err := wf.board.Store.EnsureForumPermission(ctx, board.ID, registered.ID, string(permission)); err != nil {
			wf.t.Fatalf("grant %s: %v", permission, err)
		}
	}
	return board
}

func (wf *writeFixture) createLockedTopic(board store.Forum) (store.Topic, store.Post) {
	wf.t.Helper()
	ctx := context.Background()
	topic, err := wf.board.Store.CreateTopic(ctx, store.Topic{
		ForumID:        board.ID,
		AuthorUserID:   wf.aliceID,
		Title:          "Locked topic",
		Slug:           "locked-topic-" + strconv.FormatInt(time.Now().UnixNano(), 10),
		IsLocked:       true,
		NextPostNumber: 2,
	})
	if err != nil {
		wf.t.Fatal(err)
	}
	post, err := wf.board.Store.CreatePost(ctx, store.Post{
		TopicID:      topic.ID,
		ForumID:      board.ID,
		AuthorUserID: wf.aliceID,
		PostNumber:   1,
		BodyMD:       "Locked body",
		BodyHTML:     "<p>Locked body</p>",
	})
	if err != nil {
		wf.t.Fatal(err)
	}
	return topic, post
}

func topicIDFromLocation(t *testing.T, location string) int64 {
	t.Helper()
	path, _, _ := strings.Cut(location, "#")
	query := ""
	if before, after, ok := strings.Cut(path, "?"); ok {
		path, query = before, after
	}
	_ = query
	segment := strings.TrimPrefix(path, "/t/")
	id, _, ok := parseIDSlug(segment)
	if !ok {
		t.Fatalf("parse topic location %q", location)
	}
	return id
}

func postIDFromLocation(t *testing.T, location string) int64 {
	t.Helper()
	_, fragment, ok := strings.Cut(location, "#post-")
	if !ok {
		t.Fatalf("location %q has no post fragment", location)
	}
	id, err := strconv.ParseInt(fragment, 10, 64)
	if err != nil {
		t.Fatalf("parse post location %q: %v", location, err)
	}
	return id
}

func TestNewTopicWriteFlowHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		general := wf.board.Forums["general"]
		generalPath := forumHref(general)

		guest := newAccountClient(fx)
		if rec := guest.get("/new-topic?forum=" + strconv.FormatInt(general.ID, 10)); rec.Code != http.StatusForbidden {
			t.Fatalf("guest GET new-topic status = %d, want 403", rec.Code)
		}
		if rec := guest.postForm("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{"title": {"Guest"}, "body": {"Body"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST create topic status = %d, want 403", rec.Code)
		}
		if rec := wf.alice.get("/new-topic"); rec.Code != http.StatusBadRequest {
			t.Fatalf("GET new-topic missing forum status = %d, want 400", rec.Code)
		}
		if rec := wf.alice.get("/new-topic?forum=999999"); rec.Code != http.StatusNotFound {
			t.Fatalf("GET new-topic missing forum status = %d, want 404", rec.Code)
		}
		if rec := wf.alice.get("/new-topic?forum=" + strconv.FormatInt(wf.board.Forums["private"].ID, 10)); rec.Code != http.StatusForbidden {
			t.Fatalf("GET new-topic permission denied status = %d, want 403", rec.Code)
		}
		archived := wf.createForum("archived-http", true)
		if rec := wf.alice.get("/new-topic?forum=" + strconv.FormatInt(archived.ID, 10)); rec.Code != http.StatusForbidden {
			t.Fatalf("GET archived new-topic status = %d, want 403", rec.Code)
		}
		if rec := wf.alice.postForm("/f/"+strconv.FormatInt(archived.ID, 10)+"/topics", url.Values{"title": {"No"}, "body": {"No"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("POST archived create topic status = %d, want 403", rec.Code)
		}

		form := wf.alice.get("/new-topic?forum=" + strconv.FormatInt(general.ID, 10))
		if form.Code != http.StatusOK {
			t.Fatalf("GET new-topic status = %d, body = %s", form.Code, form.Body.String())
		}
		if got := form.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("new-topic Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, form)
		mustContainAll(t, form.Body.String(),
			"<h1>New topic</h1>",
			`action="/f/`+strconv.FormatInt(general.ID, 10)+`/topics"`,
			`name="title"`,
			`name="body"`,
			`name="csrf_token"`,
			`id="new-topic-form"`,
			`id="markdown-preview"`,
			`data-on:input__debounce.300ms="@post('/markdown/preview', {contentType: 'form', retry: 'never'})"`,
			"Preview",
			"Create topic",
			`href="`+generalPath+`"`,
		)

		topicsBefore := general.TopicCount
		noCSRF := wf.alice.postFormWithoutToken("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{
			"title": {"No CSRF"}, "body": {"Body"},
		})
		if noCSRF.Code != http.StatusForbidden {
			t.Fatalf("create topic without CSRF status = %d, want 403", noCSRF.Code)
		}

		invalid := wf.alice.postForm("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{
			"title": {"   "}, "body": {"draft **body**"},
		})
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("invalid create topic status = %d, body = %s", invalid.Code, invalid.Body.String())
		}
		mustContainAll(t, invalid.Body.String(), "Enter a topic title.", "draft **body**")
		mustContainNone(t, invalid.Body.String(), "Enter a message.")

		profileBefore, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		valid := wf.alice.postForm("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{
			"title": {"First HTTP topic"},
			"body":  {"**Hello** <script>alert(1)</script> [x](javascript:alert(1))"},
		})
		if valid.Code != http.StatusSeeOther {
			t.Fatalf("create topic status = %d, body = %s", valid.Code, valid.Body.String())
		}
		location := valid.Header().Get("Location")
		if !strings.HasPrefix(location, "/t/") || !strings.HasSuffix(location, "-first-http-topic") {
			t.Fatalf("create topic Location = %q", location)
		}
		topicID := topicIDFromLocation(t, location)
		topic, err := fx.store.GetTopicByID(ctx, topicID)
		if err != nil {
			t.Fatal(err)
		}
		if topic.Slug != "first-http-topic" || topic.ReplyCount != 0 ||
			topic.NextPostNumber != 2 || topic.LastPostID == nil {
			t.Fatalf("created topic = %+v", topic)
		}
		posts, err := fx.store.ListPostsByTopic(ctx, topicID, 10, 0)
		if err != nil || len(posts) != 1 {
			t.Fatalf("created posts = %+v, err=%v", posts, err)
		}
		if posts[0].PostNumber != 1 || !strings.Contains(posts[0].BodyHTML, "<strong>Hello</strong>") ||
			strings.Contains(posts[0].BodyHTML, "<script") ||
			strings.Contains(posts[0].BodyHTML, "javascript:") {
			t.Fatalf("created first post = %+v", posts[0])
		}
		updatedForum, err := fx.store.GetForumByID(ctx, general.ID)
		if err != nil {
			t.Fatal(err)
		}
		if updatedForum.TopicCount != topicsBefore+1 || updatedForum.LastTopicID == nil ||
			*updatedForum.LastTopicID != topicID {
			t.Fatalf("forum after create = %+v, want topic count %d", updatedForum, topicsBefore+1)
		}
		profileAfter, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		if profileAfter.PostCount != profileBefore.PostCount+1 ||
			profileAfter.TopicCount != profileBefore.TopicCount+1 {
			t.Fatalf("profile after create = %+v, before = %+v", profileAfter, profileBefore)
		}
		view := wf.alice.get(location)
		if view.Code != http.StatusOK {
			t.Fatalf("GET created topic status = %d, body = %s", view.Code, view.Body.String())
		}
		mustContainAll(t, view.Body.String(),
			"<h1>First HTTP topic</h1>",
			"<strong>Hello</strong>",
			"Post #1",
			"Post a reply",
			`action="/t/`+strconv.FormatInt(topicID, 10)+`/replies"`,
			`aria-label="Quote post #1"`,
		)
		mustContainNone(t, view.Body.String(), "<script>alert(1)</script>", "javascript:")

		// Duplicate titles get collision suffixes.
		duplicate := wf.alice.postForm("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{
			"title": {"First HTTP topic"}, "body": {"Duplicate body"},
		})
		if duplicate.Code != http.StatusSeeOther {
			t.Fatalf("duplicate create topic status = %d, body = %s", duplicate.Code, duplicate.Body.String())
		}
		if got := duplicate.Header().Get("Location"); !strings.HasSuffix(got, "-first-http-topic-2") {
			t.Fatalf("duplicate Location = %q, want -first-http-topic-2", got)
		}

		// Flood-control hook blocks posts with a 429 and no write.
		fx.limiter.reset()
		fx.limiter.allow = false
		flood := wf.alice.postForm("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{
			"title": {"Flooded"}, "body": {"Body"},
		})
		if flood.Code != http.StatusTooManyRequests {
			t.Fatalf("flooded create topic status = %d, want 429", flood.Code)
		}
		if got := flood.Header().Get("Retry-After"); got != "30" {
			t.Fatalf("flood Retry-After = %q, want 30", got)
		}
		call := fx.limiter.lastCall()
		if call.key != "posting:user:"+wf.aliceID || call.limit != 1 || call.window != 30*time.Second {
			t.Fatalf("flood limiter call = %+v", call)
		}
		if got, err := fx.store.GetTopicBySlug(ctx, general.ID, "flooded"); !errors.Is(err, store.ErrNotFound) || got.ID != 0 {
			t.Fatalf("flooded topic persisted: %+v, %v", got, err)
		}
		fx.limiter.allow = true
		fx.limiter.reset()

		// Unverified accounts remain blocked from the forms and POSTs.
		fx.registerUser(t, "unverified-write@example.com", "unverifiedwrite", "TestPassword123!", false)
		unverified := newAccountClient(fx)
		if rec := unverified.postForm("/login", url.Values{
			"email": {"unverified-write@example.com"}, "password": {"TestPassword123!"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("unverified login status = %d", rec.Code)
		}
		if rec := unverified.get("/new-topic?forum=" + strconv.FormatInt(general.ID, 10)); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified GET new-topic status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}
		if rec := unverified.postForm("/f/"+strconv.FormatInt(general.ID, 10)+"/topics", url.Values{"title": {"No"}, "body": {"No"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified POST create topic status = %d, want 403", rec.Code)
		}
	})
}

func TestReplyWriteFlowHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		recent := wf.board.Topics["recent"]
		firstPost := wf.board.Posts["recent-1"]
		recentHref := topicHref(recent)
		replyPath := "/t/" + strconv.FormatInt(recent.ID, 10) + "/replies"

		quote := wf.alice.get(recentHref + "?quote=" + strconv.FormatInt(firstPost.ID, 10))
		if quote.Code != http.StatusOK {
			t.Fatalf("GET quote topic status = %d, body = %s", quote.Code, quote.Body.String())
		}
		mustContainAll(t, quote.Body.String(),
			`id="reply-form"`,
			`action="`+replyPath+`"`,
			"&gt; **alice wrote:**",
			"&gt; Body for Recent discussion",
			`name="reply_to_post_id" value="`+strconv.FormatInt(firstPost.ID, 10)+`"`,
			`aria-label="Quote post #1"`,
			`aria-label="Quote post #2"`,
		)
		crossTopicQuote := wf.alice.get(recentHref + "?quote=" + strconv.FormatInt(wf.board.Posts["pinned-1"].ID, 10))
		if crossTopicQuote.Code != http.StatusOK {
			t.Fatalf("GET cross-topic quote status = %d", crossTopicQuote.Code)
		}
		mustContainNone(t, crossTopicQuote.Body.String(), `name="reply_to_post_id"`, "Body for Pinned rules")
		if rec := wf.alice.get(recentHref + "?quote=abc"); rec.Code != http.StatusOK {
			t.Fatalf("GET invalid quote status = %d", rec.Code)
		}

		guest := newAccountClient(fx)
		guestView := guest.get(recentHref)
		if guestView.Code != http.StatusOK {
			t.Fatalf("guest GET topic status = %d", guestView.Code)
		}
		mustContainAll(t, guestView.Body.String(), "Sign in to reply to this topic.")
		mustContainNone(t, guestView.Body.String(), `id="reply-form"`, "Quote post #")

		// Missing reply permission on a visible forum.
		privateReplyPath := "/t/" + strconv.FormatInt(wf.board.Topics["private"].ID, 10) + "/replies"
		if rec := wf.alice.postForm(privateReplyPath, url.Values{"body": {"Nope"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("permissionless reply status = %d, want 403", rec.Code)
		}
		privateView := wf.alice.get(topicHref(wf.board.Topics["private"]))
		if privateView.Code != http.StatusOK {
			t.Fatalf("private topic view status = %d", privateView.Code)
		}
		mustContainNone(t, privateView.Body.String(), `id="reply-form"`)

		lockedBoard := wf.createForum("locked-http", false)
		lockedTopic, _ := wf.createLockedTopic(lockedBoard)
		lockedView := wf.alice.get(topicHref(lockedTopic))
		if lockedView.Code != http.StatusOK {
			t.Fatalf("locked topic view status = %d", lockedView.Code)
		}
		mustContainAll(t, lockedView.Body.String(), "This topic is locked and no longer accepts replies.")
		mustContainNone(t, lockedView.Body.String(), `id="reply-form"`)
		if rec := wf.alice.postForm("/t/"+strconv.FormatInt(lockedTopic.ID, 10)+"/replies", url.Values{"body": {"Nope"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("locked reply status = %d, want 403", rec.Code)
		}
		if count, err := fx.store.CountPostsByTopic(ctx, lockedTopic.ID); err != nil || count != 1 {
			t.Fatalf("locked topic posts = %d, err = %v, want 1 (only the first post)", count, err)
		}

		archivedBoard := wf.createForum("archived-replies", true)
		archivedTopic, err := fx.store.CreateTopic(ctx, store.Topic{
			ForumID:      archivedBoard.ID,
			AuthorUserID: wf.aliceID,
			Title:        "Archived topic",
			Slug:         "archived-topic",
		})
		if err != nil {
			t.Fatal(err)
		}
		archivedView := wf.alice.get(topicHref(archivedTopic))
		if archivedView.Code != http.StatusOK {
			t.Fatalf("archived topic view status = %d", archivedView.Code)
		}
		mustContainAll(t, archivedView.Body.String(), "This forum is archived and no longer accepts replies.")
		mustContainNone(t, archivedView.Body.String(), `id="reply-form"`)
		if rec := wf.alice.postForm("/t/"+strconv.FormatInt(archivedTopic.ID, 10)+"/replies", url.Values{"body": {"Nope"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("archived reply status = %d, want 403", rec.Code)
		}

		beforeTopic, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		beforeForum, err := fx.store.GetForumByID(ctx, recent.ForumID)
		if err != nil {
			t.Fatal(err)
		}
		beforeProfile, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		noCSRF := wf.alice.postFormWithoutToken(replyPath, url.Values{"body": {"No CSRF"}})
		if noCSRF.Code != http.StatusForbidden {
			t.Fatalf("reply without CSRF status = %d, want 403", noCSRF.Code)
		}
		invalid := wf.alice.postForm(replyPath, url.Values{"body": {"   "}})
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("empty reply status = %d, body = %s", invalid.Code, invalid.Body.String())
		}
		mustContainAll(t, invalid.Body.String(), "Enter a message.", `id="reply-form"`)
		invalidQuote := wf.alice.postForm(replyPath, url.Values{
			"body": {"draft reply"}, "reply_to_post_id": {"abc"},
		})
		if invalidQuote.Code != http.StatusBadRequest {
			t.Fatalf("invalid quote reply status = %d, body = %s", invalidQuote.Code, invalidQuote.Body.String())
		}
		mustContainAll(t, invalidQuote.Body.String(), "The quoted post could not be found.", "draft reply")

		valid := wf.alice.postForm(replyPath, url.Values{
			"body":             {"Reply **one** <script>alert(2)</script>"},
			"reply_to_post_id": {strconv.FormatInt(firstPost.ID, 10)},
		})
		if valid.Code != http.StatusSeeOther {
			t.Fatalf("valid reply status = %d, body = %s", valid.Code, valid.Body.String())
		}
		location := valid.Header().Get("Location")
		postID := postIDFromLocation(t, location)
		if !strings.HasPrefix(location, recentHref+"#post-") {
			t.Fatalf("reply Location = %q, want %q#post-...", location, recentHref)
		}
		posts, err := fx.store.ListPostsByTopic(ctx, recent.ID, 20, 0)
		if err != nil {
			t.Fatal(err)
		}
		lastPost := posts[len(posts)-1]
		if lastPost.ID != postID || lastPost.PostNumber != 3 ||
			lastPost.ReplyToPostID == nil || *lastPost.ReplyToPostID != firstPost.ID ||
			!strings.Contains(lastPost.BodyHTML, "<strong>one</strong>") ||
			strings.Contains(lastPost.BodyHTML, "<script") {
			t.Fatalf("created reply = %+v", lastPost)
		}
		afterTopic, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterTopic.ReplyCount != beforeTopic.ReplyCount+1 ||
			afterTopic.NextPostNumber != beforeTopic.NextPostNumber+1 ||
			afterTopic.LastPostID == nil || *afterTopic.LastPostID != postID {
			t.Fatalf("topic after reply = %+v, before = %+v", afterTopic, beforeTopic)
		}
		afterForum, err := fx.store.GetForumByID(ctx, recent.ForumID)
		if err != nil {
			t.Fatal(err)
		}
		if afterForum.PostCount != beforeForum.PostCount+1 ||
			afterForum.LastPostID == nil || *afterForum.LastPostID != postID ||
			afterForum.LastTopicID == nil || *afterForum.LastTopicID != recent.ID {
			t.Fatalf("forum after reply = %+v, before = %+v", afterForum, beforeForum)
		}
		afterProfile, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		if afterProfile.PostCount != beforeProfile.PostCount+1 ||
			afterProfile.TopicCount != beforeProfile.TopicCount {
			t.Fatalf("profile after reply = %+v, before = %+v", afterProfile, beforeProfile)
		}
		postView := wf.alice.get(recentHref)
		if postView.Code != http.StatusOK {
			t.Fatalf("topic after reply status = %d", postView.Code)
		}
		mustContainAll(t, postView.Body.String(), "<strong>one</strong>", "Reply posted.")

		// Sequential replies keep increasing post numbers; pagination redirects.
		if err := fx.store.SetSetting(ctx, "pagination.posts_per_page", "2"); err != nil {
			t.Fatal(err)
		}
		second := wf.alice.postForm(replyPath, url.Values{"body": {"Second reply"}})
		if second.Code != http.StatusSeeOther {
			t.Fatalf("second reply status = %d, body = %s", second.Code, second.Body.String())
		}
		secondLocation := second.Header().Get("Location")
		if !strings.HasPrefix(secondLocation, recentHref+"?page=2#post-") {
			t.Fatalf("second reply Location = %q, want page 2 anchor", secondLocation)
		}
		secondID := postIDFromLocation(t, secondLocation)
		secondPost, err := fx.store.GetPostByID(ctx, secondID)
		if err != nil {
			t.Fatal(err)
		}
		if secondPost.PostNumber != 4 {
			t.Fatalf("second reply post number = %d, want 4", secondPost.PostNumber)
		}
		afterSecond, err := fx.store.GetTopicByID(ctx, recent.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterSecond.ReplyCount != afterTopic.ReplyCount+1 ||
			afterSecond.NextPostNumber != afterTopic.NextPostNumber+1 {
			t.Fatalf("topic after second reply = %+v", afterSecond)
		}

		// Flood-control hook applies to replies too.
		fx.limiter.reset()
		fx.limiter.allow = false
		flood := wf.alice.postForm(replyPath, url.Values{"body": {"Flooded reply"}})
		if flood.Code != http.StatusTooManyRequests {
			t.Fatalf("flooded reply status = %d, want 429", flood.Code)
		}
		call := fx.limiter.lastCall()
		if call.key != "posting:user:"+wf.aliceID || call.limit != 1 || call.window != 30*time.Second {
			t.Fatalf("flood limiter call = %+v", call)
		}
		fx.limiter.allow = true
		fx.limiter.reset()
		if count, err := fx.store.CountPostsByTopic(ctx, recent.ID); err != nil || count != 4 {
			t.Fatalf("posts after flooded reply = %d, err = %v", count, err)
		}

		// Unverified accounts cannot reply.
		fx.registerUser(t, "unverified-reply@example.com", "unverifiedreply", "TestPassword123!", false)
		unverified := newAccountClient(fx)
		if rec := unverified.postForm("/login", url.Values{
			"email": {"unverified-reply@example.com"}, "password": {"TestPassword123!"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("unverified login status = %d", rec.Code)
		}
		if rec := unverified.postForm(replyPath, url.Values{"body": {"Nope"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified reply status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}
	})
}

func TestMarkdownPreviewHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		_ = newWriteFixture(t, fx)

		guest := newAccountClient(fx)
		if rec := guest.postForm("/markdown/preview", url.Values{"body": {"**bold**"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest preview status = %d, want 403", rec.Code)
		}

		fx.registerUser(t, "unverified-preview@example.com", "unverifiedpreview", "TestPassword123!", false)
		unverified := newAccountClient(fx)
		if rec := unverified.postForm("/login", url.Values{
			"email": {"unverified-preview@example.com"}, "password": {"TestPassword123!"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("unverified login status = %d", rec.Code)
		}
		if rec := unverified.postForm("/markdown/preview", url.Values{"body": {"**bold**"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified preview status = %d, want 403", rec.Code)
		}

		client := newAccountClient(fx)
		if rec := client.postForm("/login", url.Values{
			"email": {"alice@example.com"}, "password": {testboard.TestPassword},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("alice login status = %d", rec.Code)
		}
		fx.limiter.reset()

		noCSRF := client.postFormWithoutToken("/markdown/preview", url.Values{"body": {"**bold**"}})
		if noCSRF.Code != http.StatusForbidden {
			t.Fatalf("preview without CSRF status = %d, want 403", noCSRF.Code)
		}
		if fx.limiter.callCount() != 0 {
			t.Fatal("preview without CSRF reached the rate limiter")
		}

		preview := client.postForm("/markdown/preview", url.Values{
			"body": {"**bold** <script>alert(1)</script> [bad](javascript:alert(1))"},
		})
		if preview.Code != http.StatusOK {
			t.Fatalf("preview status = %d, body = %s", preview.Code, preview.Body.String())
		}
		if got := preview.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
			t.Fatalf("preview Content-Type = %q", got)
		}
		if got := preview.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("preview Cache-Control = %q, want no-store", got)
		}
		mustContainAll(t, preview.Body.String(),
			`id="markdown-preview"`,
			`aria-live="polite"`,
			"<strong>bold</strong>",
		)
		mustContainNone(t, preview.Body.String(), "<script", "javascript:", "<!DOCTYPE", "<html")
		call := fx.limiter.lastCall()
		if call.key != "markdown_preview:user:"+fx.userIDByUsername(t, "alice") ||
			call.limit != defaultPreviewPerMin || call.window != time.Minute {
			t.Fatalf("preview limiter call = %+v", call)
		}

		empty := client.postForm("/markdown/preview", url.Values{"body": {""}})
		if empty.Code != http.StatusOK {
			t.Fatalf("empty preview status = %d", empty.Code)
		}
		mustContainAll(t, empty.Body.String(), "Preview will appear here.")

		tooLong := client.postForm("/markdown/preview", url.Values{"body": {strings.Repeat("x", forum.MaxPostBodyRunes+1)}})
		if tooLong.Code != http.StatusBadRequest {
			t.Fatalf("too-long preview status = %d, want 400", tooLong.Code)
		}
		if got := tooLong.Header().Get("Cache-Control"); got != "no-store" {
			t.Fatalf("too-long preview Cache-Control = %q, want no-store", got)
		}

		values := url.Values{
			"body":       {"# Heading\n\n- item"},
			"csrf_token": {client.csrfToken},
		}
		req := httptest.NewRequest(http.MethodPost, "/markdown/preview", strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Datastar-Request", "true")
		patch := client.serve(req)
		if patch.Code != http.StatusOK {
			t.Fatalf("Datastar preview status = %d, body = %s", patch.Code, patch.Body.String())
		}
		if got := patch.Header().Get("Datastar-Selector"); got != "#markdown-preview" {
			t.Fatalf("Datastar-Selector = %q", got)
		}
		if got := patch.Header().Get("Datastar-Mode"); got != "outer" {
			t.Fatalf("Datastar-Mode = %q", got)
		}
		mustContainAll(t, patch.Body.String(), "<h1>Heading</h1>", "<li>item</li>", `id="markdown-preview"`)

		// JSON signal payloads with the CSRF header are also accepted.
		jsonReq := httptest.NewRequest(http.MethodPost, "/markdown/preview", strings.NewReader(`{"body":"*emphasis*"}`))
		jsonReq.Header.Set("Content-Type", "application/json")
		jsonReq.Header.Set("Datastar-Request", "true")
		jsonReq.Header.Set("X-CSRF-Token", client.csrfToken)
		jsonPatch := client.serve(jsonReq)
		if jsonPatch.Code != http.StatusOK {
			t.Fatalf("JSON preview status = %d, body = %s", jsonPatch.Code, jsonPatch.Body.String())
		}
		mustContainAll(t, jsonPatch.Body.String(), "<em>emphasis</em>")

		// Rate limit hook rejects with 429 and honors setting overrides.
		fx.limiter.reset()
		fx.limiter.allow = false
		limited := client.postForm("/markdown/preview", url.Values{"body": {"**x**"}})
		if limited.Code != http.StatusTooManyRequests {
			t.Fatalf("limited preview status = %d, want 429", limited.Code)
		}
		if got := limited.Header().Get("Retry-After"); got != "60" {
			t.Fatalf("limited Retry-After = %q, want 60", got)
		}
		call = fx.limiter.lastCall()
		if call.key != "markdown_preview:user:"+fx.userIDByUsername(t, "alice") || call.limit != defaultPreviewPerMin {
			t.Fatalf("limited limiter call = %+v", call)
		}
		fx.limiter.reset()
		fx.limiter.allow = true
		if err := fx.store.SetSetting(context.Background(), "rate_limit.markdown_preview_per_minute", "2"); err != nil {
			t.Fatal(err)
		}
		if rec := client.postForm("/markdown/preview", url.Values{"body": {"ok"}}); rec.Code != http.StatusOK {
			t.Fatalf("override preview status = %d", rec.Code)
		}
		if call := fx.limiter.lastCall(); call.limit != 2 {
			t.Fatalf("override preview limiter call = %+v, want limit 2", call)
		}
	})
}
