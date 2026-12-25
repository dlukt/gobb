package http

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/testboard"
)

func TestPublishedAttachmentEditsHTTP(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		general := wf.board.Forums["general"]
		if err := fx.store.SetSetting(ctx, "uploads.max_attachments_per_post", "2"); err != nil {
			t.Fatal(err)
		}
		const body = "Original body and files."
		created := wf.alice.postMultipart(fmt.Sprintf("/f/%d/topics", general.ID), url.Values{
			"title": {"Edit published attachments"},
			"body":  {body},
		}, map[string][]uploadFile{
			"attachments": {
				{name: "old.txt", data: []byte("old contents")},
				{name: "other.txt", data: []byte("other contents")},
			},
		})
		if created.Code != http.StatusSeeOther {
			t.Fatalf("create topic status = %d, body = %s", created.Code, created.Body.String())
		}
		topicID := topicIDFromLocation(t, created.Header().Get("Location"))
		posts, err := fx.store.ListPostsByTopic(ctx, topicID, 10, 0)
		if err != nil || len(posts) != 1 {
			t.Fatalf("topic posts = %+v, %v", posts, err)
		}
		postID := posts[0].ID
		attachments, err := fx.store.ListAttachmentsByPost(ctx, postID)
		if err != nil || len(attachments) != 2 {
			t.Fatalf("published attachments = %+v, %v", attachments, err)
		}
		oldID := strconv.FormatInt(attachments[0].ID, 10)
		otherID := strconv.FormatInt(attachments[1].ID, 10)
		oldURL := "/attachments/" + oldID
		otherURL := "/attachments/" + otherID
		editPath := fmt.Sprintf("/posts/%d/edit", postID)
		editForm := wf.alice.get(editPath)
		if editForm.Code != http.StatusOK {
			t.Fatalf("edit form status = %d, body = %s", editForm.Code, editForm.Body.String())
		}
		mustContainAll(t, editForm.Body.String(),
			fmt.Sprintf(`type="checkbox" name="remove_attachments" value="%s" aria-label="Remove old.txt on save"`, oldID),
			fmt.Sprintf(`type="checkbox" name="remove_attachments" value="%s" aria-label="Remove other.txt on save"`, otherID),
		)

		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		edit := url.Values{"body": {body}, "remove_attachments": {oldID}}
		if rec := bob.postForm(editPath, edit); rec.Code != http.StatusForbidden {
			t.Fatalf("other member's removal status = %d, body = %s", rec.Code, rec.Body.String())
		}
		guest := newAccountClient(fx)
		if rec := guest.get(oldURL); rec.Code != http.StatusOK || rec.Body.String() != "old contents" {
			t.Fatalf("old download after rejected removal = %d, %s", rec.Code, rec.Body.String())
		}

		invalid := wf.alice.postMultipart(editPath, edit, map[string][]uploadFile{
			"attachments": {{name: "bad.svg", data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)}},
		})
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("invalid replacement status = %d, body = %s", invalid.Code, invalid.Body.String())
		}
		mustContainAll(t, invalid.Body.String(), `aria-label="Remove old.txt on save" checked`, "That file type is not allowed.")
		if rec := guest.get(oldURL); rec.Code != http.StatusOK {
			t.Fatalf("old download after invalid replacement status = %d", rec.Code)
		}

		replaced := wf.alice.postMultipart(editPath, edit, map[string][]uploadFile{
			"attachments": {{name: "replacement.txt", data: []byte("replacement contents")}},
		})
		if replaced.Code != http.StatusSeeOther {
			t.Fatalf("replace at attachment limit status = %d, body = %s", replaced.Code, replaced.Body.String())
		}
		if rec := guest.get(oldURL); rec.Code != http.StatusNotFound {
			t.Fatalf("old download after replacement status = %d", rec.Code)
		}
		updated, err := fx.store.ListAttachmentsByPost(ctx, postID)
		if err != nil || len(updated) != 2 || updated[0].ID != attachments[1].ID || updated[1].OriginalName != "replacement.txt" {
			t.Fatalf("attachments after replacement = %+v, %v", updated, err)
		}
		replacementURL := fmt.Sprintf("/attachments/%d", updated[1].ID)
		if rec := guest.get(replacementURL); rec.Code != http.StatusOK || rec.Body.String() != "replacement contents" {
			t.Fatalf("replacement download = %d, %s", rec.Code, rec.Body.String())
		}

		moderators := wf.board.Groups["moderators"]
		if err := fx.store.EnsureUserGroup(ctx, wf.bobID, moderators.ID); err != nil {
			t.Fatal(err)
		}
		if err := fx.store.EnsureForumPermission(ctx, general.ID, moderators.ID, string(forum.PermissionModerate)); err != nil {
			t.Fatal(err)
		}
		moderated := bob.postForm(editPath, url.Values{"body": {body}, "remove_attachments": {otherID}})
		if moderated.Code != http.StatusSeeOther {
			t.Fatalf("moderator removal status = %d, body = %s", moderated.Code, moderated.Body.String())
		}
		if rec := bob.get(otherURL); rec.Code != http.StatusNotFound {
			t.Fatalf("removed download for moderator status = %d", rec.Code)
		}
		page := guest.get(topicHref(mustTopic(t, fx, topicID)))
		if page.Code != http.StatusOK {
			t.Fatalf("topic after attachment edits status = %d", page.Code)
		}
		mustContainAll(t, page.Body.String(), body, replacementURL)
		mustContainNone(t, page.Body.String(), oldURL, otherURL)
	})
}
