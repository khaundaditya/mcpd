// Package config provides typed configuration loading, validation, environment
// variable substitution, and file-watch–based hot-reload for mcpd.
//
// # Loading Configuration
//
// Load from a YAML file:
//
//	cfg, err := config.Load("mcpd.yaml")
//
// Use defaults (no file):
//
//	cfg := config.Default()
//
// # Environment Variable Substitution
//
// YAML values may reference environment variables:
//
//	address: "${MCPD_ADDR:-:8080}"   # with default
//	secret: "${JWT_SECRET}"            # required
//
// # Validation
//
// Validate checks all sections for consistency:
//
//	if err := config.Validate(cfg); err != nil { ... }
//
// Per-section validators check auth provider types, authz role definitions,
// rate limit strategies, tenancy settings, and more.
//
// # Hot Reload
//
// Watch a config file for changes and receive callbacks:
//
//	watcher, err := config.NewWatcher(path, func(newCfg *Config, err error) {
//	    if err != nil { log.Error("reload failed", "error", err); return }
//	    // apply new config
//	})
//	defer watcher.Close()
//
// # Configuration Sections
//
// The [Config] struct contains these sections:
//
//   - [ServerConfig] — server name, address, timeouts, body size
//   - [TransportConfig] — transport type, TLS, CORS
//   - [AuthConfig] — authentication providers (API key, JWT, OAuth2, mTLS)
//   - [AuthzConfig] — RBAC roles, ABAC rules, default policy
//   - [RateLimitConfig] — rate limiting strategy, scopes, rules
//   - [PluginsConfig] — plugin system settings, per-plugin entries
//   - [ConnectorsConfig] — external system connectors
//   - [LoggingConfig] — log level, format, PII redaction
//   - [MetricsConfig] — Prometheus metrics endpoint
//   - [ToolsConfig] — tool execution timeout, sandbox settings
//   - [TenancyConfig] — multi-tenancy identification, isolation, quotas
//
// # Duration Type
//
// The [Duration] wrapper supports human-readable durations in YAML
// (e.g. "30s", "5m", "1h30m").
package config
