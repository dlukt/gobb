package auth

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newTestCSRF(t *testing.T, rawBase string, secure bool) *csrfProtection {
	t.Helper()
	base, err := url.Parse(rawBase)
	if err != nil {
		t.Fatal(err)
	}
	c, err := newCSRF(testSecret(), base, secure)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestCSRFSignedTokenValidation(t *testing.T) {
	c := newTestCSRF(t, "https://forum.example.com", true)
	token, err := c.generate()
	if err != nil {
		t.Fatal(err)
	}
	if !c.valid(token) {
		t.Fatal("generated token did not validate")
	}
	if c.valid(token+"x") || c.valid(token[:len(token)-1]) || c.valid("."+token) {
		t.Fatal("tampered token validated")
	}

	other, err := newCSRF([]byte("ffffffffffffffffffffffffffffffff"), mustURL(t, "https://forum.example.com"), true)
	if err != nil {
		t.Fatal(err)
	}
	if other.valid(token) {
		t.Fatal("token validated under the wrong secret")
	}
	if _, err := newCSRF([]byte("short"), mustURL(t, "https://forum.example.com"), true); err == nil {
		t.Fatal("short CSRF secret was accepted")
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCSRFCookieFlags(t *testing.T) {
	for _, secure := range []bool{false, true} {
		c := newTestCSRF(t, "http://127.0.0.1:8080", secure)
		if secure {
			c = newTestCSRF(t, "https://forum.example.com", true)
		}
		rec := httptest.NewRecorder()
		token, err := c.issue(rec)
		if err != nil {
			t.Fatal(err)
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("Set-Cookie count = %d, want 1", len(cookies))
		}
		cookie := cookies[0]
		wantName := "gobb_csrf"
		if secure {
			wantName = "__Host-gobb_csrf"
		}
		if cookie.Name != wantName || cookie.Value != token {
			t.Fatalf("cookie name/value = %q/%q, want %q/%q", cookie.Name, cookie.Value, wantName, token)
		}
		if !cookie.HttpOnly || cookie.Secure != secure || cookie.SameSite != http.SameSiteLaxMode ||
			cookie.Path != "/" || cookie.Domain != "" {
			t.Fatalf("cookie flags = %+v", cookie)
		}
	}
}

func TestCSRFMiddlewareAcceptReject(t *testing.T) {
	base := "https://forum.example.com"
	c := newTestCSRF(t, base, true)
	adapter := &Adapter{
		sessions: NewCookieManager(nil, true),
		csrf:     c,
		logger:   discardLogger(),
	}
	handler := adapter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		viewer := ViewerFromContext(r.Context())
		if viewer.IsAuthenticated() {
			t.Fatal("anonymous request unexpectedly authenticated")
		}
		_, _ = w.Write([]byte(CSRFToken(r.Context())))
	}))

	// Safe request issues the CSRF cookie and exposes the matching token.
	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET status = %d", getRec.Code)
	}
	csrfCookies := getRec.Result().Cookies()
	if len(csrfCookies) != 1 || csrfCookies[0].Name != "__Host-gobb_csrf" {
		t.Fatalf("GET cookies = %+v", csrfCookies)
	}
	csrfCookie := csrfCookies[0]
	token := getRec.Body.String()
	if token == "" || token != csrfCookie.Value {
		t.Fatalf("context token = %q, cookie = %q", token, csrfCookie.Value)
	}

	post := func(body string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(csrfCookie)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := post("", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("POST without token = %d, want 403", rec.Code)
	}
	if rec := post("csrf_token="+url.QueryEscape(token), map[string]string{"Origin": base}); rec.Code != http.StatusOK {
		t.Fatalf("POST valid form = %d, want 200", rec.Code)
	}
	queryReq := httptest.NewRequest(http.MethodPost, "/submit?csrf_token="+url.QueryEscape(token), nil)
	queryReq.AddCookie(csrfCookie)
	queryRec := httptest.NewRecorder()
	handler.ServeHTTP(queryRec, queryReq)
	if queryRec.Code != http.StatusForbidden {
		t.Fatalf("POST query-only token = %d, want 403", queryRec.Code)
	}
	if rec := post("", map[string]string{"X-CSRF-Token": token}); rec.Code != http.StatusOK {
		t.Fatalf("POST valid header = %d, want 200", rec.Code)
	}
	other, err := c.generate()
	if err != nil {
		t.Fatal(err)
	}
	if rec := post("csrf_token="+url.QueryEscape(other), nil); rec.Code != http.StatusForbidden {
		t.Fatalf("POST mismatched token = %d, want 403", rec.Code)
	}
	if rec := post("csrf_token="+url.QueryEscape(token), map[string]string{"Origin": "https://evil.example"}); rec.Code != http.StatusForbidden {
		t.Fatalf("POST bad Origin = %d, want 403", rec.Code)
	}
	if rec := post("csrf_token="+url.QueryEscape(token), map[string]string{"Referer": "https://evil.example/page"}); rec.Code != http.StatusForbidden {
		t.Fatalf("POST bad Referer = %d, want 403", rec.Code)
	}
	if rec := post("csrf_token="+url.QueryEscape(token), map[string]string{"Referer": base + "/form"}); rec.Code != http.StatusOK {
		t.Fatalf("POST matching Referer = %d, want 200", rec.Code)
	}

	// A tampered cookie is invalid even if the submitted token matches it.
	tampered := *csrfCookie
	tampered.Value = csrfCookie.Value + "x"
	req := httptest.NewRequest(http.MethodPost, "/submit", strings.NewReader("csrf_token="+url.QueryEscape(tampered.Value)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&tampered)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST tampered cookie = %d, want 403", rec.Code)
	}
}

func TestCSRFMiddlewareMultipartForm(t *testing.T) {
	base := "http://127.0.0.1:8080"
	c := newTestCSRF(t, base, false)
	adapter := &Adapter{sessions: NewCookieManager(nil, false), csrf: c, logger: discardLogger()}
	handler := adapter.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("handler ParseMultipartForm: %v", err)
			}
			if got := r.FormValue("field"); got != "value" {
				t.Errorf("handler field = %q", got)
			}
		}
		w.WriteHeader(http.StatusOK)
	}))

	getRec := httptest.NewRecorder()
	handler.ServeHTTP(getRec, httptest.NewRequest(http.MethodGet, "/", nil))
	token := getRec.Result().Cookies()[0].Value

	boundary := "gobb-test-boundary"
	body := "--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"csrf_token\"\r\n\r\n" + token + "\r\n" +
		"--" + boundary + "\r\n" +
		"Content-Disposition: form-data; name=\"field\"\r\n\r\nvalue\r\n" +
		"--" + boundary + "--\r\n"
	req := httptest.NewRequest(http.MethodPost, "/upload", strings.NewReader(body))
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	req.AddCookie(getRec.Result().Cookies()[0])
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("multipart POST status = %d, want 200", rec.Code)
	}
}
