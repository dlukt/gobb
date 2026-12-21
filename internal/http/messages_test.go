package http

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
)

func messageIDFromLocation(t *testing.T, location string) int64 {
	t.Helper()
	_, fragment, ok := strings.Cut(location, "#message-")
	if !ok {
		t.Fatalf("location %q has no message fragment", location)
	}
	id, err := strconv.ParseInt(fragment, 10, 64)
	if err != nil {
		t.Fatalf("parse message location %q: %v", location, err)
	}
	return id
}

func conversationIDFromLocation(t *testing.T, location string) int64 {
	t.Helper()
	path, _, _ := strings.Cut(location, "#")
	if !strings.HasPrefix(path, "/messages/") {
		t.Fatalf("location %q is not a conversation path", location)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(path, "/messages/"), 10, 64)
	if err != nil {
		t.Fatalf("parse conversation location %q: %v", location, err)
	}
	return id
}

func TestPrivateMessagesHTTPFlowIsolationAndXSS(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)

		guest := newAccountClient(fx)
		for _, path := range []string{"/messages", "/messages/new", "/messages/1"} {
			rec := guest.get(path)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("guest GET %s status = %d, want 403", path, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}
		if rec := guest.postForm("/messages/new", url.Values{"recipients": {"bob"}}); rec.Code != http.StatusForbidden {
			t.Fatalf("guest POST /messages/new status = %d, want 403", rec.Code)
		}

		newForm := wf.alice.get("/messages/new")
		if newForm.Code != http.StatusOK {
			t.Fatalf("GET /messages/new status = %d, body = %s", newForm.Code, newForm.Body.String())
		}
		if got := newForm.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("new message Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, newForm)
		mustContainAll(t, newForm.Body.String(),
			"<h1>New message</h1>",
			`action="/messages/new"`,
			`name="recipients"`,
			`name="subject"`,
			`name="body"`,
			`name="csrf_token"`,
		)

		if rec := wf.alice.postFormWithoutToken("/messages/new", url.Values{
			"recipients": {"bob"}, "subject": {"CSRF"}, "body": {"Blocked"},
		}); rec.Code != http.StatusForbidden {
			t.Fatalf("message without CSRF status = %d, want 403", rec.Code)
		}
		if conversations, err := fx.store.ListPMConversationsForParticipant(ctx, wf.aliceID); err != nil || len(conversations) != 0 {
			t.Fatalf("CSRF-rejected message stored conversations = %+v, %v", conversations, err)
		}

		for _, tc := range []struct {
			name   string
			values url.Values
			want   string
		}{
			{name: "subject", values: url.Values{"recipients": {"bob"}, "subject": {" "}, "body": {"Hello"}}, want: "Enter a subject."},
			{name: "recipients", values: url.Values{"recipients": {"nobody"}, "subject": {"Hello"}, "body": {"Hello"}}, want: "No member named @nobody."},
			{name: "self", values: url.Values{"recipients": {"alice"}, "subject": {"Hello"}, "body": {"Hello"}}, want: "You cannot send a private message to yourself."},
			{name: "body", values: url.Values{"recipients": {"bob"}, "subject": {"Hello"}, "body": {" "}}, want: "Enter a message."},
			{name: "escaped", values: url.Values{"recipients": {""}, "subject": {"<script>alert(1)</script>"}, "body": {"Body"}}, want: "Enter at least one recipient."},
		} {
			rec := wf.alice.postForm("/messages/new", tc.values)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("%s validation status = %d, body = %s", tc.name, rec.Code, rec.Body.String())
			}
			mustContainAll(t, rec.Body.String(), tc.want)
			if tc.name == "escaped" {
				mustContainNone(t, rec.Body.String(), "<script>alert(1)</script>")
				mustContainAll(t, rec.Body.String(), "&lt;script&gt;alert(1)&lt;/script&gt;")
			}
		}

		createRec := wf.alice.postForm("/messages/new", url.Values{
			"recipients": {"bob"},
			"subject":    {"Secret plans"},
			"body":       {"top-secret-body Hello **bob** <script>alert(1)</script><img src=x onerror=alert(2)>"},
		})
		if createRec.Code != http.StatusSeeOther {
			t.Fatalf("create message status = %d, body = %s", createRec.Code, createRec.Body.String())
		}
		conversationID := conversationIDFromLocation(t, createRec.Header().Get("Location"))
		conversation, err := fx.store.GetPMConversationForParticipant(ctx, conversationID, wf.aliceID)
		if err != nil || conversation.Subject != "Secret plans" {
			t.Fatalf("stored conversation = %+v, %v", conversation, err)
		}
		messages, err := fx.store.ListPMMessagesForParticipant(ctx, conversationID, wf.aliceID)
		if err != nil || len(messages) != 1 {
			t.Fatalf("stored messages = %+v, %v", messages, err)
		}
		firstMessage := messages[0]
		if strings.Contains(firstMessage.BodyHTML, "<script") ||
			strings.Contains(strings.ToLower(firstMessage.BodyHTML), "onerror=") ||
			!strings.Contains(firstMessage.BodyHTML, "<strong>bob</strong>") {
			t.Fatalf("stored message HTML not sanitized: %q", firstMessage.BodyHTML)
		}
		bobID := wf.bobID
		notifications, err := fx.store.ListNotificationsByUser(ctx, bobID)
		if err != nil || len(notifications) != 1 || notifications[0].Kind != store.NotificationKindPM ||
			notifications[0].ConversationID == nil || *notifications[0].ConversationID != conversationID {
			t.Fatalf("bob PM notifications = %+v, %v", notifications, err)
		}
		if aliceNotifications, err := fx.store.ListNotificationsByUser(ctx, wf.aliceID); err != nil || len(aliceNotifications) != 0 {
			t.Fatalf("alice self PM notifications = %+v, %v", aliceNotifications, err)
		}
		if unread, err := fx.store.CountUnreadPMMessages(ctx, conversationID, bobID); err != nil || unread != 1 {
			t.Fatalf("bob unread before view = %d, %v, want 1", unread, err)
		}

		aliceSent := wf.alice.get("/messages?box=sent")
		if aliceSent.Code != http.StatusOK {
			t.Fatalf("alice sent status = %d, body = %s", aliceSent.Code, aliceSent.Body.String())
		}
		mustContainAll(t, aliceSent.Body.String(),
			"<h1>Messages</h1>",
			"Sent",
			"Secret plans",
			"1 conversation",
			"0 unread",
		)
		aliceInbox := wf.alice.get("/messages")
		if aliceInbox.Code != http.StatusOK {
			t.Fatalf("alice inbox status = %d", aliceInbox.Code)
		}
		mustContainAll(t, aliceInbox.Body.String(), "Secret plans", "0 unread")

		bobInbox := bob.get("/messages")
		if bobInbox.Code != http.StatusOK {
			t.Fatalf("bob inbox status = %d, body = %s", bobInbox.Code, bobInbox.Body.String())
		}
		if got := bobInbox.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("bob inbox Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		assertDocumentNonce(t, bobInbox)
		mustContainAll(t, bobInbox.Body.String(),
			"Secret plans",
			"1 conversation",
			"1 unread",
			`aria-label="1 unread messages"`,
			"top-secret-body",
		)
		mustContainNone(t, bobInbox.Body.String(), "<script>alert(1)</script>", "onerror=")

		bobNotifications := bob.get("/notifications")
		if bobNotifications.Code != http.StatusOK {
			t.Fatalf("bob notifications status = %d", bobNotifications.Code)
		}
		mustContainAll(t, bobNotifications.Body.String(),
			"alice sent you a private message: Secret plans",
			`href="/messages/`+strconv.FormatInt(conversationID, 10)+`"`,
			"Private message",
		)

		bobConversation := bob.get("/messages/" + strconv.FormatInt(conversationID, 10))
		if bobConversation.Code != http.StatusOK {
			t.Fatalf("bob conversation status = %d, body = %s", bobConversation.Code, bobConversation.Body.String())
		}
		assertDocumentNonce(t, bobConversation)
		mustContainAll(t, bobConversation.Body.String(),
			"<h1>Secret plans</h1>",
			"Participants: alice, bob",
			"<strong>bob</strong>",
			"top-secret-body",
			`href="/u/`+wf.aliceID+`-alice"`,
			`action="/messages/`+strconv.FormatInt(conversationID, 10)+`/replies"`,
			"Send reply",
		)
		mustContainNone(t, bobConversation.Body.String(),
			"<script>alert(1)</script>",
			"onerror=",
			"/delete",
		)
		if unread, err := fx.store.CountUnreadPMMessages(ctx, conversationID, bobID); err != nil || unread != 0 {
			t.Fatalf("bob unread after view = %d, %v, want 0", unread, err)
		}
		mustContainAll(t, bob.get("/messages").Body.String(), "0 unread")

		replyRec := bob.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/replies", url.Values{
			"body": {"Reply <img src=x onerror=alert(3)>"},
		})
		if replyRec.Code != http.StatusSeeOther {
			t.Fatalf("reply status = %d, body = %s", replyRec.Code, replyRec.Body.String())
		}
		replyID := messageIDFromLocation(t, replyRec.Header().Get("Location"))
		replyMessages, err := fx.store.ListPMMessagesForParticipant(ctx, conversationID, wf.aliceID)
		if err != nil || len(replyMessages) != 2 || replyMessages[1].ID != replyID {
			t.Fatalf("messages after reply = %+v, %v", replyMessages, err)
		}
		if strings.Contains(strings.ToLower(replyMessages[1].BodyHTML), "onerror=") ||
			strings.Contains(replyMessages[1].BodyHTML, "<img") {
			t.Fatalf("reply HTML not sanitized: %q", replyMessages[1].BodyHTML)
		}
		if unread, err := fx.store.CountUnreadPMMessages(ctx, conversationID, wf.aliceID); err != nil || unread != 1 {
			t.Fatalf("alice unread after reply = %d, %v, want 1", unread, err)
		}
		aliceConversation := wf.alice.get("/messages/" + strconv.FormatInt(conversationID, 10))
		if aliceConversation.Code != http.StatusOK {
			t.Fatalf("alice conversation status = %d", aliceConversation.Code)
		}
		mustContainAll(t, aliceConversation.Body.String(),
			"Reply",
			`id="message-`+strconv.FormatInt(replyID, 10)+`"`,
			"Delete",
		)
		mustContainNone(t, aliceConversation.Body.String(), "onerror=", "<img")
		if unread, err := fx.store.CountUnreadPMMessages(ctx, conversationID, wf.aliceID); err != nil || unread != 0 {
			t.Fatalf("alice unread after view = %d, %v, want 0", unread, err)
		}

		// Bob cannot delete Alice's message; Alice cannot delete Bob's reply.
		if rec := bob.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/messages/"+strconv.FormatInt(firstMessage.ID, 10)+"/delete", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("recipient delete foreign message status = %d, want 403", rec.Code)
		}
		if rec := wf.alice.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/messages/"+strconv.FormatInt(replyID, 10)+"/delete", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("sender delete foreign reply status = %d, want 403", rec.Code)
		}
		deleteRec := wf.alice.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/messages/"+strconv.FormatInt(firstMessage.ID, 10)+"/delete", nil)
		if deleteRec.Code != http.StatusSeeOther || deleteRec.Header().Get("Location") != "/messages/"+strconv.FormatInt(conversationID, 10) {
			t.Fatalf("delete own message response = %d %q", deleteRec.Code, deleteRec.Header().Get("Location"))
		}
		deletedPage := bob.get("/messages/" + strconv.FormatInt(conversationID, 10))
		if deletedPage.Code != http.StatusOK {
			t.Fatalf("deleted conversation status = %d", deletedPage.Code)
		}
		mustContainAll(t, deletedPage.Body.String(), "This message was deleted.", "Deleted")
		mustContainNone(t, deletedPage.Body.String(), "top-secret-body")
		if rec := wf.alice.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/messages/"+strconv.FormatInt(firstMessage.ID, 10)+"/delete", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("second message delete status = %d, want 404", rec.Code)
		}
		if rec := bob.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/messages/"+strconv.FormatInt(replyID, 10)+"/delete", nil); rec.Code != http.StatusSeeOther {
			t.Fatalf("delete own reply status = %d, body = %s", rec.Code, rec.Body.String())
		}

		// Non-participants (including administrators) cannot access the conversation.
		for _, rec := range []*httptest.ResponseRecorder{
			admin.get("/messages/" + strconv.FormatInt(conversationID, 10)),
		} {
			if rec.Code != http.StatusNotFound {
				t.Fatalf("admin GET conversation status = %d, want 404", rec.Code)
			}
		}
		if rec := admin.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/replies", url.Values{"body": {"Sneaky"}}); rec.Code != http.StatusNotFound {
			t.Fatalf("admin reply status = %d, want 404", rec.Code)
		}
		if rec := admin.postForm("/messages/"+strconv.FormatInt(conversationID, 10)+"/messages/"+strconv.FormatInt(replyID, 10)+"/delete", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("admin delete status = %d, want 404", rec.Code)
		}
		adminInbox := admin.get("/messages")
		if adminInbox.Code != http.StatusOK {
			t.Fatalf("admin inbox status = %d", adminInbox.Code)
		}
		mustContainNone(t, adminInbox.Body.String(), "Secret plans")

		for _, path := range []string{"/messages/abc", "/messages/999999"} {
			if rec := bob.get(path); rec.Code != http.StatusNotFound {
				t.Errorf("GET %s status = %d, want 404", path, rec.Code)
			}
		}
		for _, path := range []string{
			"/messages/999999/replies",
			"/messages/abc/replies",
			"/messages/1/messages/abc/delete",
			"/messages/abc/messages/1/delete",
		} {
			if rec := bob.postForm(path, url.Values{"body": {"x"}}); rec.Code != http.StatusNotFound {
				t.Errorf("POST %s status = %d, want 404", path, rec.Code)
			}
		}

		// Malformed and missing resources leave stored messages intact.
		allMessages, err := fx.store.ListPMMessagesForParticipant(ctx, conversationID, wf.aliceID)
		if err != nil || len(allMessages) != 2 || allMessages[1].DeletedAt == nil {
			t.Fatalf("final messages = %+v, %v", allMessages, err)
		}
	})
}

func TestPrivateMessagesHTTPRateLimitAndPermission(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)

		fx.limiter.reset()
		fx.limiter.allow = false
		rec := wf.alice.postForm("/messages/new", url.Values{
			"recipients": {"bob"}, "subject": {"Limited"}, "body": {"Hello"},
		})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rate limited message status = %d, body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(), "Too many requests")
		call := fx.limiter.lastCall()
		if call.key != "pm:user:"+wf.aliceID || call.limit != 10 || call.window != time.Minute {
			t.Fatalf("PM rate limit call = %+v", call)
		}
		if conversations, err := fx.store.ListPMConversationsForParticipant(ctx, wf.aliceID); err != nil || len(conversations) != 0 {
			t.Fatalf("rate-limited message stored conversations = %+v, %v", conversations, err)
		}
		fx.limiter.allow = true

		// Removing the registered group's use_pm permission blocks all PM routes.
		registered, err := fx.store.GetGroupBySlug(ctx, "registered")
		if err != nil {
			t.Fatal(err)
		}
		if err := fx.store.DeleteUserGroup(ctx, wf.aliceID, registered.ID); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/messages", "/messages/new"} {
			rec := wf.alice.get(path)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("GET %s without use_pm status = %d, want 403", path, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Permission denied")
		}
		if rec := wf.alice.postForm("/messages/new", url.Values{
			"recipients": {"bob"}, "subject": {"Blocked"}, "body": {"Hello"},
		}); rec.Code != http.StatusForbidden {
			t.Fatalf("POST /messages/new without use_pm status = %d, want 403", rec.Code)
		}
		if conversations, err := fx.store.ListPMConversationsForParticipant(ctx, wf.aliceID); err != nil || len(conversations) != 0 {
			t.Fatalf("permission-denied message stored conversations = %+v, %v", conversations, err)
		}
	})
}
