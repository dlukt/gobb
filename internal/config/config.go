// Package config loads and validates process configuration for gobb.
package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	DefaultAddr            = ":8080"
	DefaultBaseURL         = "http://127.0.0.1:8080"
	DefaultDatabaseDriver  = "sqlite"
	DefaultDataDir         = "./data"
	DefaultAutoMigrate     = true
	DefaultMaxUploadBytes  = int64(10 << 20)
	DefaultLogLevel        = "info"
	DefaultSMTPPort        = 587
	MinSecretBytes         = 32
	SecretFileName         = "app_secret"
	SQLiteDatabaseFileName = "gobb.db"
)

// SMTP holds outbound mail settings. Host empty means email delivery is disabled
// and development flows log links instead.
type SMTP struct {
	Host string
	Port int
	User string
	Pass string
	From string
	TLS  bool
}

// Config is the validated process configuration.
type Config struct {
	Addr string
	// BaseURL is the public origin used for canonical links and absolute URLs.
	BaseURL string
	// DatabaseDriver is "sqlite" or "postgres".
	DatabaseDriver string
	DatabaseURL    string
	// DataDir is the runtime data root for the database, uploads, avatars, and
	// generated secret material.
	DataDir        string
	AppSecret      []byte
	AutoMigrate    bool
	MaxUploadBytes int64
	TrustedProxies []netip.Prefix
	LogLevel       string
	SMTP           SMTP
}

// ParseBaseURL validates the public origin and returns a normalized copy with
// any trailing slash path removed.
func ParseBaseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") ||
		(u.Path != "" && u.Path != "/") {
		return nil, fmt.Errorf("BASE_URL must be an absolute http(s) origin without userinfo, query, fragment, or path")
	}
	u.Path = ""
	u.RawPath = ""
	return u, nil
}

// FromEnv parses and validates environment configuration without touching the
// filesystem. Use Load to also prepare DATA_DIR and APP_SECRET.
func FromEnv(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	addr := strings.TrimSpace(getenv("ADDR"))
	if addr == "" {
		addr = DefaultAddr
	}
	if strings.ContainsAny(addr, " \t\r\n") {
		return Config{}, fmt.Errorf("ADDR must not contain whitespace")
	}

	base := strings.TrimSpace(getenv("BASE_URL"))
	if base == "" {
		base = DefaultBaseURL
	}
	if _, err := ParseBaseURL(base); err != nil {
		return Config{}, err
	}

	dataDir := strings.TrimSpace(getenv("DATA_DIR"))
	if dataDir == "" {
		dataDir = DefaultDataDir
	}

	driver := strings.ToLower(strings.TrimSpace(getenv("DATABASE_DRIVER")))
	if driver == "" {
		driver = DefaultDatabaseDriver
	}
	switch driver {
	case "sqlite", "postgres":
	default:
		return Config{}, fmt.Errorf("DATABASE_DRIVER must be sqlite or postgres")
	}

	databaseURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if databaseURL == "" {
		if driver == "postgres" {
			return Config{}, fmt.Errorf("DATABASE_URL is required when DATABASE_DRIVER=postgres")
		}
		databaseURL = "file:" + strings.TrimRight(dataDir, "/") + "/" + SQLiteDatabaseFileName
	} else if driver == "postgres" {
		u, err := url.Parse(databaseURL)
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			return Config{}, fmt.Errorf("DATABASE_URL must be a postgres:// or postgresql:// URL")
		}
	}

	autoMigrate, err := parseBoolEnv(getenv, "AUTO_MIGRATE", DefaultAutoMigrate)
	if err != nil {
		return Config{}, err
	}

	maxUploadBytes := DefaultMaxUploadBytes
	if raw := strings.TrimSpace(getenv("MAX_UPLOAD_BYTES")); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("MAX_UPLOAD_BYTES must be a positive integer")
		}
		maxUploadBytes = n
	}

	logLevel := strings.ToLower(strings.TrimSpace(getenv("LOG_LEVEL")))
	if logLevel == "" {
		logLevel = DefaultLogLevel
	}
	switch logLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("LOG_LEVEL must be debug, info, warn, or error")
	}

	trustedProxies, err := parseTrustedProxies(getenv("TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}

	smtpPort := DefaultSMTPPort
	if raw := strings.TrimSpace(getenv("SMTP_PORT")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 65535 {
			return Config{}, fmt.Errorf("SMTP_PORT must be an integer between 1 and 65535")
		}
		smtpPort = n
	}
	smtpTLS, err := parseBoolEnv(getenv, "SMTP_TLS", false)
	if err != nil {
		return Config{}, err
	}

	var appSecret []byte
	if raw := getenv("APP_SECRET"); raw != "" {
		secret := strings.TrimSpace(raw)
		if len(secret) < MinSecretBytes {
			return Config{}, fmt.Errorf("APP_SECRET must be at least %d bytes", MinSecretBytes)
		}
		appSecret = []byte(secret)
	}

	return Config{
		Addr:           addr,
		BaseURL:        base,
		DatabaseDriver: driver,
		DatabaseURL:    databaseURL,
		DataDir:        dataDir,
		AppSecret:      appSecret,
		AutoMigrate:    autoMigrate,
		MaxUploadBytes: maxUploadBytes,
		TrustedProxies: trustedProxies,
		LogLevel:       logLevel,
		SMTP: SMTP{
			Host: strings.TrimSpace(getenv("SMTP_HOST")),
			Port: smtpPort,
			User: strings.TrimSpace(getenv("SMTP_USER")),
			Pass: getenv("SMTP_PASS"),
			From: strings.TrimSpace(getenv("SMTP_FROM")),
			TLS:  smtpTLS,
		},
	}, nil
}

// Load parses environment configuration and prepares runtime state: DATA_DIR is
// created with restrictive permissions and verified writable, and APP_SECRET is
// loaded or generated and persisted there when not provided in the environment.
func Load(getenv func(string) string) (Config, error) {
	cfg, err := FromEnv(getenv)
	if err != nil {
		return Config{}, err
	}
	if err := ensureDataDir(cfg.DataDir); err != nil {
		return Config{}, err
	}
	if len(cfg.AppSecret) == 0 {
		secret, err := loadOrCreateSecret(cfg.DataDir)
		if err != nil {
			return Config{}, err
		}
		cfg.AppSecret = secret
	}
	return cfg, nil
}

func parseBoolEnv(getenv func(string) string, name string, def bool) (bool, error) {
	raw := strings.TrimSpace(getenv(name))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s must be a boolean", name)
	}
	return v, nil
}

func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(part); err == nil {
			prefixes = append(prefixes, prefix)
			continue
		}
		addr, err := netip.ParseAddr(part)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXIES contains invalid address or CIDR %q", part)
		}
		prefixes = append(prefixes, netip.PrefixFrom(addr, addr.BitLen()))
	}
	if len(prefixes) == 0 {
		return nil, fmt.Errorf("TRUSTED_PROXIES must contain at least one address or CIDR")
	}
	return prefixes, nil
}

func ensureDataDir(dir string) error {
	clean := filepath.Clean(dir)
	info, err := os.Stat(clean)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(clean, 0o700); err != nil {
			return fmt.Errorf("create DATA_DIR %q: %w", dir, err)
		}
		info, err = os.Stat(clean)
	}
	if err != nil {
		return fmt.Errorf("stat DATA_DIR %q: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("DATA_DIR %q is not a directory", dir)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("DATA_DIR %q has permissions %04o; restrict it to the owner (chmod 700)", dir, perm)
	}

	probe, err := os.CreateTemp(clean, ".write-check-*")
	if err != nil {
		return fmt.Errorf("DATA_DIR %q is not writable: %w", dir, err)
	}
	name := probe.Name()
	closeErr := probe.Close()
	removeErr := os.Remove(name)
	if closeErr != nil {
		return fmt.Errorf("DATA_DIR %q is not writable: %w", dir, closeErr)
	}
	if removeErr != nil {
		return fmt.Errorf("DATA_DIR %q write check cleanup failed: %w", dir, removeErr)
	}
	return nil
}

func loadOrCreateSecret(dir string) ([]byte, error) {
	path := filepath.Join(dir, SecretFileName)
	secret, err := readSecretFile(path)
	if err == nil {
		return secret, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("generate APP_SECRET: %w", err)
	}
	secret = []byte(hex.EncodeToString(raw))

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return readSecretFile(path)
	}
	if err != nil {
		return nil, fmt.Errorf("create APP_SECRET file: %w", err)
	}
	if _, err := f.Write(append(append([]byte(nil), secret...), '\n')); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("write APP_SECRET file: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("close APP_SECRET file: %w", err)
	}
	return secret, nil
}

func readSecretFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("APP_SECRET file %q is not a regular file", path)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return nil, fmt.Errorf("APP_SECRET file %q has permissions %04o; restrict it to the owner (chmod 600)", path, perm)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read APP_SECRET file: %w", err)
	}
	secret := strings.TrimSpace(string(data))
	if len(secret) < MinSecretBytes {
		return nil, fmt.Errorf("APP_SECRET file %q must contain at least %d bytes", path, MinSecretBytes)
	}
	return []byte(secret), nil
}
