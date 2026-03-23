package plugin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
	"github.com/mcp-framework/mcpd/pkg/authz"
)

// ─── Manager errors ─────────────────────────────────────────────────────────

var (
	// ErrPluginNotFound is returned when a named plugin is not in the registry.
	ErrPluginNotFound = errors.New("plugin: not found")

	// ErrPluginDisabled is returned when a plugin is disabled in config.
	ErrPluginDisabled = errors.New("plugin: disabled")

	// ErrAlreadyStarted is returned if Init is called on a running manager.
	ErrAlreadyStarted = errors.New("plugin: manager already started")

	// ErrNotStarted is returned if Close is called on a stopped manager.
	ErrNotStarted = errors.New("plugin: manager not started")
)

// ─── Manager configuration ──────────────────────────────────────────────────

// PluginEntry is the configuration for a single plugin from YAML.
type PluginEntry struct {
	// Enabled controls whether the plugin is loaded. Default true.
	Enabled *bool `yaml:"enabled" json:"enabled"`

	// Config is arbitrary per-plugin configuration passed to Init.
	Config map[string]any `yaml:"config" json:"config"`
}

// IsEnabled returns true if the plugin is enabled (default: true).
func (pe *PluginEntry) IsEnabled() bool {
	if pe.Enabled == nil {
		return true
	}
	return *pe.Enabled
}

// ManagerConfig holds configuration for the plugin manager.
type ManagerConfig struct {
	// Plugins maps plugin names to their configuration entries.
	// Only plugins that appear here (and are enabled) will be initialized.
	// If nil or empty, all registered plugins are loaded with defaults.
	Plugins map[string]PluginEntry

	// Logger is the base logger. Plugin-specific loggers are derived from it.
	Logger *slog.Logger

	// Services provides server capabilities to plugins.
	Services ServerServices

	// HealthCheckInterval controls how often plugin health checks run.
	// Zero disables periodic health checks.
	HealthCheckInterval time.Duration

	// InitTimeout is the maximum time allowed for a single plugin's Init.
	// Zero means no timeout.
	InitTimeout time.Duration
}

// ManagerOption configures the Manager.
type ManagerOption func(*Manager)

// WithHealthCheckInterval sets the interval for periodic health checks.
func WithHealthCheckInterval(d time.Duration) ManagerOption {
	return func(m *Manager) {
		m.healthInterval = d
	}
}

// WithInitTimeout sets the maximum time for a single plugin Init call.
func WithInitTimeout(d time.Duration) ManagerOption {
	return func(m *Manager) {
		m.initTimeout = d
	}
}

// ─── Manager ────────────────────────────────────────────────────────────────

// Manager orchestrates plugin lifecycle: discovery, initialization,
// health checking, and ordered shutdown.
type Manager struct {
	logger         *slog.Logger
	services       ServerServices
	pluginConfigs  map[string]PluginEntry
	healthInterval time.Duration
	initTimeout    time.Duration

	mu          sync.RWMutex
	initialized []Plugin      // in initialization order (for ordered shutdown)
	infos       []Info        // metadata for all initialized plugins
	healthDone  chan struct{} // closed to stop health check goroutine
	started     bool
}

// NewManager creates a plugin Manager that will initialize plugins according
// to the given configuration. Only plugins that are both registered (via
// Register) and enabled in config will be loaded.
func NewManager(cfg ManagerConfig, opts ...ManagerOption) *Manager {
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.Plugins == nil {
		cfg.Plugins = make(map[string]PluginEntry)
	}

	m := &Manager{
		logger:         logger,
		services:       cfg.Services,
		pluginConfigs:  cfg.Plugins,
		healthInterval: cfg.HealthCheckInterval,
		initTimeout:    cfg.InitTimeout,
	}

	for _, opt := range opts {
		opt(m)
	}

	return m
}

// Init discovers registered plugins, filters by config (enabled/disabled),
// and initializes them in name-sorted order. Tools, auth providers, policy
// engines, and middleware are collected from capability interfaces.
//
// Calling Init on an already-started manager returns ErrAlreadyStarted.
func (m *Manager) Init(ctx context.Context) error {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return ErrAlreadyStarted
	}
	m.started = true
	m.mu.Unlock()

	allPlugins := All() // sorted by name

	var toInit []Plugin
	for _, p := range allPlugins {
		name := p.Name()
		entry, configured := m.pluginConfigs[name]

		// If config section exists, respect enabled flag.
		// If no config section, load the plugin with default (empty) config.
		if configured && !entry.IsEnabled() {
			m.logger.Info("plugin disabled", "plugin", name)
			continue
		}

		toInit = append(toInit, p)
	}

	if len(toInit) == 0 {
		m.logger.Info("no plugins to initialize")
		return nil
	}

	var initialized []Plugin
	var infos []Info

	for _, p := range toInit {
		name := p.Name()
		entry := m.pluginConfigs[name]
		pluginCfg := entry.Config
		if pluginCfg == nil {
			pluginCfg = make(map[string]any)
		}

		pctx := PluginContext{
			Logger: m.logger.With("plugin", name),
			Config: pluginCfg,
			Server: m.services,
		}

		// Apply init timeout if configured.
		initCtx := ctx
		if m.initTimeout > 0 {
			var cancel context.CancelFunc
			initCtx, cancel = context.WithTimeout(ctx, m.initTimeout)
			defer cancel() //nolint:gocritic // deferInLoop: cancel must run; each is idempotent
		}

		m.logger.Info("initializing plugin",
			"plugin", name,
			"version", p.Version(),
			"types", PluginTypes(p),
		)

		if err := p.Init(initCtx, pctx); err != nil {
			// Shut down already-initialized plugins in reverse order.
			_ = m.closePlugins(initialized)
			return fmt.Errorf("plugin %q init failed: %w", name, err)
		}

		initialized = append(initialized, p)
		info := PluginInfo(p)
		infos = append(infos, info)

		// Auto-register tools from ToolProvider plugins.
		if tp, ok := p.(ToolProvider); ok {
			tools := tp.Tools()
			for _, t := range tools {
				if err := m.services.ToolRegistry.Register(t); err != nil {
					_ = m.closePlugins(initialized)
					return fmt.Errorf("plugin %q: register tool %q: %w", name, t.Definition().Name, err)
				}
				m.logger.Info("registered plugin tool",
					"plugin", name,
					"tool", t.Definition().Name,
				)
			}
		}

		// Auto-register resources from ResourceProvider plugins.
		if rp, ok := p.(ResourceProvider); ok && m.services.ResourceRegistry != nil {
			resources := rp.Resources()
			for _, r := range resources {
				if err := m.services.ResourceRegistry.Register(r); err != nil {
					_ = m.closePlugins(initialized)
					return fmt.Errorf("plugin %q: register resource %q: %w", name, r.Definition().URI, err)
				}
				m.logger.Info("registered plugin resource",
					"plugin", name,
					"resource", r.Definition().URI,
				)
			}
		}

		// Auto-register prompts from PromptProvider plugins.
		if pp, ok := p.(PromptProvider); ok && m.services.PromptRegistry != nil {
			prompts := pp.Prompts()
			for _, pr := range prompts {
				if err := m.services.PromptRegistry.Register(pr); err != nil {
					_ = m.closePlugins(initialized)
					return fmt.Errorf("plugin %q: register prompt %q: %w", name, pr.Definition().Name, err)
				}
				m.logger.Info("registered plugin prompt",
					"plugin", name,
					"prompt", pr.Definition().Name,
				)
			}
		}

		m.logger.Info("plugin initialized",
			"plugin", name,
			"version", p.Version(),
		)
	}

	m.mu.Lock()
	m.initialized = initialized
	m.infos = infos
	m.mu.Unlock()

	// Start periodic health checks if configured.
	if m.healthInterval > 0 && len(initialized) > 0 {
		m.startHealthChecks()
	}

	m.logger.Info("plugin initialization complete", "count", len(initialized))
	return nil
}

// Close shuts down all initialized plugins in reverse order.
// Returns the first error encountered but attempts to close all plugins.
func (m *Manager) Close() error {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return ErrNotStarted
	}

	// Stop health checks.
	if m.healthDone != nil {
		close(m.healthDone)
		m.healthDone = nil
	}

	initialized := m.initialized
	m.initialized = nil
	m.infos = nil
	m.started = false
	m.mu.Unlock()

	return m.closePlugins(initialized)
}

// closePlugins shuts down plugins in reverse order.
func (m *Manager) closePlugins(plugins []Plugin) error {
	var firstErr error
	for i := len(plugins) - 1; i >= 0; i-- {
		p := plugins[i]
		m.logger.Info("closing plugin", "plugin", p.Name())
		if err := p.Close(); err != nil {
			m.logger.Error("plugin close error",
				"plugin", p.Name(),
				"error", err,
			)
			if firstErr == nil {
				firstErr = fmt.Errorf("plugin %q close: %w", p.Name(), err)
			}
		}
	}
	return firstErr
}

// Plugins returns metadata for all initialized plugins.
func (m *Manager) Plugins() []Info {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]Info, len(m.infos))
	copy(result, m.infos)
	return result
}

// AuthProviders returns all auth providers from initialized AuthProvider plugins.
func (m *Manager) AuthProviders() []auth.AuthProvider {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var providers []auth.AuthProvider
	for _, p := range m.initialized {
		if ap, ok := p.(AuthProvider); ok {
			providers = append(providers, ap.AuthProviders()...)
		}
	}
	return providers
}

// PolicyEngines returns all policy engines from initialized PolicyProvider plugins.
func (m *Manager) PolicyEngines() []authz.PolicyEngine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var engines []authz.PolicyEngine
	for _, p := range m.initialized {
		if pp, ok := p.(PolicyProvider); ok {
			engines = append(engines, pp.PolicyEngines()...)
		}
	}
	return engines
}

// Middleware returns all middleware from initialized MiddlewareProvider plugins.
func (m *Manager) Middleware() []func(http.Handler) http.Handler {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var mws []func(http.Handler) http.Handler
	for _, p := range m.initialized {
		if mp, ok := p.(MiddlewareProvider); ok {
			mws = append(mws, mp.Middleware()...)
		}
	}
	return mws
}

// HealthCheck runs health checks on all initialized plugins.
// Returns a map of plugin name → error (nil means healthy).
func (m *Manager) HealthCheck(ctx context.Context) map[string]error {
	m.mu.RLock()
	plugins := make([]Plugin, len(m.initialized))
	copy(plugins, m.initialized)
	m.mu.RUnlock()

	results := make(map[string]error, len(plugins))
	for _, p := range plugins {
		results[p.Name()] = p.Health(ctx)
	}
	return results
}

// startHealthChecks starts a background goroutine that periodically
// checks plugin health and logs warnings for unhealthy plugins.
func (m *Manager) startHealthChecks() {
	m.healthDone = make(chan struct{})
	done := m.healthDone // capture locally to avoid racing with Close()
	go func() {
		ticker := time.NewTicker(m.healthInterval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				ctx, cancel := context.WithTimeout(context.Background(), m.healthInterval/2)
				results := m.HealthCheck(ctx)
				cancel()
				for name, err := range results {
					if err != nil {
						m.logger.Warn("plugin unhealthy",
							"plugin", name,
							"error", err,
						)
					}
				}
			}
		}
	}()
}

// ToolCount returns the number of tools provided by all initialized ToolProvider plugins.
func (m *Manager) ToolCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	for _, p := range m.initialized {
		if tp, ok := p.(ToolProvider); ok {
			count += len(tp.Tools())
		}
	}
	return count
}
