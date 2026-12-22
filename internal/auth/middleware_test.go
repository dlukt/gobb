package auth

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deicod/auth/core"
)

func TestViewerMiddlewareInjectsViewerAndVerificationPolicy(t *testing.T) {
	cfg, svc, mailer := openTestService(t)
	result := registerUser(t, svc, "alice@example.com", "alice")
	requireVerification := true
	adapter, err := NewAdapter(AdapterConfig{
		Service:   svc,
		BaseURL:   cfg.BaseURL,
		AppSecret: cfg.AppSecret,
		Logger:    discardLogger(),
		Hooks: Hooks{
			RequireEmailVerification: func(context.Context) (bool, error) {
				return requireVerification, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	handler := adapter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := ViewerFromContext(r.Context())
		_, _ = fmt.Fprintf(w, "%s|auth=%t|verified=%t|admin=%t|write=%t|require=%t|csrf=%s",
			v.User.Username, v.IsAuthenticated(), v.IsVerified(), v.IsAdmin(), v.CanWrite(), v.RequireEmailVerification(),
			CSRFToken(r.Context()))
	}))

	request := func() *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: adapter.SessionCookieName(), Value: result.Token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	rec := request()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{
		"alice|auth=true|verified=false|admin=false|write=false|require=true|csrf=",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body = %q, missing %q", body, want)
		}
	}
	csrfCookies := rec.Result().Cookies()
	if len(csrfCookies) != 1 || !strings.Contains(body, csrfCookies[0].Value) {
		t.Fatalf("context CSRF token did not match cookie: %s / %+v", body, csrfCookies)
	}

	requireVerification = false
	if body := request().Body.String(); !strings.Contains(body, "|write=true|require=false|") {
		t.Fatalf("verification disabled body = %q", body)
	}

	// Verify the account; write gating now passes even with the policy on.
	requireVerification = true
	if _, err := svc.VerifyEmail(context.Background(), core.VerifyEmailCommand{
		Token: mailer.verificationToken("alice@example.com"),
	}); err != nil {
		t.Fatalf("VerifyEmail: %v", err)
	}
	if body := request().Body.String(); !strings.Contains(body, "verified=true|admin=false|write=true|require=true|") {
		t.Fatalf("verified body = %q", body)
	}

	if _, err := svc.UpdateRole(context.Background(), core.ID(result.User.ID), core.RoleAdmin); err != nil {
		t.Fatalf("UpdateRole: %v", err)
	}
	if body := request().Body.String(); !strings.Contains(body, "admin=true|write=true") {
		t.Fatalf("admin body = %q", body)
	}
}

func TestViewerMiddlewareBansAndInvalidSessions(t *testing.T) {
	cfg, svc, _ := openTestService(t)
	result := registerUser(t, svc, "bob@example.com", "bob")
	banned := false
	adapter, err := NewAdapter(AdapterConfig{
		Service:   svc,
		BaseURL:   cfg.BaseURL,
		AppSecret: cfg.AppSecret,
		Logger:    discardLogger(),
		Hooks: Hooks{
			IsBanned: func(context.Context, core.UserPublic, string) (bool, error) {
				return banned, nil
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := adapter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := ViewerFromContext(r.Context())
		_, _ = fmt.Fprintf(w, "auth=%t", v.IsAuthenticated())
	}))

	banned = true
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: adapter.SessionCookieName(), Value: result.Token})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "auth=false" {
		t.Fatalf("banned response = %d %q", rec.Code, rec.Body.String())
	}
	foundClear := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == adapter.SessionCookieName() {
			foundClear = c.MaxAge < 0 && c.Value == ""
		}
	}
	if !foundClear {
		t.Fatalf("banned session cookie was not cleared: %+v", rec.Result().Cookies())
	}

	// A stale/invalid session token is cleared and the request stays anonymous.
	banned = false
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: adapter.SessionCookieName(), Value: "not-a-real-token"})
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "auth=false" {
		t.Fatalf("invalid session response = %d %q", rec.Code, rec.Body.String())
	}
	foundClear = false
	for _, c := range rec.Result().Cookies() {
		if c.Name == adapter.SessionCookieName() {
			foundClear = c.MaxAge < 0 && c.Value == ""
		}
	}
	if !foundClear {
		t.Fatalf("invalid session cookie was not cleared: %+v", rec.Result().Cookies())
	}
}

func TestViewerMiddlewareBoundsMultipartUploadsBeforeAuth(t *testing.T) {
	cfg, svc, mailer := openTestService(t)
	verified := registerUser(t, svc, "uploader@example.com", "uploader")
	verificationToken := mailer.verificationToken("uploader@example.com")
	if _, err := svc.VerifyEmail(context.Background(), core.VerifyEmailCommand{Token: verificationToken}); err != nil {
		t.Fatalf("VerifyEmail: %v", err)
	}
	unverified := registerUser(t, svc, "unverified@example.com", "unverified")

	adapter, err := NewAdapter(AdapterConfig{
		Service:           svc,
		BaseURL:           cfg.BaseURL,
		AppSecret:         cfg.AppSecret,
		MaxMultipartBytes: 4 << 20,
		Hooks: Hooks{
			RequireEmailVerification: func(context.Context) (bool, error) { return true, nil },
		},
		Logger: discardLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	handlerCalled := false
	handler := adapter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handlerCalled = true
		if r.Method == http.MethodPost && r.MultipartForm == nil {
			t.Error("handler did not receive parsed multipart form")
		}
		w.WriteHeader(http.StatusOK)
	}))

	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if len(getRec.Result().Cookies()) != 1 {
		t.Fatalf("GET cookies = %+v", getRec.Result().Cookies())
	}
	csrfCookie := getRec.Result().Cookies()[0]

	// Above the small form cap (2 MiB) but below the configured upload budget.
	padding := strings.Repeat("a", (2<<20)+1024)
	post := func(sessionToken string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("csrf_token", csrfCookie.Value)
		_ = writer.WriteField("padding", padding)
		_ = writer.Close()
		req := httptest.NewRequest(http.MethodPost, "/upload", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.AddCookie(csrfCookie)
		if sessionToken != "" {
			req.AddCookie(&http.Cookie{Name: adapter.SessionCookieName(), Value: sessionToken})
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	for name, token := range map[string]string{
		"anonymous":  "",
		"unverified": unverified.Token,
	} {
		handlerCalled = false
		rec := post(token)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s oversized multipart status = %d, want 403", name, rec.Code)
		}
		if handlerCalled {
			t.Fatalf("%s oversized multipart reached handler", name)
		}
	}

	handlerCalled = false
	rec := post(verified.Token)
	if rec.Code != http.StatusOK || !handlerCalled {
		t.Fatalf("verified upload status=%d called=%t, want 200", rec.Code, handlerCalled)
	}
}
