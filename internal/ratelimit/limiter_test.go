package ratelimit

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestLimiter(now *time.Time) *Limiter {
	limiter := New()
	limiter.now = func() time.Time { return *now }
	return limiter
}

func TestAllowEnforcesLimitAndResetsAfterWindow(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	limiter := newTestLimiter(&now)
	ctx := context.Background()
	const (
		key    = "login:ip:192.0.2.1"
		limit  = 3
		window = time.Minute
	)

	for i := 0; i < limit; i++ {
		allowed, err := limiter.Allow(ctx, key, limit, window)
		if err != nil || !allowed {
			t.Fatalf("attempt %d allowed=%t err=%v, want allowed", i+1, allowed, err)
		}
	}
	allowed, err := limiter.Allow(ctx, key, limit, window)
	if err != nil || allowed {
		t.Fatalf("over-limit attempt allowed=%t err=%v, want denied", allowed, err)
	}

	now = now.Add(window - time.Nanosecond)
	if allowed, err = limiter.Allow(ctx, key, limit, window); err != nil || allowed {
		t.Fatalf("attempt just before reset allowed=%t err=%v, want denied", allowed, err)
	}

	now = now.Add(time.Nanosecond)
	allowed, err = limiter.Allow(ctx, key, limit, window)
	if err != nil || !allowed {
		t.Fatalf("attempt at window reset allowed=%t err=%v, want allowed", allowed, err)
	}
}

func TestAllowFloodLimitDoesNotExtendOnDenial(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	limiter := newTestLimiter(&now)
	ctx := context.Background()
	const (
		key    = "posting:user:1"
		window = 30 * time.Second
	)

	if allowed, err := limiter.Allow(ctx, key, 1, window); err != nil || !allowed {
		t.Fatalf("first post allowed=%t err=%v", allowed, err)
	}
	now = now.Add(20 * time.Second)
	if allowed, err := limiter.Allow(ctx, key, 1, window); err != nil || allowed {
		t.Fatalf("flooded post allowed=%t err=%v", allowed, err)
	}
	// Denials must not push the window forward.
	now = now.Add(10 * time.Second)
	if allowed, err := limiter.Allow(ctx, key, 1, window); err != nil || !allowed {
		t.Fatalf("post after window allowed=%t err=%v", allowed, err)
	}
}

func TestAllowKeysAreIndependent(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	limiter := newTestLimiter(&now)
	ctx := context.Background()

	if allowed, err := limiter.Allow(ctx, "search:ip:192.0.2.1", 1, time.Minute); err != nil || !allowed {
		t.Fatalf("first key allowed=%t err=%v", allowed, err)
	}
	if allowed, err := limiter.Allow(ctx, "search:ip:192.0.2.1", 1, time.Minute); err != nil || allowed {
		t.Fatalf("first key repeat allowed=%t err=%v", allowed, err)
	}
	if allowed, err := limiter.Allow(ctx, "search:ip:192.0.2.2", 1, time.Minute); err != nil || !allowed {
		t.Fatalf("second key allowed=%t err=%v", allowed, err)
	}
}

func TestAllowHonorsSettingChanges(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	limiter := newTestLimiter(&now)
	ctx := context.Background()
	const key = "report:user:1"

	for i := 0; i < 2; i++ {
		if allowed, err := limiter.Allow(ctx, key, 2, time.Hour); err != nil || !allowed {
			t.Fatalf("initial attempt %d allowed=%t err=%v", i+1, allowed, err)
		}
	}
	if allowed, err := limiter.Allow(ctx, key, 2, time.Hour); err != nil || allowed {
		t.Fatalf("over initial limit allowed=%t err=%v", allowed, err)
	}
	if allowed, err := limiter.Allow(ctx, key, 4, time.Hour); err != nil || !allowed {
		t.Fatalf("raising limit did not allow attempt: allowed=%t err=%v", allowed, err)
	}
	if allowed, err := limiter.Allow(ctx, key, 4, time.Hour); err != nil || !allowed {
		t.Fatalf("raising limit did not allow final attempt: allowed=%t err=%v", allowed, err)
	}
	if allowed, err := limiter.Allow(ctx, key, 4, time.Hour); err != nil || allowed {
		t.Fatalf("raised limit was not enforced: allowed=%t err=%v", allowed, err)
	}

	// Shortening the window lets an aged key start a fresh window early.
	now = now.Add(2 * time.Minute)
	if allowed, err := limiter.Allow(ctx, key, 4, time.Minute); err != nil || !allowed {
		t.Fatalf("shortened window did not reset: allowed=%t err=%v", allowed, err)
	}
}

func TestAllowRejectsInvalidLimits(t *testing.T) {
	limiter := New()
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		limit  int
		window time.Duration
	}{
		{"zero limit", 0, time.Minute},
		{"negative limit", -1, time.Minute},
		{"zero window", 1, 0},
		{"negative window", 1, -time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allowed, err := limiter.Allow(ctx, "key", tc.limit, tc.window)
			if err != nil || allowed {
				t.Fatalf("Allow() = %t, %v; want false, nil", allowed, err)
			}
		})
	}
}

func TestAllowHonorsCanceledContextWithoutConsumingQuota(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	limiter := newTestLimiter(&now)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	allowed, err := limiter.Allow(ctx, "login:ip:192.0.2.1", 1, time.Minute)
	if allowed || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Allow() = %t, %v; want false, context.Canceled", allowed, err)
	}
	if allowed, err := limiter.Allow(context.Background(), "login:ip:192.0.2.1", 1, time.Minute); err != nil || !allowed {
		t.Fatalf("quota was consumed by canceled call: allowed=%t err=%v", allowed, err)
	}
}

func TestAllowPrunesExpiredEntries(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	limiter := newTestLimiter(&now)
	ctx := context.Background()

	if allowed, err := limiter.Allow(ctx, "old", 1, time.Minute); err != nil || !allowed {
		t.Fatalf("old key allowed=%t err=%v", allowed, err)
	}
	now = now.Add(2 * time.Minute)
	if allowed, err := limiter.Allow(ctx, "new", 1, time.Minute); err != nil || !allowed {
		t.Fatalf("new key allowed=%t err=%v", allowed, err)
	}
	if _, ok := limiter.entries["old"]; ok {
		t.Fatal("expired entry was not pruned")
	}
	if _, ok := limiter.entries["new"]; !ok {
		t.Fatal("active entry was pruned")
	}
}

func TestConcurrentAllowEnforcesExactLimit(t *testing.T) {
	now := time.Date(2026, 12, 22, 6, 0, 0, 0, time.UTC)
	limiter := newTestLimiter(&now)
	const (
		key      = "upload:user:1"
		limit    = 25
		attempts = 200
	)

	var (
		wg      sync.WaitGroup
		allowed atomic.Int64
	)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := limiter.Allow(context.Background(), key, limit, time.Hour)
			if err != nil {
				t.Errorf("Allow() error: %v", err)
				return
			}
			if ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if got := allowed.Load(); got != limit {
		t.Fatalf("allowed = %d, want %d", got, limit)
	}
}
