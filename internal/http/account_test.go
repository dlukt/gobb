package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/deicod/auth/email"
	appauth "github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/seed"
	"github.com/dlukt/gobb/internal/store"
	postgresstore "github.com/dlukt/gobb/internal/store/postgres"
	sqlitestore "github.com/dlukt/gobb/internal/store/sqlite"
	"github.com/dlukt/gobb/internal/testdb"
)

type captureMailer struct {
	mu           sync.Mutex
	verification map[string][]string
	resets       map[string][]string
	changes      map[string][]string
	alerts       map[string][]string
}

func (m *captureMailer) add(target *map[string][]string, key, value string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if *target == nil {
		*target = make(map[string][]string)
	}
	(*target)[key] = append((*target)[key], value)
}

func (m *captureMailer) SendVerification(_ context.Context, user core.User, token string) error {
	m.add(&m.verification, user.Email, token)
	return nil
}

func (m *captureMailer) SendPasswordReset(_ context.Context, user core.User, token string) error {
	m.add(&m.resets, user.Email, token)
	return nil
}

func (m *captureMailer) SendEmailChange(_ context.Context, user core.User, newEmail, token string) error {
	m.add(&m.changes, newEmail, token)
	return nil
}

func (m *captureMailer) SendEmailChangeAlert(_ context.Context, user core.User, newEmail string) error {
	m.add(&m.alerts, user.Email, newEmail)
	return nil
}

func (m *captureMailer) tokenList(kind, key string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var source map[string][]string
	switch kind {
	case "verification":
		source = m.verification
	case "reset":
		source = m.resets
	case "change":
		source = m.changes
	}
	return append([]string(nil), source[key]...)
}

func (m *captureMailer) waitToken(t *testing.T, kind, key string, count int) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		tokens := m.tokenList(kind, key)
		if len(tokens) >= count {
			return tokens[len(tokens)-1]
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s token for %s (have %d, want %d)", kind, key, len(tokens), count)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (m *captureMailer) waitAlert(t *testing.T, key, newEmail string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		m.mu.Lock()
		alerts := append([]string(nil), m.alerts[key]...)
		m.mu.Unlock()
		for _, alert := range alerts {
			if alert == newEmail {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for email change alert to %s for %s", key, newEmail)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

type limiterCall struct {
	key    string
	limit  int
	window time.Duration
}

type stubLimiter struct {
	mu    sync.Mutex
	allow bool
	err   error
	calls []limiterCall
}

func (l *stubLimiter) Allow(_ context.Context, key string, limit int, window time.Duration) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, limiterCall{key: key, limit: limit, window: window})
	if l.err != nil {
		return false, l.err
	}
	return l.allow, nil
}

func (l *stubLimiter) lastCall() limiterCall {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.calls) == 0 {
		return limiterCall{}
	}
	return l.calls[len(l.calls)-1]
}

func (l *stubLimiter) callCount() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.calls)
}

func (l *stubLimiter) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = nil
	l.err = nil
}

type accountFixture struct {
	t       *testing.T
	harness *testdb.Harness
	store   store.Store
	adapter *appauth.Adapter
	handler http.Handler
	mailer  *captureMailer
	limiter *stubLimiter
}

func newAccountFixture(t *testing.T) *accountFixture {
	t.Helper()
	return newAccountFixtureWithHarness(t, testdb.NewSQLiteWithMailer)
}

func newAccountFixturePostgres(t *testing.T) *accountFixture {
	t.Helper()
	if strings.TrimSpace(os.Getenv("TEST_POSTGRES_URL")) == "" {
		t.Skip("TEST_POSTGRES_URL is not set")
	}
	return newAccountFixtureWithHarness(t, testdb.NewPostgresWithMailer)
}

func runAccountDBTests(t *testing.T, fn func(t *testing.T, fx *accountFixture)) {
	t.Helper()
	t.Run("sqlite", func(t *testing.T) {
		fn(t, newAccountFixture(t))
	})
	t.Run("postgres", func(t *testing.T) {
		fn(t, newAccountFixturePostgres(t))
	})
}

func newAccountFixtureWithHarness(t *testing.T, open func(*testing.T, email.Sender) *testdb.Harness) *accountFixture {
	t.Helper()
	mailer := &captureMailer{}
	harness := open(t, mailer)
	ctx := context.Background()
	var st store.Store
	switch harness.Config.DatabaseDriver {
	case "sqlite":
		st = sqlitestore.New(harness.DB.SQLite)
	case "postgres":
		st = postgresstore.New(harness.DB.Postgres)
	default:
		t.Fatalf("unexpected driver %q", harness.Config.DatabaseDriver)
	}
	if err := seed.Apply(ctx, st); err != nil {
		t.Fatalf("seed.Apply: %v", err)
	}
	secret := []byte("0123456789abcdef0123456789abcdef")
	limiter := &stubLimiter{allow: true}
	adapter, err := appauth.NewAdapter(appauth.AdapterConfig{
		Service:   harness.Auth,
		BaseURL:   testBaseURL,
		AppSecret: secret,
		Hooks: appauth.Hooks{
			IsBanned: func(ctx context.Context, user core.UserPublic, clientIP string) (bool, error) {
				return st.HasActiveBan(ctx, store.BanCheck{
					UserID: string(user.ID),
					Email:  user.Email,
					IP:     clientIP,
				}, time.Now().UTC())
			},
			RequireEmailVerification: func(ctx context.Context) (bool, error) {
				raw, err := st.GetSetting(ctx, "verification.require_email")
				if errors.Is(err, store.ErrNotFound) {
					return true, nil
				}
				if err != nil {
					return false, err
				}
				return strconv.ParseBool(strings.TrimSpace(raw))
			},
		},
		Logger: discardTestLogger(),
	})
	if err != nil {
		t.Fatalf("NewAdapter: %v", err)
	}
	handler, err := NewHandler(Config{
		BaseURL:        testBaseURL,
		Auth:           adapter,
		Store:          st,
		AppSecret:      secret,
		Logger:         discardTestLogger(),
		RateLimiter:    limiter,
		DataDir:        harness.Config.DataDir,
		MaxUploadBytes: harness.Config.MaxUploadBytes,
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	return &accountFixture{
		t:       t,
		harness: harness,
		store:   st,
		adapter: adapter,
		handler: handler,
		mailer:  mailer,
		limiter: limiter,
	}
}

func (fx *accountFixture) registerUser(t *testing.T, email, username, password string, verified bool) core.AuthResult {
	t.Helper()
	result, err := fx.harness.Auth.Register(context.Background(), core.RegisterCommand{
		Email:    email,
		Username: username,
		Password: password,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if verified {
		token := fx.mailer.waitToken(t, "verification", email, 1)
		if _, err := fx.harness.Auth.VerifyEmail(context.Background(), core.VerifyEmailCommand{Token: token}); err != nil {
			t.Fatalf("VerifyEmail: %v", err)
		}
	}
	return result
}

func (fx *accountFixture) userIDByUsername(t *testing.T, username string) string {
	t.Helper()
	var id string
	var err error
	ctx := context.Background()
	switch fx.harness.Config.DatabaseDriver {
	case "sqlite":
		err = fx.harness.DB.SQLite.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, username).Scan(&id)
	case "postgres":
		err = fx.harness.DB.Postgres.QueryRow(ctx, `SELECT id::text FROM users WHERE username = $1`, username).Scan(&id)
	default:
		t.Fatalf("unexpected driver %q", fx.harness.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("lookup user %q: %v", username, err)
	}
	return id
}

func (fx *accountFixture) countUserRows(t *testing.T, table, userID string) int64 {
	t.Helper()
	var count int64
	var err error
	ctx := context.Background()
	switch fx.harness.Config.DatabaseDriver {
	case "sqlite":
		err = fx.harness.DB.SQLite.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table+` WHERE user_id = ?`, userID).Scan(&count)
	case "postgres":
		err = fx.harness.DB.Postgres.QueryRow(ctx, `SELECT COUNT(*) FROM `+table+` WHERE user_id = $1::uuid`, userID).Scan(&count)
	default:
		t.Fatalf("unexpected driver %q", fx.harness.Config.DatabaseDriver)
	}
	if err != nil {
		t.Fatalf("count %s for %s: %v", table, userID, err)
	}
	return count
}

type accountClient struct {
	t              *testing.T
	handler        http.Handler
	baseURL        string
	csrfCookieName string
	sessionName    string
	cookies        map[string]*http.Cookie
	csrfToken      string
	remoteAddr     string
	extraHeaders   map[string]string
}

func newAccountClient(fx *accountFixture) *accountClient {
	return &accountClient{
		t:              fx.t,
		handler:        fx.handler,
		baseURL:        testBaseURL,
		csrfCookieName: fx.adapter.CSRFCookieName(),
		sessionName:    fx.adapter.SessionCookieName(),
		cookies:        make(map[string]*http.Cookie),
	}
}

func (c *accountClient) absorb(rec *httptest.ResponseRecorder) {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.MaxAge < 0 || cookie.Value == "" {
			delete(c.cookies, cookie.Name)
			if cookie.Name == c.csrfCookieName {
				c.csrfToken = ""
			}
			continue
		}
		clone := *cookie
		c.cookies[cookie.Name] = &clone
		if cookie.Name == c.csrfCookieName {
			c.csrfToken = cookie.Value
		}
	}
}

func (c *accountClient) serve(req *http.Request) *httptest.ResponseRecorder {
	if c.remoteAddr != "" {
		req.RemoteAddr = c.remoteAddr
	}
	for key, value := range c.extraHeaders {
		req.Header.Set(key, value)
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead && req.Header.Get("Origin") == "" {
		req.Header.Set("Origin", c.baseURL)
	}
	for _, cookie := range c.cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, req)
	c.absorb(rec)
	return rec
}

func (c *accountClient) get(path string) *httptest.ResponseRecorder {
	return c.serve(httptest.NewRequest(http.MethodGet, path, nil))
}

func (c *accountClient) ensureCSRF() {
	if c.csrfToken != "" {
		return
	}
	c.get("/")
	if c.csrfToken == "" {
		c.t.Fatal("CSRF cookie was not issued")
	}
}

func (c *accountClient) postFormValues(path string, values url.Values) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.serve(req)
}

func cloneValues(values url.Values) url.Values {
	clone := make(url.Values, len(values))
	for key, vals := range values {
		clone[key] = append([]string(nil), vals...)
	}
	return clone
}

func (c *accountClient) postForm(path string, values url.Values) *httptest.ResponseRecorder {
	c.ensureCSRF()
	clone := cloneValues(values)
	if clone.Get("csrf_token") == "" {
		clone.Set("csrf_token", c.csrfToken)
	}
	return c.postFormValues(path, clone)
}

func (c *accountClient) postFormWithoutToken(path string, values url.Values) *httptest.ResponseRecorder {
	return c.postFormValues(path, cloneValues(values))
}

func (c *accountClient) postFormWithToken(path string, values url.Values, token string) *httptest.ResponseRecorder {
	clone := cloneValues(values)
	clone.Set("csrf_token", token)
	return c.postFormValues(path, clone)
}

func (c *accountClient) cookie(name string) *http.Cookie {
	return c.cookies[name]
}

func (c *accountClient) sessionToken() string {
	if cookie := c.cookie(c.sessionName); cookie != nil {
		return cookie.Value
	}
	return ""
}

func (fx *accountFixture) requestWithSession(path, sessionToken string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if sessionToken != "" {
		req.AddCookie(&http.Cookie{Name: fx.adapter.SessionCookieName(), Value: sessionToken})
	}
	rec := httptest.NewRecorder()
	fx.handler.ServeHTTP(rec, req)
	return rec
}

func TestRegisterVerifyEmailFlow(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()

		c := newAccountClient(fx)
		rec := c.get("/register")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /register status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("register Cache-Control = %q", got)
		}
		mustContainAll(t, rec.Body.String(),
			"Create an account",
			`action="/register"`,
			`name="email"`,
			`name="username"`,
			`name="password"`,
			`type="password"`,
			`name="csrf_token"`,
			`href="/login"`,
		)
		assertDocumentNonce(t, rec)

		// Missing CSRF token is rejected before touching the auth service.
		noCSRF := newAccountClient(fx)
		noCSRF.get("/register")
		rec = noCSRF.postFormWithoutToken("/register", url.Values{
			"email": {"nocsrf@example.com"}, "username": {"nocsrf"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("register without CSRF status = %d, want 403", rec.Code)
		}
		if got := fx.mailer.tokenList("verification", "nocsrf@example.com"); len(got) != 0 {
			t.Fatalf("register without CSRF sent verification email")
		}

		// Invalid input re-renders the form without echoing the password.
		rec = c.postForm("/register", url.Values{
			"email": {"alice@example.com"}, "username": {"alice"}, "password": {"short"},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid register status = %d, want 400", rec.Code)
		}
		body := rec.Body.String()
		mustContainAll(t, body, "Enter a valid email address", "alice@example.com", `value="alice"`)
		mustContainNone(t, body, "short", `name="gobb_session"`)
		if c.sessionToken() != "" {
			t.Fatal("invalid registration set a session cookie")
		}

		rec = c.postForm("/register", url.Values{
			"email": {"alice@example.com"}, "username": {"alice"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("register status = %d, want 303; body=%s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Location"); got != "/" {
			t.Fatalf("register Location = %q, want /", got)
		}
		session := c.cookie(fx.adapter.SessionCookieName())
		if session == nil || session.Value == "" {
			t.Fatal("registration did not set a session cookie")
		}
		if !session.HttpOnly || session.Secure || session.SameSite != http.SameSiteLaxMode || session.Path != "/" {
			t.Fatalf("registration session cookie flags = %+v", session)
		}
		token := fx.mailer.waitToken(t, "verification", "alice@example.com", 1)
		if strings.Contains(rec.Body.String(), token) || strings.Contains(rec.Header().Get("Location"), token) {
			t.Fatal("registration response leaked the verification token")
		}

		rec = c.get("/")
		if rec.Code != http.StatusOK {
			t.Fatalf("home after register status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(),
			"alice",
			"Verify your email address",
			"Resend verification email",
			`action="/logout"`,
			"Welcome, alice",
		)
		if strings.Contains(rec.Body.String(), token) {
			t.Fatal("post-registration page leaked the verification token")
		}

		userID := fx.userIDByUsername(t, "alice")
		if _, err := fx.store.GetUserProfile(ctx, userID); err != nil {
			t.Fatalf("registration did not ensure profile: %v", err)
		}
		if _, err := fx.store.GetUserSettings(ctx, userID); err != nil {
			t.Fatalf("registration did not ensure settings: %v", err)
		}
		groups, err := fx.store.ListUserGroups(ctx, userID)
		if err != nil {
			t.Fatalf("ListUserGroups: %v", err)
		}
		foundRegistered := false
		for _, group := range groups {
			if group.Slug == "registered" {
				foundRegistered = true
			}
		}
		if !foundRegistered {
			t.Fatalf("registration groups = %+v, want registered", groups)
		}

		// The GET confirmation page renders the hidden token and does not consume it.
		rec = c.get("/verify-email?token=" + url.QueryEscape(token))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /verify-email status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("verify page Cache-Control = %q", got)
		}
		mustContainAll(t, rec.Body.String(),
			"Verify your email address",
			`action="/verify-email"`,
			`name="token"`,
			token,
			`name="csrf_token"`,
		)
		assertDocumentNonce(t, rec)
		if rec = c.get("/"); !strings.Contains(rec.Body.String(), "Verify your email address") {
			t.Fatal("GET /verify-email consumed the token")
		}

		// Invalid token errors never echo the submitted token.
		bogus := "bogus-verification-token-value"
		rec = c.postForm("/verify-email", url.Values{"token": {bogus}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid verify token status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "invalid or has expired", `href="/resend-verification"`)
		mustContainNone(t, rec.Body.String(), bogus, `name="token"`)

		rec = c.postForm("/verify-email", url.Values{"token": {token}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("verify POST status=%d location=%q, want 303 /", rec.Code, rec.Header().Get("Location"))
		}
		if strings.Contains(rec.Body.String(), token) {
			t.Fatal("verify POST response leaked token")
		}
		rec = c.get("/")
		body = rec.Body.String()
		mustContainAll(t, body, "alice", "Your email address has been verified.")
		mustContainNone(t, body, "Verify your email address")

		rec = c.postForm("/verify-email", url.Values{"token": {token}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("reused verify token status = %d, want 400", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), token)

		rec = c.get("/verify-email")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET /verify-email without token status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "missing or invalid", `href="/resend-verification"`)
	})
}

func TestLoginLogoutAndSessionCookies(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		fx.registerUser(t, "alice@example.com", "alice", "TestPassword123!", true)

		c := newAccountClient(fx)
		rec := c.get("/login?next=%2Fsettings%2Faccount")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /login status = %d, body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(),
			"Log in",
			`action="/login"`,
			`name="email"`,
			`name="password"`,
			`type="password"`,
			`name="csrf_token"`,
			`name="next"`,
			`value="/settings/account"`,
			`href="/register"`,
			`href="/forgot-password"`,
		)
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("login Cache-Control = %q", got)
		}
		assertDocumentNonce(t, rec)

		rec = c.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"WrongPassword123!"}, "next": {"/settings/account"}})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad login status = %d, want 401", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Invalid email or password", `aria-invalid="true"`, `aria-describedby="login-error"`)
		mustContainNone(t, rec.Body.String(), "WrongPassword123!", c.sessionName)
		if c.sessionToken() != "" {
			t.Fatal("failed login set a session cookie")
		}

		rec = c.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}, "next": {"/settings/account"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("login status = %d, want 303; body=%s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Location"); got != "/settings/account" {
			t.Fatalf("login Location = %q, want /settings/account", got)
		}
		session := c.cookie(fx.adapter.SessionCookieName())
		if session == nil || session.Value == "" {
			t.Fatal("login did not set session cookie")
		}
		if !session.HttpOnly || session.Secure || session.SameSite != http.SameSiteLaxMode || session.Path != "/" {
			t.Fatalf("login session cookie flags = %+v", session)
		}
		oldToken := session.Value
		rec = c.get("/settings/account")
		if rec.Code != http.StatusOK {
			t.Fatalf("settings after login status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Account settings", "alice@example.com", "alice", `aria-current="page"`)
		aliceID := fx.userIDByUsername(t, "alice")
		for _, table := range []string{"user_profiles", "user_settings", "user_groups"} {
			if got := fx.countUserRows(t, table, aliceID); got != 1 {
				t.Fatalf("login defaults %s rows = %d, want 1", table, got)
			}
		}

		rec = c.get("/login")
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("authenticated GET /login = %d %q, want 303 /", rec.Code, rec.Header().Get("Location"))
		}

		if rec = c.postFormWithoutToken("/logout", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("logout without CSRF status = %d, want 403", rec.Code)
		}
		if rec = c.get("/settings/account"); rec.Code != http.StatusOK {
			t.Fatalf("session was lost after CSRF-rejected logout: %d", rec.Code)
		}

		rec = c.postForm("/logout", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("logout status=%d location=%q, want 303 /", rec.Code, rec.Header().Get("Location"))
		}
		if c.sessionToken() != "" {
			t.Fatal("logout did not clear session cookie")
		}
		rec = c.get("/")
		mustContainAll(t, rec.Body.String(), "You have been logged out.", `href="/login"`, `href="/register"`)
		mustContainNone(t, rec.Body.String(), `action="/logout"`)

		if _, _, err := fx.harness.Auth.AuthenticateSession(ctx, oldToken); !errors.Is(err, core.ErrSessionNotFound) {
			t.Fatalf("session after logout = %v, want ErrSessionNotFound", err)
		}
		if rec = fx.requestWithSession("/", oldToken); strings.Contains(rec.Body.String(), `action="/logout"`) {
			t.Fatal("revoked session cookie was accepted as authenticated")
		}

		// External next targets are ignored to prevent open redirects.
		rec = c.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}, "next": {"https://evil.example/steal"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("login with external next status = %d", rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "/" {
			t.Fatalf("external next redirect = %q, want /", got)
		}
		for _, table := range []string{"user_profiles", "user_settings", "user_groups"} {
			if got := fx.countUserRows(t, table, aliceID); got != 1 {
				t.Fatalf("repeated login defaults %s rows = %d, want 1", table, got)
			}
		}
	})
}

func TestResendVerificationAndPasswordResetFlows(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		fx.registerUser(t, "alice@example.com", "alice", "TestPassword123!", false)
		firstToken := fx.mailer.waitToken(t, "verification", "alice@example.com", 1)

		c := newAccountClient(fx)
		rec := c.get("/resend-verification")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /resend-verification status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Resend verification email", `action="/resend-verification"`, `name="email"`, `name="csrf_token"`)
		assertDocumentNonce(t, rec)

		resendForm := url.Values{"email": {"alice@example.com"}}
		rec = c.postForm("/resend-verification", resendForm)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/resend-verification" {
			t.Fatalf("resend status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		secondToken := fx.mailer.waitToken(t, "verification", "alice@example.com", 2)
		if secondToken == firstToken {
			t.Fatal("resend did not issue a fresh token")
		}
		rec = c.get("/resend-verification")
		mustContainAll(t, rec.Body.String(), "If that account exists and needs verification, a new verification email has been sent.")
		mustContainNone(t, rec.Body.String(), firstToken, secondToken)

		// Unknown addresses receive the same generic response.
		unknownRec := c.postForm("/resend-verification", url.Values{"email": {"missing@example.com"}})
		if unknownRec.Code != http.StatusSeeOther || unknownRec.Header().Get("Location") != "/resend-verification" {
			t.Fatalf("unknown resend status=%d", unknownRec.Code)
		}
		if got := fx.mailer.tokenList("verification", "missing@example.com"); len(got) != 0 {
			t.Fatalf("unknown address received verification token: %v", got)
		}
		rec = c.get("/resend-verification")
		mustContainAll(t, rec.Body.String(), "If that account exists and needs verification, a new verification email has been sent.")

		rec = c.postForm("/resend-verification", url.Values{"email": {"not-an-email"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("malformed resend status = %d, want 303", rec.Code)
		}
		if got := fx.mailer.tokenList("verification", "not-an-email"); len(got) != 0 {
			t.Fatalf("malformed address received verification token: %v", got)
		}
		rec = c.get("/resend-verification")
		mustContainAll(t, rec.Body.String(), "If that account exists and needs verification, a new verification email has been sent.")

		// Oversized addresses fail without reflection.
		oversized := strings.Repeat("a", 255)
		rec = c.postForm("/resend-verification", url.Values{"email": {oversized}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("oversized resend status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Enter a valid email address")
		mustContainNone(t, rec.Body.String(), oversized)

		// Forgot password accepts known/unknown identically and only mails known accounts.
		rec = c.get("/forgot-password")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /forgot-password status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Forgot password", `action="/forgot-password"`, `name="email"`, `name="csrf_token"`)
		assertDocumentNonce(t, rec)
		rec = c.postForm("/forgot-password", url.Values{"email": {"alice@example.com"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/forgot-password" {
			t.Fatalf("forgot status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		resetToken := fx.mailer.waitToken(t, "reset", "alice@example.com", 1)
		rec = c.get("/forgot-password")
		mustContainAll(t, rec.Body.String(), "If an account exists for that email address, a password reset link has been sent.")
		mustContainNone(t, rec.Body.String(), resetToken)

		none := c.postForm("/forgot-password", url.Values{"email": {"missing@example.com"}})
		if none.Code != http.StatusSeeOther {
			t.Fatalf("unknown forgot status = %d", none.Code)
		}
		if got := fx.mailer.tokenList("reset", "missing@example.com"); len(got) != 0 {
			t.Fatalf("unknown address received reset token: %v", got)
		}
		rec = c.get("/forgot-password")
		mustContainAll(t, rec.Body.String(), "If an account exists for that email address, a password reset link has been sent.")

		malformedForgot := c.postForm("/forgot-password", url.Values{"email": {"not-an-email"}})
		if malformedForgot.Code != http.StatusSeeOther {
			t.Fatalf("malformed forgot status = %d, want 303", malformedForgot.Code)
		}
		if got := fx.mailer.tokenList("reset", "not-an-email"); len(got) != 0 {
			t.Fatalf("malformed address received reset token: %v", got)
		}
		rec = c.get("/forgot-password")
		mustContainAll(t, rec.Body.String(), "If an account exists for that email address, a password reset link has been sent.")
		rec = c.postForm("/forgot-password", url.Values{"email": {oversized}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("oversized forgot status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Enter a valid email address")
		mustContainNone(t, rec.Body.String(), oversized)

		// Log in with the old password so a live session can be checked for revocation.
		oldClient := newAccountClient(fx)
		oldClient.get("/login")
		rec = oldClient.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("old password login status = %d", rec.Code)
		}
		oldSession := oldClient.sessionToken()
		if oldSession == "" {
			t.Fatal("old login did not establish a session")
		}

		rec = c.get("/reset-password?token=" + url.QueryEscape(resetToken))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /reset-password status = %d", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("reset page Cache-Control = %q", got)
		}
		mustContainAll(t, rec.Body.String(), "Reset password", `action="/reset-password"`, `name="token"`, resetToken, `name="new_password"`, `name="csrf_token"`)
		assertDocumentNonce(t, rec)

		rec = c.postForm("/reset-password", url.Values{"token": {resetToken}, "new_password": {"short"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("weak reset password status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Use a new password of at least 8 characters")
		mustContainNone(t, rec.Body.String(), "short")

		rec = c.postForm("/reset-password", url.Values{"token": {resetToken}, "new_password": {"NewPassword123!"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Fatalf("reset status=%d location=%q, want 303 /login", rec.Code, rec.Header().Get("Location"))
		}
		mustContainNone(t, rec.Body.String(), resetToken, "NewPassword123!")
		if _, _, err := fx.harness.Auth.AuthenticateSession(ctx, oldSession); !errors.Is(err, core.ErrSessionNotFound) {
			t.Fatalf("session after reset = %v, want ErrSessionNotFound", err)
		}
		rec = oldClient.get("/")
		mustContainNone(t, rec.Body.String(), `action="/logout"`)

		// Old password is rejected; the new password logs in.
		loginClient := newAccountClient(fx)
		loginClient.get("/login")
		rec = loginClient.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("old password login after reset status = %d, want 401", rec.Code)
		}
		rec = loginClient.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"NewPassword123!"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("new password login after reset status = %d", rec.Code)
		}

		// Reset tokens are single-use and errors do not echo them.
		rec = c.postForm("/reset-password", url.Values{"token": {resetToken}, "new_password": {"AnotherPassword123!"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("reused reset token status = %d, want 400", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), resetToken, `name="token"`)

		rec = c.get("/reset-password")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET /reset-password without token status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "missing or invalid", `href="/forgot-password"`)
	})
}

func TestEmailChangePasswordChangeAndSessionRevocation(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		fx.registerUser(t, "alice@example.com", "alice", "TestPassword123!", true)
		fx.registerUser(t, "bob@example.com", "bob", "TestPassword123!", true)

		// Guests are redirected to login with a safe next path.
		guest := newAccountClient(fx)
		rec := guest.get("/settings/account")
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("guest settings status = %d, want 303", rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "/login?next=%2Fsettings%2Faccount" {
			t.Fatalf("guest settings Location = %q", got)
		}
		guestCSRF := newAccountClient(fx)
		guestCSRF.ensureCSRF()
		rec = guestCSRF.postForm("/settings/sessions/revoke-all", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Fatalf("guest POST revoke-all status=%d location=%q, want 303 /login", rec.Code, rec.Header().Get("Location"))
		}

		c := newAccountClient(fx)
		c.get("/login")
		rec = c.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("login status = %d", rec.Code)
		}
		originalEmailSession := c.sessionToken()

		rec = c.get("/settings/account")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /settings/account status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("account settings Cache-Control = %q", got)
		}
		mustContainAll(t, rec.Body.String(),
			"Account settings",
			"alice@example.com",
			`action="/settings/account"`,
			`name="action"`,
			`value="email"`,
			`value="username"`,
			`name="new_email"`,
			`name="password"`,
			`name="username"`,
			`name="csrf_token"`,
		)
		assertDocumentNonce(t, rec)

		// Username validation, duplicate handling, and success.
		rec = c.postForm("/settings/account", url.Values{"action": {"username"}, "username": {"x"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid username status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Usernames must be 3–30 characters")
		rec = c.postForm("/settings/account", url.Values{"action": {"username"}, "username": {"bob"}})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("duplicate username status = %d, want 400", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "already taken")
		rec = c.postForm("/settings/account", url.Values{"action": {"username"}, "username": {"alice2"}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings/account" {
			t.Fatalf("username update status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		rec = c.get("/settings/account")
		mustContainAll(t, rec.Body.String(), "alice2", "Your username has been updated.")

		// Email change initiation requires the current password.
		wrongPassword := "WrongCurrentPassword123!"
		rec = c.postForm("/settings/account", url.Values{
			"action": {"email"}, "new_email": {"new@example.com"}, "password": {wrongPassword},
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("email change wrong password status = %d, want 401", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "current password is incorrect")
		mustContainNone(t, rec.Body.String(), wrongPassword)
		if got := fx.mailer.tokenList("change", "new@example.com"); len(got) != 0 {
			t.Fatalf("failed email change sent token: %v", got)
		}

		rec = c.postForm("/settings/account", url.Values{
			"action": {"email"}, "new_email": {"new@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings/account" {
			t.Fatalf("email change status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		changeToken := fx.mailer.waitToken(t, "change", "new@example.com", 1)
		fx.mailer.waitAlert(t, "alice@example.com", "new@example.com")
		rec = c.get("/settings/account")
		mustContainAll(t, rec.Body.String(), "Check the new email address for a confirmation link")
		mustContainNone(t, rec.Body.String(), changeToken)
		if got := c.postForm("/settings/account", url.Values{
			"action": {"email"}, "new_email": {"bob@example.com"}, "password": {"TestPassword123!"},
		}); got.Code != http.StatusBadRequest {
			t.Fatalf("existing email change status = %d, want 400", got.Code)
		}

		// Confirmation via GET shows a hidden-token form; POST confirms even when
		// signed out and redirects to login.
		confirmClient := newAccountClient(fx)
		rec = confirmClient.get("/settings/account?token=" + url.QueryEscape(changeToken))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET confirm email change status = %d, body = %s", rec.Code, rec.Body.String())
		}
		mustContainAll(t, rec.Body.String(),
			"Confirm email change",
			`action="/settings/account"`,
			`value="confirm_email_change"`,
			`name="token"`,
			changeToken,
			`name="csrf_token"`,
		)
		assertDocumentNonce(t, rec)
		rec = confirmClient.postForm("/settings/account", url.Values{
			"action": {"confirm_email_change"}, "token": {changeToken},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Fatalf("confirm email change status=%d location=%q, want 303 /login", rec.Code, rec.Header().Get("Location"))
		}
		rec = confirmClient.get("/login")
		mustContainAll(t, rec.Body.String(), "Your email address has been updated")
		mustContainNone(t, rec.Body.String(), changeToken)

		rec = c.get("/settings/account")
		mustContainAll(t, rec.Body.String(), "new@example.com")
		if _, err := fx.harness.Auth.Login(ctx, core.LoginCommand{Email: "alice@example.com", Password: "TestPassword123!"}); !errors.Is(err, core.ErrInvalidCredentials) {
			t.Fatalf("old email login = %v, want ErrInvalidCredentials", err)
		}
		rec = confirmClient.postForm("/settings/account", url.Values{
			"action": {"confirm_email_change"}, "token": {changeToken},
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("reused email change token status = %d, want 400", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), changeToken)

		// Change password: wrong current, then success signs out all sessions and
		// redirects to login.
		rec = c.get("/settings/password")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /settings/password status = %d", rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("password page Cache-Control = %q", got)
		}
		mustContainAll(t, rec.Body.String(),
			"Change password",
			`action="/settings/password"`,
			`name="current_password"`,
			`name="new_password"`,
			`name="csrf_token"`,
			"signs out all active sessions",
		)
		assertDocumentNonce(t, rec)

		if rec = c.postFormWithoutToken("/settings/password", url.Values{
			"current_password": {"TestPassword123!"}, "new_password": {"NewPassword123!"},
		}); rec.Code != http.StatusForbidden {
			t.Fatalf("password change without CSRF status = %d, want 403", rec.Code)
		}
		rec = c.postForm("/settings/password", url.Values{
			"current_password": {wrongPassword}, "new_password": {"NewPassword123!"},
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong current password status = %d, want 401", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "current password is incorrect")
		mustContainNone(t, rec.Body.String(), wrongPassword, "NewPassword123!")
		if c.sessionToken() == "" {
			t.Fatal("failed password change cleared the session")
		}

		rec = c.postForm("/settings/password", url.Values{
			"current_password": {"TestPassword123!"}, "new_password": {"NewPassword123!"},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Fatalf("password change status=%d location=%q, want 303 /login", rec.Code, rec.Header().Get("Location"))
		}
		mustContainNone(t, rec.Body.String(), "TestPassword123!", "NewPassword123!")
		if c.sessionToken() != "" {
			t.Fatal("password change did not clear session cookie")
		}
		rec = c.get("/login")
		mustContainAll(t, rec.Body.String(), "Your password has been changed. Please sign in again.")
		if _, _, err := fx.harness.Auth.AuthenticateSession(ctx, originalEmailSession); !errors.Is(err, core.ErrSessionNotFound) {
			t.Fatalf("session after password change = %v, want ErrSessionNotFound", err)
		}
		if rec = fx.requestWithSession("/", originalEmailSession); strings.Contains(rec.Body.String(), `action="/logout"`) {
			t.Fatal("revoked session still showed authenticated navigation")
		}

		loginClient := newAccountClient(fx)
		loginClient.get("/login")
		rec = loginClient.postForm("/login", url.Values{"email": {"new@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("old password login status = %d, want 401", rec.Code)
		}
		rec = loginClient.postForm("/login", url.Values{"email": {"new@example.com"}, "password": {"NewPassword123!"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("new password login status = %d", rec.Code)
		}
		revokeSession := loginClient.sessionToken()

		rec = loginClient.postForm("/settings/sessions/revoke-all", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Fatalf("revoke-all status=%d location=%q, want 303 /login", rec.Code, rec.Header().Get("Location"))
		}
		if loginClient.sessionToken() != "" {
			t.Fatal("revoke-all did not clear session cookie")
		}
		if _, _, err := fx.harness.Auth.AuthenticateSession(ctx, revokeSession); !errors.Is(err, core.ErrSessionNotFound) {
			t.Fatalf("session after revoke-all = %v, want ErrSessionNotFound", err)
		}
		rec = loginClient.get("/login")
		mustContainAll(t, rec.Body.String(), "All sessions have been revoked. Please sign in again.")
	})
}

func TestVerificationWriteGating(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()

		// Guests cannot access write/PM routes.
		guest := newAccountClient(fx)
		for _, path := range []string{"/new-topic?forum=1", "/messages", "/messages/new", "/messages/1"} {
			rec := guest.get(path)
			if rec.Code != http.StatusForbidden {
				t.Errorf("guest GET %s status = %d, want 403", path, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Sign in required")
		}
		guestCSRF := newAccountClient(fx)
		guestCSRF.ensureCSRF()
		rec := guestCSRF.postForm("/f/1/topics", url.Values{"title": {"Nope"}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("guest create topic status = %d, want 403", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Sign in required")

		// Register an unverified user through the HTTP flow.
		c := newAccountClient(fx)
		c.get("/register")
		rec = c.postForm("/register", url.Values{
			"email": {"unverified@example.com"}, "username": {"unverified"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("register status = %d", rec.Code)
		}
		token := fx.mailer.waitToken(t, "verification", "unverified@example.com", 1)

		for _, path := range []string{
			"/new-topic?forum=1",
			"/messages",
			"/messages/new",
			"/messages/1",
			"/posts/1/edit",
		} {
			rec = c.get(path)
			if rec.Code != http.StatusForbidden {
				t.Errorf("unverified GET %s status = %d, want 403", path, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}
		for _, path := range []string{
			"/f/1/topics",
			"/t/1/replies",
			"/posts/1/edit",
			"/posts/1/delete",
			"/posts/1/report",
			"/markdown/preview",
			"/messages/new",
			"/messages/1/replies",
		} {
			rec = c.postForm(path, url.Values{"body": {"hello"}})
			if rec.Code != http.StatusForbidden {
				t.Errorf("unverified POST %s status = %d, want 403", path, rec.Code)
			}
			mustContainAll(t, rec.Body.String(), "Verify your email address")
		}

		// Account settings, resend verification, bookmarks/subscriptions, and
		// read-state actions remain available while unverified.
		rec = c.get("/settings/account")
		if rec.Code != http.StatusOK {
			t.Fatalf("unverified settings/account status = %d", rec.Code)
		}
		rec = c.get("/settings/password")
		if rec.Code != http.StatusOK {
			t.Fatalf("unverified settings/password status = %d", rec.Code)
		}
		rec = c.get("/resend-verification")
		if rec.Code != http.StatusOK {
			t.Fatalf("unverified resend-verification status = %d", rec.Code)
		}
		for _, path := range []string{"/topics/1/bookmark", "/topics/1/subscribe"} {
			rec = c.postForm(path, nil)
			if rec.Code != http.StatusNotFound {
				t.Errorf("unverified POST %s status = %d, want 404 for missing topic", path, rec.Code)
			}
		}
		rec = c.get("/notifications")
		if rec.Code != http.StatusOK {
			t.Fatalf("unverified GET /notifications status = %d, body = %s", rec.Code, rec.Body.String())
		}
		rec = c.get("/bookmarks")
		if rec.Code != http.StatusOK {
			t.Fatalf("unverified GET /bookmarks status = %d", rec.Code)
		}
		rec = c.get("/subscriptions")
		if rec.Code != http.StatusOK {
			t.Fatalf("unverified GET /subscriptions status = %d", rec.Code)
		}
		rec = c.postForm("/forums/1/mark-read", nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("unverified POST /forums/1/mark-read status = %d, want 404 for missing forum", rec.Code)
		}
		rec = c.postForm("/forums/mark-all-read", nil)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Errorf("unverified POST /forums/mark-all-read status=%d location=%q, want 303 /", rec.Code, rec.Header().Get("Location"))
		}

		// Verifying unlocks writes.
		rec = c.postForm("/verify-email", url.Values{"token": {token}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("verify status = %d, body = %s", rec.Code, rec.Body.String())
		}
		for _, path := range []string{"/new-topic?forum=1", "/messages", "/messages/1", "/posts/1/edit"} {
			rec = c.get(path)
			want := http.StatusOK
			switch path {
			case "/new-topic?forum=1", "/posts/1/edit", "/messages/1":
				want = http.StatusNotFound
			}
			if rec.Code != want {
				t.Errorf("verified GET %s status = %d, want %d", path, rec.Code, want)
			}
		}
		for _, path := range []string{"/f/1/topics", "/t/1/replies", "/posts/1/edit", "/markdown/preview"} {
			rec = c.postForm(path, url.Values{"body": {"hello"}})
			want := http.StatusNotImplemented
			switch path {
			case "/f/1/topics", "/t/1/replies", "/posts/1/edit":
				want = http.StatusNotFound
			case "/markdown/preview":
				want = http.StatusOK
			}
			if rec.Code != want {
				t.Errorf("verified POST %s status = %d, want %d", path, rec.Code, want)
			}
		}

		// Disabling the policy removes restrictions for unverified accounts.
		if _, err := fx.harness.Auth.Register(ctx, core.RegisterCommand{
			Email: "second@example.com", Username: "second", Password: "TestPassword123!",
		}); err != nil {
			t.Fatal(err)
		}
		second := newAccountClient(fx)
		second.get("/login")
		rec = second.postForm("/login", url.Values{"email": {"second@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("second login status = %d", rec.Code)
		}
		if err := fx.store.SetSetting(ctx, "verification.require_email", "false"); err != nil {
			t.Fatal(err)
		}
		rec = second.get("/new-topic?forum=1")
		if rec.Code == http.StatusForbidden {
			t.Fatalf("unverified GET /new-topic with verification disabled = %d, want write gate to pass", rec.Code)
		}
		rec = second.postForm("/f/1/topics", url.Values{"title": {"Allowed"}, "body": {"Allowed"}})
		if rec.Code == http.StatusForbidden {
			t.Fatalf("unverified POST create topic with verification disabled = %d, want write gate to pass", rec.Code)
		}
		if err := fx.store.SetSetting(ctx, "verification.require_email", "true"); err != nil {
			t.Fatal(err)
		}
		rec = second.get("/new-topic?forum=1")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("unverified GET /new-topic with verification enabled = %d, want 403", rec.Code)
		}
	})
}

func TestRegistrationDisabledAndRateLimitHooks(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()

		if err := fx.store.SetSetting(ctx, "registration.enabled", "false"); err != nil {
			t.Fatal(err)
		}
		c := newAccountClient(fx)
		rec := c.get("/register")
		if rec.Code != http.StatusOK {
			t.Fatalf("disabled GET /register status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Registration is disabled")
		mustContainNone(t, rec.Body.String(), `action="/register"`)
		rec = c.postForm("/register", url.Values{"email": {"new@example.com"}, "username": {"newuser"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("disabled POST /register status = %d, want 403", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "Registration is disabled")
		if got := fx.mailer.tokenList("verification", "new@example.com"); len(got) != 0 {
			t.Fatal("disabled registration created an account")
		}
		if err := fx.store.SetSetting(ctx, "registration.enabled", "true"); err != nil {
			t.Fatal(err)
		}

		// Sign in an account before installing a denying limiter so authenticated
		// actions can be checked for user-scoped keys.
		fx.registerUser(t, "alice@example.com", "alice", "TestPassword123!", true)
		authClient := newAccountClient(fx)
		authClient.get("/login")
		rec = authClient.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("setup login status = %d", rec.Code)
		}
		aliceID := fx.userIDByUsername(t, "alice")

		// Rate limit hooks receive action keys, settings-backed limits, and windows.
		fx.limiter.reset()
		fx.limiter.allow = false
		rateClient := newAccountClient(fx)
		rateClient.ensureCSRF()
		if got := fx.limiter.callCount(); got != 0 {
			t.Fatalf("GET requests triggered rate limiter %d times", got)
		}
		rec = rateClient.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
			t.Fatalf("rate-limited login status=%d retry-after=%q", rec.Code, rec.Header().Get("Retry-After"))
		}
		call := fx.limiter.lastCall()
		if call.key != "login:ip:192.0.2.1" || call.limit != 10 || call.window != time.Minute {
			t.Fatalf("login rate limit call = %+v", call)
		}
		if err := fx.store.SetSetting(ctx, "rate_limit.login_per_minute", "3"); err != nil {
			t.Fatal(err)
		}
		rec = rateClient.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("second rate-limited login status = %d", rec.Code)
		}
		if call = fx.limiter.lastCall(); call.limit != 3 {
			t.Fatalf("login setting override limit = %d, want 3", call.limit)
		}

		rec = rateClient.postForm("/register", url.Values{"email": {"a@example.com"}, "username": {"abc"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited register status = %d", rec.Code)
		}
		if call = fx.limiter.lastCall(); call.key != "register:ip:192.0.2.1" || call.limit != 5 || call.window != time.Hour {
			t.Fatalf("register rate limit call = %+v", call)
		}

		rec = rateClient.postForm("/forgot-password", url.Values{"email": {"alice@example.com"}})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited forgot status = %d", rec.Code)
		}
		if call = fx.limiter.lastCall(); call.key != "password_reset:ip:192.0.2.1" || call.limit != 5 || call.window != time.Hour {
			t.Fatalf("forgot rate limit call = %+v", call)
		}
		rec = rateClient.postForm("/reset-password", url.Values{"token": {"tok"}, "new_password": {"NewPassword123!"}})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited reset status = %d", rec.Code)
		}
		if call = fx.limiter.lastCall(); call.key != "password_reset:ip:192.0.2.1" || call.limit != 5 || call.window != time.Hour {
			t.Fatalf("reset rate limit call = %+v", call)
		}
		rec = rateClient.postForm("/resend-verification", url.Values{"email": {"alice@example.com"}})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited resend status = %d", rec.Code)
		}
		if call = fx.limiter.lastCall(); call.key != "verification_resend:ip:192.0.2.1" || call.limit != 5 || call.window != time.Hour {
			t.Fatalf("resend rate limit call = %+v", call)
		}

		rec = authClient.postForm("/settings/account", url.Values{
			"action": {"email"}, "new_email": {"new@example.com"}, "password": {"TestPassword123!"},
		})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited email change status = %d", rec.Code)
		}
		if call = fx.limiter.lastCall(); call.key != "email_change:user:"+aliceID || call.limit != 5 || call.window != time.Hour {
			t.Fatalf("email change rate limit call = %+v", call)
		}
		rec = authClient.postForm("/settings/password", url.Values{
			"current_password": {"TestPassword123!"}, "new_password": {"NewPassword123!"},
		})
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("rate-limited change password status = %d", rec.Code)
		}
		if call = fx.limiter.lastCall(); call.key != "change_password:user:"+aliceID || call.limit != 5 || call.window != time.Minute {
			t.Fatalf("change password rate limit call = %+v", call)
		}

		fx.limiter.err = errors.New("limiter dependency secret")
		rec = rateClient.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}})
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("limiter error status = %d, want 500", rec.Code)
		}
		mustContainNone(t, rec.Body.String(), "limiter dependency secret")
	})
}

func TestAccountRoutesRequireCSRF(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		fx.registerUser(t, "alice@example.com", "alice", "TestPassword123!", true)
		loggedIn := newAccountClient(fx)
		loggedIn.get("/login")
		if rec := loggedIn.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("setup login status = %d", rec.Code)
		}
		anon := newAccountClient(fx)
		anon.ensureCSRF()
		beforeVerification := len(fx.mailer.tokenList("verification", "alice@example.com"))
		beforeReset := len(fx.mailer.tokenList("reset", "alice@example.com"))
		beforeChange := len(fx.mailer.tokenList("change", "new@example.com"))

		cases := []struct {
			name   string
			client *accountClient
			path   string
			values url.Values
		}{
			{"login", anon, "/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}}},
			{"register", anon, "/register", url.Values{"email": {"new@example.com"}, "username": {"newuser"}, "password": {"TestPassword123!"}}},
			{"verify-email", anon, "/verify-email", url.Values{"token": {"bogus"}}},
			{"resend-verification", anon, "/resend-verification", url.Values{"email": {"alice@example.com"}}},
			{"forgot-password", anon, "/forgot-password", url.Values{"email": {"alice@example.com"}}},
			{"reset-password", anon, "/reset-password", url.Values{"token": {"bogus"}, "new_password": {"NewPassword123!"}}},
			{"logout", loggedIn, "/logout", nil},
			{"update-username", loggedIn, "/settings/account", url.Values{"action": {"username"}, "username": {"changed"}}},
			{"initiate-email-change", loggedIn, "/settings/account", url.Values{"action": {"email"}, "new_email": {"new@example.com"}, "password": {"TestPassword123!"}}},
			{"confirm-email-change", loggedIn, "/settings/account", url.Values{"action": {"confirm_email_change"}, "token": {"bogus"}}},
			{"change-password", loggedIn, "/settings/password", url.Values{"current_password": {"TestPassword123!"}, "new_password": {"NewPassword123!"}}},
			{"revoke-all", loggedIn, "/settings/sessions/revoke-all", nil},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := tc.client.postFormWithoutToken(tc.path, tc.values)
				if rec.Code != http.StatusForbidden {
					t.Fatalf("%s without CSRF status = %d, want 403", tc.path, rec.Code)
				}
			})
		}
		if rec := loggedIn.get("/settings/account"); rec.Code != http.StatusOK {
			t.Fatalf("session was lost after CSRF rejections: %d", rec.Code)
		}
		if got := len(fx.mailer.tokenList("verification", "alice@example.com")); got != beforeVerification {
			t.Fatalf("verification tokens changed after CSRF rejections: %d -> %d", beforeVerification, got)
		}
		if got := len(fx.mailer.tokenList("reset", "alice@example.com")); got != beforeReset {
			t.Fatalf("reset tokens changed after CSRF rejections: %d -> %d", beforeReset, got)
		}
		if got := len(fx.mailer.tokenList("change", "new@example.com")); got != beforeChange {
			t.Fatalf("email change tokens changed after CSRF rejections: %d -> %d", beforeChange, got)
		}
		if _, err := fx.store.GetUserProfile(ctx, fx.userIDByUsername(t, "alice")); err != nil {
			t.Fatalf("setup profile missing: %v", err)
		}
	})
}

func TestSafeNext(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"/", "/"},
		{"/settings/account", "/settings/account"},
		{"/login?next=%2Fsettings%2Faccount", "/login?next=%2Fsettings%2Faccount"},
		{"https://evil.example/steal", ""},
		{"//evil.example/path", ""},
		{`/\evil.example`, ""},
		{`/%5cevil`, ""},
		{`/%2f%2fevil`, ""},
		{"relative/path", ""},
		{"/ok\r\nSet-Cookie: x=1", ""},
		{"/ok\x00", ""},
		{"/ok\x7f", ""},
		{"/ok\tspace", ""},
	}
	for _, tc := range cases {
		if got := safeNext(tc.raw); got != tc.want {
			t.Errorf("safeNext(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestEmailChangeConfirmationByAnotherViewer(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		fx.registerUser(t, "alice@example.com", "alice", "TestPassword123!", true)
		fx.registerUser(t, "bob@example.com", "bob", "TestPassword123!", true)
		fx.registerUser(t, "carol@example.com", "carol", "TestPassword123!", false)

		alice := newAccountClient(fx)
		alice.get("/login")
		if rec := alice.postForm("/login", url.Values{"email": {"alice@example.com"}, "password": {"TestPassword123!"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("alice login status = %d", rec.Code)
		}
		if rec := alice.postForm("/settings/account", url.Values{
			"action": {"email"}, "new_email": {"new@example.com"}, "password": {"TestPassword123!"},
		}); rec.Code != http.StatusSeeOther {
			t.Fatalf("alice email change status = %d", rec.Code)
		}
		changeToken := fx.mailer.waitToken(t, "change", "new@example.com", 1)

		bob := newAccountClient(fx)
		bob.get("/login")
		if rec := bob.postForm("/login", url.Values{"email": {"bob@example.com"}, "password": {"TestPassword123!"}}); rec.Code != http.StatusSeeOther {
			t.Fatalf("bob login status = %d", rec.Code)
		}
		if rec := bob.get("/settings/account?token=" + url.QueryEscape(changeToken)); rec.Code != http.StatusOK {
			t.Fatalf("bob GET confirm page status = %d", rec.Code)
		}
		rec := bob.postForm("/settings/account", url.Values{
			"action": {"confirm_email_change"}, "token": {changeToken},
		})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("bob confirm status=%d location=%q, want 303 /", rec.Code, rec.Header().Get("Location"))
		}
		rec = bob.get("/")
		mustContainAll(t, rec.Body.String(), "The email address has been updated and verified.")
		mustContainNone(t, rec.Body.String(), "Your email address has been updated and verified.")
		rec = bob.get("/settings/account")
		if rec.Code != http.StatusOK {
			t.Fatalf("bob settings status = %d", rec.Code)
		}
		mustContainAll(t, rec.Body.String(), "bob@example.com")
		mustContainNone(t, rec.Body.String(), "new@example.com")

		carolToken := fx.mailer.waitToken(t, "verification", "carol@example.com", 1)
		rec = bob.postForm("/verify-email", url.Values{"token": {carolToken}})
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
			t.Fatalf("bob verify carol status=%d location=%q", rec.Code, rec.Header().Get("Location"))
		}
		rec = bob.get("/")
		mustContainAll(t, rec.Body.String(), "The email address has been verified.")
		mustContainNone(t, rec.Body.String(), "Your email address has been verified.")
		if rec := bob.get("/settings/account"); rec.Code != http.StatusOK {
			t.Fatalf("bob session after verifying carol = %d", rec.Code)
		}
	})
}

func TestAccountFlowBothDatabases(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		exerciseAccountFlow(t, newAccountFixture(t))
	})
	t.Run("postgres", func(t *testing.T) {
		exerciseAccountFlow(t, newAccountFixturePostgres(t))
	})
}

func exerciseAccountFlow(t *testing.T, fx *accountFixture) {
	t.Helper()
	ctx := context.Background()
	client := newAccountClient(fx)
	client.get("/register")
	rec := client.postForm("/register", url.Values{
		"email": {"flow@example.com"}, "username": {"flowuser"}, "password": {"TestPassword123!"},
	})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("register status = %d, body = %s", rec.Code, rec.Body.String())
	}
	token := fx.mailer.waitToken(t, "verification", "flow@example.com", 1)
	rec = client.postForm("/verify-email", url.Values{"token": {token}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("verify status = %d", rec.Code)
	}
	if rec = client.postForm("/logout", nil); rec.Code != http.StatusSeeOther {
		t.Fatalf("logout status = %d", rec.Code)
	}
	client.get("/login")
	rec = client.postForm("/login", url.Values{"email": {"flow@example.com"}, "password": {"TestPassword123!"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login status = %d", rec.Code)
	}
	session := client.sessionToken()
	if session == "" {
		t.Fatal("login did not set session")
	}
	rec = client.postForm("/settings/password", url.Values{
		"current_password": {"TestPassword123!"}, "new_password": {"NewPassword123!"},
	})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("password change status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	if _, _, err := fx.harness.Auth.AuthenticateSession(ctx, session); !errors.Is(err, core.ErrSessionNotFound) {
		t.Fatalf("old session after password change = %v, want ErrSessionNotFound", err)
	}
	client.get("/login")
	rec = client.postForm("/login", url.Values{"email": {"flow@example.com"}, "password": {"NewPassword123!"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("new password login status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestLoginInitializesRegisteredAfterProfileSettingsCreated(t *testing.T) {
	runAccountDBTests(t, func(t *testing.T, fx *accountFixture) {
		ctx := context.Background()
		result := fx.registerUser(t, "profile-first@example.com", "profilefirst", "TestPassword123!", true)
		userID := string(result.User.ID)
		// Simulate an account whose profile/settings rows were created by the
		// settings page before registration defaults completed.
		if _, err := fx.store.EnsureUserProfile(ctx, userID); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.store.EnsureUserSettings(ctx, userID); err != nil {
			t.Fatal(err)
		}
		_ = loginAccountClient(t, fx, "profile-first@example.com", "TestPassword123!")
		groups, err := fx.store.ListUserGroups(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, group := range groups {
			if group.Slug == "registered" {
				found = true
			}
		}
		if !found {
			t.Fatalf("login did not initialize registered membership: %+v", groups)
		}
		if initialized, err := fx.store.UserDefaultsInitialized(ctx, userID); err != nil || !initialized {
			t.Fatalf("UserDefaultsInitialized after first login = %t, %v", initialized, err)
		}
	})
}
