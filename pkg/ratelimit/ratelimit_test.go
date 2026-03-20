package ratelimit

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Token Bucket tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestTokenBucket_BasicAllow(t *testing.T) {
	tb := NewTokenBucket(10, time.Second, 10)
	defer tb.Stop()

	r := tb.Allow(context.Background(), "key1")
	if !r.Allowed {
		t.Fatal("first request should be allowed")
	}
	if r.Remaining != 9 {
		t.Errorf("remaining = %d, want 9", r.Remaining)
	}
	if r.Limit != 10 {
		t.Errorf("limit = %d, want 10", r.Limit)
	}
}

func TestTokenBucket_ExhaustAndRefill(t *testing.T) {
	now := time.Now()
	clock := &mockClock{t: now}

	// 5 requests per second, burst 5
	tb := NewTokenBucket(5, time.Second, 5, WithTokenBucketClock(clock.Now))
	defer tb.Stop()

	// Exhaust all tokens
	for i := 0; i < 5; i++ {
		r := tb.Allow(context.Background(), "key1")
		if !r.Allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}

	// Next request should be denied
	r := tb.Allow(context.Background(), "key1")
	if r.Allowed {
		t.Fatal("6th request should be denied")
	}
	if r.RetryAfter <= 0 {
		t.Error("RetryAfter should be positive when denied")
	}

	// Advance time by 1 second — should refill 5 tokens
	clock.advance(time.Second)

	r = tb.Allow(context.Background(), "key1")
	if !r.Allowed {
		t.Fatal("request after refill should be allowed")
	}
}

func TestTokenBucket_BurstCapacity(t *testing.T) {
	now := time.Now()
	clock := &mockClock{t: now}

	// 10 req/min but burst of 3
	tb := NewTokenBucket(10, time.Minute, 3, WithTokenBucketClock(clock.Now))
	defer tb.Stop()

	// Should allow exactly 3 requests (burst capacity)
	for i := 0; i < 3; i++ {
		r := tb.Allow(context.Background(), "key1")
		if !r.Allowed {
			t.Fatalf("request %d should be allowed (within burst)", i)
		}
	}

	// 4th should be denied
	r := tb.Allow(context.Background(), "key1")
	if r.Allowed {
		t.Fatal("request beyond burst should be denied")
	}
}

func TestTokenBucket_IndependentKeys(t *testing.T) {
	tb := NewTokenBucket(2, time.Second, 2)
	defer tb.Stop()

	// Exhaust key1
	tb.Allow(context.Background(), "key1")
	tb.Allow(context.Background(), "key1")
	r1 := tb.Allow(context.Background(), "key1")
	if r1.Allowed {
		t.Fatal("key1 should be exhausted")
	}

	// key2 should still be allowed
	r2 := tb.Allow(context.Background(), "key2")
	if !r2.Allowed {
		t.Fatal("key2 should be allowed (independent)")
	}
}

func TestTokenBucket_Name(t *testing.T) {
	tb := NewTokenBucket(10, time.Second, 10)
	defer tb.Stop()
	if tb.Name() != "token_bucket" {
		t.Errorf("Name() = %q, want token_bucket", tb.Name())
	}
}

func TestTokenBucket_Cleanup(t *testing.T) {
	now := time.Now()
	clock := &mockClock{t: now}

	tb := NewTokenBucket(10, time.Second, 10, WithTokenBucketClock(clock.Now))
	defer tb.Stop()

	// Create some buckets
	tb.Allow(context.Background(), "key1")
	tb.Allow(context.Background(), "key2")
	if tb.Len() != 2 {
		t.Fatalf("expected 2 buckets, got %d", tb.Len())
	}

	// Advance past cleanup threshold (2x interval)
	clock.advance(3 * time.Second)

	tb.cleanup()
	if tb.Len() != 0 {
		t.Errorf("expected 0 buckets after cleanup, got %d", tb.Len())
	}
}

func TestTokenBucket_Concurrent(t *testing.T) {
	// Use a frozen clock so no tokens refill during the test.
	clock := &mockClock{t: time.Now()}
	tb := NewTokenBucket(1000, time.Second, 1000, WithTokenBucketClock(clock.Now))
	defer tb.Stop()

	var wg sync.WaitGroup
	var allowed atomic.Int64
	var denied atomic.Int64

	for i := 0; i < 2000; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := tb.Allow(context.Background(), "concurrent")
			if r.Allowed {
				allowed.Add(1)
			} else {
				denied.Add(1)
			}
		}()
	}
	wg.Wait()

	if allowed.Load() != 1000 {
		t.Errorf("allowed = %d, want 1000", allowed.Load())
	}
	if denied.Load() != 1000 {
		t.Errorf("denied = %d, want 1000", denied.Load())
	}
}

func TestTokenBucket_InvalidParams(t *testing.T) {
	// Should not panic on zero/negative params
	tb := NewTokenBucket(0, 0, 0)
	defer tb.Stop()

	r := tb.Allow(context.Background(), "key")
	if !r.Allowed {
		t.Error("default params should allow at least 1")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Fixed Window tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestFixedWindow_BasicAllow(t *testing.T) {
	fw := NewFixedWindow(5, time.Minute)
	defer fw.Stop()

	for i := 0; i < 5; i++ {
		r := fw.Allow(context.Background(), "key1")
		if !r.Allowed {
			t.Fatalf("request %d should be allowed", i)
		}
		if r.Remaining != 5-i-1 {
			t.Errorf("request %d: remaining = %d, want %d", i, r.Remaining, 5-i-1)
		}
	}

	// 6th should be denied
	r := fw.Allow(context.Background(), "key1")
	if r.Allowed {
		t.Fatal("6th request should be denied")
	}
	if r.RetryAfter <= 0 {
		t.Error("RetryAfter should be positive when denied")
	}
}

func TestFixedWindow_WindowReset(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{t: now}

	fw := NewFixedWindow(3, time.Minute, WithFixedWindowClock(clock.Now))
	defer fw.Stop()

	// Exhaust the window
	for i := 0; i < 3; i++ {
		fw.Allow(context.Background(), "key1")
	}
	r := fw.Allow(context.Background(), "key1")
	if r.Allowed {
		t.Fatal("should be denied after exhausting window")
	}

	// Advance to next window
	clock.advance(time.Minute)

	r = fw.Allow(context.Background(), "key1")
	if !r.Allowed {
		t.Fatal("should be allowed in new window")
	}
	if r.Remaining != 2 {
		t.Errorf("remaining = %d, want 2", r.Remaining)
	}
}

func TestFixedWindow_IndependentKeys(t *testing.T) {
	fw := NewFixedWindow(2, time.Minute)
	defer fw.Stop()

	fw.Allow(context.Background(), "a")
	fw.Allow(context.Background(), "a")
	r := fw.Allow(context.Background(), "a")
	if r.Allowed {
		t.Fatal("key 'a' should be exhausted")
	}

	r = fw.Allow(context.Background(), "b")
	if !r.Allowed {
		t.Fatal("key 'b' should be allowed")
	}
}

func TestFixedWindow_Name(t *testing.T) {
	fw := NewFixedWindow(10, time.Minute)
	defer fw.Stop()
	if fw.Name() != "fixed_window" {
		t.Errorf("Name() = %q", fw.Name())
	}
}

func TestFixedWindow_Cleanup(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{t: now}

	fw := NewFixedWindow(10, time.Minute, WithFixedWindowClock(clock.Now))
	defer fw.Stop()

	fw.Allow(context.Background(), "key1")
	fw.Allow(context.Background(), "key2")

	// Advance past 2 windows
	clock.advance(3 * time.Minute)
	fw.cleanup()

	if fw.Len() != 0 {
		t.Errorf("expected 0 after cleanup, got %d", fw.Len())
	}
}

func TestFixedWindow_Concurrent(t *testing.T) {
	fw := NewFixedWindow(500, time.Minute)
	defer fw.Stop()

	var wg sync.WaitGroup
	var allowed atomic.Int64

	for i := 0; i < 1000; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if fw.Allow(context.Background(), "key").Allowed {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()

	if allowed.Load() != 500 {
		t.Errorf("allowed = %d, want 500", allowed.Load())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Sliding Window tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestSlidingWindow_BasicAllow(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{t: now}

	sw := NewSlidingWindow(10, time.Minute, WithSlidingWindowClock(clock.Now))
	defer sw.Stop()

	for i := 0; i < 10; i++ {
		r := sw.Allow(context.Background(), "key1")
		if !r.Allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}

	r := sw.Allow(context.Background(), "key1")
	if r.Allowed {
		t.Fatal("11th request should be denied")
	}
}

func TestSlidingWindow_WeightedCount(t *testing.T) {
	// Start at a window boundary
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{t: now}

	sw := NewSlidingWindow(10, time.Minute, WithSlidingWindowClock(clock.Now))
	defer sw.Stop()

	// Use 8 requests in the first window
	for i := 0; i < 8; i++ {
		sw.Allow(context.Background(), "key1")
	}

	// Advance 30 seconds into the second window
	clock.advance(time.Minute + 30*time.Second)

	// Weighted count: 8 * (1 - 30/60) + 0 = 8 * 0.5 = 4
	// So we should have ~6 more requests available
	var allowed int
	for i := 0; i < 7; i++ {
		r := sw.Allow(context.Background(), "key1")
		if r.Allowed {
			allowed++
		}
	}

	// Should allow approximately 6 requests (limit 10 - weighted 4 = 6)
	if allowed < 5 || allowed > 7 {
		t.Errorf("allowed %d requests, expected ~6 (weighted sliding window)", allowed)
	}
}

func TestSlidingWindow_WindowAdvance(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{t: now}

	sw := NewSlidingWindow(5, time.Minute, WithSlidingWindowClock(clock.Now))
	defer sw.Stop()

	// Exhaust the window
	for i := 0; i < 5; i++ {
		sw.Allow(context.Background(), "key1")
	}

	// Skip ahead 2 full windows — previous count should be 0
	clock.advance(2*time.Minute + 1*time.Second)

	r := sw.Allow(context.Background(), "key1")
	if !r.Allowed {
		t.Fatal("should be allowed after 2 full windows")
	}
	if r.Remaining < 3 {
		t.Errorf("remaining = %d, expected >= 3", r.Remaining)
	}
}

func TestSlidingWindow_Name(t *testing.T) {
	sw := NewSlidingWindow(10, time.Minute)
	defer sw.Stop()
	if sw.Name() != "sliding_window" {
		t.Errorf("Name() = %q", sw.Name())
	}
}

func TestSlidingWindow_Cleanup(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := &mockClock{t: now}

	sw := NewSlidingWindow(10, time.Minute, WithSlidingWindowClock(clock.Now))
	defer sw.Stop()

	sw.Allow(context.Background(), "key1")
	clock.advance(5 * time.Minute)
	sw.cleanup()

	if sw.Len() != 0 {
		t.Errorf("expected 0 after cleanup, got %d", sw.Len())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// MultiLimiter tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestMultiLimiter_AllAllow(t *testing.T) {
	l1 := NewFixedWindow(10, time.Minute)
	l2 := NewFixedWindow(20, time.Minute)
	defer l1.Stop()
	defer l2.Stop()

	ml := NewMultiLimiter(l1, l2)
	r := ml.Allow(context.Background(), "key1")
	if !r.Allowed {
		t.Fatal("should be allowed")
	}
}

func TestMultiLimiter_FirstDenyWins(t *testing.T) {
	l1 := NewFixedWindow(1, time.Minute) // exhausts after 1
	l2 := NewFixedWindow(100, time.Minute)
	defer l1.Stop()
	defer l2.Stop()

	ml := NewMultiLimiter(l1, l2)

	// First request OK
	ml.Allow(context.Background(), "key")

	// Second request denied by l1
	r := ml.Allow(context.Background(), "key")
	if r.Allowed {
		t.Fatal("should be denied by first limiter")
	}
}

func TestMultiLimiter_ReturnsLowestRemaining(t *testing.T) {
	l1 := NewFixedWindow(10, time.Minute) // 9 remaining after 1
	l2 := NewFixedWindow(3, time.Minute)  // 2 remaining after 1
	defer l1.Stop()
	defer l2.Stop()

	ml := NewMultiLimiter(l1, l2)
	r := ml.Allow(context.Background(), "key")
	if !r.Allowed {
		t.Fatal("should be allowed")
	}
	// Should return the lower remaining
	if r.Remaining != 2 {
		t.Errorf("remaining = %d, want 2 (from l2)", r.Remaining)
	}
}

func TestMultiLimiter_Name(t *testing.T) {
	ml := NewMultiLimiter()
	if ml.Name() != "multi" {
		t.Errorf("Name() = %q", ml.Name())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// ScopedLimiter tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestScopedLimiter_GlobalScope(t *testing.T) {
	fw := NewFixedWindow(5, time.Minute)
	defer fw.Stop()

	sl := NewScopedLimiter(fw, ScopeGlobal)

	// All requests share the same global key
	for i := 0; i < 5; i++ {
		r := sl.Allow(context.Background(), "ignored")
		if !r.Allowed {
			t.Fatalf("request %d should be allowed", i)
		}
	}

	r := sl.Allow(context.Background(), "also-ignored")
	if r.Allowed {
		t.Fatal("should be denied (global limit exceeded)")
	}
}

func TestScopedLimiter_UserScope(t *testing.T) {
	fw := NewFixedWindow(3, time.Minute)
	defer fw.Stop()

	sl := NewScopedLimiter(fw, ScopeUser)

	// User "alice" exhausts her limit
	aliceCtx := auth.WithIdentity(context.Background(), &auth.Identity{Subject: "alice"})
	for i := 0; i < 3; i++ {
		sl.Allow(aliceCtx, "")
	}
	r := sl.Allow(aliceCtx, "")
	if r.Allowed {
		t.Fatal("alice should be denied")
	}

	// User "bob" should still be allowed
	bobCtx := auth.WithIdentity(context.Background(), &auth.Identity{Subject: "bob"})
	r = sl.Allow(bobCtx, "")
	if !r.Allowed {
		t.Fatal("bob should still be allowed")
	}
}

func TestScopedLimiter_TenantScope(t *testing.T) {
	fw := NewFixedWindow(3, time.Minute)
	defer fw.Stop()

	sl := NewScopedLimiter(fw, ScopeTenant)

	tenantCtx := auth.WithIdentity(context.Background(), &auth.Identity{
		Subject: "user1",
		Claims:  map[string]any{"tenant": "acme"},
	})

	for i := 0; i < 3; i++ {
		sl.Allow(tenantCtx, "")
	}

	r := sl.Allow(tenantCtx, "")
	if r.Allowed {
		t.Fatal("acme tenant should be denied")
	}

	// Different tenant still OK
	otherCtx := auth.WithIdentity(context.Background(), &auth.Identity{
		Subject: "user2",
		Claims:  map[string]any{"tenant": "other"},
	})
	r = sl.Allow(otherCtx, "")
	if !r.Allowed {
		t.Fatal("other tenant should be allowed")
	}
}

func TestScopedLimiter_ToolScope(t *testing.T) {
	fw := NewFixedWindow(2, time.Minute)
	defer fw.Stop()

	sl := NewScopedLimiter(fw, ScopeTool)

	echoCtx := WithToolName(context.Background(), "echo")
	sl.Allow(echoCtx, "")
	sl.Allow(echoCtx, "")

	r := sl.Allow(echoCtx, "")
	if r.Allowed {
		t.Fatal("echo tool should be denied")
	}

	// Different tool still OK
	pingCtx := WithToolName(context.Background(), "ping")
	r = sl.Allow(pingCtx, "")
	if !r.Allowed {
		t.Fatal("ping tool should be allowed")
	}
}

func TestScopedLimiter_IPScope(t *testing.T) {
	fw := NewFixedWindow(2, time.Minute)
	defer fw.Stop()

	sl := NewScopedLimiter(fw, ScopeIP)

	ipCtx := WithClientIP(context.Background(), "192.168.1.100")
	sl.Allow(ipCtx, "")
	sl.Allow(ipCtx, "")

	r := sl.Allow(ipCtx, "")
	if r.Allowed {
		t.Fatal("IP should be denied")
	}

	// Different IP still OK
	other := WithClientIP(context.Background(), "10.0.0.1")
	r = sl.Allow(other, "")
	if !r.Allowed {
		t.Fatal("other IP should be allowed")
	}
}

func TestScopedLimiter_AnonymousUser(t *testing.T) {
	fw := NewFixedWindow(5, time.Minute)
	defer fw.Stop()

	sl := NewScopedLimiter(fw, ScopeUser)

	// No identity → falls back to _anonymous_
	r := sl.Allow(context.Background(), "")
	if !r.Allowed {
		t.Fatal("anonymous should be allowed")
	}
}

func TestScopedLimiter_Name(t *testing.T) {
	fw := NewFixedWindow(10, time.Minute)
	defer fw.Stop()

	sl := NewScopedLimiter(fw, ScopeUser)
	if sl.Name() != "scoped:user:fixed_window" {
		t.Errorf("Name() = %q", sl.Name())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Middleware tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestMiddleware_Allowed(t *testing.T) {
	fw := NewFixedWindow(100, time.Minute)
	defer fw.Stop()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	mw := Middleware(fw)(handler)

	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "192.168.1.1:12345"
	rec := httptest.NewRecorder()

	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}

	// Check rate limit headers
	if rec.Header().Get("X-RateLimit-Limit") == "" {
		t.Error("missing X-RateLimit-Limit header")
	}
	if rec.Header().Get("X-RateLimit-Remaining") == "" {
		t.Error("missing X-RateLimit-Remaining header")
	}
	if rec.Header().Get("X-RateLimit-Reset") == "" {
		t.Error("missing X-RateLimit-Reset header")
	}
}

func TestMiddleware_RateLimited(t *testing.T) {
	fw := NewFixedWindow(1, time.Minute)
	defer fw.Stop()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mw := Middleware(fw)(handler)

	// First request OK
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("first request: status = %d, want 200", rec.Code)
	}

	// Second request rate limited
	req = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	rec = httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second request: status = %d, want 429", rec.Code)
	}

	// Check Retry-After header
	if rec.Header().Get("Retry-After") == "" {
		t.Error("missing Retry-After header on 429")
	}

	// Check JSON-RPC error body
	var body map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode body: %v", err)
	}
	errObj, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatal("missing error in response")
	}
	if errObj["code"].(float64) != -32029 {
		t.Errorf("error code = %v, want -32029", errObj["code"])
	}
}

func TestMiddleware_SkipPaths(t *testing.T) {
	fw := NewFixedWindow(1, time.Minute)
	defer fw.Stop()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	mw := Middleware(fw, SkipPaths("/healthz", "/metrics"))(handler)

	// Use up the limit
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	// Health check should bypass rate limiting
	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	rec = httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("healthz status = %d, want 200 (should skip rate limiting)", rec.Code)
	}
}

func TestMiddleware_IPExtraction(t *testing.T) {
	fw := NewFixedWindow(100, time.Minute)
	defer fw.Stop()

	var capturedIP string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedIP = ClientIPFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	})

	mw := Middleware(fw, WithIPExtraction())(handler)

	// Test X-Forwarded-For
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "203.0.113.50, 70.41.3.18")
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if capturedIP != "203.0.113.50" {
		t.Errorf("IP = %q, want 203.0.113.50", capturedIP)
	}

	// Test X-Real-IP
	capturedIP = ""
	req = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "10.0.0.1:1234"
	req.Header.Set("X-Real-IP", "198.51.100.78")
	rec = httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if capturedIP != "198.51.100.78" {
		t.Errorf("IP = %q, want 198.51.100.78", capturedIP)
	}

	// Test RemoteAddr fallback
	capturedIP = ""
	req = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "192.168.1.100:54321"
	rec = httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if capturedIP != "192.168.1.100" {
		t.Errorf("IP = %q, want 192.168.1.100", capturedIP)
	}
}

func TestMiddleware_CustomOnLimited(t *testing.T) {
	fw := NewFixedWindow(1, time.Minute)
	defer fw.Stop()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	customCalled := false
	mw := Middleware(fw, OnLimited(func(w http.ResponseWriter, r *http.Request, result Result) {
		customCalled = true
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("custom limit"))
	}))(handler)

	// First request OK
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	rec := httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	// Second request triggers custom handler
	req = httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.RemoteAddr = "1.2.3.4:1234"
	rec = httptest.NewRecorder()
	mw.ServeHTTP(rec, req)

	if !customCalled {
		t.Error("custom OnLimited handler was not called")
	}
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	body, _ := io.ReadAll(rec.Body)
	if string(body) != "custom limit" {
		t.Errorf("body = %q, want 'custom limit'", string(body))
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Context helpers tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestContextHelpers(t *testing.T) {
	ctx := context.Background()

	// Tool name
	ctx = WithToolName(ctx, "my-tool")
	if ToolNameFromContext(ctx) != "my-tool" {
		t.Errorf("tool name = %q", ToolNameFromContext(ctx))
	}

	// Client IP
	ctx = WithClientIP(ctx, "10.0.0.1")
	if ClientIPFromContext(ctx) != "10.0.0.1" {
		t.Errorf("client IP = %q", ClientIPFromContext(ctx))
	}

	// Empty context returns empty
	if ToolNameFromContext(context.Background()) != "" {
		t.Error("expected empty tool name from empty context")
	}
	if ClientIPFromContext(context.Background()) != "" {
		t.Error("expected empty client IP from empty context")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// IP extraction tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestExtractClientIP(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		xff        string
		xri        string
		want       string
	}{
		{"RemoteAddr only", "192.168.1.1:12345", "", "", "192.168.1.1"},
		{"XFF single", "10.0.0.1:1", "203.0.113.50", "", "203.0.113.50"},
		{"XFF multi", "10.0.0.1:1", "203.0.113.50, 70.41.3.18", "", "203.0.113.50"},
		{"XRI", "10.0.0.1:1", "", "198.51.100.78", "198.51.100.78"},
		{"XFF takes precedence over XRI", "10.0.0.1:1", "203.0.113.50", "198.51.100.78", "203.0.113.50"},
		{"No port", "10.0.0.1", "", "", "10.0.0.1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			req.RemoteAddr = tt.remoteAddr
			if tt.xff != "" {
				req.Header.Set("X-Forwarded-For", tt.xff)
			}
			if tt.xri != "" {
				req.Header.Set("X-Real-IP", tt.xri)
			}

			got := extractClientIP(req)
			if got != tt.want {
				t.Errorf("extractClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// splitCSV tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestSplitCSV(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{"a, b, c", []string{"a", "b", "c"}},
		{"single", []string{"single"}},
		{"", nil},
		{" spaced , values ", []string{"spaced", "values"}},
	}
	for _, tt := range tests {
		got := splitCSV(tt.input)
		if len(got) != len(tt.want) {
			t.Errorf("splitCSV(%q) = %v, want %v", tt.input, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("splitCSV(%q)[%d] = %q, want %q", tt.input, i, got[i], tt.want[i])
			}
		}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Integration: composition of scoped limiters
// ═══════════════════════════════════════════════════════════════════════════════

func TestIntegration_MultiScope(t *testing.T) {
	// Global: 100 req/min, Per-user: 10 req/min
	globalLimiter := NewFixedWindow(100, time.Minute)
	userLimiter := NewFixedWindow(10, time.Minute)
	defer globalLimiter.Stop()
	defer userLimiter.Stop()

	globalScoped := NewScopedLimiter(globalLimiter, ScopeGlobal)
	userScoped := NewScopedLimiter(userLimiter, ScopeUser)

	multi := NewMultiLimiter(globalScoped, userScoped)

	aliceCtx := auth.WithIdentity(context.Background(), &auth.Identity{Subject: "alice"})

	// Alice makes 10 requests — all should succeed
	for i := 0; i < 10; i++ {
		r := multi.Allow(aliceCtx, "")
		if !r.Allowed {
			t.Fatalf("alice request %d should be allowed", i)
		}
	}

	// Alice's 11th request should be denied (per-user limit)
	r := multi.Allow(aliceCtx, "")
	if r.Allowed {
		t.Fatal("alice should be denied by per-user limit")
	}

	// Bob should still be allowed (different user key)
	bobCtx := auth.WithIdentity(context.Background(), &auth.Identity{Subject: "bob"})
	r = multi.Allow(bobCtx, "")
	if !r.Allowed {
		t.Fatal("bob should still be allowed")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Mock clock
// ═══════════════════════════════════════════════════════════════════════════════

type mockClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *mockClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *mockClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}
