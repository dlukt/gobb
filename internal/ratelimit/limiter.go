// Package ratelimit provides an in-process, per-key fixed-window limiter for
// abuse controls. State is process-local and uses constant memory per active
// key; a shared backend can be substituted behind http.RateLimiter later.
package ratelimit

import (
	"context"
	"sync"
	"time"
)

const defaultCleanupInterval = time.Minute

// Limiter enforces a fixed window per key. The first allowed request opens the
// window; when window elapses the next request starts a fresh window. Denied
// requests do not extend the window or consume quota. Expired entries are
// pruned periodically during Allow calls so idle keys do not accumulate.
//
// A zero-value Limiter is ready for use. Sharing one Limiter across requests
// is safe.
type Limiter struct {
	mu              sync.Mutex
	entries         map[string]entry
	now             func() time.Time
	cleanupInterval time.Duration
	lastCleanup     time.Time
}

type entry struct {
	windowStart time.Time
	window      time.Duration
	count       int
}

// New returns an empty in-process limiter.
func New() *Limiter {
	return &Limiter{
		entries:         make(map[string]entry),
		now:             time.Now,
		cleanupInterval: defaultCleanupInterval,
	}
}

// Allow reports whether key may perform another action: at most limit actions
// are allowed per window. Non-positive limits or windows deny the action.
// Canceled contexts return the context error without consuming quota.
func (l *Limiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return false, err
		}
	}
	if limit <= 0 || window <= 0 {
		return false, nil
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.clock()
	if l.entries == nil {
		l.entries = make(map[string]entry)
	}
	l.pruneExpired(now)

	e, ok := l.entries[key]
	if !ok || now.Before(e.windowStart) || now.Sub(e.windowStart) >= window {
		e = entry{windowStart: now, window: window}
	} else {
		e.window = window
	}
	if e.count >= limit {
		l.entries[key] = e
		return false, nil
	}
	e.count++
	l.entries[key] = e
	return true, nil
}

func (l *Limiter) clock() time.Time {
	if l.now != nil {
		return l.now()
	}
	return time.Now()
}

func (l *Limiter) pruneExpired(now time.Time) {
	interval := l.cleanupInterval
	if interval <= 0 {
		interval = defaultCleanupInterval
	}
	if !l.lastCleanup.IsZero() && now.Sub(l.lastCleanup) < interval {
		return
	}
	l.lastCleanup = now
	for key, e := range l.entries {
		if now.Before(e.windowStart) || now.Sub(e.windowStart) >= e.window {
			delete(l.entries, key)
		}
	}
}
