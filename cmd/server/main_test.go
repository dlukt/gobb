package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRunRejectsInvalidConfig(t *testing.T) {
	err := run(context.Background(), func(key string) string {
		if key == "BASE_URL" {
			return "ftp://example.com"
		}
		return ""
	}, io.Discard)
	if err == nil {
		t.Fatal("run accepted invalid BASE_URL")
	}
}

func startRunServer(t *testing.T, env map[string]string) string {
	t.Helper()
	pr, pw := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		err := run(ctx, func(key string) string { return env[key] }, pw)
		_ = pw.Close()
		done <- err
	}()
	type readyResult struct {
		line string
		err  error
	}
	ready := make(chan readyResult, 1)
	go func() {
		scanner := bufio.NewScanner(pr)
		if scanner.Scan() {
			ready <- readyResult{line: scanner.Text()}
			return
		}
		err := scanner.Err()
		if err == nil {
			err = io.EOF
		}
		ready <- readyResult{err: err}
	}()
	var base string
	select {
	case res := <-ready:
		if res.err != nil {
			t.Fatalf("reading ready line: %v", res.err)
		}
		if !strings.HasPrefix(res.line, "listening on ") {
			t.Fatalf("ready line = %q", res.line)
		}
		base = "http://" + strings.TrimPrefix(res.line, "listening on ")
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for listener")
	}
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("run returned error after cancellation: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("timed out waiting for graceful shutdown")
		}
		_ = pr.Close()
		_ = pw.Close()
	})
	return base
}

func TestRunEnforcesRateLimitsWithTrustedProxies(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	base := startRunServer(t, map[string]string{
		"ADDR":            "127.0.0.1:0",
		"BASE_URL":        "http://127.0.0.1:8080",
		"DATA_DIR":        dataDir,
		"LOG_LEVEL":       "error",
		"TRUSTED_PROXIES": "127.0.0.1/32",
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, Jar: jar}
	res, err := client.Get(base + "/login")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("GET /login status = %d", res.StatusCode)
	}
	var csrf string
	for _, cookie := range res.Cookies() {
		if cookie.Name == "gobb_csrf" {
			csrf = cookie.Value
		}
	}
	if csrf == "" {
		t.Fatal("GET /login did not issue a CSRF cookie")
	}
	postLogin := func(forwardedFor string) *http.Response {
		t.Helper()
		form := url.Values{"csrf_token": {csrf}, "email": {""}, "password": {""}}
		req, err := http.NewRequest(http.MethodPost, base+"/login", strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", forwardedFor)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp
	}
	for i := 0; i < 10; i++ {
		resp := postLogin("198.51.100.10")
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("login attempt %d status = %d, want 400", i+1, resp.StatusCode)
		}
	}
	resp := postLogin("198.51.100.10")
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "60" {
		t.Fatalf("over-limit login status=%d Retry-After=%q, want 429/60", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	resp = postLogin("198.51.100.11")
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("login from another forwarded IP status = %d, want 400", resp.StatusCode)
	}
}

func TestRunStartsAndShutsDown(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.Chmod(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"ADDR":     "127.0.0.1:0",
		"BASE_URL": "http://127.0.0.1:8080",
		"DATA_DIR": dataDir,
	}
	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, func(key string) string { return env[key] }, pw)
	}()

	lineCh := make(chan string, 1)
	readErrCh := make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(pr)
		if scanner.Scan() {
			lineCh <- scanner.Text()
			return
		}
		readErrCh <- scanner.Err()
	}()

	select {
	case line := <-lineCh:
		if !strings.HasPrefix(line, "listening on ") {
			t.Fatalf("ready line = %q", line)
		}
	case err := <-readErrCh:
		t.Fatalf("reading ready line: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for listener")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned error after cancellation: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for graceful shutdown")
	}
}
