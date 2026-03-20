package ratelimit

import (
	"context"
	"sync"
	"time"
)

// TokenBucket implements a token-bucket rate limiter.
//
// Each key gets a bucket that fills at a steady rate (refillRate tokens per
// refillInterval) up to a maximum capacity (burst). A request consumes one
// token; if no tokens are available, the request is denied.
//
// This algorithm provides smooth rate limiting with configurable burst
// capacity, making it ideal for API rate limiting where short bursts are
// acceptable but sustained over-usage is not.
//
// Memory: O(active keys). Expired buckets are cleaned up every cleanInterval.
type TokenBucket struct {
	rate     float64       // tokens per second
	burst    int           // maximum tokens (bucket capacity)
	interval time.Duration // refill calculation interval

	mu      sync.Mutex
	buckets map[string]*bucket
	cleaner *cleaner
	nowFunc func() time.Time // injectable clock for testing
}

type bucket struct {
	tokens   float64
	lastFill time.Time
}

// TokenBucketOption configures a TokenBucket.
type TokenBucketOption func(*TokenBucket)

// WithTokenBucketClock sets a custom clock (for testing).
func WithTokenBucketClock(fn func() time.Time) TokenBucketOption {
	return func(tb *TokenBucket) { tb.nowFunc = fn }
}

// NewTokenBucket creates a token bucket rate limiter.
//
// Parameters:
//   - rate: number of requests allowed per interval (e.g. 100 per minute)
//   - interval: the time window for the rate (e.g. time.Minute)
//   - burst: maximum burst capacity (peak concurrent tokens)
//
// Example: NewTokenBucket(100, time.Minute, 20) allows 100 req/min with bursts up to 20.
func NewTokenBucket(rate int, interval time.Duration, burst int, opts ...TokenBucketOption) *TokenBucket {
	if rate <= 0 {
		rate = 1
	}
	if burst <= 0 {
		burst = rate
	}
	if interval <= 0 {
		interval = time.Minute
	}

	tb := &TokenBucket{
		rate:     float64(rate) / interval.Seconds(),
		burst:    burst,
		interval: interval,
		buckets:  make(map[string]*bucket),
		cleaner:  newCleaner(),
		nowFunc:  time.Now,
	}
	for _, opt := range opts {
		opt(tb)
	}

	// Clean up expired buckets every 5 minutes
	tb.cleaner.start(5*time.Minute, tb.cleanup)
	return tb
}

// Allow consumes one token from the bucket for the given key.
func (tb *TokenBucket) Allow(_ context.Context, key string) Result {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	now := tb.nowFunc()
	b, ok := tb.buckets[key]
	if !ok {
		// New bucket starts full
		b = &bucket{
			tokens:   float64(tb.burst),
			lastFill: now,
		}
		tb.buckets[key] = b
	}

	// Refill tokens based on elapsed time
	elapsed := now.Sub(b.lastFill).Seconds()
	b.tokens += elapsed * tb.rate
	if b.tokens > float64(tb.burst) {
		b.tokens = float64(tb.burst)
	}
	b.lastFill = now

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		remaining := int(b.tokens)
		return Result{
			Allowed:   true,
			Remaining: remaining,
			Limit:     tb.burst,
			ResetAt:   now.Add(time.Duration(float64(time.Second) / tb.rate)),
		}
	}

	// Denied: calculate when the next token will be available
	deficit := 1.0 - b.tokens
	waitSeconds := deficit / tb.rate
	retryAfter := time.Duration(waitSeconds * float64(time.Second))

	return Result{
		Allowed:    false,
		Remaining:  0,
		Limit:      tb.burst,
		RetryAfter: retryAfter,
		ResetAt:    now.Add(retryAfter),
	}
}

// Name returns "token_bucket".
func (tb *TokenBucket) Name() string { return "token_bucket" }

// Stop terminates the background cleanup goroutine.
func (tb *TokenBucket) Stop() { tb.cleaner.Stop() }

// cleanup removes buckets that have been full (idle) for longer than the interval.
func (tb *TokenBucket) cleanup() {
	tb.mu.Lock()
	defer tb.mu.Unlock()

	cutoff := tb.nowFunc().Add(-2 * tb.interval)
	for key, b := range tb.buckets {
		if b.lastFill.Before(cutoff) && b.tokens >= float64(tb.burst)-1 {
			delete(tb.buckets, key)
		}
	}
}

// Len returns the number of tracked buckets (for testing/metrics).
func (tb *TokenBucket) Len() int {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	return len(tb.buckets)
}
