package tenant

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// Quota — per-tenant call/token budgets
// ──────────────────────────────────────────────────────────────────────────────

// Quota tracks per-tenant resource usage with a hard limit.
type Quota struct {
	mu      sync.Mutex
	tenants map[string]*tenantQuota
	config  QuotaConfig
	resetFn func() time.Time // injectable for testing
}

// QuotaConfig configures per-tenant quotas.
type QuotaConfig struct {
	// MaxCallsPerWindow is the max tool calls per window per tenant.
	// 0 = unlimited.
	MaxCallsPerWindow int64

	// Window is the quota reset period (e.g. 24h for daily, 720h for monthly).
	Window time.Duration

	// TenantOverrides provides per-tenant limit overrides.
	// Key: tenant ID. If a tenant is not listed, the global limit applies.
	TenantOverrides map[string]TenantQuotaOverride
}

// TenantQuotaOverride holds per-tenant overrides.
type TenantQuotaOverride struct {
	// MaxCallsPerWindow overrides the global calls limit. -1 = unlimited, 0 = use global.
	MaxCallsPerWindow int64

	// RateLimitMultiplier scales the base rate limit for this tenant.
	// 1.0 = no change, 2.0 = double, 0.5 = half.
	RateLimitMultiplier float64
}

type tenantQuota struct {
	calls       int64
	windowStart time.Time
}

// NewQuota creates a per-tenant quota tracker.
func NewQuota(cfg QuotaConfig) *Quota {
	if cfg.Window <= 0 {
		cfg.Window = 24 * time.Hour
	}
	return &Quota{
		tenants: make(map[string]*tenantQuota),
		config:  cfg,
		resetFn: func() time.Time { return time.Now() },
	}
}

// Allow checks if the tenant is within their quota for the current window.
// Returns an error if the quota is exceeded.
func (q *Quota) Allow(ctx context.Context, tenantID string) error {
	limit := q.limitFor(tenantID)
	if limit == 0 {
		return nil // unlimited
	}

	q.mu.Lock()
	defer q.mu.Unlock()

	tq := q.tenants[tenantID]
	now := q.resetFn()

	if tq == nil || now.Sub(tq.windowStart) >= q.config.Window {
		// New window or first request.
		q.tenants[tenantID] = &tenantQuota{
			calls:       1,
			windowStart: now,
		}
		return nil
	}

	if tq.calls >= limit {
		remaining := q.config.Window - now.Sub(tq.windowStart)
		return &QuotaExceededError{
			TenantID: tenantID,
			Limit:    limit,
			Used:     tq.calls,
			ResetIn:  remaining,
		}
	}

	tq.calls++
	return nil
}

// Usage returns the current usage for a tenant.
func (q *Quota) Usage(tenantID string) (calls int64, limit int64, remaining time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()

	limit = q.limitFor(tenantID)
	tq := q.tenants[tenantID]
	now := q.resetFn()

	if tq == nil || now.Sub(tq.windowStart) >= q.config.Window {
		return 0, limit, 0
	}

	return tq.calls, limit, q.config.Window - now.Sub(tq.windowStart)
}

// RateLimitMultiplier returns the rate limit multiplier for a tenant.
// Returns 1.0 if no override is configured.
func (q *Quota) RateLimitMultiplier(tenantID string) float64 {
	if override, ok := q.config.TenantOverrides[tenantID]; ok {
		if override.RateLimitMultiplier > 0 {
			return override.RateLimitMultiplier
		}
	}
	return 1.0
}

func (q *Quota) limitFor(tenantID string) int64 {
	if override, ok := q.config.TenantOverrides[tenantID]; ok {
		if override.MaxCallsPerWindow == -1 {
			return 0 // unlimited
		}
		if override.MaxCallsPerWindow > 0 {
			return override.MaxCallsPerWindow
		}
	}
	return q.config.MaxCallsPerWindow
}

// ──────────────────────────────────────────────────────────────────────────────
// QuotaExceededError
// ──────────────────────────────────────────────────────────────────────────────

// QuotaExceededError is returned when a tenant exceeds their quota.
type QuotaExceededError struct {
	TenantID string
	Limit    int64
	Used     int64
	ResetIn  time.Duration
}

func (e *QuotaExceededError) Error() string {
	return fmt.Sprintf("tenant %q quota exceeded: %d/%d calls, resets in %s",
		e.TenantID, e.Used, e.Limit, e.ResetIn.Truncate(time.Second))
}

// IsQuotaExceeded returns true if err is a *QuotaExceededError.
func IsQuotaExceeded(err error) bool {
	_, ok := err.(*QuotaExceededError)
	return ok
}
