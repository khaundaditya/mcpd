// Package config provides typed configuration loading, validation, environment
// variable substitution, and file-watch–based hot-reload for mcpd.
//
// Usage:
//
//	cfg, err := config.Load("config.yaml")
//	cfg, err := config.LoadWithDefaults()   // uses defaults, no file
//
// Environment variables may be referenced in YAML values:
//
//	address: "${MCPD_ADDR:-:8080}"
package config

import "time"

// Config is the top-level mcpd configuration.
type Config struct {
	Server     ServerConfig     `yaml:"server"     json:"server"`
	Transport  TransportConfig  `yaml:"transport"  json:"transport"`
	Auth       AuthConfig       `yaml:"auth"       json:"auth"`
	Authz      AuthzConfig      `yaml:"authz"      json:"authz"`
	RateLimit  RateLimitConfig  `yaml:"rate_limit"  json:"rate_limit"`
	Plugins    PluginsConfig    `yaml:"plugins"    json:"plugins"`
	Connectors ConnectorsConfig `yaml:"connectors" json:"connectors"`
	Logging    LoggingConfig    `yaml:"logging"    json:"logging"`
	Metrics    MetricsConfig    `yaml:"metrics"    json:"metrics"`
	Tools      ToolsConfig      `yaml:"tools"      json:"tools"`
	Tenancy    TenancyConfig    `yaml:"tenancy"    json:"tenancy"`
}

// ServerConfig controls the core server behaviour.
type ServerConfig struct {
	// Name is the server name returned in MCP initialize.
	Name string `yaml:"name" json:"name"`

	// Address to bind (host:port). Default ":8080".
	Address string `yaml:"address" json:"address"`

	// ShutdownTimeout is the maximum time for in-flight requests to complete
	// during graceful shutdown.
	ShutdownTimeout Duration `yaml:"shutdown_timeout" json:"shutdown_timeout"`

	// ReadTimeout is the maximum duration for reading an entire request.
	ReadTimeout Duration `yaml:"read_timeout" json:"read_timeout"`

	// WriteTimeout is the maximum duration before timing out writes of the response.
	WriteTimeout Duration `yaml:"write_timeout" json:"write_timeout"`

	// IdleTimeout is the maximum time to wait for the next request when keep-alives are enabled.
	IdleTimeout Duration `yaml:"idle_timeout" json:"idle_timeout"`

	// MaxBodySize is the maximum request body size in bytes.
	MaxBodySize int64 `yaml:"max_body_size" json:"max_body_size"`
}

// TransportConfig controls transport layer settings.
type TransportConfig struct {
	// Type is the transport type: "http", "websocket", "stdio".
	Type string `yaml:"type" json:"type"`

	// Path is the HTTP endpoint path for the MCP protocol.
	Path string `yaml:"path" json:"path"`

	// TLS configures TLS termination.
	TLS TLSConfig `yaml:"tls" json:"tls"`

	// CORS configures Cross-Origin Resource Sharing.
	CORS CORSConfig `yaml:"cors" json:"cors"`
}

// TLSConfig controls TLS settings.
type TLSConfig struct {
	Enabled    bool   `yaml:"enabled"     json:"enabled"`
	CertFile   string `yaml:"cert_file"   json:"cert_file"`
	KeyFile    string `yaml:"key_file"    json:"key_file"`
	CAFile     string `yaml:"ca_file"     json:"ca_file"`
	MinVersion string `yaml:"min_version" json:"min_version"`
	// ClientAuth controls mTLS: "none", "request", "require".
	ClientAuth string `yaml:"client_auth" json:"client_auth"`
}

// CORSConfig controls CORS settings.
type CORSConfig struct {
	Enabled        bool     `yaml:"enabled"         json:"enabled"`
	AllowedOrigins []string `yaml:"allowed_origins" json:"allowed_origins"`
	AllowedMethods []string `yaml:"allowed_methods" json:"allowed_methods"`
	AllowedHeaders []string `yaml:"allowed_headers" json:"allowed_headers"`
	MaxAge         int      `yaml:"max_age"         json:"max_age"`
}

// LoggingConfig controls structured logging.
type LoggingConfig struct {
	// Level: "debug", "info", "warn", "error".
	Level string `yaml:"level" json:"level"`

	// Format: "json", "text".
	Format string `yaml:"format" json:"format"`

	// RedactPatterns are regex patterns for PII/secret redaction.
	RedactPatterns []string `yaml:"redact_patterns" json:"redact_patterns"`

	// AddSource adds source file/line to log entries.
	AddSource bool `yaml:"add_source" json:"add_source"`
}

// MetricsConfig controls metrics exposition.
type MetricsConfig struct {
	Enabled     bool   `yaml:"enabled"      json:"enabled"`
	Path        string `yaml:"path"         json:"path"`
	RequireAuth bool   `yaml:"require_auth" json:"require_auth"`
}

// AuthConfig controls authentication settings.
type AuthConfig struct {
	// Enabled toggles authentication. When false, all requests are anonymous.
	Enabled bool `yaml:"enabled" json:"enabled"`

	// Providers is the ordered list of authentication providers.
	// The first provider to succeed authenticates the request.
	Providers []AuthProviderConfig `yaml:"providers" json:"providers"`

	// SkipPaths are URL paths that bypass authentication (e.g. health checks).
	SkipPaths []string `yaml:"skip_paths" json:"skip_paths"`

	// AllowAnonymous allows unauthenticated requests to pass through.
	// Identity will be nil in the context but the request won't be rejected.
	AllowAnonymous bool `yaml:"allow_anonymous" json:"allow_anonymous"`
}

// AuthProviderConfig configures a single authentication provider.
type AuthProviderConfig struct {
	// Type is the provider type: "apikey", "jwt", "oauth2", "mtls".
	Type string `yaml:"type" json:"type"`

	// --- API Key settings ---

	// APIKeys is a list of pre-hashed API key entries.
	APIKeys []APIKeyEntryConfig `yaml:"api_keys" json:"api_keys,omitempty"`

	// APIKeyPrefix is the required prefix for API keys (e.g. "mcpd_").
	APIKeyPrefix string `yaml:"api_key_prefix" json:"api_key_prefix,omitempty"`

	// --- JWT settings ---

	// JWTSecret is the HS256 signing secret (base64 or plaintext).
	JWTSecret string `yaml:"jwt_secret" json:"jwt_secret,omitempty"`

	// JWTIssuer is the required "iss" claim value.
	JWTIssuer string `yaml:"jwt_issuer" json:"jwt_issuer,omitempty"`

	// JWTAudience is the required "aud" claim value.
	JWTAudience string `yaml:"jwt_audience" json:"jwt_audience,omitempty"`

	// --- OAuth2 settings ---

	// IntrospectionURL is the OAuth2 token introspection endpoint (RFC 7662).
	IntrospectionURL string `yaml:"introspection_url" json:"introspection_url,omitempty"`

	// ClientID for authenticating to the introspection endpoint.
	ClientID string `yaml:"client_id" json:"client_id,omitempty"`

	// ClientSecret for authenticating to the introspection endpoint.
	ClientSecret string `yaml:"client_secret" json:"client_secret,omitempty"`

	// RequiredScopes are OAuth2 scopes that must be present.
	RequiredScopes []string `yaml:"required_scopes" json:"required_scopes,omitempty"`

	// --- mTLS settings ---

	// AllowedCNs restricts mTLS to specific Common Names.
	AllowedCNs []string `yaml:"allowed_cns" json:"allowed_cns,omitempty"`

	// AllowedOUs restricts mTLS to specific Organizational Units.
	AllowedOUs []string `yaml:"allowed_ous" json:"allowed_ous,omitempty"`
}

// APIKeyEntryConfig represents a pre-configured API key entry in config.
type APIKeyEntryConfig struct {
	// Hash is the SHA-256 hex hash of the API key.
	Hash string `yaml:"hash" json:"hash"`

	// Subject is the identity associated with this key.
	Subject string `yaml:"subject" json:"subject"`

	// Roles are the roles granted to this key.
	Roles []string `yaml:"roles" json:"roles,omitempty"`
}

// ToolsConfig controls the tool execution engine.
type ToolsConfig struct {
	// DefaultTimeout is the maximum execution time per tool call.
	DefaultTimeout Duration `yaml:"default_timeout" json:"default_timeout"`

	// MaxConcurrent limits concurrent tool executions (0 = unlimited).
	MaxConcurrent int `yaml:"max_concurrent" json:"max_concurrent"`

	// Sandbox configures the sandbox execution environment.
	Sandbox SandboxConfig `yaml:"sandbox" json:"sandbox"`
}

// SandboxConfig controls the sandbox execution environment for tools.
type SandboxConfig struct {
	// Enabled toggles sandbox enforcement globally. Default: false.
	Enabled bool `yaml:"enabled" json:"enabled"`

	// DefaultPolicy names the default sandbox policy: "unrestricted" or "restricted".
	// "unrestricted" = no limits (default when sandbox is enabled).
	// "restricted" = conservative defaults (256MB mem, no network, read-only FS).
	DefaultPolicy string `yaml:"default_policy" json:"default_policy"`

	// MaxMemoryBytes is the default memory limit (0 = unlimited).
	MaxMemoryBytes int64 `yaml:"max_memory_bytes" json:"max_memory_bytes"`

	// MaxOutputBytes is the default output size limit (0 = unlimited).
	MaxOutputBytes int64 `yaml:"max_output_bytes" json:"max_output_bytes"`

	// MaxDuration overrides executor timeout inside the sandbox.
	MaxDuration Duration `yaml:"max_duration" json:"max_duration"`

	// AllowNetwork controls default network access.
	AllowNetwork *bool `yaml:"allow_network" json:"allow_network"`

	// AllowedHosts is the default host whitelist (empty = all).
	AllowedHosts []string `yaml:"allowed_hosts" json:"allowed_hosts,omitempty"`

	// DeniedHosts is the default host blacklist.
	DeniedHosts []string `yaml:"denied_hosts" json:"denied_hosts,omitempty"`

	// AllowedPorts is the default port whitelist (empty = all).
	AllowedPorts []int `yaml:"allowed_ports" json:"allowed_ports,omitempty"`

	// MaxGoroutines limits goroutines per execution (0 = unlimited).
	MaxGoroutines int `yaml:"max_goroutines" json:"max_goroutines"`

	// Filesystem controls default filesystem policy.
	Filesystem *SandboxFilesystemConfig `yaml:"filesystem" json:"filesystem,omitempty"`

	// ToolOverrides provides per-tool sandbox policy overrides.
	ToolOverrides map[string]SandboxToolOverride `yaml:"tool_overrides" json:"tool_overrides,omitempty"`
}

// SandboxFilesystemConfig controls filesystem access for sandboxed tools.
type SandboxFilesystemConfig struct {
	// ReadOnly prevents write operations. Default: false.
	ReadOnly bool `yaml:"read_only" json:"read_only"`

	// AllowedPaths are path prefixes the tool can access.
	AllowedPaths []string `yaml:"allowed_paths" json:"allowed_paths,omitempty"`

	// DeniedPaths are path prefixes the tool cannot access.
	DeniedPaths []string `yaml:"denied_paths" json:"denied_paths,omitempty"`

	// AllowTempDir allows access to the system temp directory.
	AllowTempDir bool `yaml:"allow_temp_dir" json:"allow_temp_dir"`
}

// SandboxToolOverride provides per-tool sandbox policy overrides.
type SandboxToolOverride struct {
	// MaxMemoryBytes overrides the memory limit for this tool. -1 = unlimited.
	MaxMemoryBytes *int64 `yaml:"max_memory_bytes" json:"max_memory_bytes,omitempty"`

	// MaxOutputBytes overrides the output limit for this tool. -1 = unlimited.
	MaxOutputBytes *int64 `yaml:"max_output_bytes" json:"max_output_bytes,omitempty"`

	// MaxDuration overrides the timeout for this tool.
	MaxDuration *Duration `yaml:"max_duration" json:"max_duration,omitempty"`

	// AllowNetwork overrides network access for this tool.
	AllowNetwork *bool `yaml:"allow_network" json:"allow_network,omitempty"`

	// AllowedHosts overrides the host whitelist for this tool.
	AllowedHosts []string `yaml:"allowed_hosts" json:"allowed_hosts,omitempty"`

	// MaxGoroutines overrides the goroutine limit for this tool.
	MaxGoroutines *int `yaml:"max_goroutines" json:"max_goroutines,omitempty"`

	// Filesystem overrides filesystem policy for this tool.
	Filesystem *SandboxFilesystemConfig `yaml:"filesystem" json:"filesystem,omitempty"`
}

// AuthzConfig controls authorization and policy engine settings.
type AuthzConfig struct {
	// Enabled toggles authorization checks. When false, all authenticated requests are allowed.
	Enabled bool `yaml:"enabled" json:"enabled"`

	// DefaultPolicy is the default decision when no rule matches: "deny" (default) or "allow".
	DefaultPolicy string `yaml:"default_policy" json:"default_policy"`

	// Roles defines RBAC role-to-permission mappings.
	Roles []RoleConfig `yaml:"roles" json:"roles,omitempty"`

	// Rules defines ABAC rules evaluated in priority order.
	Rules []RuleConfig `yaml:"rules" json:"rules,omitempty"`

	// SuperRoles are roles that bypass all authorization checks.
	SuperRoles []string `yaml:"super_roles" json:"super_roles,omitempty"`
}

// RoleConfig defines RBAC permissions for a single role.
type RoleConfig struct {
	// Role is the role name matching the identity's "roles" claim.
	Role string `yaml:"role" json:"role"`

	// Actions are allowed MCP actions (e.g. "tools/call", "tools/list", "*").
	Actions []string `yaml:"actions" json:"actions"`

	// Resources are allowed resource names (tool names, "*", "prefix:*").
	Resources []string `yaml:"resources" json:"resources"`
}

// RuleConfig defines a single ABAC rule.
type RuleConfig struct {
	// Name identifies this rule for logging.
	Name string `yaml:"name" json:"name"`

	// Effect is "allow" or "deny".
	Effect string `yaml:"effect" json:"effect"`

	// Priority controls evaluation order (lower = first). Default 0.
	Priority int `yaml:"priority" json:"priority"`

	// Conditions are all evaluated with AND logic.
	Conditions []ConditionConfig `yaml:"conditions" json:"conditions"`
}

// ConditionConfig defines a single ABAC condition.
type ConditionConfig struct {
	// Type: "role", "action", "resource", "claim", "ip", "time", "tenant", "auth_method", "attribute".
	Type string `yaml:"type" json:"type"`

	// Key is used for claim/attribute conditions.
	Key string `yaml:"key" json:"key,omitempty"`

	// Operator: "eq", "neq", "contains", "not_contains", "in", "not_in", "matches".
	Operator string `yaml:"operator" json:"operator,omitempty"`

	// Value is the expected value.
	Value string `yaml:"value" json:"value,omitempty"`

	// Values is used for multi-value operators (in, not_in).
	Values []string `yaml:"values" json:"values,omitempty"`
}

// RateLimitConfig controls rate limiting settings.
type RateLimitConfig struct {
	// Enabled toggles rate limiting globally.
	Enabled bool `yaml:"enabled" json:"enabled"`

	// Strategy is the rate limiting algorithm: "token_bucket", "fixed_window", "sliding_window".
	Strategy string `yaml:"strategy" json:"strategy"`

	// Limits defines one or more rate limit rules applied in order.
	Limits []RateLimitRule `yaml:"limits" json:"limits"`

	// SkipPaths are URL paths that bypass rate limiting (e.g. health checks).
	SkipPaths []string `yaml:"skip_paths" json:"skip_paths,omitempty"`
}

// RateLimitRule defines a single rate limit rule with scope and limits.
type RateLimitRule struct {
	// Name identifies this limit rule for logging/metrics.
	Name string `yaml:"name" json:"name"`

	// Scope determines key extraction: "global", "user", "tenant", "tool", "ip".
	Scope string `yaml:"scope" json:"scope"`

	// Rate is the number of requests allowed per Window.
	Rate int `yaml:"rate" json:"rate"`

	// Window is the time period for the rate limit (e.g. "1m", "1h").
	Window Duration `yaml:"window" json:"window"`

	// Burst is the maximum burst capacity (token bucket only).
	// If 0, defaults to Rate.
	Burst int `yaml:"burst" json:"burst,omitempty"`

	// Strategy overrides the global strategy for this specific rule.
	// If empty, uses the global RateLimitConfig.Strategy.
	Strategy string `yaml:"strategy" json:"strategy,omitempty"`
}

// PluginsConfig controls the plugin system.
type PluginsConfig struct {
	// Enabled toggles the plugin system globally. Default: true when plugins are registered.
	Enabled *bool `yaml:"enabled" json:"enabled"`

	// HealthCheckInterval controls how often plugin health checks run.
	// Default: 30s. Set to 0 to disable.
	HealthCheckInterval Duration `yaml:"health_check_interval" json:"health_check_interval"`

	// InitTimeout is the maximum time for a single plugin's Init call.
	// Default: 30s. Set to 0 for no timeout.
	InitTimeout Duration `yaml:"init_timeout" json:"init_timeout"`

	// Entries holds per-plugin configuration, keyed by plugin name.
	Entries map[string]PluginEntryConfig `yaml:"entries" json:"entries"`
}

// IsEnabled returns true if the plugin system is enabled.
// Defaults to true if Enabled is not explicitly set.
func (pc *PluginsConfig) IsEnabled() bool {
	if pc.Enabled == nil {
		return true
	}
	return *pc.Enabled
}

// PluginEntryConfig is per-plugin configuration from YAML.
type PluginEntryConfig struct {
	// Enabled controls whether this specific plugin is loaded. Default: true.
	Enabled *bool `yaml:"enabled" json:"enabled"`

	// Config is arbitrary key-value configuration passed to the plugin's Init.
	Config map[string]any `yaml:"config" json:"config"`
}

// ConnectorsConfig controls the connector system.
type ConnectorsConfig struct {
	// Connectors is a list of connector definitions.
	Connectors []ConnectorEntryConfig `yaml:"entries" json:"entries"`
}

// ConnectorEntryConfig configures a single connector instance.
type ConnectorEntryConfig struct {
	// Name is the unique connector identifier.
	Name string `yaml:"name" json:"name"`

	// Type is the connector type: "http", "filesystem".
	Type string `yaml:"type" json:"type"`

	// Enabled controls whether this connector is loaded. Default: true.
	Enabled *bool `yaml:"enabled" json:"enabled"`

	// BaseURL is used by the HTTP connector.
	BaseURL string `yaml:"base_url" json:"base_url,omitempty"`

	// RootDir is used by the filesystem connector.
	RootDir string `yaml:"root_dir" json:"root_dir,omitempty"`

	// ReadOnly is used by the filesystem connector.
	ReadOnly bool `yaml:"read_only" json:"read_only,omitempty"`

	// Timeout for connector requests.
	Timeout Duration `yaml:"timeout" json:"timeout,omitempty"`

	// Headers are added to HTTP connector requests.
	Headers map[string]string `yaml:"headers" json:"headers,omitempty"`

	// AllowedMethods restricts HTTP connector methods.
	AllowedMethods []string `yaml:"allowed_methods" json:"allowed_methods,omitempty"`

	// AllowedExtensions restricts filesystem connector file types.
	AllowedExtensions []string `yaml:"allowed_extensions" json:"allowed_extensions,omitempty"`

	// MaxFileSize for filesystem connector (bytes). Default: 10MB.
	MaxFileSize int64 `yaml:"max_file_size" json:"max_file_size,omitempty"`

	// AuthHeader is the header name for bearer token auth (HTTP connector).
	AuthHeader string `yaml:"auth_header" json:"auth_header,omitempty"`

	// AuthCredentialKey is the credential store key (HTTP connector).
	AuthCredentialKey string `yaml:"auth_credential_key" json:"auth_credential_key,omitempty"`

	// Resilience configures retry, circuit breaker, and bulkhead.
	Resilience *ResilienceConfig `yaml:"resilience" json:"resilience,omitempty"`
}

// IsEnabled returns whether this connector entry is enabled (default true).
func (c *ConnectorEntryConfig) IsEnabled() bool {
	if c.Enabled == nil {
		return true
	}
	return *c.Enabled
}

// ResilienceConfig configures resilience policies for a connector.
type ResilienceConfig struct {
	// Retry configures retry behaviour.
	Retry *RetryPolicyConfig `yaml:"retry" json:"retry,omitempty"`

	// CircuitBreaker configures circuit breaker behaviour.
	CircuitBreaker *CircuitBreakerPolicyConfig `yaml:"circuit_breaker" json:"circuit_breaker,omitempty"`

	// Bulkhead configures concurrency limits.
	Bulkhead *BulkheadPolicyConfig `yaml:"bulkhead" json:"bulkhead,omitempty"`
}

// RetryPolicyConfig configures retry behaviour.
type RetryPolicyConfig struct {
	MaxAttempts    int      `yaml:"max_attempts"    json:"max_attempts"`
	InitialBackoff Duration `yaml:"initial_backoff" json:"initial_backoff"`
	MaxBackoff     Duration `yaml:"max_backoff"     json:"max_backoff"`
	Multiplier     float64  `yaml:"multiplier"      json:"multiplier"`
}

// CircuitBreakerPolicyConfig configures circuit breaker behaviour.
type CircuitBreakerPolicyConfig struct {
	FailureThreshold int      `yaml:"failure_threshold" json:"failure_threshold"`
	SuccessThreshold int      `yaml:"success_threshold" json:"success_threshold"`
	OpenTimeout      Duration `yaml:"open_timeout"      json:"open_timeout"`
}

// BulkheadPolicyConfig configures bulkhead concurrency limits.
type BulkheadPolicyConfig struct {
	MaxConcurrency int `yaml:"max_concurrency" json:"max_concurrency"`
}

// TenancyConfig controls multi-tenancy settings.
type TenancyConfig struct {
	// Enabled toggles tenant identification and isolation. Default: false.
	Enabled bool `yaml:"enabled" json:"enabled"`

	// Method controls how the tenant is identified: "claim", "header", "both".
	// Default: "claim".
	Method string `yaml:"method" json:"method"`

	// ClaimKey is the identity claim key for tenant identification.
	// Default: "tenant".
	ClaimKey string `yaml:"claim_key" json:"claim_key"`

	// HeaderName is the HTTP header for tenant identification.
	// Default: "X-Tenant-Id".
	HeaderName string `yaml:"header_name" json:"header_name"`

	// DefaultTenant is the fallback tenant ID when none is resolved.
	// Default: "default".
	DefaultTenant string `yaml:"default_tenant" json:"default_tenant"`

	// ToolIsolation controls tool visibility: "shared", "isolated", "overlay".
	// Default: "shared".
	ToolIsolation string `yaml:"tool_isolation" json:"tool_isolation"`

	// TenantTools maps tenant IDs to lists of tools visible to that tenant.
	// Only used when ToolIsolation is "isolated" or "overlay".
	TenantTools map[string][]string `yaml:"tenant_tools" json:"tenant_tools,omitempty"`

	// Quota configures per-tenant call budgets.
	Quota *TenancyQuotaConfig `yaml:"quota" json:"quota,omitempty"`

	// TenantOverrides provides per-tenant rate limit multipliers.
	TenantOverrides map[string]TenantOverrideConfig `yaml:"tenant_overrides" json:"tenant_overrides,omitempty"`
}

// TenancyQuotaConfig configures per-tenant call quotas.
type TenancyQuotaConfig struct {
	// MaxCallsPerWindow is the max tool calls per window per tenant. 0 = unlimited.
	MaxCallsPerWindow int64 `yaml:"max_calls_per_window" json:"max_calls_per_window"`

	// Window is the quota reset period (e.g. "24h", "720h"). Default: "24h".
	Window Duration `yaml:"window" json:"window"`
}

// TenantOverrideConfig provides per-tenant overrides.
type TenantOverrideConfig struct {
	// MaxCallsPerWindow overrides the global quota. -1 = unlimited, 0 = use global.
	MaxCallsPerWindow int64 `yaml:"max_calls_per_window" json:"max_calls_per_window"`

	// RateLimitMultiplier scales base rate limits for this tenant.
	// 1.0 = no change, 2.0 = double, 0.5 = half.
	RateLimitMultiplier float64 `yaml:"rate_limit_multiplier" json:"rate_limit_multiplier"`
}

// Duration wraps time.Duration to support YAML unmarshalling of human-readable
// duration strings (e.g. "30s", "5m", "1h30m").
type Duration struct {
	time.Duration
}

// MarshalYAML implements yaml.Marshaler.
func (d Duration) MarshalYAML() (any, error) {
	return d.Duration.String(), nil
}

// UnmarshalYAML implements yaml.Unmarshaler.
func (d *Duration) UnmarshalYAML(unmarshal func(any) error) error {
	var s string
	if err := unmarshal(&s); err != nil {
		return err
	}
	dur, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	d.Duration = dur
	return nil
}

// MarshalJSON implements json.Marshaler.
func (d Duration) MarshalJSON() ([]byte, error) {
	return []byte(`"` + d.Duration.String() + `"`), nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (d *Duration) UnmarshalJSON(b []byte) error {
	// Strip quotes
	s := string(b)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	dur, err := time.ParseDuration(s)
	if err != nil {
		return err
	}
	d.Duration = dur
	return nil
}

// Default returns a Config populated with production-safe defaults.
func Default() *Config {
	return &Config{
		Server: ServerConfig{
			Name:            "mcpd",
			Address:         ":8080",
			ShutdownTimeout: Duration{30 * time.Second},
			ReadTimeout:     Duration{30 * time.Second},
			WriteTimeout:    Duration{0}, // SSE needs no write timeout
			IdleTimeout:     Duration{120 * time.Second},
			MaxBodySize:     4 << 20, // 4MB
		},
		Transport: TransportConfig{
			Type: "http",
			Path: "/mcp",
			TLS:  TLSConfig{MinVersion: "1.2"},
			CORS: CORSConfig{
				Enabled:        true,
				AllowedOrigins: []string{"*"},
				AllowedMethods: []string{"GET", "POST"},
				AllowedHeaders: []string{"Content-Type", "Authorization", "Mcp-Session-Id"},
				MaxAge:         3600,
			},
		},
		Logging: LoggingConfig{
			Level:  "info",
			Format: "json",
		},
		Metrics: MetricsConfig{
			Enabled: true,
			Path:    "/metrics",
		},
		Auth: AuthConfig{
			Enabled:   false,
			SkipPaths: []string{"/healthz", "/readyz", "/startupz", "/metrics"},
		},
		Authz: AuthzConfig{
			Enabled:       false,
			DefaultPolicy: "deny",
		},
		RateLimit: RateLimitConfig{
			Enabled:   false,
			Strategy:  "token_bucket",
			SkipPaths: []string{"/healthz", "/readyz", "/startupz", "/metrics"},
		},
		Plugins: PluginsConfig{
			HealthCheckInterval: Duration{30 * time.Second},
			InitTimeout:         Duration{30 * time.Second},
		},
		Tools: ToolsConfig{
			DefaultTimeout: Duration{30 * time.Second},
		},
	}
}
