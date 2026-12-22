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

	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/storage"
	"github.com/dlukt/gobb/internal/store"
)

func TestSecurityHeadersHTTPSAddsHSTS(t *testing.T) {
	httpHandler := mustHandler(t, "http://127.0.0.1:8080")
	if got := get(t, httpHandler, "/").Header().Get("Strict-Transport-Security"); got != "" {
		t.Fatalf("HTTP Strict-Transport-Security = %q, want empty", got)
	}

	httpsHandler, err := NewHandler(Config{BaseURL: "https://forum.example.com", Logger: discardTestLogger()})
	if err != nil {
		t.Fatal(err)
	}
	rec := get(t, httpsHandler, "/")
	if got := rec.Header().Get("Strict-Transport-Security"); !strings.Contains(got, "max-age=31536000") {
		t.Fatalf("HTTPS Strict-Transport-Security = %q", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := rec.Header().Get("Permissions-Policy"); got == "" {
		t.Fatal("Permissions-Policy is empty")
	}
	assertDocumentNonce(t, rec)
}

func TestAuthenticatedBoardPagesArePrivateNoStore(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		wf := newWriteFixture(t, fx)
		rec := wf.alice.get("/")
		if rec.Code != http.StatusOK {
			t.Fatalf("authenticated home status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("authenticated home Cache-Control = %q, want %q", got, accountPageCacheControl)
		}
		topic := wf.board.Topics["recent"]
		topicRec := wf.alice.get(topicHref(topic))
		if topicRec.Code != http.StatusOK {
			t.Fatalf("authenticated topic status = %d", topicRec.Code)
		}
		if got := topicRec.Header().Get("Cache-Control"); got != accountPageCacheControl {
			t.Fatalf("authenticated topic Cache-Control = %q, want %q", got, accountPageCacheControl)
		}

		guest := newAccountClient(fx)
		guestHome := guest.get("/")
		if guestHome.Code != http.StatusOK {
			t.Fatalf("guest home status = %d", guestHome.Code)
		}
		if got := guestHome.Header().Get("Cache-Control"); got != "no-cache" {
			t.Fatalf("guest home Cache-Control = %q, want no-cache", got)
		}
	})
}

func TestGuestViewCookieUsesHostPrefixForHTTPS(t *testing.T) {
	h, err := newHandler(Config{BaseURL: "https://forum.example.com", Logger: discardTestLogger()})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/t/1-example", nil)
	key := h.topicViewKey(rec, req, &appauth.Viewer{})
	if !strings.HasPrefix(key, "guest:") {
		t.Fatalf("topicViewKey = %q, want guest key", key)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("guest cookie count = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != "__Host-gobb_guest" || cookie.Value == "" || !cookie.HttpOnly ||
		!cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("HTTPS guest view cookie = %+v", cookie)
	}

	// Existing __Host- guest cookies are reused without reissuing.
	existing := strings.Repeat("ab", guestViewIDBytes)
	req = httptest.NewRequest(http.MethodGet, "/t/1-example", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-gobb_guest", Value: existing})
	rec = httptest.NewRecorder()
	if got := h.topicViewKey(rec, req, &appauth.Viewer{}); got != "guest:"+existing {
		t.Fatalf("existing HTTPS guest key = %q", got)
	}
	if cookies := rec.Result().Cookies(); len(cookies) != 0 {
		t.Fatalf("reused guest cookie was reissued: %+v", cookies)
	}
}

func TestRedirectQueryControlCharactersAreDropped(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/c/1-general", nil)
	req.URL.RawQuery = "page=2\r\nSet-Cookie: injected=1"
	redirectCanonical(rec, req, "/c/1-general")
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("status = %d, want 301", rec.Code)
	}
	location := rec.Header().Get("Location")
	if location != "/c/1-general" {
		t.Fatalf("Location = %q, want query dropped", location)
	}
	if strings.ContainsAny(location, "\r\n") || len(rec.Result().Header.Values("Set-Cookie")) != 0 {
		t.Fatalf("unsafe redirect headers: location=%q headers=%v", location, rec.Result().Header)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/c/1-general", nil)
	req.URL.RawQuery = "page=2&sort=recent"
	redirectCanonical(rec, req, "/c/1-general")
	if got := rec.Header().Get("Location"); got != "/c/1-general?page=2&sort=recent" {
		t.Fatalf("safe query Location = %q", got)
	}
}

func TestAttachmentDownloadSanitizesStoredFilename(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		wf := newWriteFixture(t, fx)
		media, err := storage.NewLocal(fx.harness.Config.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		key := strings.Repeat("e", 32)
		body := []byte("safe")
		if err := media.Put(ctx, storage.BucketUploads, key, body); err != nil {
			t.Fatal(err)
		}
		postID := wf.board.Posts["recent-1"].ID
		attachment, err := fx.store.CreateAttachment(ctx, store.Attachment{
			UploaderUserID: wf.aliceID,
			PostID:         &postID,
			OriginalName:   "evil\"\r\nX-Injected: 1.txt",
			StorageKey:     key,
			MIMEType:       "text/plain",
			SizeBytes:      int64(len(body)),
			ChecksumSHA256: strings.Repeat("a", 64),
			CreatedAt:      time.Now().UTC(),
		})
		if err != nil {
			t.Fatal(err)
		}
		guest := newAccountClient(fx)
		rec := guest.get("/attachments/" + strconv.FormatInt(attachment.ID, 10))
		if rec.Code != http.StatusOK {
			t.Fatalf("attachment status = %d, body = %s", rec.Code, rec.Body.String())
		}
		disposition := rec.Header().Get("Content-Disposition")
		if !strings.HasPrefix(disposition, "attachment") {
			t.Fatalf("Content-Disposition = %q, want attachment", disposition)
		}
		if strings.ContainsAny(disposition, "\r\n") {
			t.Fatalf("Content-Disposition contains CR/LF: %q", disposition)
		}
		if rec.Header().Get("X-Injected") != "" {
			t.Fatalf("injected response header present: %q", rec.Header().Get("X-Injected"))
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("X-Content-Type-Options = %q", got)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("Cache-Control = %q", got)
		}
		if rec.Body.String() != string(body) {
			t.Fatalf("attachment body = %q, want %q", rec.Body.String(), body)
		}
	})
}

func TestRegistrationRejectsActiveBans(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		creator := fx.registerUser(t, "ban-creator@example.com", "bancreator", "TestPassword123!", true)
		creatorID := string(creator.User.ID)

		bannedEmail := "banned-register@example.com"
		if _, err := fx.store.CreateBan(ctx, store.Ban{
			Email:     &bannedEmail,
			Reason:    "Registration test",
			CreatedBy: creatorID,
			CreatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		emailClient := newAccountClient(fx)
		emailClient.get("/register")
		rec := emailClient.postForm("/register", url.Values{
			"email": {bannedEmail}, "username": {"bannedemail"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("email-banned register status = %d, want 403; body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(), "Registration is unavailable for this account or network.")
		if emailClient.sessionToken() != "" {
			t.Fatal("email-banned registration set a session cookie")
		}
		if got := fx.mailer.tokenList("verification", bannedEmail); len(got) != 0 {
			t.Fatalf("email-banned registration sent verification email: %v", got)
		}

		bannedIP := "203.0.113.207"
		if _, err := fx.store.CreateBan(ctx, store.Ban{
			IP:        &bannedIP,
			Reason:    "Registration test",
			CreatedBy: creatorID,
			CreatedAt: time.Now().UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		ipClient := newAccountClient(fx)
		ipClient.remoteAddr = bannedIP + ":40000"
		ipClient.get("/register")
		rec = ipClient.postForm("/register", url.Values{
			"email": {"ipban-register@example.com"}, "username": {"ipbanregister"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("IP-banned register status = %d, want 403; body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(), "Registration is unavailable for this account or network.")
		if ipClient.sessionToken() != "" {
			t.Fatal("IP-banned registration set a session cookie")
		}
		if got := fx.mailer.tokenList("verification", "ipban-register@example.com"); len(got) != 0 {
			t.Fatalf("IP-banned registration sent verification email: %v", got)
		}
		refs, err := fx.store.LookupUserRefsByUsernames(ctx, []string{"ipbanregister"})
		if err != nil {
			t.Fatal(err)
		}
		if len(refs) != 0 {
			t.Fatalf("IP-banned registration created account: %+v", refs)
		}
	})
}
