package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envMap(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestFromEnvDefaults(t *testing.T) {
	cfg, err := FromEnv(envMap(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.BaseURL != "http://127.0.0.1:8080" {
		t.Errorf("BaseURL = %q", cfg.BaseURL)
	}
	if cfg.DatabaseDriver != "sqlite" {
		t.Errorf("DatabaseDriver = %q", cfg.DatabaseDriver)
	}
	if cfg.DatabaseURL != "file:./data/gobb.db" {
		t.Errorf("DatabaseURL = %q", cfg.DatabaseURL)
	}
	if cfg.DataDir != "./data" {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if !cfg.AutoMigrate {
		t.Error("AutoMigrate = false, want true")
	}
	if cfg.MaxUploadBytes != 10<<20 {
		t.Errorf("MaxUploadBytes = %d", cfg.MaxUploadBytes)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("LogLevel = %q", cfg.LogLevel)
	}
	if cfg.SMTP.Port != 587 || cfg.SMTP.TLS || cfg.SMTP.Host != "" {
		t.Errorf("SMTP = %+v", cfg.SMTP)
	}
	if len(cfg.AppSecret) != 0 || len(cfg.TrustedProxies) != 0 {
		t.Errorf("defaults populated secret/proxies: %+v", cfg)
	}
}

func TestFromEnvOverrides(t *testing.T) {
	secret := strings.Repeat("s", MinSecretBytes)
	cfg, err := FromEnv(envMap(map[string]string{
		"ADDR":             "127.0.0.1:9090",
		"BASE_URL":         "https://forum.example.com",
		"DATABASE_DRIVER":  "POSTGRES",
		"DATABASE_URL":     "postgres://user:pass@db.example.com:5432/gobb?sslmode=require",
		"DATA_DIR":         "/srv/gobb",
		"APP_SECRET":       secret,
		"AUTO_MIGRATE":     "false",
		"MAX_UPLOAD_BYTES": "2048",
		"TRUSTED_PROXIES":  "127.0.0.1, 10.0.0.0/8, ::1",
		"LOG_LEVEL":        "DEBUG",
		"SMTP_HOST":        "smtp.example.com",
		"SMTP_PORT":        "465",
		"SMTP_USER":        "forum",
		"SMTP_PASS":        "secret pass",
		"SMTP_FROM":        "Forum <forum@example.com>",
		"SMTP_TLS":         "true",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr != "127.0.0.1:9090" || cfg.BaseURL != "https://forum.example.com" {
		t.Fatalf("addr/base = %q %q", cfg.Addr, cfg.BaseURL)
	}
	if cfg.DatabaseDriver != "postgres" || cfg.DatabaseURL == "" {
		t.Fatalf("db = %q %q", cfg.DatabaseDriver, cfg.DatabaseURL)
	}
	if cfg.DataDir != "/srv/gobb" || string(cfg.AppSecret) != secret {
		t.Fatalf("data/secret = %q %q", cfg.DataDir, cfg.AppSecret)
	}
	if cfg.AutoMigrate || cfg.MaxUploadBytes != 2048 || cfg.LogLevel != "debug" {
		t.Fatalf("flags = %+v", cfg)
	}
	if len(cfg.TrustedProxies) != 3 {
		t.Fatalf("trusted proxies = %v", cfg.TrustedProxies)
	}
	if cfg.TrustedProxies[0].String() != "127.0.0.1/32" || cfg.TrustedProxies[1].String() != "10.0.0.0/8" || cfg.TrustedProxies[2].String() != "::1/128" {
		t.Fatalf("trusted proxies = %v", cfg.TrustedProxies)
	}
	if cfg.SMTP.Host != "smtp.example.com" || cfg.SMTP.Port != 465 || cfg.SMTP.User != "forum" ||
		cfg.SMTP.Pass != "secret pass" || cfg.SMTP.From != "Forum <forum@example.com>" || !cfg.SMTP.TLS {
		t.Fatalf("SMTP = %+v", cfg.SMTP)
	}
}

func TestFromEnvSQLiteDefaultURLFollowsDataDir(t *testing.T) {
	cfg, err := FromEnv(envMap(map[string]string{"DATA_DIR": "/var/lib/gobb/"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DatabaseURL != "file:/var/lib/gobb/gobb.db" {
		t.Fatalf("DatabaseURL = %q", cfg.DatabaseURL)
	}
}

func TestFromEnvRejectsInvalidValues(t *testing.T) {
	shortSecret := strings.Repeat("x", MinSecretBytes-1)
	tests := []struct {
		name string
		env  map[string]string
	}{
		{"addr whitespace", map[string]string{"ADDR": "127.0.0.1: 8080"}},
		{"bad base url", map[string]string{"BASE_URL": "ftp://example.com"}},
		{"base url path", map[string]string{"BASE_URL": "https://example.com/app"}},
		{"bad driver", map[string]string{"DATABASE_DRIVER": "mysql"}},
		{"postgres missing url", map[string]string{"DATABASE_DRIVER": "postgres"}},
		{"postgres bad url", map[string]string{"DATABASE_DRIVER": "postgres", "DATABASE_URL": "http://localhost/gobb"}},
		{"bad auto migrate", map[string]string{"AUTO_MIGRATE": "sometimes"}},
		{"zero upload", map[string]string{"MAX_UPLOAD_BYTES": "0"}},
		{"bad upload", map[string]string{"MAX_UPLOAD_BYTES": "many"}},
		{"bad log level", map[string]string{"LOG_LEVEL": "trace"}},
		{"bad smtp port", map[string]string{"SMTP_PORT": "70000"}},
		{"bad smtp port alpha", map[string]string{"SMTP_PORT": "smtp"}},
		{"bad smtp tls", map[string]string{"SMTP_TLS": "maybe"}},
		{"bad proxy", map[string]string{"TRUSTED_PROXIES": "not-an-ip"}},
		{"empty proxy entries", map[string]string{"TRUSTED_PROXIES": " , "}},
		{"short app secret", map[string]string{"APP_SECRET": shortSecret}},
		{"blank app secret", map[string]string{"APP_SECRET": "   "}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := FromEnv(envMap(tc.env)); err == nil {
				t.Fatalf("FromEnv(%v) succeeded, want error", tc.env)
			}
		})
	}
}

func TestLoadCreatesDataDirAndSecret(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	getenv := envMap(map[string]string{"DATA_DIR": dataDir})

	cfg, err := Load(getenv)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("data dir mode = %v, want owner-only directory", info.Mode())
	}
	if len(cfg.AppSecret) < MinSecretBytes {
		t.Fatalf("secret too short: %d", len(cfg.AppSecret))
	}
	secretPath := filepath.Join(dataDir, SecretFileName)
	secretInfo, err := os.Stat(secretPath)
	if err != nil {
		t.Fatal(err)
	}
	if secretInfo.Mode().Perm() != 0o600 {
		t.Fatalf("secret mode = %04o, want 0600", secretInfo.Mode().Perm())
	}
	data, err := os.ReadFile(secretPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != string(cfg.AppSecret) {
		t.Fatal("persisted secret does not match loaded secret")
	}

	again, err := Load(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if string(again.AppSecret) != string(cfg.AppSecret) {
		t.Fatal("secret changed across loads")
	}
}

func TestLoadUsesEnvSecretWithoutSecretFile(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("e", MinSecretBytes)
	cfg, err := Load(envMap(map[string]string{"DATA_DIR": dataDir, "APP_SECRET": secret}))
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.AppSecret) != secret {
		t.Fatalf("AppSecret = %q", cfg.AppSecret)
	}
	if _, err := os.Stat(filepath.Join(dataDir, SecretFileName)); !os.IsNotExist(err) {
		t.Fatalf("secret file unexpectedly created: %v", err)
	}
}

func TestLoadRejectsLooseDataDirPermissions(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(envMap(map[string]string{"DATA_DIR": dataDir})); err == nil {
		t.Fatal("Load accepted group/world-accessible DATA_DIR")
	}
}

func TestLoadRejectsNonDirectoryDataDir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(envMap(map[string]string{"DATA_DIR": file})); err == nil {
		t.Fatal("Load accepted a non-directory DATA_DIR")
	}
}

func TestLoadRejectsInvalidSecretFile(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode os.FileMode
		data string
	}{
		{"loose perms", 0o644, strings.Repeat("s", MinSecretBytes)},
		{"short secret", 0o600, "short"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			if err := os.Chmod(dataDir, 0o700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dataDir, SecretFileName)
			if err := os.WriteFile(path, []byte(tc.data), tc.mode); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(envMap(map[string]string{"DATA_DIR": dataDir})); err == nil {
				t.Fatal("Load accepted invalid APP_SECRET file")
			}
		})
	}
}

func TestLoadRejectsUnwritableDataDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dataDir, 0o700) }()
	if _, err := Load(envMap(map[string]string{"DATA_DIR": dataDir})); err == nil {
		t.Fatal("Load accepted unwritable DATA_DIR")
	}
}
