package sandbox

import (
	"log/slog"
	"sync"
)

// Manager assigns sandboxes to tools based on per-tool policies and defaults.
type Manager struct {
	mu            sync.RWMutex
	defaultPolicy *Policy
	toolPolicies  map[string]*Policy // tool name → policy override
	logger        *slog.Logger
}

// ManagerOption configures a Manager.
type ManagerOption func(*Manager)

// WithDefaultPolicy sets the default sandbox policy for all tools.
func WithDefaultPolicy(p *Policy) ManagerOption {
	return func(m *Manager) { m.defaultPolicy = p }
}

// WithToolPolicy sets a per-tool policy override.
func WithToolPolicy(toolName string, p *Policy) ManagerOption {
	return func(m *Manager) {
		m.toolPolicies[toolName] = p
	}
}

// WithManagerLogger sets the logger for the manager.
func WithManagerLogger(logger *slog.Logger) ManagerOption {
	return func(m *Manager) { m.logger = logger }
}

// NewManager creates a sandbox Manager.
// If no default policy is provided, Unrestricted() is used.
func NewManager(opts ...ManagerOption) *Manager {
	m := &Manager{
		defaultPolicy: Unrestricted(),
		toolPolicies:  make(map[string]*Policy),
		logger:        slog.Default(),
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// SandboxFor returns a Sandbox configured for the named tool.
func (m *Manager) SandboxFor(toolName string) Sandbox {
	m.mu.RLock()
	defer m.mu.RUnlock()

	policy := m.defaultPolicy
	if tp, ok := m.toolPolicies[toolName]; ok {
		policy = tp
	}

	return NewPolicySandbox(policy, m.logger.With("tool", toolName))
}

// PolicyFor returns the policy that would be applied to the named tool.
func (m *Manager) PolicyFor(toolName string) *Policy {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if tp, ok := m.toolPolicies[toolName]; ok {
		return tp
	}
	return m.defaultPolicy
}

// SetDefaultPolicy updates the default policy at runtime.
func (m *Manager) SetDefaultPolicy(p *Policy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.defaultPolicy = p
}

// SetToolPolicy sets or updates a per-tool policy at runtime.
func (m *Manager) SetToolPolicy(toolName string, p *Policy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.toolPolicies[toolName] = p
}

// RemoveToolPolicy removes a per-tool policy, reverting to the default.
func (m *Manager) RemoveToolPolicy(toolName string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.toolPolicies, toolName)
}
