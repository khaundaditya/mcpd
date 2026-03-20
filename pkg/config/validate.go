package config

import (
	"fmt"
	"net"
	"strings"
)

// ValidationError collects multiple configuration errors.
type ValidationError struct {
	Errors []string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("config validation failed:\n  - %s", strings.Join(e.Errors, "\n  - "))
}

// add appends an error message.
func (e *ValidationError) add(format string, args ...any) {
	e.Errors = append(e.Errors, fmt.Sprintf(format, args...))
}

// Validate checks a Config for semantic errors.
// Returns nil if valid, or a *ValidationError with all problems.
func Validate(cfg *Config) error {
	ve := &ValidationError{}

	validateServer(cfg, ve)
	validateTransport(cfg, ve)
	validateAuth(cfg, ve)
	validateAuthz(cfg, ve)
	validateRateLimit(cfg, ve)
	validatePlugins(cfg, ve)
	validateConnectors(cfg, ve)
	validateLogging(cfg, ve)
	validateMetrics(cfg, ve)
	validateTools(cfg, ve)
	validateTenancy(cfg, ve)

	if len(ve.Errors) > 0 {
		return ve
	}
	return nil
}

func validateServer(cfg *Config, ve *ValidationError) {
	if cfg.Server.Name == "" {
		ve.add("server.name is required")
	}

	if cfg.Server.Address == "" {
		ve.add("server.address is required")
	} else {
		// Validate it looks like a valid listen address
		_, _, err := net.SplitHostPort(cfg.Server.Address)
		if err != nil {
			ve.add("server.address %q is not a valid host:port: %v", cfg.Server.Address, err)
		}
	}

	if cfg.Server.ShutdownTimeout.Duration < 0 {
		ve.add("server.shutdown_timeout must be non-negative")
	}

	if cfg.Server.ReadTimeout.Duration < 0 {
		ve.add("server.read_timeout must be non-negative")
	}

	if cfg.Server.MaxBodySize < 0 {
		ve.add("server.max_body_size must be non-negative")
	}

	if cfg.Server.MaxBodySize > 100<<20 { // 100MB sanity cap
		ve.add("server.max_body_size exceeds 100MB maximum (%d)", cfg.Server.MaxBodySize)
	}
}

func validateTransport(cfg *Config, ve *ValidationError) {
	switch cfg.Transport.Type {
	case "http", "websocket", "stdio":
		// ok
	case "":
		ve.add("transport.type is required")
	default:
		ve.add("transport.type %q is not supported (use http, websocket, or stdio)", cfg.Transport.Type)
	}

	if cfg.Transport.Path == "" {
		ve.add("transport.path is required")
	} else if !strings.HasPrefix(cfg.Transport.Path, "/") {
		ve.add("transport.path must start with /")
	}

	if cfg.Transport.TLS.Enabled {
		if cfg.Transport.TLS.CertFile == "" {
			ve.add("transport.tls.cert_file is required when TLS is enabled")
		}
		if cfg.Transport.TLS.KeyFile == "" {
			ve.add("transport.tls.key_file is required when TLS is enabled")
		}
		switch cfg.Transport.TLS.MinVersion {
		case "1.2", "1.3", "":
			// ok
		default:
			ve.add("transport.tls.min_version must be \"1.2\" or \"1.3\" (got %q)", cfg.Transport.TLS.MinVersion)
		}
		switch cfg.Transport.TLS.ClientAuth {
		case "", "none", "request", "require":
			// ok
		default:
			ve.add("transport.tls.client_auth must be none, request, or require (got %q)", cfg.Transport.TLS.ClientAuth)
		}
	}

	if cfg.Transport.CORS.Enabled {
		if len(cfg.Transport.CORS.AllowedOrigins) == 0 {
			ve.add("transport.cors.allowed_origins must not be empty when CORS is enabled")
		}
		if cfg.Transport.CORS.MaxAge < 0 {
			ve.add("transport.cors.max_age must be non-negative")
		}
	}
}

func validateLogging(cfg *Config, ve *ValidationError) {
	switch strings.ToLower(cfg.Logging.Level) {
	case "debug", "info", "warn", "error", "":
		// ok
	default:
		ve.add("logging.level %q is not valid (use debug, info, warn, or error)", cfg.Logging.Level)
	}

	switch strings.ToLower(cfg.Logging.Format) {
	case "json", "text", "":
		// ok
	default:
		ve.add("logging.format %q is not valid (use json or text)", cfg.Logging.Format)
	}
}

func validateMetrics(cfg *Config, ve *ValidationError) {
	if cfg.Metrics.Enabled && cfg.Metrics.Path == "" {
		ve.add("metrics.path is required when metrics are enabled")
	}
	if cfg.Metrics.Path != "" && !strings.HasPrefix(cfg.Metrics.Path, "/") {
		ve.add("metrics.path must start with /")
	}
}

func validateTools(cfg *Config, ve *ValidationError) {
	if cfg.Tools.DefaultTimeout.Duration < 0 {
		ve.add("tools.default_timeout must be non-negative")
	}
	if cfg.Tools.MaxConcurrent < 0 {
		ve.add("tools.max_concurrent must be non-negative")
	}
	validateSandbox(&cfg.Tools.Sandbox, ve)
}

func validateSandbox(sc *SandboxConfig, ve *ValidationError) {
	if !sc.Enabled {
		return
	}

	switch sc.DefaultPolicy {
	case "", "unrestricted", "restricted":
		// valid
	default:
		ve.add("tools.sandbox.default_policy must be 'unrestricted' or 'restricted'")
	}

	if sc.MaxMemoryBytes < 0 {
		ve.add("tools.sandbox.max_memory_bytes must be non-negative")
	}
	if sc.MaxOutputBytes < 0 {
		ve.add("tools.sandbox.max_output_bytes must be non-negative")
	}
	if sc.MaxDuration.Duration < 0 {
		ve.add("tools.sandbox.max_duration must be non-negative")
	}
	if sc.MaxGoroutines < 0 {
		ve.add("tools.sandbox.max_goroutines must be non-negative")
	}

	for name, override := range sc.ToolOverrides {
		if override.MaxMemoryBytes != nil && *override.MaxMemoryBytes < -1 {
			ve.add("tools.sandbox.tool_overrides[%s].max_memory_bytes must be >= -1", name)
		}
		if override.MaxOutputBytes != nil && *override.MaxOutputBytes < -1 {
			ve.add("tools.sandbox.tool_overrides[%s].max_output_bytes must be >= -1", name)
		}
		if override.MaxDuration != nil && override.MaxDuration.Duration < 0 {
			ve.add("tools.sandbox.tool_overrides[%s].max_duration must be non-negative", name)
		}
		if override.MaxGoroutines != nil && *override.MaxGoroutines < -1 {
			ve.add("tools.sandbox.tool_overrides[%s].max_goroutines must be >= -1", name)
		}
	}
}

func validateAuth(cfg *Config, ve *ValidationError) {
	if !cfg.Auth.Enabled {
		return
	}
	if len(cfg.Auth.Providers) == 0 {
		ve.add("auth.providers must not be empty when auth is enabled")
		return
	}
	for i, p := range cfg.Auth.Providers {
		switch p.Type {
		case "apikey":
			if len(p.APIKeys) == 0 {
				ve.add("auth.providers[%d] (apikey): api_keys must not be empty", i)
			}
			for j, k := range p.APIKeys {
				if k.Hash == "" {
					ve.add("auth.providers[%d].api_keys[%d]: hash is required", i, j)
				}
				if k.Subject == "" {
					ve.add("auth.providers[%d].api_keys[%d]: subject is required", i, j)
				}
			}
		case "jwt":
			if p.JWTSecret == "" {
				ve.add("auth.providers[%d] (jwt): jwt_secret is required", i)
			}
		case "oauth2":
			if p.IntrospectionURL == "" {
				ve.add("auth.providers[%d] (oauth2): introspection_url is required", i)
			}
			if p.ClientID == "" {
				ve.add("auth.providers[%d] (oauth2): client_id is required", i)
			}
		case "mtls":
			// mTLS has no required fields beyond tls.client_auth=require
			if !cfg.Transport.TLS.Enabled {
				ve.add("auth.providers[%d] (mtls): TLS must be enabled for mTLS", i)
			}
		default:
			ve.add("auth.providers[%d]: unknown type %q (use apikey, jwt, oauth2, or mtls)", i, p.Type)
		}
	}
}

func validateAuthz(cfg *Config, ve *ValidationError) {
	if !cfg.Authz.Enabled {
		return
	}
	switch cfg.Authz.DefaultPolicy {
	case "deny", "allow", "":
		// ok
	default:
		ve.add("authz.default_policy must be \"deny\" or \"allow\" (got %q)", cfg.Authz.DefaultPolicy)
	}
	if len(cfg.Authz.Roles) == 0 && len(cfg.Authz.Rules) == 0 {
		ve.add("authz: at least one role or rule must be defined when authz is enabled")
	}
	for i, r := range cfg.Authz.Roles {
		if r.Role == "" {
			ve.add("authz.roles[%d]: role name is required", i)
		}
		if len(r.Actions) == 0 {
			ve.add("authz.roles[%d] (%s): actions must not be empty", i, r.Role)
		}
		if len(r.Resources) == 0 {
			ve.add("authz.roles[%d] (%s): resources must not be empty", i, r.Role)
		}
	}
	for i, r := range cfg.Authz.Rules {
		if r.Name == "" {
			ve.add("authz.rules[%d]: name is required", i)
		}
		switch r.Effect {
		case "allow", "deny":
			// ok
		case "":
			ve.add("authz.rules[%d] (%s): effect is required", i, r.Name)
		default:
			ve.add("authz.rules[%d] (%s): effect must be \"allow\" or \"deny\" (got %q)", i, r.Name, r.Effect)
		}
		if len(r.Conditions) == 0 {
			ve.add("authz.rules[%d] (%s): at least one condition is required", i, r.Name)
		}
		for j, c := range r.Conditions {
			switch c.Type {
			case "role", "action", "resource", "claim", "ip", "time", "tenant", "auth_method", "attribute":
				// ok
			case "":
				ve.add("authz.rules[%d].conditions[%d]: type is required", i, j)
			default:
				ve.add("authz.rules[%d].conditions[%d]: unknown type %q", i, j, c.Type)
			}
		}
	}
}

func validateRateLimit(cfg *Config, ve *ValidationError) {
	if !cfg.RateLimit.Enabled {
		return
	}

	switch cfg.RateLimit.Strategy {
	case "token_bucket", "fixed_window", "sliding_window", "":
		// ok
	default:
		ve.add("rate_limit.strategy %q is not valid (use token_bucket, fixed_window, or sliding_window)", cfg.RateLimit.Strategy)
	}

	if len(cfg.RateLimit.Limits) == 0 {
		ve.add("rate_limit.limits must not be empty when rate limiting is enabled")
	}

	names := make(map[string]bool, len(cfg.RateLimit.Limits))
	for i, rule := range cfg.RateLimit.Limits {
		if rule.Name == "" {
			ve.add("rate_limit.limits[%d]: name is required", i)
		} else if names[rule.Name] {
			ve.add("rate_limit.limits[%d]: duplicate name %q", i, rule.Name)
		} else {
			names[rule.Name] = true
		}

		switch rule.Scope {
		case "global", "user", "tenant", "tool", "ip":
			// ok
		case "":
			ve.add("rate_limit.limits[%d] (%s): scope is required", i, rule.Name)
		default:
			ve.add("rate_limit.limits[%d] (%s): scope %q is not valid (use global, user, tenant, tool, or ip)", i, rule.Name, rule.Scope)
		}

		if rule.Rate <= 0 {
			ve.add("rate_limit.limits[%d] (%s): rate must be positive", i, rule.Name)
		}

		if rule.Window.Duration <= 0 {
			ve.add("rate_limit.limits[%d] (%s): window must be positive (e.g. \"1m\", \"1h\")", i, rule.Name)
		}

		if rule.Burst < 0 {
			ve.add("rate_limit.limits[%d] (%s): burst must be non-negative", i, rule.Name)
		}

		if rule.Strategy != "" {
			switch rule.Strategy {
			case "token_bucket", "fixed_window", "sliding_window":
				// ok
			default:
				ve.add("rate_limit.limits[%d] (%s): strategy %q is not valid", i, rule.Name, rule.Strategy)
			}
		}
	}
}

func validatePlugins(cfg *Config, ve *ValidationError) {
	if cfg.Plugins.HealthCheckInterval.Duration < 0 {
		ve.add("plugins.health_check_interval must be non-negative")
	}
	if cfg.Plugins.InitTimeout.Duration < 0 {
		ve.add("plugins.init_timeout must be non-negative")
	}
	seen := make(map[string]bool)
	for name := range cfg.Plugins.Entries {
		if name == "" {
			ve.add("plugins.entries: empty plugin name")
			continue
		}
		if seen[name] {
			ve.add("plugins.entries: duplicate plugin name %q", name)
		}
		seen[name] = true
	}
}

func validateConnectors(cfg *Config, ve *ValidationError) {
	seen := make(map[string]bool)
	for i, entry := range cfg.Connectors.Connectors {
		if entry.Name == "" {
			ve.add("connectors.entries[%d]: name is required", i)
			continue
		}
		if seen[entry.Name] {
			ve.add("connectors.entries: duplicate connector name %q", entry.Name)
		}
		seen[entry.Name] = true

		switch entry.Type {
		case "http":
			if entry.BaseURL == "" {
				ve.add("connectors.entries[%s]: base_url is required for http connector", entry.Name)
			}
		case "filesystem":
			if entry.RootDir == "" {
				ve.add("connectors.entries[%s]: root_dir is required for filesystem connector", entry.Name)
			}
		case "":
			ve.add("connectors.entries[%s]: type is required", entry.Name)
		default:
			ve.add("connectors.entries[%s]: unknown type %q (supported: http, filesystem)", entry.Name, entry.Type)
		}
	}
}

func validateTenancy(cfg *Config, ve *ValidationError) {
	if !cfg.Tenancy.Enabled {
		return
	}
	switch cfg.Tenancy.Method {
	case "", "claim", "header", "both":
		// ok
	default:
		ve.add("tenancy.method must be one of: claim, header, both")
	}
	switch cfg.Tenancy.ToolIsolation {
	case "", "shared", "isolated", "overlay":
		// ok
	default:
		ve.add("tenancy.tool_isolation must be one of: shared, isolated, overlay")
	}
	if cfg.Tenancy.Quota != nil {
		if cfg.Tenancy.Quota.MaxCallsPerWindow < 0 {
			ve.add("tenancy.quota.max_calls_per_window must be non-negative")
		}
		if cfg.Tenancy.Quota.Window.Duration < 0 {
			ve.add("tenancy.quota.window must be non-negative")
		}
	}
	for name, override := range cfg.Tenancy.TenantOverrides {
		if override.RateLimitMultiplier < 0 {
			ve.add("tenancy.tenant_overrides[%s].rate_limit_multiplier must be non-negative", name)
		}
	}
}
