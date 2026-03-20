package resilience

import (
	"context"
	"errors"
)

// ErrBulkheadFull is returned when all slots in a bulkhead are occupied.
var ErrBulkheadFull = errors.New("bulkhead: concurrency limit reached")

// Bulkhead limits the number of concurrent executions of a function.
//
// It implements the bulkhead pattern to prevent a single slow backend from
// consuming all available goroutines. When all slots are taken, new callers
// can either wait (blocking) or fail fast.
type Bulkhead struct {
	sem chan struct{}
}

// NewBulkhead creates a bulkhead with the given maximum concurrency.
// If maxConcurrency <= 0, it defaults to 10.
func NewBulkhead(maxConcurrency int) *Bulkhead {
	if maxConcurrency <= 0 {
		maxConcurrency = 10
	}
	return &Bulkhead{
		sem: make(chan struct{}, maxConcurrency),
	}
}

// Execute runs fn under the concurrency limit.
//
// If a slot is available, fn runs immediately. If all slots are taken,
// Execute blocks until a slot frees up or the context is cancelled.
// Returns context.DeadlineExceeded or context.Canceled if the context
// expires while waiting.
func (b *Bulkhead) Execute(ctx context.Context, fn func() error) error {
	select {
	case b.sem <- struct{}{}:
		defer func() { <-b.sem }()
		return fn()
	case <-ctx.Done():
		return ctx.Err()
	}
}

// TryExecute runs fn if a slot is immediately available, otherwise
// returns ErrBulkheadFull without blocking.
func (b *Bulkhead) TryExecute(fn func() error) error {
	select {
	case b.sem <- struct{}{}:
		defer func() { <-b.sem }()
		return fn()
	default:
		return ErrBulkheadFull
	}
}

// Available returns the number of currently available slots.
func (b *Bulkhead) Available() int {
	return cap(b.sem) - len(b.sem)
}

// MaxConcurrency returns the configured maximum concurrency.
func (b *Bulkhead) MaxConcurrency() int {
	return cap(b.sem)
}
