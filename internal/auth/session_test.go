package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	authpkg "github.com/deicod/auth"
	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/config"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return config.Config{
		Addr:           "127.0.0.1:0",
		BaseURL:        "http://127.0.0.1:8080",
		DatabaseDriver: "sqlite",
		DatabaseURL:    "file:" + filepath.Join(dir, "gobb.db"),
		DataDir:        dir,
		AppSecret:      []byte("0123456789abcdef0123456789abcdef"),
	}
}

func testSecret() []byte {
	return []byte("0123456789abcdef0123456789abcdef")
}

func openTestService(t *testing.T) (config.Config, authpkg.ManagementService, *captureMailer) {
	t.Helper()
	cfg := testConfig(t)
	mailer := &captureMailer{}
	svc, err := openService(context.Background(), cfg, mailer)
	if err != nil {
		t.Fatalf("open auth service: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = svc.Close(ctx)
	})
	return cfg, svc, mailer
}

func registerUser(t *testing.T, svc authpkg.ManagementService, email, username string) core.AuthResult {
	t.Helper()
	result, err := svc.Register(context.Background(), core.RegisterCommand{
		Email:    email,
		Username: username,
		Password: "TestPassword123!",
	})
	if err != nil {
		t.Fatalf("register user: %v", err)
	}
	return result
}

func TestSessionCookieFlagsAndNames(t *testing.T) {
	for _, secure := range []bool{false, true} {
		name := "insecure"
		if secure {
			name = "secure"
		}
		t.Run(name, func(t *testing.T) {
			manager := NewCookieManager(nil, secure)
			expires := time.Now().Add(time.Hour)
			rec := httptest.NewRecorder()
			manager.SetSessionToken(rec, "session-token", expires)

			cookies := rec.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("Set-Cookie count = %d, want 1", len(cookies))
			}
			cookie := cookies[0]
			wantName := "gobb_session"
			if secure {
				wantName = "__Host-gobb_session"
			}
			if cookie.Name != wantName || manager.SessionCookieName() != wantName {
				t.Fatalf("cookie name = %q, want %q", cookie.Name, wantName)
			}
			if cookie.Value != "session-token" {
				t.Fatalf("cookie value = %q", cookie.Value)
			}
			if !cookie.HttpOnly || cookie.Secure != secure || cookie.SameSite != http.SameSiteLaxMode {
				t.Fatalf("cookie flags = %+v", cookie)
			}
			if cookie.Path != "/" || cookie.Domain != "" {
				t.Fatalf("cookie scope path=%q domain=%q", cookie.Path, cookie.Domain)
			}
			if cookie.MaxAge <= 0 || cookie.Expires.IsZero() {
				t.Fatalf("cookie expiry = maxage %d expires %v", cookie.MaxAge, cookie.Expires)
			}

			clearRec := httptest.NewRecorder()
			manager.ClearSession(clearRec)
			cleared := clearRec.Result().Cookies()
			if len(cleared) != 1 {
				t.Fatalf("clear Set-Cookie count = %d, want 1", len(cleared))
			}
			if c := cleared[0]; c.Name != wantName || c.Value != "" || c.MaxAge >= 0 ||
				!c.HttpOnly || c.Secure != secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
				t.Fatalf("cleared cookie = %+v", c)
			}
		})
	}
}

func TestLogoutClearsCookieAndRevokesSession(t *testing.T) {
	cfg, svc, _ := openTestService(t)
	result := registerUser(t, svc, "alice@example.com", "alice")
	adapter, err := NewAdapter(AdapterConfig{
		Service:   svc,
		BaseURL:   cfg.BaseURL,
		AppSecret: cfg.AppSecret,
		Logger:    discardLogger(),
	})
	if err != nil {
		t.Fatal(err)
	}

	loginRec := httptest.NewRecorder()
	adapter.SetSession(loginRec, result)
	cookies := loginRec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("login Set-Cookie count = %d", len(cookies))
	}
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.AddCookie(cookies[0])
	rec := httptest.NewRecorder()
	if err := adapter.Logout(context.Background(), rec, req); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	cleared := rec.Result().Cookies()
	if len(cleared) != 1 || cleared[0].MaxAge >= 0 || cleared[0].Name != adapter.SessionCookieName() {
		t.Fatalf("logout cookies = %+v", cleared)
	}
	if _, _, err := svc.AuthenticateSession(context.Background(), result.Token); !errors.Is(err, core.ErrSessionNotFound) {
		t.Fatalf("AuthenticateSession after logout = %v, want ErrSessionNotFound", err)
	}

	// Logging out without a cookie still clears it and succeeds.
	rec = httptest.NewRecorder()
	if err := adapter.Logout(context.Background(), rec, httptest.NewRequest(http.MethodPost, "/logout", nil)); err != nil {
		t.Fatalf("guest Logout: %v", err)
	}
	if len(rec.Result().Cookies()) != 1 || rec.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatalf("guest logout did not clear cookie")
	}
}
