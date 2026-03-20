package connector

import (
	"context"
	"fmt"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/resilience"
)

// Connector is the interface every backend integration must implement.
type Connector interface {
	// Name returns a unique identifier for this connector.
	Name() string

	// Init initializes the connector with the given context.
	// Called once during server startup.
	Init(ctx context.Context) error

	// Health checks the connector's backend availability.
	// Returns nil if healthy.
	Health(ctx context.Context) error

	// Close releases resources held by the connector.
	Close() error
}

// ToolProvider is implemented by connectors that expose MCP tools.
type ToolProvider interface {
	// Tools returns the tools provided by this connector.
	Tools() []engine.Tool
}

// ResourceProvider is implemented by connectors that expose MCP resources.
type ResourceProvider interface {
	// Resources returns the resources provided by this connector.
	Resources() []engine.Resource
}

// ──────────────────────────────────────────
// Credential Store
// ──────────────────────────────────────────

// CredentialStore provides secrets to connectors.
// Implementations may read from environment variables, vaults, or files.
type CredentialStore interface {
	// Get retrieves a credential by key. Returns ("", ErrCredentialNotFound) if missing.
	Get(key string) (string, error)
}

// ErrCredentialNotFound is returned when a credential key is not found.
var ErrCredentialNotFound = fmt.Errorf("credential not found")

// EnvCredentialStore reads credentials from a map (typically populated from env vars).
type EnvCredentialStore struct {
	mu     sync.RWMutex
	values map[string]string
}

// NewEnvCredentialStore creates a credential store pre-loaded with the given map.
func NewEnvCredentialStore(values map[string]string) *EnvCredentialStore {
	m := make(map[string]string, len(values))
	for k, v := range values {
		m[k] = v
	}
	return &EnvCredentialStore{values: m}
}

// Get retrieves a credential by key.
func (s *EnvCredentialStore) Get(key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.values[key]
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrCredentialNotFound, key)
	}
	return v, nil
}

// Set stores a credential. Thread-safe.
func (s *EnvCredentialStore) Set(key, value string) {
	s.mu.Lock()
	s.values[key] = value
	s.mu.Unlock()
}

// ──────────────────────────────────────────
// Registry
// ──────────────────────────────────────────

// Registry manages named connectors and their lifecycle.
type Registry struct {
	mu         sync.RWMutex
	connectors map[string]Connector
	order      []string // insertion order for deterministic shutdown
}

// NewRegistry creates an empty connector registry.
func NewRegistry() *Registry {
	return &Registry{
		connectors: make(map[string]Connector),
	}
}

// Register adds a connector. Returns an error if the name is already registered.
func (r *Registry) Register(c Connector) error {
	name := c.Name()
	if name == "" {
		return fmt.Errorf("connector name must not be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.connectors[name]; exists {
		return fmt.Errorf("connector %q already registered", name)
	}
	r.connectors[name] = c
	r.order = append(r.order, name)
	return nil
}

// Get returns a connector by name, or nil.
func (r *Registry) Get(name string) Connector {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.connectors[name]
}

// All returns all connectors in registration order.
func (r *Registry) All() []Connector {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]Connector, 0, len(r.order))
	for _, name := range r.order {
		result = append(result, r.connectors[name])
	}
	return result
}

// Count returns the number of registered connectors.
func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.connectors)
}

// InitAll initializes all connectors. Stops at the first error.
func (r *Registry) InitAll(ctx context.Context) error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, name := range r.order {
		if err := r.connectors[name].Init(ctx); err != nil {
			return fmt.Errorf("init connector %q: %w", name, err)
		}
	}
	return nil
}

// HealthAll checks health of all connectors. Returns a map of name → error.
// nil values indicate healthy connectors.
func (r *Registry) HealthAll(ctx context.Context) map[string]error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	results := make(map[string]error, len(r.connectors))
	for _, name := range r.order {
		results[name] = r.connectors[name].Health(ctx)
	}
	return results
}

// CloseAll closes all connectors in reverse registration order.
func (r *Registry) CloseAll() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var firstErr error
	for i := len(r.order) - 1; i >= 0; i-- {
		if err := r.connectors[r.order[i]].Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ──────────────────────────────────────────
// Resilient wrapper
// ──────────────────────────────────────────

// ResilientConnector wraps a Connector with a resilience policy.
type ResilientConnector struct {
	inner  Connector
	policy *resilience.Policy
}

// NewResilientConnector wraps a connector with the given resilience policy.
func NewResilientConnector(c Connector, policy *resilience.Policy) *ResilientConnector {
	return &ResilientConnector{inner: c, policy: policy}
}

// Name returns the underlying connector's name.
func (rc *ResilientConnector) Name() string { return rc.inner.Name() }

// Init delegates to the underlying connector (no resilience wrapping for setup).
func (rc *ResilientConnector) Init(ctx context.Context) error { return rc.inner.Init(ctx) }

// Health runs the health check through the resilience policy.
func (rc *ResilientConnector) Health(ctx context.Context) error {
	return rc.policy.Execute(ctx, func(ctx context.Context) error {
		return rc.inner.Health(ctx)
	})
}

// Close delegates to the underlying connector.
func (rc *ResilientConnector) Close() error { return rc.inner.Close() }

// Inner returns the underlying unwrapped connector.
func (rc *ResilientConnector) Inner() Connector { return rc.inner }

// Policy returns the resilience policy applied to this connector.
func (rc *ResilientConnector) Policy() *resilience.Policy { return rc.policy }

// Tools delegates to the inner connector if it implements ToolProvider.
func (rc *ResilientConnector) Tools() []engine.Tool {
	if tp, ok := rc.inner.(ToolProvider); ok {
		return tp.Tools()
	}
	return nil
}

// Resources delegates to the inner connector if it implements ResourceProvider.
func (rc *ResilientConnector) Resources() []engine.Resource {
	if rp, ok := rc.inner.(ResourceProvider); ok {
		return rp.Resources()
	}
	return nil
}
