package http

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/dlukt/gobb/internal/forum"
	"github.com/dlukt/gobb/internal/store"
	"github.com/dlukt/gobb/internal/testboard"
	"github.com/dlukt/gobb/internal/testdb"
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

func TestPrivateMessagePagination(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		bob := loginAccountClient(t, fx, "bob@example.com", testboard.TestPassword)
		admin := loginAccountClient(t, fx, "admin@example.com", testboard.TestPassword)
		adminID := wf.board.Users["admin"].ID
		at := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)

		message := func(conversationID int64, sender, body string, when time.Time) store.PMMessage {
			t.Helper()
			msg, err := fx.store.CreatePMMessage(ctx, store.PMMessage{
				ConversationID: conversationID, SenderUserID: sender, BodyMD: body, BodyHTML: "<p>" + body + "</p>", CreatedAt: when,
			})
			if err != nil {
				t.Fatal(err)
			}
			return msg
		}
		thread := func(subject, sender string, when time.Time) store.PMConversation {
			t.Helper()
			conversation, err := fx.store.CreatePMConversation(ctx, store.PMConversation{
				Subject: subject, CreatedByUserID: sender, CreatedAt: when, LastMessageAt: when,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, userID := range []string{wf.aliceID, wf.bobID} {
				if _, err := fx.store.EnsurePMParticipant(ctx, store.PMParticipant{
					ConversationID: conversation.ID, UserID: userID, JoinedAt: when,
				}); err != nil {
					t.Fatal(err)
				}
			}
			message(conversation.ID, sender, "Starter preview", when)
			return conversation
		}
		const pageSize = forum.DefaultPMPageSize
		subject := func(i int) string { return fmt.Sprintf("Mailbox thread %03d", i) }
		longThread := thread(subject(1), wf.bobID, at)
		traced, log := testdb.OpenTracedStore(t, fx.harness)
		service := forum.NewService(traced)
		inboxQueries := func(box string, page int64, wantRows int) int {
			t.Helper()
			start := len(log.Statements())
			inbox, err := service.ListPMInbox(ctx, wf.board.Users["bob"].Viewer(), box, page)
			if err != nil || len(inbox.Conversations) != wantRows {
				t.Fatalf("list %s page %d returned %d rows, %v, want %d rows", box, page, len(inbox.Conversations), err, wantRows)
			}
			queries := 0
			for _, statement := range log.Statements()[start:] {
				if strings.HasPrefix(statement, "-- name:") {
					queries++
				}
			}
			return queries
		}
		baseline := inboxQueries("inbox", 1, 1)
		if baseline == 0 {
			t.Fatal("inbox query log is empty")
		}

		for i := 2; i <= pageSize+1; i++ {
			item := thread(subject(i), wf.bobID, at)
			if i == 2 {
				if _, err := fx.store.EnsurePMParticipant(ctx, store.PMParticipant{
					ConversationID: item.ID, UserID: adminID, JoinedAt: at,
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
		thread("Incoming only", wf.aliceID, at.Add(time.Second))
		if _, err := fx.store.EnsurePMParticipant(ctx, store.PMParticipant{
			ConversationID: longThread.ID, UserID: adminID, JoinedAt: at, LeftAt: &at,
		}); err != nil {
			t.Fatal(err)
		}
		var boundaryMessage store.PMMessage
		for i := 1; i <= pageSize+2; i++ {
			sender := wf.aliceID
			if i == pageSize+2 {
				// The latest sender left this conversation and remains active in another.
				sender = adminID
			}
			msg := message(longThread.ID, sender, fmt.Sprintf("page-body-%03d", i), at)
			if i == 2 {
				boundaryMessage = msg
			}
		}
		if got := inboxQueries("inbox", 1, pageSize); got != baseline {
			t.Fatalf("full inbox used %d queries, single-row inbox used %d", got, baseline)
		}
		if got := inboxQueries("inbox", 2, 2); got != baseline {
			t.Fatalf("second inbox page used %d queries, single-row inbox used %d", got, baseline)
		}
		if got := inboxQueries("sent", 1, pageSize); got != baseline {
			t.Fatalf("full sent page used %d queries, single-row inbox used %d", got, baseline)
		}

		getPage := func(path string) string {
			t.Helper()
			rec := bob.get(path)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200", path, rec.Code)
			}
			return rec.Body.String()
		}
		path := fmt.Sprintf("/messages/%d", longThread.ID)
		inbox := getPage("/messages")
		mustContainAll(t, inbox, "Page 1 of 2", `href="/messages?page=2"`, "Incoming only", subject(pageSize+1), fmt.Sprintf("%d unread", pageSize+3))
		mustContainNone(t, inbox, subject(1), subject(2))
		olderInbox := getPage("/messages?page=2")
		mustContainAll(t, olderInbox, "Page 2 of 2", `href="/messages" rel="prev"`, subject(1), subject(2), `href="`+path+`"`, "alice, bob", fmt.Sprintf("page-body-%03d", pageSize+2), "Unknown user ·")
		mustContainNone(t, olderInbox, "Incoming only", subject(3))
		sent := getPage("/messages?box=sent")
		mustContainAll(t, sent, `href="/messages?box=sent&amp;page=2"`, subject(2), fmt.Sprintf("%d unread", pageSize+2))
		mustContainNone(t, sent, "Incoming only", subject(1))
		olderSent := getPage("/messages?box=sent&page=2")
		mustContainAll(t, olderSent, `href="/messages?box=sent" rel="prev"`, "Page 2 of 2", subject(1))
		mustContainNone(t, olderSent, "Incoming only", subject(2))

		if rec := admin.get(path + "?page=2"); rec.Code != http.StatusNotFound {
			t.Fatalf("former participant old page status = %d, want 404", rec.Code)
		}
		for _, invalid := range []string{"/messages?page=3", "/messages?box=sent&page=3", path + "?page=3"} {
			if rec := bob.get(invalid); rec.Code != http.StatusNotFound {
				t.Fatalf("out-of-range GET %s status = %d, want 404", invalid, rec.Code)
			}
		}
		assertUnread := func(want int64) {
			t.Helper()
			if got, err := fx.store.CountUnreadPMMessages(ctx, longThread.ID, wf.bobID); err != nil || got != want {
				t.Fatalf("unread = %d, %v, want %d", got, err, want)
			}
		}
		assertUnread(pageSize + 2)
		older := getPage(path + "?page=2")
		mustContainAll(t, older, "Page 2 of 2", "Starter preview", "page-body-001", "page-body-002", `href="`+path+`" rel="prev"`, `action="`+path+`/replies?page=2"`)
		mustContainNone(t, older, "page-body-003")
		if strings.Index(older, "page-body-001") >= strings.Index(older, "page-body-002") {
			t.Fatal("old messages are out of chronological order")
		}
		assertUnread(pageSize)
		participant, err := fx.store.GetPMParticipant(ctx, longThread.ID, wf.bobID)
		if err != nil || participant.LastReadMessageID == nil || *participant.LastReadMessageID != boundaryMessage.ID {
			t.Fatalf("older page read marker = %+v, %v, want message %d", participant, err, boundaryMessage.ID)
		}

		invalidReply := bob.postForm(path+"/replies?page=2", url.Values{"body": {""}})
		if invalidReply.Code != http.StatusBadRequest {
			t.Fatalf("invalid reply status = %d, want 400", invalidReply.Code)
		}
		mustContainAll(t, invalidReply.Body.String(), "Page 2 of 2", "page-body-002")
		assertUnread(pageSize)
		mustContainAll(t, getPage("/messages?page=2"), fmt.Sprintf("%d unread", pageSize+1))

		latest := getPage(path)
		mustContainAll(t, latest, "Page 1 of 2", "page-body-003", fmt.Sprintf("page-body-%03d", pageSize+2), `href="`+path+`?page=2" rel="next"`)
		mustContainNone(t, latest, "page-body-002", "Starter preview")
		assertUnread(0)
		getPage(path + "?page=2")
		assertUnread(0)

		reply := bob.postForm(path+"/replies?page=2", url.Values{"body": {"Reply from older page"}})
		location := reply.Header().Get("Location")
		if reply.Code != http.StatusSeeOther || !strings.HasPrefix(location, path+"#message-") {
			t.Fatalf("reply from older page redirect = %d %q", reply.Code, location)
		}
		mustContainAll(t, getPage(path), "Reply from older page", fmt.Sprintf(`id="message-%d"`, messageIDFromLocation(t, location)))
	})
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
		if conversations, err := fx.store.ListPMMailbox(ctx, wf.aliceID, false, 20, 0); err != nil || conversations.Total != 0 {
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
		messages, _, err := fx.store.ListPMMessagesForParticipant(ctx, conversationID, wf.aliceID, 20, 0)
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
		replyMessages, _, err := fx.store.ListPMMessagesForParticipant(ctx, conversationID, wf.aliceID, 20, 0)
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
		allMessages, _, err := fx.store.ListPMMessagesForParticipant(ctx, conversationID, wf.aliceID, 20, 0)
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
		if conversations, err := fx.store.ListPMMailbox(ctx, wf.aliceID, false, 20, 0); err != nil || conversations.Total != 0 {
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
		if conversations, err := fx.store.ListPMMailbox(ctx, wf.aliceID, false, 20, 0); err != nil || conversations.Total != 0 {
			t.Fatalf("permission-denied message stored conversations = %+v, %v", conversations, err)
		}
	})
}
