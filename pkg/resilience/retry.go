package resilience

import (
	"context"
	"math"
	"math/rand/v2"
	"time"
)

// RetryConfig configures retry behaviour.
type RetryConfig struct {
	// MaxAttempts is the total number of attempts (including the initial call). Default: 3.
	MaxAttempts int

	// InitialBackoff is the wait time after the first failure. Default: 100ms.
	InitialBackoff time.Duration

	// MaxBackoff caps the backoff duration. Default: 10s.
	MaxBackoff time.Duration

	// Multiplier scales the backoff between retries. Default: 2.0.
	Multiplier float64

	// JitterFraction adds randomization as a fraction of the computed delay (0.0–1.0).
	// Default: 0.2 (±20%).
	JitterFraction float64

	// IsRetryable determines whether an error should be retried.
	// If nil, all non-nil errors are retried.
	IsRetryable func(err error) bool

	// OnRetry is called before each retry attempt (optional).
	OnRetry func(attempt int, err error, delay time.Duration)
}

func (c *RetryConfig) setDefaults() {
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 3
	}
	if c.InitialBackoff <= 0 {
		c.InitialBackoff = 100 * time.Millisecond
	}
	if c.MaxBackoff <= 0 {
		c.MaxBackoff = 10 * time.Second
	}
	if c.Multiplier <= 0 {
		c.Multiplier = 2.0
	}
	if c.JitterFraction <= 0 {
		c.JitterFraction = 0.2
	}
}

// Retry executes fn with retries according to cfg.
// Returns the last error if all attempts fail.
// Respects context cancellation between retries.
func Retry(ctx context.Context, cfg RetryConfig, fn func(ctx context.Context) error) error {
	cfg.setDefaults()

	var lastErr error
	for attempt := 0; attempt < cfg.MaxAttempts; attempt++ {
		lastErr = fn(ctx)
		if lastErr == nil {
			return nil
		}

		// Check if the error is retryable.
		if cfg.IsRetryable != nil && !cfg.IsRetryable(lastErr) {
			return lastErr
		}

		// Don't sleep after the last attempt.
		if attempt >= cfg.MaxAttempts-1 {
			break
		}

		delay := computeBackoff(cfg.InitialBackoff, cfg.MaxBackoff, cfg.Multiplier, cfg.JitterFraction, attempt)

		if cfg.OnRetry != nil {
			cfg.OnRetry(attempt+1, lastErr, delay)
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
	}
	return lastErr
}

// computeBackoff calculates the delay for a given attempt using exponential
// backoff with jitter.
func computeBackoff(initial, max time.Duration, multiplier, jitterFrac float64, attempt int) time.Duration {
	delay := float64(initial) * math.Pow(multiplier, float64(attempt))
	if delay > float64(max) {
		delay = float64(max)
	}

	// Apply jitter: delay ± jitterFrac * delay
	if jitterFrac > 0 {
		jitter := delay * jitterFrac
		delay = delay - jitter + rand.Float64()*2*jitter //nolint:gosec // G404: jitter doesn't need crypto/rand
	}

	if delay < 0 {
		delay = 0
	}
	return time.Duration(delay)
}
