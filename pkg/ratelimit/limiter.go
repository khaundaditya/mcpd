package ratelimit

import (
	"context"
	"math"
	"sync"
	"time"
)

// Limiter defines the interface for all rate limiting strategies.
//
// Implementations must be safe for concurrent use from multiple goroutines.
type Limiter interface {
	// Allow checks whether a request identified by key is allowed.
	// Returns a Result indicating whether the request should proceed.
	Allow(ctx context.Context, key string) Result

	// Name returns the limiter's name (for logging/metrics).
	Name() string
}

// Result contains the outcome of a rate limit check.
type Result struct {
	// Allowed is true if the request may proceed.
	Allowed bool

	// Remaining is the approximate number of remaining requests in the current window/bucket.
	Remaining int

	// Limit is the maximum requests allowed in the window/refill period.
	Limit int

	// RetryAfter is the recommended duration to wait before retrying.
	// Only meaningful when Allowed is false.
	RetryAfter time.Duration

	// ResetAt is the time when the rate limit resets (for fixed/sliding windows)
	// or the next token is available (for token bucket).
	ResetAt time.Time
}

// Scope determines how rate limit keys are derived from requests.
type Scope string

const (
	// ScopeGlobal applies a single rate limit across all requests.
	ScopeGlobal Scope = "global"

	// ScopeUser applies per-user rate limits keyed by auth identity subject.
	ScopeUser Scope = "user"

	// ScopeTenant applies per-tenant rate limits keyed by identity "tenant" claim.
	ScopeTenant Scope = "tenant"

	// ScopeTool applies per-tool rate limits keyed by the MCP tool name.
	ScopeTool Scope = "tool"

	// ScopeIP applies per-IP rate limits keyed by client IP address.
	ScopeIP Scope = "ip"
)

// MultiLimiter evaluates multiple limiters in sequence.
// All limiters must allow the request; the first denial is returned.
// This enables composing global + per-user + per-tool limits together.
type MultiLimiter struct {
	limiters []Limiter
}

// NewMultiLimiter creates a composite limiter.
func NewMultiLimiter(limiters ...Limiter) *MultiLimiter {
	return &MultiLimiter{limiters: limiters}
}

// Allow checks all limiters in order. Returns the first denial, or the most
// restrictive allow result (lowest Remaining).
func (m *MultiLimiter) Allow(ctx context.Context, key string) Result {
	var best Result
	best.Allowed = true
	best.Remaining = math.MaxInt

	for _, l := range m.limiters {
		r := l.Allow(ctx, key)
		if !r.Allowed {
			return r // fail fast on first denial
		}
		if r.Remaining < best.Remaining {
			best = r
		}
	}
	return best
}

// Name returns "multi".
func (m *MultiLimiter) Name() string { return "multi" }

// ── Key extractor ──────────────────────────────────────────────────────────

// KeyFunc extracts a rate limit key from context.
// Returns the key string. If the key cannot be determined, it should return
// a fallback (e.g. "unknown") so the request is still rate-limited.
type KeyFunc func(ctx context.Context) string

// ── Cleaner ────────────────────────────────────────────────────────────────

// cleaner is a background goroutine that periodically purges expired entries
// from sharded maps to prevent unbounded memory growth.
type cleaner struct {
	stop chan struct{}
	once sync.Once
}

func newCleaner() *cleaner {
	return &cleaner{stop: make(chan struct{})}
}

func (c *cleaner) start(interval time.Duration, fn func()) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				fn()
			case <-c.stop:
				return
			}
		}
	}()
}

// Stop terminates the cleaner goroutine.
func (c *cleaner) Stop() {
	c.once.Do(func() { close(c.stop) })
}
