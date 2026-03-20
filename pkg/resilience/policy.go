package resilience

import (
	"context"
	"errors"
	"log/slog"
)

// FallbackFunc is called when the primary function fails, receiving the error.
type FallbackFunc[T any] func(ctx context.Context, err error) (T, error)

// ErrAllFailed indicates both the primary call and the fallback failed.
var ErrAllFailed = errors.New("primary and fallback both failed")

// WithFallback executes fn and, on failure, calls fallback to provide a
// degraded response. If the fallback also fails, both errors are returned.
func WithFallback[T any](ctx context.Context, fn func(ctx context.Context) (T, error), fallback FallbackFunc[T]) (T, error) {
	result, err := fn(ctx)
	if err == nil {
		return result, nil
	}

	slog.Debug("primary call failed, trying fallback", "error", err)
	fbResult, fbErr := fallback(ctx, err)
	if fbErr != nil {
		var zero T
		return zero, errors.Join(err, fbErr)
	}
	return fbResult, nil
}

// Policy composes resilience patterns into a single execution wrapper.
//
// The execution order is:
//
//	Bulkhead → CircuitBreaker → Retry → fn
//
// Each layer is optional (nil means skip).
type Policy struct {
	// CircuitBreaker gates calls to detect failing backends. Optional.
	CircuitBreaker *CircuitBreaker

	// Retry configuration for transient errors. nil means no retry.
	Retry *RetryConfig

	// Bulkhead limits concurrency. Optional.
	Bulkhead *Bulkhead

	// Fallback provides a degraded response when all else fails. Optional.
	Fallback func(ctx context.Context, err error) error
}

// Execute runs fn through the composed resilience layers.
func (p *Policy) Execute(ctx context.Context, fn func(ctx context.Context) error) error {
	// Layer 1: Bulkhead (outermost)
	if p.Bulkhead != nil {
		var outerErr error
		bhErr := p.Bulkhead.Execute(ctx, func() error {
			outerErr = p.executeInner(ctx, fn)
			return outerErr
		})
		if bhErr != nil && outerErr == nil {
			// Bulkhead itself returned an error (context cancelled while waiting)
			return p.fallback(ctx, bhErr)
		}
		return p.fallback(ctx, outerErr)
	}

	return p.fallback(ctx, p.executeInner(ctx, fn))
}

// executeInner runs circuit breaker → retry → fn.
func (p *Policy) executeInner(ctx context.Context, fn func(ctx context.Context) error) error {
	call := fn

	// Layer 2: Circuit Breaker
	if p.CircuitBreaker != nil {
		inner := call
		call = func(ctx context.Context) error {
			return p.CircuitBreaker.Execute(func() error {
				return inner(ctx)
			})
		}
	}

	// Layer 3: Retry (innermost, wraps circuit-breaker-wrapped fn)
	if p.Retry != nil {
		retryCfg := *p.Retry
		// Don't retry circuit breaker open errors — they're not transient.
		origRetryable := retryCfg.IsRetryable
		retryCfg.IsRetryable = func(err error) bool {
			if errors.Is(err, ErrCircuitOpen) {
				return false
			}
			if origRetryable != nil {
				return origRetryable(err)
			}
			return true
		}
		return Retry(ctx, retryCfg, call)
	}

	return call(ctx)
}

// fallback applies the fallback function if present and there's an error.
func (p *Policy) fallback(ctx context.Context, err error) error {
	if err == nil || p.Fallback == nil {
		return err
	}
	return p.Fallback(ctx, err)
}
