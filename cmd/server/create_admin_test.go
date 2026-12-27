package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/deicod/auth/core"
	"github.com/dlukt/gobb/internal/auth"
	"github.com/dlukt/gobb/internal/config"
	"github.com/dlukt/gobb/internal/database"
)

func createAdminEnv(t *testing.T) map[string]string {
	t.Helper()
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"DATA_DIR":  dataDir,
		"BASE_URL":  "http://127.0.0.1:8080",
		"LOG_LEVEL": "error",
	}
}

func envFunc(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestCreateAdminFlags(t *testing.T) {
	env := createAdminEnv(t)
	// Flags must win over environment automation values.
	env["ADMIN_USERNAME"] = "envshouldnotwin"
	env["ADMIN_EMAIL"] = "envshouldnotwin@example.com"
	env["ADMIN_PASSWORD"] = "EnvPasswordShouldNotWin123!"
	const password = "TestPassword123!"
	var stdout, stderr bytes.Buffer
	err := runCreateAdmin(context.Background(), []string{
		"--username=rootadmin",
		"--email=root@example.com",
		"--password=" + password,
	}, envFunc(env), strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("runCreateAdmin: %v (stderr=%s)", err, stderr.String())
	}
	output := stdout.String()
	if !strings.Contains(output, `created administrator "rootadmin" <root@example.com>`) {
		t.Fatalf("output = %q", output)
	}
	if strings.Contains(output, password) || strings.Contains(stderr.String(), password) {
		t.Fatal("create-admin leaked the password in output")
	}
	assertCreatedAdmin(t, env, "rootadmin", "root@example.com", password)
}

func TestCreateAdminEnvironment(t *testing.T) {
	env := createAdminEnv(t)
	const password = "EnvPassword123!"
	env["ADMIN_USERNAME"] = "envadmin"
	env["ADMIN_EMAIL"] = "env@example.com"
	env["ADMIN_PASSWORD"] = password
	var stdout, stderr bytes.Buffer
	err := runCreateAdmin(context.Background(), nil, envFunc(env), strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("runCreateAdmin: %v (stderr=%s)", err, stderr.String())
	}
	if strings.Contains(stdout.String(), "Username:") {
		t.Fatalf("env input unexpectedly prompted: %q", stdout.String())
	}
	assertCreatedAdmin(t, env, "envadmin", "env@example.com", password)
}

func TestCreateAdminInteractivePromptsAndValidation(t *testing.T) {
	env := createAdminEnv(t)
	const password = "InteractivePassword123!"
	stdin := strings.NewReader(strings.Join([]string{
		"ab",
		"interactiveadmin",
		"not-an-email",
		"interactive@example.com",
		"short",
		password,
	}, "\n") + "\n")
	var stdout, stderr bytes.Buffer
	err := runCreateAdmin(context.Background(), nil, envFunc(env), stdin, &stdout, &stderr)
	if err != nil {
		t.Fatalf("runCreateAdmin: %v (stderr=%s)", err, stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{
		"Username: ",
		"Email: ",
		"Password: ",
		"invalid username",
		"invalid email format",
		"password must be at least 8 characters",
		`created administrator "interactiveadmin" <interactive@example.com>`,
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, password) || strings.Contains(stderr.String(), password) {
		t.Fatal("interactive create-admin echoed the password")
	}
	assertCreatedAdmin(t, env, "interactiveadmin", "interactive@example.com", password)
}

func TestCreateAdminDuplicateFailures(t *testing.T) {
	env := createAdminEnv(t)
	const password = "DuplicatePassword123!"
	run := func(username, email string) error {
		var stdout, stderr bytes.Buffer
		return runCreateAdmin(context.Background(), []string{
			"--username=" + username,
			"--email=" + email,
			"--password=" + password,
		}, envFunc(env), strings.NewReader(""), &stdout, &stderr)
	}
	if err := run("firstadmin", "first@example.com"); err != nil {
		t.Fatalf("create first admin: %v", err)
	}
	if err := run("otheradmin", "first@example.com"); !errors.Is(err, core.ErrEmailExists) ||
		!strings.Contains(err.Error(), "already registered") {
		t.Fatalf("duplicate email error = %v", err)
	}
	if err := run("FirstAdmin", "other@example.com"); !errors.Is(err, core.ErrUsernameExists) ||
		!strings.Contains(err.Error(), "already registered") {
		t.Fatalf("duplicate username error = %v", err)
	}
	cfg, err := config.Load(envFunc(env))
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var users, audits, memberships int
	if err := db.SQLite.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM users WHERE email <> ''`).Scan(&users); err != nil {
		t.Fatal(err)
	}
	if err := db.SQLite.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM audit_log`).Scan(&audits); err != nil {
		t.Fatal(err)
	}
	if err := db.SQLite.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM user_groups`).Scan(&memberships); err != nil {
		t.Fatal(err)
	}
	if users != 1 || audits != 1 || memberships != 1 {
		t.Fatalf("counts after duplicate attempts: users=%d audits=%d memberships=%d", users, audits, memberships)
	}
}

func TestCreateAdminRejectsInvalidProvidedInput(t *testing.T) {
	env := createAdminEnv(t)
	tests := []struct {
		name string
		args []string
	}{
		{"short password", []string{"--username=rootadmin", "--email=root@example.com", "--password=short"}},
		{"bad email", []string{"--username=rootadmin", "--email=invalid", "--password=TestPassword123!"}},
		{"bad username", []string{"--username=a!", "--email=root@example.com", "--password=TestPassword123!"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			err := runCreateAdmin(context.Background(), tc.args, envFunc(env), strings.NewReader(""), &stdout, &stderr)
			if !errors.Is(err, core.ErrInvalidInput) {
				t.Fatalf("error = %v, want ErrInvalidInput", err)
			}
		})
	}
}

func TestCreateAdminPromptsFailOnEOF(t *testing.T) {
	env := createAdminEnv(t)
	var stdout, stderr bytes.Buffer
	err := runCreateAdmin(context.Background(), nil, envFunc(env), strings.NewReader(""), &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "read username") {
		t.Fatalf("error = %v, want read username failure", err)
	}
}

func TestCreateAdminUsageDoesNotLeakEnvironment(t *testing.T) {
	env := createAdminEnv(t)
	const (
		secretUsername = "privateadmin"
		secretEmail    = "private@example.com"
		secretPassword = "SuperSecretEnvPassword123!"
	)
	env["ADMIN_USERNAME"] = secretUsername
	env["ADMIN_EMAIL"] = secretEmail
	env["ADMIN_PASSWORD"] = secretPassword
	for _, args := range [][]string{{"--not-a-real-flag"}, {"--help"}} {
		var stdout, stderr bytes.Buffer
		_ = runCreateAdmin(context.Background(), args, envFunc(env), strings.NewReader(""), &stdout, &stderr)
		combined := stdout.String() + stderr.String()
		for _, secret := range []string{secretUsername, secretEmail, secretPassword} {
			if strings.Contains(combined, secret) {
				t.Fatalf("args %v usage output leaked %q:\n%s", args, secret, combined)
			}
		}
	}
}

func assertCreatedAdmin(t *testing.T, env map[string]string, username, email, password string) {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.Load(envFunc(env))
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authSvc, err := auth.OpenServiceWithLogger(ctx, cfg, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = authSvc.Close(closeCtx)
	}()

	db, err := database.Open(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	st, err := openStore(db)
	if err != nil {
		t.Fatal(err)
	}

	var userID string
	if err := db.SQLite.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&userID); err != nil {
		t.Fatalf("query created user: %v", err)
	}
	var activeSessions int
	if err := db.SQLite.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE user_id = ? AND revoked = 0`, userID).Scan(&activeSessions); err != nil {
		t.Fatal(err)
	}
	if activeSessions != 0 {
		t.Fatalf("create-admin left %d active session(s)", activeSessions)
	}

	login, err := authSvc.Login(ctx, core.LoginCommand{Email: email, Password: password})
	if err != nil {
		t.Fatalf("login created admin: %v", err)
	}
	if login.User.ID != core.ID(userID) || login.User.Username != username || login.User.Email != email {
		t.Fatalf("login user = %+v", login.User)
	}
	if login.User.Role != core.RoleAdmin {
		t.Fatalf("role = %q, want admin", login.User.Role)
	}
	if !login.User.IsVerified || login.User.VerifiedAt == nil {
		t.Fatalf("admin is not verified: %+v", login.User)
	}

	groups, err := st.ListUserGroups(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Slug != "administrators" || !groups[0].IsSystem {
		t.Fatalf("admin groups = %+v", groups)
	}

	var action, targetType, targetID, metadata string
	if err := db.SQLite.QueryRowContext(ctx, `
		SELECT action, target_type, target_id, metadata
		FROM audit_log
		WHERE actor_user_id = ?`, userID,
	).Scan(&action, &targetType, &targetID, &metadata); err != nil {
		t.Fatalf("query audit log: %v", err)
	}
	if action != "admin.create" || targetType != "user" || targetID != userID {
		t.Fatalf("audit = action %q type %q target %q", action, targetType, targetID)
	}
	var meta map[string]string
	if err := json.Unmarshal([]byte(metadata), &meta); err != nil {
		t.Fatalf("audit metadata %q: %v", metadata, err)
	}
	if meta["username"] != username || meta["email"] != email {
		t.Fatalf("audit metadata = %v", meta)
	}
	if strings.Contains(metadata, password) {
		t.Fatal("audit metadata contains the password")
	}
}
