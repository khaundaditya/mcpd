package resilience

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// CircuitState represents the current state of the circuit breaker.
type CircuitState int

const (
	// StateClosed means the circuit is healthy — requests flow normally.
	StateClosed CircuitState = iota
	// StateOpen means the circuit has tripped — requests are rejected immediately.
	StateOpen
	// StateHalfOpen means the circuit is probing — one request is allowed through.
	StateHalfOpen
)

func (s CircuitState) String() string {
	switch s {
	case StateClosed:
		return "closed"
	case StateOpen:
		return "open"
	case StateHalfOpen:
		return "half-open"
	default:
		return fmt.Sprintf("unknown(%d)", int(s))
	}
}

// ErrCircuitOpen is returned when a call is rejected because the circuit is open.
var ErrCircuitOpen = errors.New("circuit breaker is open")

// CircuitBreakerConfig configures a CircuitBreaker.
type CircuitBreakerConfig struct {
	// FailureThreshold is the number of consecutive failures before tripping. Default: 5.
	FailureThreshold int

	// SuccessThreshold is the number of consecutive successes in half-open
	// state required to close the circuit. Default: 2.
	SuccessThreshold int

	// OpenTimeout is how long the circuit stays open before probing. Default: 30s.
	OpenTimeout time.Duration

	// OnStateChange is called when the circuit state changes (optional).
	OnStateChange func(from, to CircuitState)

	// IsFailure classifies an error as a circuit-breaking failure.
	// If nil, all non-nil errors are failures.
	IsFailure func(err error) bool

	// Now returns the current time. Used for testing. Defaults to time.Now.
	Now func() time.Time
}

func (c *CircuitBreakerConfig) setDefaults() {
	if c.FailureThreshold <= 0 {
		c.FailureThreshold = 5
	}
	if c.SuccessThreshold <= 0 {
		c.SuccessThreshold = 2
	}
	if c.OpenTimeout <= 0 {
		c.OpenTimeout = 30 * time.Second
	}
	if c.Now == nil {
		c.Now = time.Now
	}
}

// CircuitBreaker implements the circuit breaker pattern.
//
// It tracks consecutive failures and transitions between three states:
//
//	Closed  → (failures >= threshold)  → Open
//	Open    → (timeout elapsed)        → HalfOpen
//	HalfOpen → (success threshold met) → Closed
//	HalfOpen → (any failure)           → Open
type CircuitBreaker struct {
	cfg CircuitBreakerConfig

	mu               sync.Mutex
	state            CircuitState
	failures         int
	successes        int
	lastFailureTime  time.Time
	halfOpenAllowed  atomic.Bool
	totalTrips       int64 // for metrics
}

// NewCircuitBreaker creates a new CircuitBreaker with the given config.
func NewCircuitBreaker(cfg CircuitBreakerConfig) *CircuitBreaker {
	cfg.setDefaults()
	cb := &CircuitBreaker{
		cfg:   cfg,
		state: StateClosed,
	}
	cb.halfOpenAllowed.Store(true)
	return cb
}

// Execute runs fn if the circuit allows it. Returns ErrCircuitOpen if the
// circuit is open and the timeout hasn't elapsed.
func (cb *CircuitBreaker) Execute(fn func() error) error {
	if !cb.allow() {
		return ErrCircuitOpen
	}

	err := fn()
	cb.record(err)
	return err
}

// State returns the current circuit state.
func (cb *CircuitBreaker) State() CircuitState {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	// Check for automatic transition from open to half-open.
	if cb.state == StateOpen && cb.cfg.Now().Sub(cb.lastFailureTime) >= cb.cfg.OpenTimeout {
		return StateHalfOpen
	}
	return cb.state
}

// Counts returns (failures, successes, totalTrips) for monitoring.
func (cb *CircuitBreaker) Counts() (failures, successes int, totalTrips int64) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	return cb.failures, cb.successes, atomic.LoadInt64(&cb.totalTrips)
}

// Reset forces the circuit back to closed state. For administrative use only.
func (cb *CircuitBreaker) Reset() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	oldState := cb.state
	cb.state = StateClosed
	cb.failures = 0
	cb.successes = 0
	cb.halfOpenAllowed.Store(true)
	if oldState != StateClosed && cb.cfg.OnStateChange != nil {
		cb.cfg.OnStateChange(oldState, StateClosed)
	}
}

// allow determines if the next call should be permitted.
func (cb *CircuitBreaker) allow() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case StateClosed:
		return true
	case StateOpen:
		// Check if enough time has passed to probe.
		if cb.cfg.Now().Sub(cb.lastFailureTime) >= cb.cfg.OpenTimeout {
			cb.transition(StateHalfOpen)
			cb.successes = 0
			// Only allow one probe at a time.
			if cb.halfOpenAllowed.CompareAndSwap(true, false) {
				return true
			}
			return false
		}
		return false
	case StateHalfOpen:
		// In half-open, allow one request at a time.
		return cb.halfOpenAllowed.CompareAndSwap(true, false)
	default:
		return false
	}
}

// record updates state based on the result of a call.
func (cb *CircuitBreaker) record(err error) {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	isFailure := err != nil
	if isFailure && cb.cfg.IsFailure != nil {
		isFailure = cb.cfg.IsFailure(err)
	}

	switch cb.state {
	case StateClosed:
		if isFailure {
			cb.failures++
			cb.lastFailureTime = cb.cfg.Now()
			if cb.failures >= cb.cfg.FailureThreshold {
				cb.transition(StateOpen)
				atomic.AddInt64(&cb.totalTrips, 1)
			}
		} else {
			cb.failures = 0
		}
	case StateHalfOpen:
		if isFailure {
			cb.failures++
			cb.lastFailureTime = cb.cfg.Now()
			cb.transition(StateOpen)
			atomic.AddInt64(&cb.totalTrips, 1)
		} else {
			cb.successes++
			if cb.successes >= cb.cfg.SuccessThreshold {
				cb.transition(StateClosed)
				cb.failures = 0
			}
			// Allow next probe.
			cb.halfOpenAllowed.Store(true)
		}
	case StateOpen:
		// Should not happen — calls are rejected in open state.
	}
}

// transition changes state and fires the callback.
func (cb *CircuitBreaker) transition(to CircuitState) {
	from := cb.state
	if from == to {
		return
	}
	cb.state = to
	// Reset half-open gate on any transition.
	cb.halfOpenAllowed.Store(true)

	if cb.cfg.OnStateChange != nil {
		cb.cfg.OnStateChange(from, to)
	}
}
