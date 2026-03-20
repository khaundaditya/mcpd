package ratelimit

import (
	"context"
	"sync"
	"time"
)

// SlidingWindow implements a sliding-window rate limiter using a weighted
// counter approximation.
//
// This approach keeps counters for the current and previous fixed windows,
// then calculates a weighted count:
//
//	weighted = prev_count * (1 - elapsed/window) + curr_count
//
// This smooths the boundary burst problem of fixed windows while using
// constant memory per key (only two counters instead of a request log).
//
// The algorithm is described in:
// https://blog.cloudflare.com/counting-things-a-lot-of-different-things/
//
// Memory: O(active keys). Expired windows are cleaned up periodically.
type SlidingWindow struct {
	limit   int
	window  time.Duration
	mu      sync.Mutex
	windows map[string]*slidingEntry
	cleaner *cleaner
	nowFunc func() time.Time
}

type slidingEntry struct {
	prevCount int   // count in the previous window
	currCount int   // count in the current window
	windowID  int64 // current window number
}

// SlidingWindowOption configures a SlidingWindow.
type SlidingWindowOption func(*SlidingWindow)

// WithSlidingWindowClock sets a custom clock (for testing).
func WithSlidingWindowClock(fn func() time.Time) SlidingWindowOption {
	return func(sw *SlidingWindow) { sw.nowFunc = fn }
}

// NewSlidingWindow creates a sliding-window rate limiter.
//
// Parameters:
//   - limit: maximum requests allowed per window
//   - window: the duration of the sliding window (e.g. time.Minute)
//
// Example: NewSlidingWindow(100, time.Minute) allows ~100 requests per minute.
func NewSlidingWindow(limit int, window time.Duration, opts ...SlidingWindowOption) *SlidingWindow {
	if limit <= 0 {
		limit = 1
	}
	if window <= 0 {
		window = time.Minute
	}

	sw := &SlidingWindow{
		limit:   limit,
		window:  window,
		windows: make(map[string]*slidingEntry),
		cleaner: newCleaner(),
		nowFunc: time.Now,
	}
	for _, opt := range opts {
		opt(sw)
	}

	sw.cleaner.start(5*time.Minute, sw.cleanup)
	return sw
}

func (sw *SlidingWindow) windowID(t time.Time) int64 {
	return t.UnixNano() / int64(sw.window)
}

func (sw *SlidingWindow) windowStart(wid int64) time.Time {
	return time.Unix(0, wid*int64(sw.window))
}

// weighted returns the weighted count for a sliding window check.
func (sw *SlidingWindow) weighted(entry *slidingEntry, now time.Time) float64 {
	wid := sw.windowID(now)
	wstart := sw.windowStart(wid)
	elapsed := now.Sub(wstart).Seconds()
	fraction := elapsed / sw.window.Seconds()

	prevWeight := 1.0 - fraction
	return float64(entry.prevCount)*prevWeight + float64(entry.currCount)
}

// Allow checks the sliding-window count for the given key.
func (sw *SlidingWindow) Allow(_ context.Context, key string) Result {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	now := sw.nowFunc()
	wid := sw.windowID(now)
	windowEnd := sw.windowStart(wid + 1)

	entry, ok := sw.windows[key]
	if !ok {
		entry = &slidingEntry{windowID: wid}
		sw.windows[key] = entry
	}

	// Advance window if needed
	if entry.windowID < wid {
		if entry.windowID == wid-1 {
			// Previous window becomes the "prev" counter
			entry.prevCount = entry.currCount
		} else {
			// Gap of more than one window — previous is 0
			entry.prevCount = 0
		}
		entry.currCount = 0
		entry.windowID = wid
	}

	// Calculate weighted count
	w := sw.weighted(entry, now)

	if w >= float64(sw.limit) {
		retryAfter := windowEnd.Sub(now)
		if retryAfter < 0 {
			retryAfter = 0
		}
		remaining := sw.limit - int(w)
		if remaining < 0 {
			remaining = 0
		}
		return Result{
			Allowed:    false,
			Remaining:  remaining,
			Limit:      sw.limit,
			RetryAfter: retryAfter,
			ResetAt:    windowEnd,
		}
	}

	entry.currCount++
	remaining := sw.limit - int(sw.weighted(entry, now))
	if remaining < 0 {
		remaining = 0
	}

	return Result{
		Allowed:   true,
		Remaining: remaining,
		Limit:     sw.limit,
		ResetAt:   windowEnd,
	}
}

// Name returns "sliding_window".
func (sw *SlidingWindow) Name() string { return "sliding_window" }

// Stop terminates the background cleanup goroutine.
func (sw *SlidingWindow) Stop() { sw.cleaner.Stop() }

// cleanup removes entries older than 2 windows ago.
func (sw *SlidingWindow) cleanup() {
	sw.mu.Lock()
	defer sw.mu.Unlock()

	cutoff := sw.windowID(sw.nowFunc()) - 2
	for key, entry := range sw.windows {
		if entry.windowID < cutoff {
			delete(sw.windows, key)
		}
	}
}

// Len returns the number of tracked keys (for testing/metrics).
func (sw *SlidingWindow) Len() int {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	return len(sw.windows)
}
