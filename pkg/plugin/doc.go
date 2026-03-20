// Package plugin provides a production-grade plugin system for extending the
// MCP server with custom tools, authentication providers, policy engines,
// and middleware.
//
// The plugin system follows the database/sql driver registration pattern:
// plugins register themselves at program init-time via [Register], and the
// server discovers them by name at startup. This enables both static
// (compile-time) and build-tag-gated plugin loading with zero reflection.
//
// # Plugin Interface
//
// Every plugin implements the core [Plugin] interface which provides:
//   - Identity (Name, Version)
//   - Lifecycle (Init, Close)
//   - Health checking (Health)
//
// Plugins additionally implement one or more capability interfaces to
// declare what they provide:
//   - [ToolProvider] — registers MCP tools with the engine
//   - [AuthProvider] — supplies authentication providers
//   - [PolicyProvider] — supplies authorization policy engines
//   - [MiddlewareProvider] — supplies HTTP middleware
//
// # Registration
//
// Plugins register themselves in init() functions:
//
//	func init() {
//	    plugin.Register(&myPlugin{})
//	}
//
// # Lifecycle
//
// The [Manager] handles plugin lifecycle in dependency-safe order:
//
//  1. Init — called with [PluginContext] carrying logger, config, and services
//  2. Health — polled periodically; unhealthy plugins are logged
//  3. Close — called in reverse-init order during graceful shutdown
//
// # Configuration
//
// Per-plugin configuration is injected via [PluginContext.Config], populated
// from the YAML config file's plugins section:
//
//	plugins:
//	  my-plugin:
//	    enabled: true
//	    config:
//	      key: value
package plugin
