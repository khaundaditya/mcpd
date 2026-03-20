package auth

import (
	"context"
	"sync"
	"time"
)

// MemoryRevoker is an in-memory token revocation store.
// Suitable for single-instance deployments and testing.
// For distributed deployments, implement TokenRevoker backed by Redis/database.
type MemoryRevoker struct {
	mu      sync.RWMutex
	revoked map[string]time.Time // tokenID → revocation time
}

// NewMemoryRevoker creates a new in-memory token revoker.
func NewMemoryRevoker() *MemoryRevoker {
	return &MemoryRevoker{
		revoked: make(map[string]time.Time),
	}
}

// IsRevoked checks if a token has been revoked.
func (r *MemoryRevoker) IsRevoked(_ context.Context, tokenID string) (bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.revoked[tokenID]
	return ok, nil
}

// Revoke marks a token as revoked.
func (r *MemoryRevoker) Revoke(_ context.Context, tokenID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.revoked[tokenID] = time.Now()
	return nil
}

// Count returns the number of revoked tokens. Useful for metrics/monitoring.
func (r *MemoryRevoker) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.revoked)
}

// Purge removes revocation entries older than maxAge.
// Call this periodically to prevent unbounded memory growth.
func (r *MemoryRevoker) Purge(maxAge time.Duration) int {
	r.mu.Lock()
	defer r.mu.Unlock()

	cutoff := time.Now().Add(-maxAge)
	purged := 0
	for id, when := range r.revoked {
		if when.Before(cutoff) {
			delete(r.revoked, id)
			purged++
		}
	}
	return purged
}
