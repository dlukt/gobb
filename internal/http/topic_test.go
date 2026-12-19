package http

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/store"
)

func createTopicWithPosts(t *testing.T, fx *boardFixture, forumKey, title, slug, authorID string, postCount int) (store.Topic, []store.Post) {
	t.Helper()
	ctx := context.Background()
	topic, err := fx.store.CreateTopic(ctx, store.Topic{
		ForumID:          fx.forums[forumKey].ID,
		AuthorUserID:     authorID,
		Title:            title,
		Slug:             slug,
		LastPostAt:       &fx.base,
		LastPosterUserID: &authorID,
		CreatedAt:        fx.base,
		UpdatedAt:        fx.base,
	})
	if err != nil {
		t.Fatalf("CreateTopic(%q): %v", title, err)
	}
	posts := make([]store.Post, 0, postCount)
	for i := 1; i <= postCount; i++ {
		postAuthor := authorID
		if i%2 == 0 {
			postAuthor = fx.bobID
		}
		created := fx.base.Add(time.Duration(i) * time.Minute)
		post, err := fx.store.CreatePost(ctx, store.Post{
			TopicID:      topic.ID,
			ForumID:      fx.forums[forumKey].ID,
			AuthorUserID: postAuthor,
			PostNumber:   int64(i),
			BodyMD:       "Entry " + strconv.Itoa(i),
			BodyHTML:     "<p>Entry " + strconv.Itoa(i) + "</p>",
			CreatedAt:    created,
			UpdatedAt:    created,
		})
		if err != nil {
			t.Fatalf("CreatePost(%q #%d): %v", title, i, err)
		}
		posts = append(posts, post)
	}
	return topic, posts
}

func userCreatedAt(t *testing.T, fx *boardFixture, userID string) time.Time {
	t.Helper()
	var raw string
	if err := fx.harness.DB.SQLite.QueryRowContext(context.Background(),
		`SELECT created_at FROM users WHERE id = ?`, userID).Scan(&raw); err != nil {
		t.Fatalf("query user created_at: %v", err)
	}
	created, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		t.Fatalf("parse user created_at %q: %v", raw, err)
	}
	return created.UTC()
}

func TestTopicViewRendersPostsAndAuthorPanel(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	if _, err := fx.store.EnsureUserProfile(ctx, fx.aliceID); err != nil {
		t.Fatalf("EnsureUserProfile: %v", err)
	}
	if _, err := fx.harness.DB.SQLite.ExecContext(ctx,
		`UPDATE user_profiles SET post_count = 42 WHERE user_id = ?`, fx.aliceID); err != nil {
		t.Fatalf("update alice post_count: %v", err)
	}

	recent := fx.topics["recent"]
	href := topicHref(recent)
	rec := fx.get(nil, href)
	if rec.Code != http.StatusOK {
		t.Fatalf("guest topic status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	firstPost := fx.posts["recent-1"]
	secondPost := fx.posts["recent-2"]
	firstAnchor := `id="post-` + strconv.FormatInt(firstPost.ID, 10) + `"`
	secondAnchor := `id="post-` + strconv.FormatInt(secondPost.ID, 10) + `"`
	aliceJoined := userCreatedAt(t, fx, fx.aliceID).Format(defaultDateFormat)
	bobJoined := userCreatedAt(t, fx, fx.bobID).Format(defaultDateFormat)
	mustContainAll(t, body,
		"<h1>Recent discussion</h1>",
		`aria-label="Breadcrumb"`,
		`href="`+categoryHref(fx.categories["general"])+`"`,
		`href="`+forumHref(fx.forums["general"])+`"`,
		`aria-current="page"`,
		firstAnchor,
		secondAnchor,
		`href="/p/`+strconv.FormatInt(firstPost.ID, 10)+`"`,
		`href="/p/`+strconv.FormatInt(secondPost.ID, 10)+`"`,
		`aria-label="Permalink to post #1"`,
		`aria-label="Permalink to post #2"`,
		"Post #1",
		"Post #2",
		"<p>Body for Recent discussion</p>",
		"<p>Reply</p>",
		`href="/u/`+fx.aliceID+`-alice"`,
		`href="/u/`+fx.bobID+`-bob"`,
		">A</span>",
		">B</span>",
		"Junior Member",
		"New Member",
		"42",
		aliceJoined,
		bobJoined,
		`<link rel="canonical" href="`+testBaseURL+href+`">`,
	)
	if strings.Index(body, firstAnchor) > strings.Index(body, secondAnchor) {
		t.Fatal("topic posts are not rendered in chronological order")
	}
	mustContainNone(t, body, "Pinned", "Locked")
}

func TestTopicViewPinnedLockedEditedAndSanitized(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	editedAt := fx.base.Add(15 * time.Minute)
	topic, err := fx.store.CreateTopic(ctx, store.Topic{
		ForumID:          fx.forums["general"].ID,
		AuthorUserID:     fx.aliceID,
		Title:            `<script>alert(1)</script> Announcement <b>rules</b>`,
		Slug:             "announcement-rules",
		IsPinned:         true,
		IsLocked:         true,
		LastPostAt:       &editedAt,
		LastPosterUserID: &fx.aliceID,
		CreatedAt:        fx.base,
		UpdatedAt:        editedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	post, err := fx.store.CreatePost(ctx, store.Post{
		TopicID:      topic.ID,
		ForumID:      fx.forums["general"].ID,
		AuthorUserID: fx.aliceID,
		PostNumber:   1,
		BodyMD:       "Safe",
		BodyHTML:     `<p>Safe</p><script>alert(2)</script><img src="javascript:alert(3)" onerror="alert(4)">`,
		EditedAt:     &editedAt,
		EditCount:    1,
		CreatedAt:    fx.base,
		UpdatedAt:    editedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := fx.get(nil, topicHref(topic))
	if rec.Code != http.StatusOK {
		t.Fatalf("topic status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	mustContainAll(t, body,
		"&lt;script&gt;alert(1)&lt;/script&gt; Announcement &lt;b&gt;rules&lt;/b&gt;",
		"Pinned",
		"Locked",
		"Edited "+editedAt.Format(defaultDateFormat),
		"<p>Safe</p>",
		`id="post-`+strconv.FormatInt(post.ID, 10)+`"`,
	)
	mustContainNone(t, body,
		"<script>alert(1)</script>",
		"<script>alert(2)</script>",
		"onerror",
		"javascript:",
	)
}

func TestTopicViewPaginationAndUserOverride(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	if err := fx.store.SetSetting(ctx, "pagination.posts_per_page", "2"); err != nil {
		t.Fatal(err)
	}
	topic, posts := createTopicWithPosts(t, fx, "general", "Five entries", "five-entries", fx.aliceID, 5)
	href := topicHref(topic)

	page1 := fx.get(nil, href)
	if page1.Code != http.StatusOK {
		t.Fatalf("page 1 status = %d, body = %s", page1.Code, page1.Body.String())
	}
	body := page1.Body.String()
	mustContainAll(t, body,
		"Entry 1", "Entry 2", "Page 1 of 3",
		`rel="next"`, `href="`+href+`?page=2"`,
		`<link rel="canonical" href="`+testBaseURL+href+`">`,
		`id="post-`+strconv.FormatInt(posts[0].ID, 10)+`"`,
		`id="post-`+strconv.FormatInt(posts[1].ID, 10)+`"`,
	)
	mustContainNone(t, body, "Entry 3", "Entry 4", "Entry 5", `rel="prev"`)

	page2 := fx.get(nil, href+"?page=2")
	if page2.Code != http.StatusOK {
		t.Fatalf("page 2 status = %d, body = %s", page2.Code, page2.Body.String())
	}
	body2 := page2.Body.String()
	mustContainAll(t, body2,
		"Entry 3", "Entry 4", "Page 2 of 3",
		`rel="prev"`, `href="`+href+`"`,
		`rel="next"`, `href="`+href+`?page=3"`,
		`<link rel="canonical" href="`+testBaseURL+href+`?page=2">`,
	)
	mustContainNone(t, body2, "Entry 1", "Entry 2", "Entry 5")

	page3 := fx.get(nil, href+"?page=3")
	if page3.Code != http.StatusOK {
		t.Fatalf("page 3 status = %d", page3.Code)
	}
	mustContainAll(t, page3.Body.String(),
		"Entry 5", "Page 3 of 3",
		`rel="prev"`, `href="`+href+`?page=2"`,
		`<link rel="canonical" href="`+testBaseURL+href+`?page=3">`,
	)
	mustContainNone(t, page3.Body.String(), "Entry 1", `rel="next"`)

	for _, query := range []string{"?page=0", "?page=-1", "?page=abc", "?page="} {
		rec := fx.get(nil, href+query)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", href+query, rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Entry 1", "Entry 2", "Page 1 of 3")
	}
	for _, query := range []string{"?page=4", "?page=999"} {
		rec := fx.get(nil, href+query)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", href+query, rec.Code)
		}
	}

	if _, err := fx.store.EnsureUserSettings(ctx, fx.aliceID); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.harness.DB.SQLite.ExecContext(ctx,
		`UPDATE user_settings SET posts_per_page = 3 WHERE user_id = ?`, fx.aliceID); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.SetSetting(ctx, "pagination.min_posts_per_page", "2"); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.SetSetting(ctx, "pagination.max_posts_per_page", "4"); err != nil {
		t.Fatal(err)
	}
	override := fx.get(fx.registeredViewer(), href)
	if override.Code != http.StatusOK {
		t.Fatalf("override page 1 status = %d, body = %s", override.Code, override.Body.String())
	}
	mustContainAll(t, override.Body.String(),
		"Entry 1", "Entry 2", "Entry 3", "Page 1 of 2",
		`href="`+href+`?page=2"`,
	)
	mustContainNone(t, override.Body.String(), "Entry 4", "Entry 5")

	if _, err := fx.harness.DB.SQLite.ExecContext(ctx,
		`UPDATE user_settings SET posts_per_page = 99 WHERE user_id = ?`, fx.aliceID); err != nil {
		t.Fatal(err)
	}
	clamped := fx.get(fx.registeredViewer(), href)
	if clamped.Code != http.StatusOK {
		t.Fatalf("clamped page status = %d", clamped.Code)
	}
	mustContainAll(t, clamped.Body.String(),
		"Entry 1", "Entry 2", "Entry 3", "Entry 4", "Page 1 of 2",
	)
	mustContainNone(t, clamped.Body.String(), "Entry 5")

	if _, err := fx.harness.DB.SQLite.ExecContext(ctx,
		`UPDATE user_settings SET posts_per_page = 1 WHERE user_id = ?`, fx.aliceID); err != nil {
		t.Fatal(err)
	}
	minClamped := fx.get(fx.registeredViewer(), href)
	if minClamped.Code != http.StatusOK {
		t.Fatalf("min clamped page status = %d", minClamped.Code)
	}
	mustContainAll(t, minClamped.Body.String(),
		"Entry 1", "Entry 2", "Page 1 of 3",
	)
	mustContainNone(t, minClamped.Body.String(), "Entry 3")
}

func TestTopicViewVisibilityAndDeletedContent(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()

	privateHref := topicHref(fx.topics["private"])
	if rec := fx.get(nil, privateHref); rec.Code != http.StatusNotFound {
		t.Fatalf("guest private topic status = %d, want 404", rec.Code)
	}
	if rec := fx.get(fx.registeredViewer(), privateHref); rec.Code != http.StatusOK {
		t.Fatalf("registered private topic status = %d, body = %s", rec.Code, rec.Body.String())
	} else {
		mustContainAll(t, rec.Body.String(), "Private topic")
	}

	hiddenHref := topicHref(fx.topics["hidden"])
	if rec := fx.get(nil, hiddenHref); rec.Code != http.StatusNotFound {
		t.Fatalf("guest hidden topic status = %d, want 404", rec.Code)
	}
	if rec := fx.get(fx.registeredViewer(), hiddenHref); rec.Code != http.StatusNotFound {
		t.Fatalf("registered hidden topic status = %d, want 404", rec.Code)
	}
	if rec := fx.get(fx.adminViewer(), hiddenHref); rec.Code != http.StatusOK {
		t.Fatalf("admin hidden topic status = %d, body = %s", rec.Code, rec.Body.String())
	} else {
		mustContainAll(t, rec.Body.String(), "Hidden topic")
	}

	deletedAt := fx.base.Add(30 * time.Minute)
	deletedTopic, err := fx.store.CreateTopic(ctx, store.Topic{
		ForumID:      fx.forums["general"].ID,
		AuthorUserID: fx.aliceID,
		Title:        "Deleted topic",
		Slug:         "deleted-topic",
		DeletedAt:    &deletedAt,
		CreatedAt:    fx.base,
		UpdatedAt:    fx.base,
	})
	if err != nil {
		t.Fatal(err)
	}
	deletedTopicPost, err := fx.store.CreatePost(ctx, store.Post{
		TopicID:      deletedTopic.ID,
		ForumID:      fx.forums["general"].ID,
		AuthorUserID: fx.aliceID,
		PostNumber:   1,
		BodyMD:       "Body of deleted topic",
		BodyHTML:     "<p>Body of deleted topic</p>",
	})
	if err != nil {
		t.Fatal(err)
	}
	deletedHref := topicHref(deletedTopic)
	if rec := fx.get(nil, deletedHref); rec.Code != http.StatusNotFound {
		t.Fatalf("guest deleted topic status = %d, want 404", rec.Code)
	}
	if rec := fx.get(fx.registeredViewer(), deletedHref); rec.Code != http.StatusNotFound {
		t.Fatalf("registered deleted topic status = %d, want 404", rec.Code)
	}
	if rec := fx.get(fx.adminViewer(), deletedHref); rec.Code != http.StatusOK {
		t.Fatalf("admin deleted topic status = %d, body = %s", rec.Code, rec.Body.String())
	} else {
		mustContainAll(t, rec.Body.String(), "Deleted topic", "Body of deleted topic")
		mustContainNone(t, rec.Body.String(),
			"/posts/"+strconv.FormatInt(deletedTopicPost.ID, 10)+"/edit",
			"/posts/"+strconv.FormatInt(deletedTopicPost.ID, 10)+"/delete",
		)
	}
	deletedTopicPostPath := "/p/" + strconv.FormatInt(deletedTopicPost.ID, 10)
	for _, viewer := range []*appauth.Viewer{nil, fx.registeredViewer()} {
		if rec := fx.get(viewer, deletedTopicPostPath); rec.Code != http.StatusNotFound {
			t.Fatalf("deleted topic post permalink status = %d, want 404", rec.Code)
		}
	}
	adminDeletedTopicPost := fx.get(fx.adminViewer(), deletedTopicPostPath)
	if adminDeletedTopicPost.Code != http.StatusFound {
		t.Fatalf("admin deleted topic post permalink status = %d, want 302", adminDeletedTopicPost.Code)
	}
	if got, want := adminDeletedTopicPost.Header().Get("Location"),
		deletedHref+"#post-"+strconv.FormatInt(deletedTopicPost.ID, 10); got != want {
		t.Fatalf("admin deleted topic post Location = %q, want %q", got, want)
	}
	if got := adminDeletedTopicPost.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("permalink Cache-Control = %q, want private, no-store", got)
	}

	deletedPost, err := fx.store.CreatePost(ctx, store.Post{
		TopicID:      fx.topics["recent"].ID,
		ForumID:      fx.forums["general"].ID,
		AuthorUserID: fx.aliceID,
		PostNumber:   3,
		BodyMD:       "Deleted post body",
		BodyHTML:     "<p>Deleted post body</p>",
		DeletedAt:    &deletedAt,
		CreatedAt:    fx.base.Add(4 * time.Hour),
		UpdatedAt:    fx.base.Add(4 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	deletedPostPath := "/p/" + strconv.FormatInt(deletedPost.ID, 10)
	for _, viewer := range []*appauth.Viewer{nil, fx.registeredViewer()} {
		if rec := fx.get(viewer, deletedPostPath); rec.Code != http.StatusNotFound {
			t.Fatalf("deleted post permalink status = %d, want 404", rec.Code)
		}
	}
	privatePostPath := "/p/" + strconv.FormatInt(fx.posts["private-1"].ID, 10)
	if rec := fx.get(nil, privatePostPath); rec.Code != http.StatusNotFound {
		t.Fatalf("guest private post permalink status = %d, want 404", rec.Code)
	}
	privatePostRec := fx.get(fx.registeredViewer(), privatePostPath)
	if privatePostRec.Code != http.StatusFound {
		t.Fatalf("registered private post permalink status = %d, want 302", privatePostRec.Code)
	}
	if got, want := privatePostRec.Header().Get("Location"),
		topicHref(fx.topics["private"])+"#post-"+strconv.FormatInt(fx.posts["private-1"].ID, 10); got != want {
		t.Fatalf("private post Location = %q, want %q", got, want)
	}
	hiddenPostPath := "/p/" + strconv.FormatInt(fx.posts["hidden-1"].ID, 10)
	if rec := fx.get(nil, hiddenPostPath); rec.Code != http.StatusNotFound {
		t.Fatalf("guest hidden post permalink status = %d, want 404", rec.Code)
	}
	hiddenPostRec := fx.get(fx.adminViewer(), hiddenPostPath)
	if hiddenPostRec.Code != http.StatusFound {
		t.Fatalf("admin hidden post permalink status = %d, want 302", hiddenPostRec.Code)
	}
	if got, want := hiddenPostRec.Header().Get("Location"),
		topicHref(fx.topics["hidden"])+"#post-"+strconv.FormatInt(fx.posts["hidden-1"].ID, 10); got != want {
		t.Fatalf("hidden post Location = %q, want %q", got, want)
	}
	recent := fx.topics["recent"]
	adminDeleted := fx.get(fx.adminViewer(), deletedPostPath)
	if adminDeleted.Code != http.StatusFound {
		t.Fatalf("admin deleted post permalink status = %d, want 302", adminDeleted.Code)
	}
	if got, want := adminDeleted.Header().Get("Location"),
		topicHref(recent)+"#post-"+strconv.FormatInt(deletedPost.ID, 10); got != want {
		t.Fatalf("admin deleted post Location = %q, want %q", got, want)
	}
	// Deleted posts are not rendered in the public topic view.
	recentView := fx.get(nil, topicHref(recent))
	if recentView.Code != http.StatusOK {
		t.Fatalf("recent topic status = %d", recentView.Code)
	}
	mustContainNone(t, recentView.Body.String(), "Deleted post body")

	for _, path := range []string{"/t/0-x", "/t/not-a-number", "/t/999999-missing", "/p/0", "/p/-1", "/p/abc", "/p/999999"} {
		if rec := fx.get(nil, path); rec.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want 404", path, rec.Code)
		}
	}

	emptyTopic, err := fx.store.CreateTopic(ctx, store.Topic{
		ForumID:      fx.forums["general"].ID,
		AuthorUserID: fx.aliceID,
		Title:        "Empty topic",
		Slug:         "empty-topic",
		CreatedAt:    fx.base,
		UpdatedAt:    fx.base,
	})
	if err != nil {
		t.Fatal(err)
	}
	emptyHref := topicHref(emptyTopic)
	emptyView := fx.get(nil, emptyHref)
	if emptyView.Code != http.StatusOK {
		t.Fatalf("empty topic status = %d, body = %s", emptyView.Code, emptyView.Body.String())
	}
	mustContainAll(t, emptyView.Body.String(), "Empty topic", "No posts yet", "This topic has no visible posts.")
	mustContainNone(t, emptyView.Body.String(), "<article", "Page 1 of")
	if rec := fx.get(nil, emptyHref+"?page=2"); rec.Code != http.StatusNotFound {
		t.Fatalf("empty topic page 2 status = %d, want 404", rec.Code)
	}
}

func TestPostPermalinkRedirectsToTopicPageAnchor(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	if err := fx.store.SetSetting(ctx, "pagination.posts_per_page", "2"); err != nil {
		t.Fatal(err)
	}
	topic, posts := createTopicWithPosts(t, fx, "general", "Permalink entries", "permalink-entries", fx.aliceID, 5)
	// Hide the second post; it must not shift the page of later posts.
	if _, err := fx.harness.DB.SQLite.ExecContext(ctx,
		`UPDATE posts SET deleted_at = ?, deleted_by = ? WHERE id = ?`,
		fx.base.Add(30*time.Minute), fx.aliceID, posts[1].ID); err != nil {
		t.Fatal(err)
	}
	base := topicHref(topic)
	cases := []struct {
		name     string
		postID   int64
		location string
	}{
		{"first", posts[0].ID, base + "#post-" + strconv.FormatInt(posts[0].ID, 10)},
		{"after_deleted_visible_page_one", posts[2].ID, base + "#post-" + strconv.FormatInt(posts[2].ID, 10)},
		{"page_two_first", posts[3].ID, base + "?page=2#post-" + strconv.FormatInt(posts[3].ID, 10)},
		{"page_two_second", posts[4].ID, base + "?page=2#post-" + strconv.FormatInt(posts[4].ID, 10)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := fx.get(nil, "/p/"+strconv.FormatInt(tc.postID, 10))
			if rec.Code != http.StatusFound {
				t.Fatalf("status = %d, want 302", rec.Code)
			}
			if got := rec.Header().Get("Location"); got != tc.location {
				t.Fatalf("Location = %q, want %q", got, tc.location)
			}
			if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
				t.Fatalf("Cache-Control = %q, want private, no-store", got)
			}
		})
	}

	if _, err := fx.store.EnsureUserSettings(ctx, fx.aliceID); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.harness.DB.SQLite.ExecContext(ctx,
		`UPDATE user_settings SET posts_per_page = 3 WHERE user_id = ?`, fx.aliceID); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.SetSetting(ctx, "pagination.min_posts_per_page", "2"); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.SetSetting(ctx, "pagination.max_posts_per_page", "4"); err != nil {
		t.Fatal(err)
	}
	override := fx.get(fx.registeredViewer(), "/p/"+strconv.FormatInt(posts[3].ID, 10))
	if override.Code != http.StatusFound {
		t.Fatalf("override permalink status = %d, want 302", override.Code)
	}
	if got, want := override.Header().Get("Location"),
		base+"#post-"+strconv.FormatInt(posts[3].ID, 10); got != want {
		t.Fatalf("override permalink Location = %q, want %q", got, want)
	}
}

func TestDeletedPostPermalinkIncludesModeratorPlaceholderPage(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	if err := fx.store.SetSetting(ctx, "pagination.posts_per_page", "2"); err != nil {
		t.Fatal(err)
	}
	topic, _ := createTopicWithPosts(t, fx, "general", "Deleted tail", "deleted-tail", fx.aliceID, 4)
	deletedAt := fx.base.Add(30 * time.Minute)
	deletedPost, err := fx.store.CreatePost(ctx, store.Post{
		TopicID:      topic.ID,
		ForumID:      fx.forums["general"].ID,
		AuthorUserID: fx.aliceID,
		PostNumber:   5,
		BodyMD:       "Deleted tail post",
		BodyHTML:     "<p>Deleted tail post</p>",
		DeletedAt:    &deletedAt,
		CreatedAt:    fx.base.Add(5 * time.Hour),
		UpdatedAt:    deletedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/p/" + strconv.FormatInt(deletedPost.ID, 10)
	if rec := fx.get(nil, path); rec.Code != http.StatusNotFound {
		t.Fatalf("guest deleted post status = %d, want 404", rec.Code)
	}
	rec := fx.get(fx.adminViewer(), path)
	if rec.Code != http.StatusFound {
		t.Fatalf("admin deleted post status = %d, want 302", rec.Code)
	}
	location := rec.Header().Get("Location")
	wantLocation := topicHref(topic) + "?page=3#post-" + strconv.FormatInt(deletedPost.ID, 10)
	if location != wantLocation {
		t.Fatalf("Location = %q, want %q", location, wantLocation)
	}
	target, _, _ := strings.Cut(location, "#")
	follow := fx.get(fx.adminViewer(), target)
	if follow.Code != http.StatusOK {
		t.Fatalf("permalink target GET %s status = %d, want 200", target, follow.Code)
	}
	mustContainAll(t, follow.Body.String(), "Page 3 of 3", "This post was deleted.", "Deleted")
}
