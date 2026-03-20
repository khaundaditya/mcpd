package plugin

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mcp-framework/mcpd/pkg/auth"
	"github.com/mcp-framework/mcpd/pkg/authz"
	"github.com/mcp-framework/mcpd/pkg/engine"
)

// Plugin is the core interface that all plugins must implement.
// Plugins are self-contained extensions that can provide tools,
// authentication providers, policy engines, or middleware.
//
// Implementations must be safe for concurrent use after Init returns.
type Plugin interface {
	// Name returns the unique identifier for this plugin.
	// Names must be stable across restarts (used as config keys).
	Name() string

	// Version returns the plugin's semantic version (e.g. "1.2.3").
	Version() string

	// Init initializes the plugin with the given context.
	// Called once during server startup. Plugins should validate their
	// configuration and establish any connections here.
	// Returning an error aborts server startup.
	Init(ctx context.Context, pctx PluginContext) error

	// Health returns nil if the plugin is operating normally.
	// Called periodically by the health check system.
	Health(ctx context.Context) error

	// Close performs graceful shutdown. Release resources, close connections.
	// Called during server shutdown in reverse-init order.
	Close() error
}

// PluginContext carries dependencies injected into plugins during Init.
// It provides access to the logger, configuration, and server services
// that plugins may need.
type PluginContext struct {
	// Logger is a structured logger scoped to the plugin's name.
	Logger *slog.Logger

	// Config is the per-plugin configuration map from the YAML config.
	// Empty map if no config is provided for this plugin.
	Config map[string]any

	// Server provides access to server-level services.
	Server ServerServices
}

// ServerServices exposes server capabilities to plugins.
// This is a narrow interface to prevent plugins from having
// unrestricted access to server internals.
type ServerServices struct {
	// ToolRegistry allows plugins to register/unregister tools dynamically.
	ToolRegistry *engine.Registry

	// ResourceRegistry allows plugins to register/unregister resources.
	ResourceRegistry *engine.ResourceRegistry

	// PromptRegistry allows plugins to register/unregister prompts.
	PromptRegistry *engine.PromptRegistry
}

// ─── Capability interfaces ──────────────────────────────────────────────────
// Plugins implement one or more of these to declare what they provide.

// ToolProvider is implemented by plugins that supply MCP tools.
// Tools are registered into the engine.Registry during Init, but
// this interface allows the Manager to introspect plugin capabilities
// and to call Tools() for declarative registration.
type ToolProvider interface {
	Plugin

	// Tools returns the set of tools this plugin provides.
	// Called after Init. The Manager registers them automatically.
	Tools() []engine.Tool
}

// AuthProvider is implemented by plugins that supply authentication providers.
type AuthProvider interface {
	Plugin

	// AuthProviders returns the authentication provider(s) this plugin supplies.
	// Called after Init. The Manager wires them into the auth middleware.
	AuthProviders() []auth.AuthProvider
}

// PolicyProvider is implemented by plugins that supply authorization policy engines.
type PolicyProvider interface {
	Plugin

	// PolicyEngines returns the policy engine(s) this plugin supplies.
	// Called after Init. The Manager wires them into the authz chain.
	PolicyEngines() []authz.PolicyEngine
}

// MiddlewareProvider is implemented by plugins that supply HTTP middleware.
type MiddlewareProvider interface {
	Plugin

	// Middleware returns ordered middleware handlers this plugin provides.
	// Called after Init. The Manager inserts them into the HTTP chain.
	Middleware() []func(http.Handler) http.Handler
}

// ResourceProvider is implemented by plugins that supply MCP resources.
type ResourceProvider interface {
	Plugin

	// Resources returns the set of resources this plugin provides.
	// Called after Init. The Manager registers them automatically.
	Resources() []engine.Resource
}

// PromptProvider is implemented by plugins that supply MCP prompts.
type PromptProvider interface {
	Plugin

	// Prompts returns the set of prompts this plugin provides.
	// Called after Init. The Manager registers them automatically.
	Prompts() []engine.Prompt
}

// ─── Plugin metadata ────────────────────────────────────────────────────────

// Info holds metadata about a registered plugin, used for logging and
// introspection.
type Info struct {
	Name    string   `json:"name"`
	Version string   `json:"version"`
	Types   []string `json:"types"` // e.g. ["tool", "auth", "policy", "middleware"]
}

// PluginTypes returns the capability type strings for a plugin.
func PluginTypes(p Plugin) []string {
	var types []string
	if _, ok := p.(ToolProvider); ok {
		types = append(types, "tool")
	}
	if _, ok := p.(AuthProvider); ok {
		types = append(types, "auth")
	}
	if _, ok := p.(PolicyProvider); ok {
		types = append(types, "policy")
	}
	if _, ok := p.(MiddlewareProvider); ok {
		types = append(types, "middleware")
	}
	if _, ok := p.(ResourceProvider); ok {
		types = append(types, "resource")
	}
	if _, ok := p.(PromptProvider); ok {
		types = append(types, "prompt")
	}
	if len(types) == 0 {
		types = append(types, "base")
	}
	return types
}

// PluginInfo returns metadata for a registered plugin.
func PluginInfo(p Plugin) Info {
	return Info{
		Name:    p.Name(),
		Version: p.Version(),
		Types:   PluginTypes(p),
	}
}
