package resilience

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Circuit Breaker
// ═══════════════════════════════════════════════════════════════════════════════

func TestCircuitBreaker_ClosedState(t *testing.T) {
	cb := NewCircuitBreaker(CircuitBreakerConfig{FailureThreshold: 3})

	// Successful calls keep it closed.
	for i := 0; i < 10; i++ {
		err := cb.Execute(func() error { return nil })
		if err != nil {
			t.Fatalf("call %d: unexpected error: %v", i, err)
		}
	}
	if cb.State() != StateClosed {
		t.Errorf("state = %v, want Closed", cb.State())
	}
}

func TestCircuitBreaker_OpensAfterThreshold(t *testing.T) {
	var transitions []string
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 3,
		OpenTimeout:      time.Hour, // won't elapse in test
		OnStateChange: func(from, to CircuitState) {
			transitions = append(transitions, from.String()+"->"+to.String())
		},
	})

	fail := errors.New("fail")
	for i := 0; i < 3; i++ {
		_ = cb.Execute(func() error { return fail })
	}

	if cb.State() != StateOpen {
		t.Errorf("state = %v, want Open", cb.State())
	}

	// Next call should be rejected.
	err := cb.Execute(func() error { return nil })
	if !errors.Is(err, ErrCircuitOpen) {
		t.Errorf("err = %v, want ErrCircuitOpen", err)
	}

	if len(transitions) != 1 || transitions[0] != "closed->open" {
		t.Errorf("transitions = %v", transitions)
	}
}

func TestCircuitBreaker_FailureCountResets(t *testing.T) {
	cb := NewCircuitBreaker(CircuitBreakerConfig{FailureThreshold: 3})

	fail := errors.New("fail")
	// 2 failures, then a success should reset the counter.
	_ = cb.Execute(func() error { return fail })
	_ = cb.Execute(func() error { return fail })
	_ = cb.Execute(func() error { return nil })

	// 2 more failures should not trip.
	_ = cb.Execute(func() error { return fail })
	_ = cb.Execute(func() error { return fail })

	if cb.State() != StateClosed {
		t.Errorf("state = %v, want Closed after counter reset", cb.State())
	}
}

func TestCircuitBreaker_HalfOpenAndRecovery(t *testing.T) {
	now := time.Now()
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 2,
		SuccessThreshold: 2,
		OpenTimeout:      100 * time.Millisecond,
		Now:              func() time.Time { return now },
	})

	fail := errors.New("fail")
	_ = cb.Execute(func() error { return fail })
	_ = cb.Execute(func() error { return fail })

	if cb.State() != StateOpen {
		t.Fatal("expected Open")
	}

	// Advance time past timeout.
	now = now.Add(200 * time.Millisecond)

	// State should report half-open.
	if cb.State() != StateHalfOpen {
		t.Fatalf("state = %v, want HalfOpen", cb.State())
	}

	// First probe succeeds.
	err := cb.Execute(func() error { return nil })
	if err != nil {
		t.Fatalf("probe 1 error: %v", err)
	}

	// Second success should close the circuit.
	err = cb.Execute(func() error { return nil })
	if err != nil {
		t.Fatalf("probe 2 error: %v", err)
	}

	if cb.State() != StateClosed {
		t.Errorf("state = %v, want Closed after recovery", cb.State())
	}
}

func TestCircuitBreaker_HalfOpenFailure(t *testing.T) {
	now := time.Now()
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 2,
		OpenTimeout:      100 * time.Millisecond,
		Now:              func() time.Time { return now },
	})

	fail := errors.New("fail")
	_ = cb.Execute(func() error { return fail })
	_ = cb.Execute(func() error { return fail })

	// Advance past timeout.
	now = now.Add(200 * time.Millisecond)

	// Probe fails → re-open.
	_ = cb.Execute(func() error { return fail })

	if cb.State() != StateOpen {
		t.Errorf("state = %v, want Open after half-open failure", cb.State())
	}
}

func TestCircuitBreaker_IsFailureFilter(t *testing.T) {
	transient := errors.New("transient")
	permanent := errors.New("permanent")

	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 2,
		IsFailure: func(err error) bool {
			return errors.Is(err, transient)
		},
	})

	// Permanent errors should not count.
	_ = cb.Execute(func() error { return permanent })
	_ = cb.Execute(func() error { return permanent })
	_ = cb.Execute(func() error { return permanent })

	if cb.State() != StateClosed {
		t.Errorf("permanent errors should not trip circuit")
	}

	// Transient errors should count.
	_ = cb.Execute(func() error { return transient })
	_ = cb.Execute(func() error { return transient })

	if cb.State() != StateOpen {
		t.Errorf("transient errors should trip circuit")
	}
}

func TestCircuitBreaker_Reset(t *testing.T) {
	cb := NewCircuitBreaker(CircuitBreakerConfig{FailureThreshold: 1})
	_ = cb.Execute(func() error { return errors.New("fail") })

	cb.Reset()
	if cb.State() != StateClosed {
		t.Errorf("state after Reset = %v, want Closed", cb.State())
	}
}

func TestCircuitBreaker_Counts(t *testing.T) {
	cb := NewCircuitBreaker(CircuitBreakerConfig{FailureThreshold: 2})
	_ = cb.Execute(func() error { return errors.New("f") })
	_ = cb.Execute(func() error { return errors.New("f") })

	failures, _, trips := cb.Counts()
	if failures != 2 || trips != 1 {
		t.Errorf("failures=%d, trips=%d", failures, trips)
	}
}

func TestCircuitState_String(t *testing.T) {
	tests := map[CircuitState]string{
		StateClosed:      "closed",
		StateOpen:        "open",
		StateHalfOpen:    "half-open",
		CircuitState(99): "unknown(99)",
	}
	for s, want := range tests {
		if s.String() != want {
			t.Errorf("State(%d).String() = %q, want %q", int(s), s.String(), want)
		}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Retry
// ═══════════════════════════════════════════════════════════════════════════════

func TestRetry_Success(t *testing.T) {
	calls := 0
	err := Retry(context.Background(), RetryConfig{MaxAttempts: 3}, func(_ context.Context) error {
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

func TestRetry_EventualSuccess(t *testing.T) {
	calls := 0
	err := Retry(context.Background(), RetryConfig{
		MaxAttempts:    3,
		InitialBackoff: time.Millisecond,
	}, func(_ context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("transient")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

func TestRetry_AllFail(t *testing.T) {
	calls := 0
	err := Retry(context.Background(), RetryConfig{
		MaxAttempts:    3,
		InitialBackoff: time.Millisecond,
	}, func(_ context.Context) error {
		calls++
		return errors.New("always fail")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

func TestRetry_NonRetryable(t *testing.T) {
	permanent := errors.New("permanent")
	calls := 0
	err := Retry(context.Background(), RetryConfig{
		MaxAttempts:    5,
		InitialBackoff: time.Millisecond,
		IsRetryable:    func(err error) bool { return !errors.Is(err, permanent) },
	}, func(_ context.Context) error {
		calls++
		return permanent
	})
	if !errors.Is(err, permanent) {
		t.Fatalf("err = %v, want permanent", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1 (should not retry)", calls)
	}
}

func TestRetry_ContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	err := Retry(ctx, RetryConfig{
		MaxAttempts:    10,
		InitialBackoff: 50 * time.Millisecond,
	}, func(_ context.Context) error {
		calls++
		if calls == 2 {
			cancel()
		}
		return errors.New("fail")
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestRetry_OnRetryCallback(t *testing.T) {
	var retries []int
	_ = Retry(context.Background(), RetryConfig{
		MaxAttempts:    3,
		InitialBackoff: time.Millisecond,
		OnRetry: func(attempt int, err error, delay time.Duration) {
			retries = append(retries, attempt)
		},
	}, func(_ context.Context) error {
		return errors.New("fail")
	})
	if len(retries) != 2 {
		t.Errorf("retries = %v, want [1, 2]", retries)
	}
}

func TestComputeBackoff(t *testing.T) {
	// Basic exponential backoff without jitter.
	d := computeBackoff(100*time.Millisecond, 10*time.Second, 2.0, 0, 0)
	if d != 100*time.Millisecond {
		t.Errorf("attempt 0 = %v, want 100ms", d)
	}
	d = computeBackoff(100*time.Millisecond, 10*time.Second, 2.0, 0, 2)
	if d != 400*time.Millisecond {
		t.Errorf("attempt 2 = %v, want 400ms", d)
	}

	// Max backoff cap.
	d = computeBackoff(100*time.Millisecond, 500*time.Millisecond, 2.0, 0, 10)
	if d != 500*time.Millisecond {
		t.Errorf("capped = %v, want 500ms", d)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Bulkhead
// ═══════════════════════════════════════════════════════════════════════════════

func TestBulkhead_Execute(t *testing.T) {
	b := NewBulkhead(2)
	if b.MaxConcurrency() != 2 {
		t.Errorf("MaxConcurrency = %d", b.MaxConcurrency())
	}
	if b.Available() != 2 {
		t.Errorf("Available = %d", b.Available())
	}

	err := b.Execute(context.Background(), func() error {
		if b.Available() != 1 {
			t.Errorf("Available during exec = %d, want 1", b.Available())
		}
		return nil
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestBulkhead_TryExecute_Full(t *testing.T) {
	b := NewBulkhead(1)

	// Occupy the single slot.
	started := make(chan struct{})
	done := make(chan struct{})
	go func() {
		b.Execute(context.Background(), func() error {
			close(started)
			<-done
			return nil
		})
	}()
	<-started

	// TryExecute should fail immediately.
	err := b.TryExecute(func() error { return nil })
	if !errors.Is(err, ErrBulkheadFull) {
		t.Errorf("err = %v, want ErrBulkheadFull", err)
	}
	close(done)
}

func TestBulkhead_ContextCancelled(t *testing.T) {
	b := NewBulkhead(1)

	// Occupy the slot.
	started := make(chan struct{})
	done := make(chan struct{})
	go func() {
		b.Execute(context.Background(), func() error {
			close(started)
			<-done
			return nil
		})
	}()
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	err := b.Execute(ctx, func() error { return nil })
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want DeadlineExceeded", err)
	}
	close(done)
}

func TestBulkhead_ConcurrencyLimit(t *testing.T) {
	b := NewBulkhead(3)
	var maxConcurrent atomic.Int32
	var current atomic.Int32

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Execute(context.Background(), func() error {
				c := current.Add(1)
				for {
					max := maxConcurrent.Load()
					if c <= max || maxConcurrent.CompareAndSwap(max, c) {
						break
					}
				}
				time.Sleep(time.Millisecond)
				current.Add(-1)
				return nil
			})
		}()
	}
	wg.Wait()

	if maxConcurrent.Load() > 3 {
		t.Errorf("max concurrent = %d, should be <= 3", maxConcurrent.Load())
	}
}

func TestBulkhead_Default(t *testing.T) {
	b := NewBulkhead(0)
	if b.MaxConcurrency() != 10 {
		t.Errorf("default MaxConcurrency = %d, want 10", b.MaxConcurrency())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Fallback
// ═══════════════════════════════════════════════════════════════════════════════

func TestWithFallback_PrimarySucceeds(t *testing.T) {
	result, err := WithFallback(context.Background(),
		func(_ context.Context) (string, error) { return "ok", nil },
		func(_ context.Context, _ error) (string, error) { return "fallback", nil },
	)
	if err != nil || result != "ok" {
		t.Errorf("result=%q, err=%v", result, err)
	}
}

func TestWithFallback_FallbackUsed(t *testing.T) {
	result, err := WithFallback(context.Background(),
		func(_ context.Context) (string, error) { return "", errors.New("fail") },
		func(_ context.Context, _ error) (string, error) { return "degraded", nil },
	)
	if err != nil || result != "degraded" {
		t.Errorf("result=%q, err=%v", result, err)
	}
}

func TestWithFallback_BothFail(t *testing.T) {
	_, err := WithFallback(context.Background(),
		func(_ context.Context) (string, error) { return "", errors.New("primary") },
		func(_ context.Context, _ error) (string, error) { return "", errors.New("fallback") },
	)
	if err == nil {
		t.Fatal("expected error when both fail")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Policy (composed resilience)
// ═══════════════════════════════════════════════════════════════════════════════

func TestPolicy_RetryOnly(t *testing.T) {
	calls := 0
	p := &Policy{
		Retry: &RetryConfig{
			MaxAttempts:    3,
			InitialBackoff: time.Millisecond,
		},
	}
	err := p.Execute(context.Background(), func(_ context.Context) error {
		calls++
		if calls < 3 {
			return errors.New("transient")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

func TestPolicy_CircuitBreakerOnly(t *testing.T) {
	p := &Policy{
		CircuitBreaker: NewCircuitBreaker(CircuitBreakerConfig{
			FailureThreshold: 2,
			OpenTimeout:      time.Hour,
		}),
	}

	fail := errors.New("fail")
	_ = p.Execute(context.Background(), func(_ context.Context) error { return fail })
	_ = p.Execute(context.Background(), func(_ context.Context) error { return fail })

	err := p.Execute(context.Background(), func(_ context.Context) error { return nil })
	if !errors.Is(err, ErrCircuitOpen) {
		t.Errorf("err = %v, want ErrCircuitOpen", err)
	}
}

func TestPolicy_BulkheadAndRetry(t *testing.T) {
	calls := 0
	p := &Policy{
		Bulkhead: NewBulkhead(5),
		Retry: &RetryConfig{
			MaxAttempts:    2,
			InitialBackoff: time.Millisecond,
		},
	}
	err := p.Execute(context.Background(), func(_ context.Context) error {
		calls++
		if calls < 2 {
			return errors.New("transient")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
}

func TestPolicy_FallbackOnFailure(t *testing.T) {
	p := &Policy{
		CircuitBreaker: NewCircuitBreaker(CircuitBreakerConfig{
			FailureThreshold: 1,
			OpenTimeout:      time.Hour,
		}),
		Fallback: func(_ context.Context, err error) error {
			if errors.Is(err, ErrCircuitOpen) {
				return nil // graceful degradation
			}
			return err
		},
	}

	fail := errors.New("fail")
	_ = p.Execute(context.Background(), func(_ context.Context) error { return fail })

	// Circuit is open, but fallback intercepts.
	err := p.Execute(context.Background(), func(_ context.Context) error { return nil })
	if err != nil {
		t.Errorf("err = %v, want nil (fallback should handle circuit open)", err)
	}
}

func TestPolicy_RetryDoesNotRetryCircuitOpen(t *testing.T) {
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 1,
		OpenTimeout:      time.Hour,
	})
	_ = cb.Execute(func() error { return errors.New("trip") })

	calls := 0
	p := &Policy{
		CircuitBreaker: cb,
		Retry: &RetryConfig{
			MaxAttempts:    5,
			InitialBackoff: time.Millisecond,
		},
	}

	err := p.Execute(context.Background(), func(_ context.Context) error {
		calls++
		return nil
	})

	if !errors.Is(err, ErrCircuitOpen) {
		t.Errorf("err = %v, want ErrCircuitOpen", err)
	}
	// Should NOT have retried — circuit open is not retryable.
	if calls != 0 {
		t.Errorf("calls = %d, want 0 (circuit open should not retry)", calls)
	}
}
