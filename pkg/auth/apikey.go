package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"
)

// APIKeyEntry represents a stored API key with associated metadata.
type APIKeyEntry struct {
	// Hash is the SHA-256 hash of the key (hex-encoded). Keys are never stored in plaintext.
	Hash string

	// Subject is the identity associated with this key.
	Subject string

	// Claims are arbitrary claims attached to this key (roles, tenant, etc.).
	Claims map[string]any

	// ExpiresAt is when the key expires. Zero means no expiry.
	ExpiresAt time.Time

	// Revoked is true if the key has been revoked.
	Revoked bool
}

// APIKeyStore is the interface for API key storage backends.
// Implementations must be safe for concurrent use.
type APIKeyStore interface {
	// Lookup finds an API key entry by key hash. Returns nil, nil if not found.
	Lookup(ctx context.Context, keyHash string) (*APIKeyEntry, error)
}

// APIKeyOption configures the API key provider.
type APIKeyOption func(*APIKeyProvider)

// WithAPIKeyPrefix sets the expected prefix for API key values (e.g. "mcpd_").
// Keys sent by clients must start with this prefix.
func WithAPIKeyPrefix(prefix string) APIKeyOption {
	return func(p *APIKeyProvider) { p.prefix = prefix }
}

// WithAPIKeyHeader sets the header name from which to extract the API key.
// Defaults to "Authorization" (Bearer scheme). Alternatively "X-API-Key".
func WithAPIKeyHeader(header string) APIKeyOption {
	return func(p *APIKeyProvider) { p.header = header }
}

// APIKeyProvider authenticates requests using API keys.
//
// Keys are transmitted as:
//   - Authorization: Bearer <key>
//   - X-API-Key: <key>   (if configured via WithAPIKeyHeader)
//
// Keys are stored as SHA-256 hashes — the provider never retains the
// plaintext key. This follows OWASP API key best practices.
type APIKeyProvider struct {
	store  APIKeyStore
	prefix string
	header string
}

// NewAPIKeyProvider creates a new API key authentication provider.
func NewAPIKeyProvider(store APIKeyStore, opts ...APIKeyOption) *APIKeyProvider {
	p := &APIKeyProvider{
		store:  store,
		header: "Authorization",
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Name returns "apikey".
func (p *APIKeyProvider) Name() string { return "apikey" }

// Authenticate verifies an API key credential.
func (p *APIKeyProvider) Authenticate(ctx context.Context, creds Credentials) (*Identity, error) {
	key := creds.Token
	if key == "" {
		return nil, ErrUnauthenticated
	}

	// Validate prefix if configured
	if p.prefix != "" && !strings.HasPrefix(key, p.prefix) {
		return nil, fmt.Errorf("%w: missing required prefix %q", ErrInvalidCredentials, p.prefix)
	}

	// Hash the key for lookup (constant-time not needed here — the hash is the identifier)
	hash := HashAPIKey(key)

	// Look up in store
	entry, err := p.store.Lookup(ctx, hash)
	if err != nil {
		return nil, fmt.Errorf("apikey store lookup: %w", err)
	}
	if entry == nil {
		return nil, ErrInvalidCredentials
	}

	// Constant-time compare of hashes to prevent timing attacks
	if !hmac.Equal([]byte(entry.Hash), []byte(hash)) {
		return nil, ErrInvalidCredentials
	}

	// Check revocation
	if entry.Revoked {
		return nil, ErrTokenRevoked
	}

	// Check expiry
	if !entry.ExpiresAt.IsZero() && time.Now().After(entry.ExpiresAt) {
		return nil, ErrTokenExpired
	}

	return &Identity{
		Subject:    entry.Subject,
		Issuer:     "apikey",
		Claims:     entry.Claims,
		ExpiresAt:  entry.ExpiresAt,
		AuthMethod: "apikey",
	}, nil
}

// HashAPIKey returns the SHA-256 hex hash of a plaintext API key.
// This is the canonical hashing function for API key storage and lookup.
func HashAPIKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// MemoryKeyStore is an in-memory API key store, useful for testing and simple deployments.
type MemoryKeyStore struct {
	mu      sync.RWMutex
	entries map[string]*APIKeyEntry // keyed by hash
}

// NewMemoryKeyStore creates an in-memory API key store.
func NewMemoryKeyStore() *MemoryKeyStore {
	return &MemoryKeyStore{entries: make(map[string]*APIKeyEntry)}
}

// Add stores an API key entry. The key should already be hashed.
func (s *MemoryKeyStore) Add(entry *APIKeyEntry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.entries[entry.Hash] = entry
}

// AddKey is a convenience method that hashes a plaintext key and stores it.
func (s *MemoryKeyStore) AddKey(plaintextKey, subject string, claims map[string]any, expiresAt time.Time) {
	s.Add(&APIKeyEntry{
		Hash:      HashAPIKey(plaintextKey),
		Subject:   subject,
		Claims:    claims,
		ExpiresAt: expiresAt,
	})
}

// Revoke marks a key as revoked by hash.
func (s *MemoryKeyStore) Revoke(hash string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.entries[hash]; ok {
		entry.Revoked = true
	}
}

// Lookup implements APIKeyStore.
func (s *MemoryKeyStore) Lookup(_ context.Context, keyHash string) (*APIKeyEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.entries[keyHash]
	if !ok {
		return nil, nil
	}
	// Return a copy to prevent mutation
	cp := *entry
	if entry.Claims != nil {
		cp.Claims = make(map[string]any, len(entry.Claims))
		for k, v := range entry.Claims {
			cp.Claims[k] = v
		}
	}
	return &cp, nil
}
