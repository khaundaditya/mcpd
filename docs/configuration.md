# Configuration Reference

Complete reference for all mcpd configuration options.

## Loading

Configuration is loaded from YAML files with environment variable substitution:

```bash
# Explicit path
mcpd -config mcpd.yaml

# Auto-detection (checks mcpd.yaml, mcpd.yml, configs/default.yaml)
mcpd

# Environment variables
MCPD_ADDR=:9090 MCPD_LOG_LEVEL=debug mcpd
```

### Environment Variable Substitution

YAML values can reference environment variables:

```yaml
server:
  address: "${MCPD_ADDR:-:8080}"    # with default
  name: "${SERVER_NAME}"             # required (fails if unset)
```

### Hot Reload

When started with a config file, mcpd watches for changes and hot-reloads:
- **Log level** — adjusted immediately on reload
- **Other settings** — config is replaced but most require restart to take effect

---

## Server

```yaml
server:
  # Server name returned in MCP initialize response.
  # Type: string | Default: "mcpd"
  name: mcpd

  # Address to listen on (host:port).
  # Type: string | Default: ":8080"
  address: ":8080"

  # Maximum time for in-flight requests to complete during shutdown.
  # Type: duration | Default: 30s
  shutdown_timeout: 30s

  # Maximum duration for reading an entire request.
  # Type: duration | Default: 30s
  read_timeout: 30s

  # Maximum duration for writing a response. 0 disables (required for SSE).
  # Type: duration | Default: 0s
  write_timeout: 0s

  # Maximum wait for the next request on a keep-alive connection.
  # Type: duration | Default: 120s
  idle_timeout: 120s

  # Maximum request body size in bytes.
  # Type: int64 | Default: 4194304 (4MB)
  max_body_size: 4194304
```

## Transport

```yaml
transport:
  # Transport type: "http", "websocket", "stdio".
  # Type: string | Default: "http"
  type: http

  # HTTP endpoint path for the MCP protocol.
  # Type: string | Default: "/mcp"
  path: /mcp

  tls:
    # Enable TLS termination.
    # Type: bool | Default: false
    enabled: false

    # Path to TLS certificate file (PEM).
    # Type: string | Default: ""
    cert_file: ""

    # Path to TLS private key file (PEM).
    # Type: string | Default: ""
    key_file: ""

    # Path to CA certificate for client verification (mTLS).
    # Type: string | Default: ""
    ca_file: ""

    # Minimum TLS version: "1.2" or "1.3".
    # Type: string | Default: "1.2"
    min_version: "1.2"

    # mTLS client certificate requirement: "none", "request", "require".
    # Type: string | Default: "none"
    client_auth: "none"

  cors:
    # Enable CORS headers.
    # Type: bool | Default: true
    enabled: true

    # Allowed origins. Use ["*"] for any origin.
    # Type: []string | Default: ["*"]
    allowed_origins:
      - "*"

    # Allowed HTTP methods.
    # Type: []string | Default: ["GET", "POST"]
    allowed_methods:
      - GET
      - POST

    # Allowed request headers.
    # Type: []string | Default: ["Content-Type", "Authorization", "Mcp-Session-Id"]
    allowed_headers:
      - Content-Type
      - Authorization
      - Mcp-Session-Id

    # Access-Control-Max-Age in seconds.
    # Type: int | Default: 3600
    max_age: 3600
```

## Logging

```yaml
logging:
  # Log level: "debug", "info", "warn", "error".
  # Type: string | Default: "info"
  # Hot-reloadable: yes
  level: info

  # Log format: "json" (structured), "text" (human-readable).
  # Type: string | Default: "json"
  format: json

  # Include source file and line in log entries.
  # Type: bool | Default: false
  add_source: false

  # Regex patterns for PII/secret redaction in log values.
  # Type: []string | Default: []
  redact_patterns:
    - '(?i)password["\']?\s*[:=]\s*["\'][^"\']*["\']'
    - '(?i)token["\']?\s*[:=]\s*["\'][^"\']*["\']'
    - '(?i)secret["\']?\s*[:=]\s*["\'][^"\']*["\']'
    - '(?i)api[_-]?key["\']?\s*[:=]\s*["\'][^"\']*["\']'
```

## Metrics

```yaml
metrics:
  # Enable Prometheus-compatible metrics endpoint.
  # Type: bool | Default: true
  enabled: true

  # HTTP path for the metrics endpoint.
  # Type: string | Default: "/metrics"
  path: /metrics

  # Require authentication for the metrics endpoint.
  # Type: bool | Default: false
  require_auth: false
```

## Tools

```yaml
tools:
  # Default per-tool execution timeout.
  # Type: duration | Default: 30s
  default_timeout: 30s

  # Maximum concurrent tool executions. 0 = unlimited.
  # Type: int | Default: 0
  max_concurrent: 0

  sandbox:
    # Enable sandbox enforcement globally.
    # Type: bool | Default: false
    enabled: false

    # Default sandbox policy: "unrestricted" or "restricted".
    #   unrestricted: no limits
    #   restricted: conservative defaults (256MB mem, no network, read-only FS)
    # Type: string | Default: "unrestricted"
    default_policy: unrestricted

    # Default memory limit in bytes. 0 = unlimited.
    # Type: int64 | Default: 0
    max_memory_bytes: 0

    # Default output size limit in bytes. 0 = unlimited.
    # Type: int64 | Default: 0
    max_output_bytes: 0

    # Override executor timeout inside the sandbox.
    # Type: duration | Default: 0 (use executor default)
    max_duration: 0s

    # Default network access control. null = use policy default.
    # Type: *bool | Default: null
    allow_network: null

    # Network host whitelist (empty = all allowed when network is enabled).
    # Type: []string | Default: []
    allowed_hosts: []

    # Network host blacklist.
    # Type: []string | Default: []
    denied_hosts: []

    # Network port whitelist (empty = all allowed).
    # Type: []int | Default: []
    allowed_ports: []

    # Goroutine limit per execution. 0 = unlimited.
    # Type: int | Default: 0
    max_goroutines: 0

    filesystem:
      # Prevent write operations.
      # Type: bool | Default: false
      read_only: false

      # Path prefixes the tool can access.
      # Type: []string | Default: []
      allowed_paths: []

      # Path prefixes the tool cannot access.
      # Type: []string | Default: []
      denied_paths: []

      # Allow access to the system temp directory.
      # Type: bool | Default: false
      allow_temp_dir: false

    # Per-tool sandbox overrides (keyed by tool name).
    tool_overrides:
      # Example:
      # dangerous_tool:
      #   max_memory_bytes: 134217728  # 128MB
      #   allow_network: false
      #   max_goroutines: 10
      #   filesystem:
      #     read_only: true
      #     allowed_paths: ["/data"]
```

### Sandbox Tool Override Fields

Each entry under `tool_overrides.<tool_name>` supports:

| Field | Type | Description |
|-------|------|-------------|
| `max_memory_bytes` | `*int64` | Memory limit. `-1` = unlimited |
| `max_output_bytes` | `*int64` | Output limit. `-1` = unlimited |
| `max_duration` | `*duration` | Execution timeout override |
| `allow_network` | `*bool` | Network access |
| `allowed_hosts` | `[]string` | Host whitelist |
| `max_goroutines` | `*int` | Goroutine limit. `-1` = unlimited |
| `filesystem` | object | Filesystem policy override |

## Authentication

```yaml
auth:
  # Enable authentication. When false, all requests are anonymous.
  # Type: bool | Default: false
  enabled: false

  # URL paths that bypass authentication (e.g. health checks).
  # Type: []string | Default: ["/healthz", "/readyz", "/startupz", "/metrics"]
  skip_paths:
    - /healthz
    - /readyz

  # Allow unauthenticated requests through (identity will be nil).
  # Type: bool | Default: false
  allow_anonymous: false

  # Ordered list of auth providers. First successful match wins.
  providers: []
```

### API Key Provider

```yaml
auth:
  enabled: true
  providers:
    - type: apikey

      # Required prefix for API keys (e.g. "mcpd_").
      # Type: string | Default: ""
      api_key_prefix: "mcpd_"

      # Pre-hashed API key entries.
      api_keys:
        - hash: "sha256-hex-hash-of-the-key"
          subject: "service-a"
          roles:
            - reader
            - writer
```

Generate a key hash: `echo -n "your-api-key" | sha256sum`

### JWT Provider

```yaml
auth:
  enabled: true
  providers:
    - type: jwt

      # HS256 signing secret.
      # Type: string | Required
      jwt_secret: "${JWT_SECRET}"

      # Required "iss" claim value.
      # Type: string | Default: "" (any issuer)
      jwt_issuer: "my-identity-provider"

      # Required "aud" claim value.
      # Type: string | Default: "" (any audience)
      jwt_audience: "my-mcp-server"
```

### OAuth2 / OIDC Provider

```yaml
auth:
  enabled: true
  providers:
    - type: oauth2

      # Token introspection endpoint (RFC 7662).
      # Type: string | Required
      introspection_url: "https://auth.example.com/oauth2/introspect"

      # Client credentials for introspection.
      # Type: string | Required
      client_id: "${OAUTH2_CLIENT_ID}"
      client_secret: "${OAUTH2_CLIENT_SECRET}"

      # Required scopes (all must be present).
      # Type: []string | Default: []
      required_scopes:
        - mcp:read
        - mcp:write
```

### mTLS Provider

```yaml
auth:
  enabled: true
  providers:
    - type: mtls

      # Restrict to specific Common Names.
      # Type: []string | Default: [] (any CN)
      allowed_cns:
        - "service-a.internal"

      # Restrict to specific Organizational Units.
      # Type: []string | Default: [] (any OU)
      allowed_ous:
        - "Engineering"
```

Requires TLS with `client_auth: require` in the transport section.

## Authorization

```yaml
authz:
  # Enable authorization checks.
  # Type: bool | Default: false
  enabled: false

  # Default policy when no rule matches: "deny" or "allow".
  # Type: string | Default: "deny"
  default_policy: deny

  # Roles that bypass all authorization checks.
  # Type: []string | Default: []
  super_roles:
    - superadmin

  # RBAC role-to-permission mappings.
  roles: []

  # ABAC attribute-based rules.
  rules: []
```

### RBAC Roles

```yaml
authz:
  enabled: true
  roles:
    - role: reader
      actions:
        - "tools/list"
        - "tools/call"
      resources:
        - "echo"
        - "search_*"    # prefix wildcard

    - role: admin
      actions:
        - "*"            # all actions
      resources:
        - "*"            # all resources
```

### ABAC Rules

```yaml
authz:
  enabled: true
  rules:
    - name: deny-dangerous-outside-hours
      effect: deny
      priority: 10  # lower = evaluated first
      conditions:
        - type: resource
          operator: eq
          value: "dangerous_tool"
        - type: time
          operator: not_contains
          value: "09:00-17:00"

    - name: allow-premium-tenants
      effect: allow
      priority: 20
      conditions:
        - type: tenant
          operator: in
          values: ["premium", "enterprise"]
        - type: action
          operator: eq
          value: "tools/call"
```

### Condition Types

| Type | Description | Operators |
|------|-------------|-----------|
| `role` | Identity role | eq, neq, in, not_in |
| `action` | MCP action (e.g., `tools/call`) | eq, neq, contains |
| `resource` | Tool/resource name | eq, neq, matches |
| `claim` | Identity claim value (key required) | eq, neq, in, contains |
| `ip` | Client IP address | eq, in, matches |
| `time` | Current time window | contains, not_contains |
| `tenant` | Tenant ID | eq, neq, in, not_in |
| `auth_method` | Authentication method | eq, neq, in |
| `attribute` | Generic attribute (key required) | eq, neq, in, contains, matches |

## Rate Limiting

```yaml
rate_limit:
  # Enable rate limiting.
  # Type: bool | Default: false
  enabled: false

  # Default algorithm: "token_bucket", "fixed_window", "sliding_window".
  # Type: string | Default: "token_bucket"
  strategy: token_bucket

  # URL paths that bypass rate limiting.
  # Type: []string | Default: ["/healthz", "/readyz", "/startupz", "/metrics"]
  skip_paths:
    - /healthz
    - /readyz

  # Rate limit rules (evaluated in order).
  limits: []
```

### Rate Limit Rules

```yaml
rate_limit:
  enabled: true
  strategy: token_bucket
  limits:
    - name: global
      scope: global      # one bucket for all requests
      rate: 1000         # requests per window
      window: 1m
      burst: 1500        # token bucket burst capacity

    - name: per-user
      scope: user        # one bucket per authenticated user
      rate: 100
      window: 1m
      burst: 150

    - name: per-tool
      scope: tool        # one bucket per tool name
      rate: 50
      window: 1m
      strategy: sliding_window  # override global strategy
```

### Scopes

| Scope | Key | Description |
|-------|-----|-------------|
| `global` | shared | Single bucket for all clients |
| `user` | identity subject | Per authenticated user |
| `tenant` | tenant ID | Per tenant |
| `tool` | tool name | Per tool |
| `ip` | client IP | Per source IP |

## Plugins

```yaml
plugins:
  # Global plugin toggle. Default: true.
  # Type: *bool | Default: true
  enabled: true

  # Periodic health check interval. 0 = disabled.
  # Type: duration | Default: 30s
  health_check_interval: 30s

  # Maximum time for a single plugin's Init(). 0 = no timeout.
  # Type: duration | Default: 30s
  init_timeout: 30s

  # Per-plugin configuration.
  entries:
    plugin-name:
      # Per-plugin toggle. Default: true.
      # Type: *bool | Default: true
      enabled: true

      # Arbitrary plugin-specific config (plugin parses this).
      # Type: map[string]any
      config:
        key: value
```

## Connectors

```yaml
connectors:
  entries:
    - name: my-api
      # Connector type: "http", "filesystem".
      # Type: string | Required
      type: http

      # Per-connector toggle. Default: true.
      # Type: *bool | Default: true
      enabled: true

      # ── HTTP connector settings ──
      base_url: "https://api.example.com"
      timeout: 10s

      # Static headers added to all requests.
      headers:
        Accept: "application/json"

      # Restrict allowed HTTP methods.
      # Type: []string | Default: [] (all methods)
      allowed_methods:
        - GET
        - POST

      # Auth header name for bearer token injection.
      auth_header: "Authorization"

      # Key in the credential store (env: MCPD_CRED_<key>).
      auth_credential_key: "MY_API_TOKEN"

      # ── Filesystem connector settings ──
      # root_dir: "/data/files"
      # read_only: true
      # max_file_size: 10485760  # 10MB
      # allowed_extensions: [".txt", ".json", ".md"]

      # ── Resilience ──
      resilience:
        retry:
          max_attempts: 3
          initial_backoff: 100ms
          max_backoff: 5s
          multiplier: 2.0

        circuit_breaker:
          failure_threshold: 5
          success_threshold: 2
          open_timeout: 30s

        bulkhead:
          max_concurrency: 10
```

### Connector Credentials

HTTP connectors authenticate via credential store backed by environment variables:

```bash
# Pattern: MCPD_CRED_<key>=<value>
export MCPD_CRED_MY_API_TOKEN="Bearer sk-..."
```

The connector injects the credential into the configured `auth_header`.

## Multi-Tenancy

```yaml
tenancy:
  # Enable tenant identification and isolation.
  # Type: bool | Default: false
  enabled: false

  # Identification method: "claim" (from JWT), "header", "both".
  # Type: string | Default: "claim"
  method: claim

  # JWT claim key for tenant ID.
  # Type: string | Default: "tenant"
  claim_key: tenant

  # HTTP header name for tenant ID.
  # Type: string | Default: "X-Tenant-Id"
  header_name: X-Tenant-Id

  # Fallback tenant ID when none is resolved.
  # Type: string | Default: "default"
  default_tenant: default

  # Tool visibility: "shared" (all tools), "isolated" (per-tenant), "overlay" (global + per-tenant).
  # Type: string | Default: "shared"
  tool_isolation: shared

  # Per-tenant tool lists (for isolated/overlay modes).
  # Type: map[string][]string | Default: {}
  tenant_tools:
    premium:
      - advanced_search
      - bulk_export

  # Per-tenant call quotas.
  quota:
    # Max tool calls per window per tenant. 0 = unlimited.
    # Type: int64 | Default: 0
    max_calls_per_window: 10000

    # Quota reset period.
    # Type: duration | Default: 24h
    window: 24h

  # Per-tenant overrides.
  tenant_overrides:
    premium:
      max_calls_per_window: 100000  # 10x quota
      rate_limit_multiplier: 2.0    # 2x rate limit

    enterprise:
      max_calls_per_window: -1      # unlimited
      rate_limit_multiplier: 5.0
```

## Duration Format

All duration fields accept Go duration strings:

| Example | Meaning |
|---------|---------|
| `100ms` | 100 milliseconds |
| `5s` | 5 seconds |
| `1m` | 1 minute |
| `1h30m` | 1 hour 30 minutes |
| `24h` | 24 hours |
| `0s` | Disabled / unlimited |

## Complete Example

```yaml
server:
  name: production-mcpd
  address: ":8443"
  shutdown_timeout: 60s
  max_body_size: 10485760

transport:
  type: http
  path: /mcp
  tls:
    enabled: true
    cert_file: /etc/certs/server.crt
    key_file: /etc/certs/server.key
    min_version: "1.3"
  cors:
    enabled: true
    allowed_origins: ["https://app.example.com"]

logging:
  level: info
  format: json
  add_source: false
  redact_patterns:
    - '(?i)password["\']?\s*[:=]\s*["\'][^"\']*["\']'

metrics:
  enabled: true
  path: /metrics

auth:
  enabled: true
  skip_paths: ["/healthz", "/readyz", "/metrics"]
  providers:
    - type: jwt
      jwt_secret: "${JWT_SECRET}"
      jwt_issuer: "auth.example.com"
      jwt_audience: "mcp-server"

authz:
  enabled: true
  default_policy: deny
  super_roles: [admin]
  roles:
    - role: editor
      actions: ["tools/list", "tools/call"]
      resources: ["*"]
    - role: viewer
      actions: ["tools/list", "resources/list", "resources/read"]
      resources: ["*"]

rate_limit:
  enabled: true
  strategy: token_bucket
  limits:
    - name: per-user
      scope: user
      rate: 100
      window: 1m
      burst: 150

tools:
  default_timeout: 60s
  sandbox:
    enabled: true
    default_policy: restricted
    max_memory_bytes: 268435456
    allowed_hosts: ["api.example.com"]

plugins:
  health_check_interval: 30s
  init_timeout: 30s

tenancy:
  enabled: true
  method: claim
  claim_key: org_id
  default_tenant: default
  quota:
    max_calls_per_window: 50000
    window: 24h
```

## Related Guides

- [Getting Started](getting-started.md) — quick setup
- [Security](security.md) — auth, TLS, hardening
- [Architecture](architecture.md) — how config flows through the system
