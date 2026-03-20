package ratelimit

import (
	"context"
	"sync"
	"time"
)

// FixedWindow implements a fixed-window rate limiter.
//
// Each window starts at a time aligned to the window duration. For example,
// a 1-minute window starting at 12:00:00 covers [12:00:00, 12:01:00). A
// counter is incremented for each request; once it reaches the limit, further
// requests are denied until the next window starts.
//
// Pros: simple, low memory, predictable resets.
// Cons: boundary burst problem — up to 2x the limit around window edges.
// Use SlidingWindow for smoother limiting at a slight memory cost.
//
// Memory: O(active keys). Expired windows are cleaned up periodically.
type FixedWindow struct {
	limit    int
	window   time.Duration
	mu       sync.Mutex
	counters map[string]*fixedCounter
	cleaner  *cleaner
	nowFunc  func() time.Time
}

type fixedCounter struct {
	count    int
	windowID int64 // window number (unix nanos / window duration)
}

// FixedWindowOption configures a FixedWindow.
type FixedWindowOption func(*FixedWindow)

// WithFixedWindowClock sets a custom clock (for testing).
func WithFixedWindowClock(fn func() time.Time) FixedWindowOption {
	return func(fw *FixedWindow) { fw.nowFunc = fn }
}

// NewFixedWindow creates a fixed-window rate limiter.
//
// Parameters:
//   - limit: maximum requests allowed per window
//   - window: the duration of each window (e.g. time.Minute)
//
// Example: NewFixedWindow(100, time.Minute) allows 100 requests per minute.
func NewFixedWindow(limit int, window time.Duration, opts ...FixedWindowOption) *FixedWindow {
	if limit <= 0 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}

	fw := &FixedWindow{
		limit:    limit,
		window:   window,
		counters: make(map[string]*fixedCounter),
		cleaner:  newCleaner(),
		nowFunc:  time.Now,
	}
	for _, opt := range opts {
		opt(fw)
	}

	fw.cleaner.start(5*time.Minute, fw.cleanup)
	return fw
}

func (fw *FixedWindow) windowID(t time.Time) int64 {
	return t.UnixNano() / int64(fw.window)
}

func (fw *FixedWindow) windowStart(wid int64) time.Time {
	return time.Unix(0, wid*int64(fw.window))
}

// Allow checks and increments the counter for the given key.
func (fw *FixedWindow) Allow(_ context.Context, key string) Result {
	fw.mu.Lock()
	defer fw.mu.Unlock()

	now := fw.nowFunc()
	wid := fw.windowID(now)
	windowEnd := fw.windowStart(wid + 1)

	c, ok := fw.counters[key]
	if !ok || c.windowID != wid {
		// New window or first request
		c = &fixedCounter{count: 0, windowID: wid}
		fw.counters[key] = c
	}

	if c.count >= fw.limit {
		retryAfter := windowEnd.Sub(now)
		if retryAfter < 0 {
			retryAfter = 0
		}
		return Result{
			Allowed:    false,
			Remaining:  0,
			Limit:      fw.limit,
			RetryAfter: retryAfter,
			ResetAt:    windowEnd,
		}
	}

	c.count++
	return Result{
		Allowed:   true,
		Remaining: fw.limit - c.count,
		Limit:     fw.limit,
		ResetAt:   windowEnd,
	}
}

// Name returns "fixed_window".
func (fw *FixedWindow) Name() string { return "fixed_window" }

// Stop terminates the background cleanup goroutine.
func (fw *FixedWindow) Stop() { fw.cleaner.Stop() }

// cleanup removes entries from previous windows.
func (fw *FixedWindow) cleanup() {
	fw.mu.Lock()
	defer fw.mu.Unlock()

	currentWID := fw.windowID(fw.nowFunc())
	for key, c := range fw.counters {
		if c.windowID < currentWID-1 {
			delete(fw.counters, key)
		}
	}
}

// Len returns the number of tracked keys (for testing/metrics).
func (fw *FixedWindow) Len() int {
	fw.mu.Lock()
	defer fw.mu.Unlock()
	return len(fw.counters)
}
