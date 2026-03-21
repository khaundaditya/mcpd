package ratelimit

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// ─── Token Bucket Benchmarks ────────────────────────────────────────────────

func BenchmarkTokenBucket_Allow(b *testing.B) {
	// Use an advancing clock so that tokens refill continuously.
	var counter atomic.Int64
	start := time.Now()
	tb := NewTokenBucket(1000000000, time.Second, 1000000000,
		WithTokenBucketClock(func() time.Time {
			// Advance 1 microsecond per call
			n := counter.Add(1)
			return start.Add(time.Duration(n) * time.Microsecond)
		}))

	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tb.Allow(ctx, "bench-user")
	}
}

func BenchmarkTokenBucket_Allow_MultiKey(b *testing.B) {
	var counter atomic.Int64
	start := time.Now()
	tb := NewTokenBucket(1000000000, time.Second, 1000000000,
		WithTokenBucketClock(func() time.Time {
			n := counter.Add(1)
			return start.Add(time.Duration(n) * time.Microsecond)
		}))

	ctx := context.Background()
	keys := make([]string, 1000)
	for i := range keys {
		keys[i] = fmt.Sprintf("user-%04d", i)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tb.Allow(ctx, keys[i%len(keys)])
	}
}

func BenchmarkTokenBucket_Allow_Parallel(b *testing.B) {
	var counter atomic.Int64
	start := time.Now()
	tb := NewTokenBucket(1000000000, time.Second, 1000000000,
		WithTokenBucketClock(func() time.Time {
			n := counter.Add(1)
			return start.Add(time.Duration(n) * time.Microsecond)
		}))

	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			tb.Allow(ctx, "bench-user")
		}
	})
}

// ─── Fixed Window Benchmarks ────────────────────────────────────────────────

func BenchmarkFixedWindow_Allow(b *testing.B) {
	var counter atomic.Int64
	start := time.Now()
	fw := NewFixedWindow(1000000000, time.Minute,
		WithFixedWindowClock(func() time.Time {
			n := counter.Add(1)
			return start.Add(time.Duration(n) * time.Microsecond)
		}))

	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		fw.Allow(ctx, "bench-user")
	}
}

// ─── Sliding Window Benchmarks ──────────────────────────────────────────────

func BenchmarkSlidingWindow_Allow(b *testing.B) {
	var counter atomic.Int64
	start := time.Now()
	sw := NewSlidingWindow(1000000000, time.Minute,
		WithSlidingWindowClock(func() time.Time {
			n := counter.Add(1)
			return start.Add(time.Duration(n) * time.Microsecond)
		}))

	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sw.Allow(ctx, "bench-user")
	}
}
