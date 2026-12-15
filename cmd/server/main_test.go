package main

import (
	"bufio"
	"context"
	"io"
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
