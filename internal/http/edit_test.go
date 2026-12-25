package http

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func loginAccountClient(t *testing.T, fx *accountFixture, email, password string) *accountClient {
	t.Helper()
	client := newAccountClient(fx)
	client.get("/login")
	rec := client.postForm("/login", url.Values{"email": {email}, "password": {password}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login %s status = %d, body = %s", email, rec.Code, rec.Body.String())
	}
	fx.limiter.reset()
	return client
}

func verifyFixtureAccount(t *testing.T, fx *accountFixture, email string) {
	t.Helper()
	token := fx.mailer.waitToken(t, "verification", email, 1)
	if _, err := fx.harness.Auth.VerifyEmail(context.Background(), core.VerifyEmailCommand{Token: token}); err != nil {
		t.Fatalf("verify %s: %v", email, err)
	}
}

func createHTTPTopic(t *testing.T, wf *writeFixture, board store.Forum, title, body string) (store.Topic, store.Post) {
	t.Helper()
	rec := wf.alice.postForm("/f/"+strconv.FormatInt(board.ID, 10)+"/topics", url.Values{
		"title": {title}, "body": {body},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("create topic %q status = %d, body = %s", title, rec.Code, rec.Body.String())
	}
	topicID := topicIDFromLocation(t, rec.Header().Get("Location"))
	ctx := context.Background()
	topic, err := wf.board.Store.GetTopicByID(ctx, topicID)
	if err != nil {
		t.Fatalf("GetTopicByID: %v", err)
	}
	posts, err := wf.board.Store.ListPostsByTopic(ctx, topicID, 10, 0)
	if err != nil || len(posts) == 0 {
		t.Fatalf("ListPostsByTopic: %v (len %d)", err, len(posts))
	}
	return topic, posts[0]
}

func setPostCreatedAt(t *testing.T, fx *accountFixture, postID int64, at time.Time) {
	t.Helper()
	at = at.UTC()
	ctx := context.Background()
	var err error
	switch fx.harness.Config.DatabaseDriver {
	case "sqlite":
		_, err = fx.harness.DB.SQLite.ExecContext(ctx,
			`UPDATE posts SET created_at = ?, updated_at = ? WHERE id = ?`, at, at, postID)
	case "postgres":
		_, err = fx.harness.DB.Postgres.Exec(ctx,
			`UPDATE posts SET created_at = $1, updated_at = $2 WHERE id = $3`, at, at, postID)
	default:
		t.Fatalf("unexpected driver %q", fx.harness.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("set post created_at: %v", err)
	}
}

func TestEditPostHTTPFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		board := wf.board.Forums["general"]
		topic, first := createHTTPTopic(t, wf, board, "HTTP editable topic", "Original **body**")
		topicPath := topicHref(topic)
		editPath := fmt.Sprintf("/posts/%d/edit", first.ID)
		deletePath := fmt.Sprintf("/posts/%d/delete", first.ID)

		ownView := wf.alice.get(topicPath)
		if ownView.Code != http.StatusOK {
			t.Fatalf("own topic view status = %d, body = %s", ownView.Code, ownView.Body.String())
		}
		mustContainAll(t, ownView.Body.String(),
			`href="`+editPath+`"`,
			`action="`+deletePath+`"`,
			`aria-label="Edit post #1"`,
			"Delete topic",
			"Deleting this topic hides the entire discussion, including any replies. A moderator can restore it.",
			"Confirm deletion",
		)
		guest := newAccountClient(fx)
		guestView := guest.get(topicPath)
		if guestView.Code != http.StatusOK {
			t.Fatalf("guest topic view status = %d", guestView.Code)
		}
		mustContainNone(t, guestView.Body.String(), editPath, deletePath, `aria-label="Edit post #1"`, "Delete topic")

		if rec := guest.get(editPath); rec.Code != http.StatusForbidden {
			t.Fatalf("guest GET edit status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}
		guest.ensureCSRF()
		if rec := guest.postForm(editPath, url.Values{"body": {"Guest edit"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST edit status = %d, want 403", rec.Code)
		}

		fx.registerUser(t, "unverified-edit@example.com", "unverifiededit", "TestPassword123!", false)
		unverified := loginAccountClient(t, fx, "unverified-edit@example.com", "TestPassword123!")
		if rec := unverified.get(editPath); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified GET edit status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}
		if rec := unverified.postForm(editPath, url.Values{"body": {"Unverified edit"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified POST edit status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}
		if rec := unverified.postForm(deletePath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified POST delete status = %d, want 403", rec.Code)
		}

		form := wf.alice.get(editPath)
		if form.Code != http.StatusOK {
			t.Fatalf("GET edit status = %d, body = %s", form.Code, form.Body.String())
		}
		if got := form.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("edit Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, form)
		mustContainAll(t, form.Body.String(),
			"<h1>Edit post</h1>",
			`action="`+editPath+`"`,
			`id="edit-post-form"`,
			`id="edit-body"`,
			"Original **body**",
			`name="edit_reason"`,
			`name="csrf_token"`,
			`id="markdown-preview"`,
			"Save changes",
			`href="`+topicPath+`"`,
		)
		mustContainNone(t, form.Body.String(), "Revision history")

		noCSRF := wf.alice.postFormWithoutToken(editPath, url.Values{"body": {"No CSRF edit"}})
		if noCSRF.Code != http.StatusForbidden {
			t.Fatalf("edit without CSRF status = %d, want 403", noCSRF.Code)
		}
		invalid := wf.alice.postForm(editPath, url.Values{
			"body": {"   "}, "edit_reason": {"still here"},
		})
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("invalid edit status = %d, body = %s", invalid.Code, invalid.Body.String())
		}
		mustContainAll(t, invalid.Body.String(), "Enter a message.", `id="edit-body"`, "still here")
		reloaded, err := fx.store.GetPostByID(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.BodyMD != "Original **body**" || reloaded.EditCount != 0 {
			t.Fatalf("rejected edit changed post = %+v", reloaded)
		}

		valid := wf.alice.postForm(editPath, url.Values{
			"body":        {"Edited **body** <script>alert(1)</script>"},
			"edit_reason": {"fix typo"},
		})
		if valid.Code != http.StatusSeeOther {
			t.Fatalf("edit status = %d, body = %s", valid.Code, valid.Body.String())
		}
		location := valid.Header().Get("Location")
		if want := topicPath + "#post-" + strconv.FormatInt(first.ID, 10); location != want {
			t.Fatalf("edit Location = %q, want %q", location, want)
		}
		reloaded, err = fx.store.GetPostByID(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if reloaded.BodyMD != "Edited **body** <script>alert(1)</script>" ||
			!strings.Contains(reloaded.BodyHTML, "<strong>body</strong>") ||
			strings.Contains(reloaded.BodyHTML, "<script") ||
			reloaded.EditCount != 1 || reloaded.EditedAt == nil {
			t.Fatalf("post after edit = %+v", reloaded)
		}
		revisions, err := fx.store.ListPostRevisionsByPost(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(revisions) != 1 || revisions[0].BodyMD != "Original **body**" ||
			revisions[0].EditorUserID != wf.aliceID || revisions[0].EditReason != "fix typo" {
			t.Fatalf("revisions after edit = %+v", revisions)
		}
		afterEdit := wf.alice.get(topicPath)
		if afterEdit.Code != http.StatusOK {
			t.Fatalf("topic after edit status = %d", afterEdit.Code)
		}
		mustContainAll(t, afterEdit.Body.String(), "Post updated.", "<strong>body</strong>", "Edited ")
		mustContainNone(t, afterEdit.Body.String(), "<script>alert(1)</script>", "Original **body**")

		// Moderators see revision history on the edit form.
		verifyFixtureAccount(t, fx, "admin@example.com")
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		adminForm := admin.get(editPath)
		if adminForm.Code != http.StatusOK {
			t.Fatalf("admin GET edit status = %d, body = %s", adminForm.Code, adminForm.Body.String())
		}
		mustContainAll(t, adminForm.Body.String(),
			"Revision history",
			"Original <strong>body</strong>",
			"fix typo",
			"alice",
		)

		// Another verified regular user cannot edit or delete the post.
		fx.registerUser(t, "other-editor@example.com", "othereditor", "TestPassword123!", true)
		other := loginAccountClient(t, fx, "other-editor@example.com", "TestPassword123!")
		if rec := other.get(editPath); rec.Code != http.StatusForbidden {
			t.Fatalf("other GET edit status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Permission denied")
		}
		if rec := other.postForm(editPath, url.Values{"body": {"Hijack"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("other POST edit status = %d, want 403", rec.Code)
		}
		if rec := other.postForm(deletePath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("other POST delete status = %d, want 403", rec.Code)
		}
		otherView := other.get(topicPath)
		if otherView.Code != http.StatusOK {
			t.Fatalf("other topic view status = %d", otherView.Code)
		}
		mustContainNone(t, otherView.Body.String(), editPath, deletePath)

		// Own-post edit window expiry blocks the author, and zero is unlimited.
		if err := fx.store.SetSetting(ctx, "posting.edit_window_minutes", "1"); err != nil {
			t.Fatal(err)
		}
		setPostCreatedAt(t, fx, first.ID, time.Now().UTC().Add(-2*time.Hour))
		if rec := wf.alice.get(editPath); rec.Code != http.StatusForbidden {
			t.Fatalf("expired GET edit status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Edit window expired")
		}
		if rec := wf.alice.postForm(editPath, url.Values{"body": {"Too late"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("expired POST edit status = %d, want 403", rec.Code)
		}
		if err := fx.store.SetSetting(ctx, "posting.edit_window_minutes", "0"); err != nil {
			t.Fatal(err)
		}
		if rec := wf.alice.get(editPath); rec.Code != http.StatusOK {
			t.Fatalf("unlimited window GET edit status = %d, want 200", rec.Code)
		}
	})
}

func TestDeletePostHTTPFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		ctx := context.Background()
		board := wf.board.Forums["general"]
		topic, first := createHTTPTopic(t, wf, board, "HTTP delete topic", "First post body")
		topicPath := topicHref(topic)

		replyRec := wf.alice.postForm(fmt.Sprintf("/t/%d/replies", topic.ID), url.Values{"body": {"Reply to delete"}})
		if replyRec.Code != http.StatusSeeOther {
			t.Fatalf("create reply status = %d, body = %s", replyRec.Code, replyRec.Body.String())
		}
		replyID := postIDFromLocation(t, replyRec.Header().Get("Location"))
		replyDeletePath := fmt.Sprintf("/posts/%d/delete", replyID)
		firstDeletePath := fmt.Sprintf("/posts/%d/delete", first.ID)

		topicView := wf.alice.get(topicPath)
		if topicView.Code != http.StatusOK {
			t.Fatalf("topic view status = %d", topicView.Code)
		}
		mustContainAll(t, topicView.Body.String(),
			`action="`+firstDeletePath+`"`,
			`action="`+replyDeletePath+`"`,
			"Delete topic",
			`aria-label="Delete post #2"`,
		)

		beforeTopic, err := fx.store.GetTopicByID(ctx, topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		beforeForum, err := fx.store.GetForumByID(ctx, board.ID)
		if err != nil {
			t.Fatal(err)
		}
		beforeProfile, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}

		noCSRF := wf.alice.postFormWithoutToken(replyDeletePath, nil)
		if noCSRF.Code != http.StatusForbidden {
			t.Fatalf("delete without CSRF status = %d, want 403", noCSRF.Code)
		}
		fx.registerUser(t, "unverified-delete@example.com", "unverifieddelete", "TestPassword123!", false)
		unverified := loginAccountClient(t, fx, "unverified-delete@example.com", "TestPassword123!")
		if rec := unverified.postForm(replyDeletePath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("unverified delete status = %d, want 403", rec.Code)
		} else {
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}
		fx.registerUser(t, "other-deleter@example.com", "otherdeleter", "TestPassword123!", true)
		other := loginAccountClient(t, fx, "other-deleter@example.com", "TestPassword123!")
		if rec := other.postForm(replyDeletePath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("other delete status = %d, want 403", rec.Code)
		}

		delReply := wf.alice.postForm(replyDeletePath, nil)
		if delReply.Code != http.StatusSeeOther {
			t.Fatalf("delete reply status = %d, body = %s", delReply.Code, delReply.Body.String())
		}
		if got := delReply.Header().Get("Location"); got != topicPath {
			t.Fatalf("delete reply Location = %q, want %q", got, topicPath)
		}
		deletedReply, err := fx.store.GetPostByID(ctx, replyID)
		if err != nil {
			t.Fatal(err)
		}
		if deletedReply.DeletedAt == nil || deletedReply.DeletedBy == nil || *deletedReply.DeletedBy != wf.aliceID {
			t.Fatalf("deleted reply = %+v", deletedReply)
		}
		afterTopic, err := fx.store.GetTopicByID(ctx, topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterTopic.ReplyCount != beforeTopic.ReplyCount-1 ||
			afterTopic.LastPostID == nil || *afterTopic.LastPostID != first.ID {
			t.Fatalf("topic after reply delete = %+v, before = %+v", afterTopic, beforeTopic)
		}
		afterForum, err := fx.store.GetForumByID(ctx, board.ID)
		if err != nil {
			t.Fatal(err)
		}
		if afterForum.PostCount != beforeForum.PostCount-1 ||
			afterForum.LastPostID == nil || *afterForum.LastPostID != first.ID {
			t.Fatalf("forum after reply delete = %+v, before = %+v", afterForum, beforeForum)
		}
		afterProfile, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		if afterProfile.PostCount != beforeProfile.PostCount-1 ||
			afterProfile.TopicCount != beforeProfile.TopicCount {
			t.Fatalf("profile after reply delete = %+v, before = %+v", afterProfile, beforeProfile)
		}
		deletedView := wf.alice.get(topicPath)
		if deletedView.Code != http.StatusOK {
			t.Fatalf("topic after reply delete status = %d", deletedView.Code)
		}
		mustContainAll(t, deletedView.Body.String(), "Post deleted.")
		mustContainNone(t, deletedView.Body.String(), "Reply to delete")

		delFirst := wf.alice.postForm(firstDeletePath, nil)
		if delFirst.Code != http.StatusSeeOther {
			t.Fatalf("delete first post status = %d, body = %s", delFirst.Code, delFirst.Body.String())
		}
		if got, want := delFirst.Header().Get("Location"), forumHref(board); got != want {
			t.Fatalf("delete first Location = %q, want %q", got, want)
		}
		deletedTopic, err := fx.store.GetTopicByID(ctx, topic.ID)
		if err != nil {
			t.Fatal(err)
		}
		if deletedTopic.DeletedAt == nil || deletedTopic.DeletedBy == nil || *deletedTopic.DeletedBy != wf.aliceID {
			t.Fatalf("soft-deleted topic = %+v", deletedTopic)
		}
		deletedFirst, err := fx.store.GetPostByID(ctx, first.ID)
		if err != nil {
			t.Fatal(err)
		}
		if deletedFirst.DeletedAt == nil || deletedFirst.DeletedBy == nil || *deletedFirst.DeletedBy != wf.aliceID {
			t.Fatalf("soft-deleted first post = %+v", deletedFirst)
		}
		finalForum, err := fx.store.GetForumByID(ctx, board.ID)
		if err != nil {
			t.Fatal(err)
		}
		if finalForum.TopicCount != afterForum.TopicCount-1 ||
			finalForum.PostCount != afterForum.PostCount-1 {
			t.Fatalf("forum after topic delete = %+v, before = %+v", finalForum, afterForum)
		}
		finalProfile, err := fx.store.GetUserProfile(ctx, wf.aliceID)
		if err != nil {
			t.Fatal(err)
		}
		if finalProfile.PostCount != afterProfile.PostCount-1 ||
			finalProfile.TopicCount != afterProfile.TopicCount-1 {
			t.Fatalf("profile after topic delete = %+v, before = %+v", finalProfile, afterProfile)
		}
		forumPage := wf.alice.get(forumHref(board))
		if forumPage.Code != http.StatusOK {
			t.Fatalf("forum after topic delete status = %d", forumPage.Code)
		}
		mustContainAll(t, forumPage.Body.String(), "Topic deleted.")
		mustContainNone(t, forumPage.Body.String(), "HTTP delete topic")
		if rec := wf.alice.get(topicPath); rec.Code != http.StatusNotFound {
			t.Fatalf("deleted topic GET status = %d, want 404", rec.Code)
		}
		if rec := wf.alice.postForm(firstDeletePath, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("repeat delete status = %d, want 404", rec.Code)
		}
	})
}

func TestTopicDeleteProtectsOtherMembersReplies(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		board := wf.board.Forums["general"]
		topic, first := createHTTPTopic(t, wf, board, "Shared discussion", "Opening post")
		topicPath := topicHref(topic)
		firstDeletePath := fmt.Sprintf("/posts/%d/delete", first.ID)
		modDeletePath := fmt.Sprintf("/mod/topics/%d/delete", topic.ID)
		modRestorePath := fmt.Sprintf("/mod/topics/%d/restore", topic.ID)
		const restriction = "Only moderators can delete topics with visible replies from other members."
		const replyBody = "Reply from a second member"

		// Submit the author's old action after another member replies.
		authorPage := wf.alice.get(topicPath)
		mustContainAll(t, authorPage.Body.String(), `action="`+firstDeletePath+`"`)
		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		if rec := bob.postForm(fmt.Sprintf("/t/%d/replies", topic.ID), url.Values{"body": {replyBody}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("create reply status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if rec := wf.alice.postForm(firstDeletePath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("author delete status = %d, want 403, body = %s", rec.Code, rec.Body.String())
		} else {
			mustContainAll(t, rec.Body.String(), restriction)
		}
		if rec := wf.alice.postForm(modDeletePath, nil); rec.Code != http.StatusForbidden {
			t.Fatalf("author moderation delete status = %d, want 403", rec.Code)
		}
		authorPage = wf.alice.get(topicPath)
		if authorPage.Code != http.StatusOK {
			t.Fatalf("author topic status = %d, want 200", authorPage.Code)
		}
		mustContainAll(t, authorPage.Body.String(), restriction)
		mustContainNone(t, authorPage.Body.String(), firstDeletePath, modDeletePath, "Delete topic")

		checkReplyVisible := func() {
			t.Helper()
			rec := bob.get(topicPath)
			if rec.Code != http.StatusOK {
				t.Fatalf("reply author's topic status = %d, want 200", rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Opening post", replyBody)
		}
		checkReplyVisible()

		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		modPage := admin.get(topicPath)
		mustContainAll(t, modPage.Body.String(),
			`action="`+modDeletePath+`"`, "Delete topic", "including any replies", "Confirm deletion")
		mustContainNone(t, modPage.Body.String(), `aria-label="Delete post #1"`, fmt.Sprintf("/mod/posts/%d/delete", first.ID))
		if rec := admin.postForm(modDeletePath, nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != forumHref(board) {
			t.Fatalf("moderator delete response = %d %q", rec.Code, rec.Header().Get("Location"))
		}
		if rec := bob.get(topicPath); rec.Code != http.StatusNotFound {
			t.Fatalf("deleted topic status for reply author = %d, want 404", rec.Code)
		}
		if rec := admin.postForm(modRestorePath, nil); rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != topicPath {
			t.Fatalf("moderator restore response = %d %q", rec.Code, rec.Header().Get("Location"))
		}
		checkReplyVisible()
	})
}
