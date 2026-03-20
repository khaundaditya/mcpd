// Package resilience provides resilience patterns for external calls.
//
// The package implements four complementary patterns that can be composed:
//
//   - Circuit Breaker: Prevents cascading failures by stopping calls to
//     failing backends after a threshold, allowing periodic probe attempts.
//
//   - Retry: Retries transient failures with exponential backoff and jitter.
//
//   - Bulkhead: Limits per-backend concurrency to prevent a single slow
//     backend from exhausting all goroutines.
//
//   - Fallback: Provides graceful degradation with user-defined fallback
//     responses when all resilience layers fail.
//
// These patterns are used by the connector package but can also be applied
// independently to any function call via the [Call] wrapper.
//
// # Example (Circuit Breaker + Retry)
//
//	cb := resilience.NewCircuitBreaker(resilience.CircuitBreakerConfig{
//	    FailureThreshold: 5,
//	    ResetTimeout:     30 * time.Second,
//	})
//	retrier := resilience.NewRetry(resilience.RetryConfig{
//	    MaxAttempts:  3,
//	    InitialDelay: 100 * time.Millisecond,
//	})
//	result, err := retrier.Do(ctx, func() (string, error) {
//	    return cb.Execute(ctx, func() (string, error) {
//	        return callExternalAPI()
//	    })
//	})
//
// # Example (Bulkhead)
//
//	bh := resilience.NewBulkhead(10) // max 10 concurrent calls
//	result, err := bh.Execute(ctx, func() (string, error) {
//	    return callSlowBackend()
//	})
package resilience
