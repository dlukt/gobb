package http

import (
	"context"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/deicod/auth/core"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func (fx *boardFixture) post(viewer *appauth.Viewer, path string, values url.Values) *httptest.ResponseRecorder {
	fx.t.Helper()
	body := ""
	if values != nil {
		body = values.Encode()
	}
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if viewer != nil {
		req = req.WithContext(appauth.WithViewer(req.Context(), viewer))
	}
	rec := httptest.NewRecorder()
	fx.handler.ServeHTTP(rec, req)
	return rec
}

func grantBoardModerator(t *testing.T, fx *boardFixture, userID string, forums ...store.Forum) *appauth.Viewer {
	t.Helper()
	ctx := context.Background()
	moderators, err := fx.store.GetGroupBySlug(ctx, "moderators")
	if err != nil {
		t.Fatalf("GetGroupBySlug(moderators): %v", err)
	}
	if err := fx.store.EnsureUserGroup(ctx, userID, moderators.ID); err != nil {
		t.Fatalf("EnsureUserGroup moderator: %v", err)
	}
	for _, board := range forums {
		for _, permission := range []forum.Permission{forum.PermissionView, forum.PermissionModerate} {
			if err := fx.store.EnsureForumPermission(ctx, board.ID, moderators.ID, string(permission)); err != nil {
				t.Fatalf("EnsureForumPermission %s: %v", permission, err)
			}
		}
	}
	return fx.viewerFor(userID, "bob", core.RoleUser)
}

func TestModerationHTTPActionsAndPermissions(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	general := fx.forums["general"]
	announcements := fx.forums["announcements"]
	moderator := grantBoardModerator(t, fx, fx.bobID, general, announcements)
	service := forum.NewService(fx.store)

	created, err := service.CreateTopic(ctx, fx.registeredViewer(), general.ID, "Moderate HTTP", "First body")
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}
	topicID := created.Topic.ID
	reply, err := service.CreateReply(ctx, fx.viewerFor(fx.bobID, "bob", core.RoleUser), topicID, "Reply body", nil)
	if err != nil {
		t.Fatalf("CreateReply: %v", err)
	}
	topicPath := topicHref(created.Topic)

	if rec := fx.post(nil, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/pin", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("guest pin status = %d, want 403", rec.Code)
	} else {
		mustContainAll(t, rec.Body.String(), "Sign in required")
	}
	if rec := fx.post(fx.registeredViewer(), "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/pin", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("non-mod pin status = %d, want 403", rec.Code)
	} else {
		mustContainAll(t, rec.Body.String(), "Permission denied")
	}
	if rec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/nope", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown moderation action status = %d, want 404", rec.Code)
	}

	// A forum where moderators have moderate but not view is neither
	// actionable nor offered as a destination.
	moderateOnly := store.Forum{CategoryID: general.CategoryID, Title: "Moderate Only Forum", Slug: "moderate-only-forum"}
	if _, err := fx.store.CreateForum(ctx, moderateOnly); err != nil {
		t.Fatal(err)
	}
	moderators, err := fx.store.GetGroupBySlug(ctx, "moderators")
	if err != nil {
		t.Fatal(err)
	}
	moderateOnly, err = fx.store.GetForumByCategoryAndSlug(ctx, general.CategoryID, "moderate-only-forum")
	if err != nil {
		t.Fatal(err)
	}
	if err := fx.store.EnsureForumPermission(ctx, moderateOnly.ID, moderators.ID, string(forum.PermissionModerate)); err != nil {
		t.Fatal(err)
	}

	// Moderator topic page exposes all moderation forms and actions.
	page := fx.get(moderator, topicPath)
	if page.Code != http.StatusOK {
		t.Fatalf("moderator topic page status = %d, body = %s", page.Code, page.Body.String())
	}
	mustContainAll(t, page.Body.String(),
		`aria-label="Moderation"`,
		`href="/mod/reports"`,
		`action="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/pin"`,
		`action="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/lock"`,
		`action="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/delete"`,
		`action="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/move"`,
		`href="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/split"`,
		`href="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/merge"`,
		`id="mod-move-form"`,
		`action="/mod/posts/`+strconv.FormatInt(reply.Post.ID, 10)+`/delete"`,
	)
	mustContainNone(t, page.Body.String(), "Moderate Only Forum")
	// Regular viewers do not see moderation forms.
	regularPage := fx.get(fx.registeredViewer(), topicPath)
	if regularPage.Code != http.StatusOK {
		t.Fatalf("regular topic page status = %d", regularPage.Code)
	}
	mustContainNone(t, regularPage.Body.String(), `aria-label="Moderation"`, `/mod/topics/`, `/mod/posts/`, `/mod/reports`)

	pinRec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/pin", nil)
	if pinRec.Code != http.StatusSeeOther || pinRec.Header().Get("Location") != topicPath {
		t.Fatalf("pin response = %d %q", pinRec.Code, pinRec.Header().Get("Location"))
	}
	topic, err := fx.store.GetTopicByID(ctx, topicID)
	if err != nil || !topic.IsPinned {
		t.Fatalf("topic after pin = %+v, %v", topic, err)
	}
	unpinRec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/pin", url.Values{"pinned": {"0"}})
	if unpinRec.Code != http.StatusSeeOther {
		t.Fatalf("unpin status = %d, body = %s", unpinRec.Code, unpinRec.Body.String())
	}
	topic, err = fx.store.GetTopicByID(ctx, topicID)
	if err != nil || topic.IsPinned {
		t.Fatalf("topic after unpin = %+v, %v", topic, err)
	}
	if rec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/lock", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("lock status = %d", rec.Code)
	}
	topic, err = fx.store.GetTopicByID(ctx, topicID)
	if err != nil || !topic.IsLocked {
		t.Fatalf("topic after lock = %+v, %v", topic, err)
	}
	if rec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/unlock", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("unlock status = %d", rec.Code)
	}
	topic, err = fx.store.GetTopicByID(ctx, topicID)
	if err != nil || topic.IsLocked {
		t.Fatalf("topic after unlock = %+v, %v", topic, err)
	}
	var auditCount int
	if err := fx.harness.DB.SQLite.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_log WHERE action IN (?, ?, ?, ?)`,
		forum.ActionTopicPin, forum.ActionTopicUnpin, forum.ActionTopicLock, forum.ActionTopicUnlock).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 4 {
		t.Fatalf("moderation audit count = %d, want 4", auditCount)
	}

	// Move to another moderated forum.
	moveRec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/move", url.Values{
		"forum_id": {strconv.FormatInt(announcements.ID, 10)},
	})
	if moveRec.Code != http.StatusSeeOther {
		t.Fatalf("move status = %d, body = %s", moveRec.Code, moveRec.Body.String())
	}
	movedTopic, err := fx.store.GetTopicByID(ctx, topicID)
	if err != nil || movedTopic.ForumID != announcements.ID {
		t.Fatalf("moved topic = %+v, %v", movedTopic, err)
	}
	if got, want := moveRec.Header().Get("Location"), topicHref(movedTopic); got != want {
		t.Fatalf("move Location = %q, want %q", got, want)
	}
	if rec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/move", url.Values{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("move missing forum status = %d, want 400", rec.Code)
	}
	// Split a reply into a new topic in the original forum.
	splitRec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/split", url.Values{
		"title":    {"HTTP Split Topic"},
		"forum_id": {strconv.FormatInt(announcements.ID, 10)},
		"post_ids": {strconv.FormatInt(reply.Post.ID, 10)},
	})
	if splitRec.Code != http.StatusSeeOther {
		t.Fatalf("split status = %d, body = %s", splitRec.Code, splitRec.Body.String())
	}
	newTopic, err := fx.store.GetTopicBySlug(ctx, announcements.ID, "http-split-topic")
	if err != nil {
		t.Fatalf("split new topic lookup: %v", err)
	}
	if got, want := splitRec.Header().Get("Location"), topicHref(newTopic); got != want {
		t.Fatalf("split Location = %q, want %q", got, want)
	}
	if newTopic.AuthorUserID != fx.bobID {
		t.Fatalf("split topic author = %q, want bob", newTopic.AuthorUserID)
	}

	// Merge the split topic back into the original topic.
	mergeRec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(newTopic.ID, 10)+"/merge", url.Values{
		"target_topic_id": {strconv.FormatInt(topicID, 10)},
	})
	if mergeRec.Code != http.StatusSeeOther {
		t.Fatalf("merge status = %d, body = %s", mergeRec.Code, mergeRec.Body.String())
	}
	mergedTarget, err := fx.store.GetTopicByID(ctx, topicID)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := mergeRec.Header().Get("Location"), topicHref(mergedTarget); got != want {
		t.Fatalf("merge Location = %q, want %q", got, want)
	}
	mergedSource, err := fx.store.GetTopicByID(ctx, newTopic.ID)
	if err != nil || mergedSource.MergedIntoTopicID == nil || *mergedSource.MergedIntoTopicID != topicID {
		t.Fatalf("merged source = %+v, %v", mergedSource, err)
	}
	redirectRec := fx.get(fx.registeredViewer(), topicHref(newTopic))
	if redirectRec.Code != http.StatusMovedPermanently ||
		redirectRec.Header().Get("Location") != topicHref(mergedTarget) {
		t.Fatalf("merged source redirect = %d %q, want 301 %q", redirectRec.Code, redirectRec.Header().Get("Location"), topicHref(mergedTarget))
	}

	// Post delete/restore placeholders, then first-post topic delete/restore.
	if rec := fx.post(moderator, "/mod/posts/"+strconv.FormatInt(reply.Post.ID, 10)+"/delete", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("post delete status = %d, body = %s", rec.Code, rec.Body.String())
	}
	regularAfterDelete := fx.get(fx.registeredViewer(), topicHref(mergedTarget))
	if regularAfterDelete.Code != http.StatusOK {
		t.Fatalf("regular topic after post delete status = %d", regularAfterDelete.Code)
	}
	mustContainNone(t, regularAfterDelete.Body.String(), "Reply body")
	modAfterDelete := fx.get(moderator, topicHref(mergedTarget))
	if modAfterDelete.Code != http.StatusOK {
		t.Fatalf("moderator topic after post delete status = %d", modAfterDelete.Code)
	}
	mustContainAll(t, modAfterDelete.Body.String(),
		"This post was deleted.",
		`action="/mod/posts/`+strconv.FormatInt(reply.Post.ID, 10)+`/restore"`,
		`aria-label="Restore post #2"`,
	)
	restorePostRec := fx.post(moderator, "/mod/posts/"+strconv.FormatInt(reply.Post.ID, 10)+"/restore", nil)
	if restorePostRec.Code != http.StatusSeeOther ||
		!strings.HasSuffix(restorePostRec.Header().Get("Location"), "#post-"+strconv.FormatInt(reply.Post.ID, 10)) {
		t.Fatalf("post restore response = %d %q", restorePostRec.Code, restorePostRec.Header().Get("Location"))
	}
	regularRestored := fx.get(fx.registeredViewer(), topicHref(mergedTarget))
	mustContainAll(t, regularRestored.Body.String(), "Reply body")

	if rec := fx.post(moderator, "/mod/posts/"+strconv.FormatInt(created.Post.ID, 10)+"/delete", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("first post delete status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if got, want := fx.post(moderator, "/mod/posts/"+strconv.FormatInt(created.Post.ID, 10)+"/delete", nil).Code, http.StatusNotFound; got != want {
		t.Fatalf("repeat first post delete status = %d, want %d", got, want)
	}
	if rec := fx.get(fx.registeredViewer(), topicHref(mergedTarget)); rec.Code != http.StatusNotFound {
		t.Fatalf("regular deleted topic status = %d, want 404", rec.Code)
	}
	forumPage := fx.get(moderator, forumHref(announcements))
	if forumPage.Code != http.StatusOK {
		t.Fatalf("moderator forum page status = %d", forumPage.Code)
	}
	mustContainAll(t, forumPage.Body.String(),
		"Moderate HTTP",
		"Deleted",
		`action="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/restore"`,
	)
	modDeletedTopic := fx.get(moderator, topicHref(mergedTarget))
	if modDeletedTopic.Code != http.StatusOK {
		t.Fatalf("moderator deleted topic status = %d, body = %s", modDeletedTopic.Code, modDeletedTopic.Body.String())
	}
	mustContainAll(t, modDeletedTopic.Body.String(),
		"Deleted topic",
		`id="mod-restore-topic-form"`,
		`action="/mod/topics/`+strconv.FormatInt(topicID, 10)+`/restore"`,
		"This post was deleted.",
	)
	if rec := fx.post(moderator, "/mod/topics/"+strconv.FormatInt(topicID, 10)+"/restore", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("topic restore status = %d, body = %s", rec.Code, rec.Body.String())
	}
	restoredTopic, err := fx.store.GetTopicByID(ctx, topicID)
	if err != nil || restoredTopic.DeletedAt != nil {
		t.Fatalf("restored topic = %+v, %v", restoredTopic, err)
	}
	restoredPage := fx.get(fx.registeredViewer(), topicHref(restoredTopic))
	if restoredPage.Code != http.StatusOK {
		t.Fatalf("regular restored topic status = %d", restoredPage.Code)
	}
	mustContainAll(t, restoredPage.Body.String(), "First body", "Reply body")
}

func TestModerationHTTPRejectsCSRFAndUnverified(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		board := wf.board.Forums["general"]
		topic, _ := createHTTPTopic(t, wf, board, "CSRF moderation", "First body")
		path := "/mod/topics/" + strconv.FormatInt(topic.ID, 10) + "/pin"

		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		noCSRF := admin.postFormWithoutToken(path, nil)
		if noCSRF.Code != http.StatusForbidden {
			t.Fatalf("moderation without CSRF status = %d, want 403", noCSRF.Code)
		}
		rec := admin.postForm(path, nil)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("admin moderation status = %d, body = %s", rec.Code, rec.Body.String())
		}
		pinned, err := fx.store.GetTopicByID(ctx, topic.ID)
		if err != nil || !pinned.IsPinned {
			t.Fatalf("topic after admin pin = %+v, %v", pinned, err)
		}

		// Unverified moderators cannot use moderation endpoints until verified.
		fx.registerUser(t, "unverified-mod@example.com", "unverifiedmod", "TestPassword123!", false)
		unverifiedID := fx.userIDByUsername(t, "unverifiedmod")
		moderators, err := fx.store.GetGroupBySlug(ctx, "moderators")
		if err != nil {
			t.Fatal(err)
		}
		if err := fx.store.EnsureUserGroup(ctx, unverifiedID, moderators.ID); err != nil {
			t.Fatal(err)
		}
		for _, permission := range []forum.Permission{forum.PermissionView, forum.PermissionModerate} {
			if err := fx.store.EnsureForumPermission(ctx, board.ID, moderators.ID, string(permission)); err != nil {
				t.Fatal(err)
			}
		}
		unverified := loginAccountClient(t, fx, "unverified-mod@example.com", "TestPassword123!")
		if rec := unverified.postForm("/mod/topics/"+strconv.FormatInt(topic.ID, 10)+"/lock", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified moderation status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}
	})
}

func TestModerationRestoreRedirectsToPostPage(t *testing.T) {
	fx := newBoardFixture(t)
	ctx := context.Background()
	if err := fx.store.SetSetting(ctx, "pagination.posts_per_page", "2"); err != nil {
		t.Fatal(err)
	}
	general := fx.forums["general"]
	moderator := grantBoardModerator(t, fx, fx.bobID, general)
	svc := forum.NewService(fx.store)
	created, err := svc.CreateTopic(ctx, fx.registeredViewer(), general.ID, "Paged restore", "Post one")
	if err != nil {
		t.Fatal(err)
	}
	var last store.Post
	for i := 2; i <= 4; i++ {
		reply, err := svc.CreateReply(ctx, fx.registeredViewer(), created.Topic.ID, "Post "+strconv.Itoa(i), nil)
		if err != nil {
			t.Fatal(err)
		}
		last = reply.Post
	}
	if rec := fx.post(moderator, "/mod/posts/"+strconv.FormatInt(last.ID, 10)+"/delete", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("delete last post status = %d, body = %s", rec.Code, rec.Body.String())
	}
	restore := fx.post(moderator, "/mod/posts/"+strconv.FormatInt(last.ID, 10)+"/restore", nil)
	if restore.Code != http.StatusSeeOther {
		t.Fatalf("restore last post status = %d, body = %s", restore.Code, restore.Body.String())
	}
	want := topicHref(created.Topic) + "?page=2#post-" + strconv.FormatInt(last.ID, 10)
	if got := restore.Header().Get("Location"); got != want {
		t.Fatalf("restore Location = %q, want %q", got, want)
	}
}

func TestModerationMergePickerScope(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		general := wf.board.Forums["general"]
		announcements := wf.board.Forums["announcements"]
		archived := wf.createForum("merge-archived", true)
		moderators := wf.board.Groups["moderators"]
		if err := fx.store.EnsureUserGroup(ctx, wf.aliceID, moderators.ID); err != nil {
			t.Fatal(err)
		}
		for _, board := range []store.Forum{general, announcements, archived, wf.board.Forums["hidden"]} {
			for _, permission := range []forum.Permission{forum.PermissionView, forum.PermissionModerate} {
				if err := fx.store.EnsureForumPermission(ctx, board.ID, moderators.ID, string(permission)); err != nil {
					t.Fatal(err)
				}
			}
		}

		createTopic := func(board store.Forum, name string) store.Topic {
			t.Helper()
			topic, err := fx.store.CreateTopic(ctx, store.Topic{
				ForumID: board.ID, AuthorUserID: wf.aliceID,
				Title: "Merge candidate " + name, Slug: "merge-candidate-" + name,
			})
			if err != nil {
				t.Fatal(err)
			}
			return topic
		}
		source := createTopic(general, "source")
		allowed := createTopic(announcements, "destination")
		if _, err := fx.store.CreateTopic(ctx, store.Topic{
			ForumID: announcements.ID, AuthorUserID: wf.aliceID,
			Title: "Éclair destination", Slug: "eclair-destination",
		}); err != nil {
			t.Fatal(err)
		}
		private := createTopic(wf.board.Forums["private"], "view-only")
		hidden := createTopic(wf.board.Forums["hidden"], "hidden")
		archivedTarget := createTopic(archived, "archived")
		deleted := createTopic(announcements, "deleted")
		if _, err := fx.store.SoftDeleteTopic(ctx, deleted.ID, wf.aliceID, wf.board.BaseTime); err != nil {
			t.Fatal(err)
		}
		for i := int64(0); i < mergeTargetsPerPage; i++ {
			createTopic(announcements, "extra-"+strconv.FormatInt(i, 10))
		}

		path := topicModerationPath(source.ID, "merge")
		for _, query := range []string{"Éclair", "éclair"} {
			page := wf.alice.get(path + "?" + url.Values{"q": {query}}.Encode())
			if page.Code != http.StatusOK {
				t.Fatalf("merge picker for %q status = %d, want 200", query, page.Code)
			}
			mustContainAll(t, page.Body.String(), "Preview merge into Éclair destination")
		}
		params := url.Values{"q": {"MERGE CANDIDATE"}}
		list := wf.alice.get(path + "?" + params.Encode())
		if list.Code != http.StatusOK {
			t.Fatalf("merge picker status = %d, body = %s", list.Code, list.Body.String())
		}
		mustContainAll(t, list.Body.String(), "Merge candidate extra-0", "Page 1 of 2", `rel="next"`)
		mustContainNone(t, list.Body.String(), private.Title, hidden.Title, archivedTarget.Title, deleted.Title,
			"Preview merge into "+source.Title, "Confirm merge")
		params.Set("page", "2")
		lastPage := wf.alice.get(path + "?" + params.Encode())
		if lastPage.Code != http.StatusOK {
			t.Fatalf("second page status = %d, body = %s", lastPage.Code, lastPage.Body.String())
		}
		backPath := path + "?" + params.Encode()
		params.Set("target", strconv.FormatInt(allowed.ID, 10))
		previewPath := path + "?" + params.Encode()
		mustContainAll(t, lastPage.Body.String(), allowed.Title, "Page 2 of 2", `rel="prev"`,
			`href="`+html.EscapeString(previewPath)+`"`)
		mustContainNone(t, lastPage.Body.String(), "Merge candidate extra-0")

		if guest := newAccountClient(fx).get(path); guest.Code != http.StatusForbidden {
			t.Fatalf("guest merge picker status = %d, want 403", guest.Code)
		}
		for _, target := range []struct {
			id     int64
			status int
		}{
			{source.ID, http.StatusBadRequest},
			{private.ID, http.StatusForbidden},
			{hidden.ID, http.StatusNotFound},
			{archivedTarget.ID, http.StatusForbidden},
			{deleted.ID, http.StatusNotFound},
			{allowed.ID, http.StatusOK},
		} {
			targetPath := path + "?target=" + strconv.FormatInt(target.id, 10)
			if target.status == http.StatusOK {
				targetPath = previewPath
			}
			preview := wf.alice.get(targetPath)
			if preview.Code != target.status {
				t.Fatalf("merge preview for topic %d status = %d, want %d", target.id, preview.Code, target.status)
			}
			if target.status == http.StatusOK {
				mustContainAll(t, preview.Body.String(), source.Title, allowed.Title, general.Title, announcements.Title,
					`id="mod-merge-form"`, `name="target_topic_id"`, "Confirm merge",
					`href="`+html.EscapeString(backPath)+`"`, "Change destination")
			} else {
				mustContainNone(t, preview.Body.String(), `id="mod-merge-form"`, "Confirm merge")
			}
		}
	})
}
