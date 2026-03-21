package resilience

import (
	"errors"
	"testing"
	"time"
)

// ─── Circuit Breaker Benchmarks ─────────────────────────────────────────────

func BenchmarkCircuitBreaker_Execute_Closed(b *testing.B) {
	now := time.Now()
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 5,
		SuccessThreshold: 2,
		OpenTimeout:      30 * time.Second,
		Now:              func() time.Time { return now },
	})

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		err := cb.Execute(func() error {
			return nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCircuitBreaker_Execute_Parallel(b *testing.B) {
	now := time.Now()
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 5,
		SuccessThreshold: 2,
		OpenTimeout:      30 * time.Second,
		Now:              func() time.Time { return now },
	})

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			cb.Execute(func() error {
				return nil
			})
		}
	})
}

func BenchmarkCircuitBreaker_Execute_Open(b *testing.B) {
	now := time.Now()
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		FailureThreshold: 1,
		OpenTimeout:      time.Hour,
		Now:              func() time.Time { return now },
	})

	// Trip the circuit
	cb.Execute(func() error { return errors.New("fail") })

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		err := cb.Execute(func() error { return nil })
		if !errors.Is(err, ErrCircuitOpen) {
			b.Fatalf("expected ErrCircuitOpen, got: %v", err)
		}
	}
}

func BenchmarkCircuitBreaker_State(b *testing.B) {
	now := time.Now()
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		Now: func() time.Time { return now },
	})

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := cb.State()
		if s != StateClosed {
			b.Fatal("expected closed")
		}
	}
}
