# Security Hardening Guide

Best practices for securing an mcpd deployment in production.

## TLS Configuration

### Basic TLS

```yaml
transport:
  tls:
    enabled: true
    cert_file: /etc/certs/server.crt
    key_file: /etc/certs/server.key
    min_version: "1.3"   # prefer TLS 1.3
```

### Mutual TLS (mTLS)

For service-to-service authentication where both client and server present certificates:

```yaml
transport:
  tls:
    enabled: true
    cert_file: /etc/certs/server.crt
    key_file: /etc/certs/server.key
    ca_file: /etc/certs/ca.crt   # CA that signed client certs
    min_version: "1.3"
    client_auth: require          # enforce client certificates

auth:
  enabled: true
  providers:
    - type: mtls
      allowed_cns:
        - "service-a.internal"
        - "service-b.internal"
      allowed_ous:
        - "Engineering"
```

### Behind a Reverse Proxy

If TLS is terminated at a load balancer or reverse proxy, disable TLS in mcpd and ensure the proxy forwards auth headers:

```yaml
transport:
  tls:
    enabled: false
```

Ensure the proxy:
- Terminates TLS with strong cipher suites
- Forwards `Authorization`, `X-API-Key`, and `Mcp-Session-Id` headers
- Sets `X-Forwarded-For` for IP-based rate limiting

## Authentication

### API Key Best Practices

1. **Hash keys before storing** — never store plaintext API keys:
   ```bash
   echo -n "your-api-key" | sha256sum
   ```

2. **Use key prefixes** for identification:
   ```yaml
   auth:
     providers:
       - type: apikey
         api_key_prefix: "mcpd_"
   ```

3. **Rotate keys regularly** — issue new keys and revoke old ones

4. **Assign minimal roles** — each key should have only the roles it needs:
   ```yaml
   api_keys:
     - hash: "abc123..."
       subject: "read-only-service"
       roles: [reader]
   ```

### JWT Best Practices

1. **Use strong secrets** — minimum 256 bits of entropy:
   ```bash
   openssl rand -base64 32
   ```

2. **Validate issuer and audience** — prevent token confusion:
   ```yaml
   providers:
     - type: jwt
       jwt_secret: "${JWT_SECRET}"
       jwt_issuer: "auth.example.com"
       jwt_audience: "mcp-server"
   ```

3. **Set short expiration** — tokens should expire within hours, not days

4. **Store secrets in environment variables** — never commit to source:
   ```yaml
   jwt_secret: "${JWT_SECRET}"
   ```

### OAuth2 Best Practices

1. **Use HTTPS** for introspection endpoints
2. **Require specific scopes** for fine-grained access:
   ```yaml
   providers:
     - type: oauth2
       introspection_url: "https://auth.example.com/introspect"
       required_scopes: [mcp:read, mcp:write]
   ```
3. **Cache introspection results** — avoid hitting the auth server per request (built-in caching supported)

## Authorization

### RBAC Design

Create roles matching your access patterns:

```yaml
authz:
  enabled: true
  default_policy: deny    # deny-by-default is crucial
  super_roles: [admin]    # use sparingly

  roles:
    # Minimal read-only access
    - role: viewer
      actions: ["tools/list", "resources/list", "resources/read", "prompts/list"]
      resources: ["*"]

    # Can execute safe tools
    - role: operator
      actions: ["tools/list", "tools/call"]
      resources: ["echo", "search_*", "status_*"]

    # Full tool access
    - role: editor
      actions: ["tools/list", "tools/call", "resources/list", "resources/read"]
      resources: ["*"]
```

### ABAC Rules

Use ABAC for context-dependent access control:

```yaml
authz:
  rules:
    # Deny dangerous tools outside business hours
    - name: business-hours-only
      effect: deny
      priority: 1
      conditions:
        - type: resource
          operator: in
          values: ["destructive_tool", "admin_reset"]
        - type: time
          operator: not_contains
          value: "09:00-17:00"

    # Allow premium tenants extra access
    - name: premium-tenant-access
      effect: allow
      priority: 10
      conditions:
        - type: tenant
          operator: in
          values: ["premium", "enterprise"]
```

### Principle of Least Privilege

- Always use `default_policy: deny`
- Define the minimum permissions for each role
- Use `super_roles` sparingly (only for break-glass scenarios)
- Prefer specific resource names over wildcards

## Rate Limiting

### Defense in Depth

Layer rate limits at multiple scopes:

```yaml
rate_limit:
  enabled: true
  strategy: token_bucket
  limits:
    # Global safety net
    - name: global
      scope: global
      rate: 10000
      window: 1m
      burst: 15000

    # Per-user limits
    - name: per-user
      scope: user
      rate: 100
      window: 1m
      burst: 150

    # Per-tool limits for expensive operations
    - name: expensive-tools
      scope: tool
      rate: 10
      window: 1m
```

### Skip Health Endpoints

Always exclude health check paths from rate limiting:

```yaml
rate_limit:
  skip_paths:
    - /healthz
    - /readyz
    - /startupz
    - /metrics
```

## Sandbox Execution

### Enable for Untrusted Tools

When tools execute untrusted or user-provided logic:

```yaml
tools:
  sandbox:
    enabled: true
    default_policy: restricted

    # Conservative defaults
    max_memory_bytes: 268435456   # 256 MB
    max_output_bytes: 1048576     # 1 MB
    max_duration: 30s
    allow_network: false
    max_goroutines: 50

    filesystem:
      read_only: true
      allowed_paths: ["/data/readonly"]
      denied_paths: ["/etc", "/var"]
      allow_temp_dir: true
```

### Per-Tool Overrides

Grant specific tools more permissions as needed:

```yaml
tools:
  sandbox:
    enabled: true
    default_policy: restricted
    tool_overrides:
      # This tool needs network access
      api_client:
        allow_network: true
        allowed_hosts: ["api.example.com"]
        max_memory_bytes: 536870912  # 512 MB

      # This tool can write files
      file_writer:
        filesystem:
          read_only: false
          allowed_paths: ["/data/output"]
```

## Multi-Tenancy

### Tenant Isolation

```yaml
tenancy:
  enabled: true
  method: claim
  claim_key: org_id
  tool_isolation: overlay   # global tools + per-tenant tools

  tenant_tools:
    premium:
      - advanced_analytics
      - bulk_export

  quota:
    max_calls_per_window: 10000
    window: 24h

  tenant_overrides:
    enterprise:
      max_calls_per_window: -1  # unlimited
```

## Logging and Audit

### PII Redaction

Configure patterns to redact sensitive data from logs:

```yaml
logging:
  redact_patterns:
    - '(?i)password["\']?\s*[:=]\s*["\'][^"\']*["\']'
    - '(?i)token["\']?\s*[:=]\s*["\'][^"\']*["\']'
    - '(?i)secret["\']?\s*[:=]\s*["\'][^"\']*["\']'
    - '(?i)api[_-]?key["\']?\s*[:=]\s*["\'][^"\']*["\']'
    - '\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Z|a-z]{2,}\b'  # emails
    - '\b\d{3}-\d{2}-\d{4}\b'  # SSN format
```

### Audit Trail

The audit logger records:
- Tool calls (who, what tool, when, tenant)
- Access events (authentication successes/failures)
- Administrative events

These are emitted as structured log entries and can be shipped to a SIEM system.

## Request Size Limits

```yaml
server:
  max_body_size: 4194304    # 4 MB (default)
```

The `BodyLimit` middleware rejects requests exceeding this size.

## CORS

For browser-based MCP clients:

```yaml
transport:
  cors:
    enabled: true
    allowed_origins:
      - "https://app.example.com"     # specific origins, NOT "*"
    allowed_methods: [GET, POST]
    allowed_headers:
      - Content-Type
      - Authorization
      - Mcp-Session-Id
    max_age: 3600
```

**Never use `*` for allowed origins in production** when auth cookies or tokens are involved.

## Environment Variables

Store all secrets in environment variables:

```bash
# JWT signing secret
export JWT_SECRET="$(openssl rand -base64 32)"

# OAuth2 client credentials
export OAUTH2_CLIENT_ID="..."
export OAUTH2_CLIENT_SECRET="..."

# Connector credentials
export MCPD_CRED_MY_API_TOKEN="Bearer sk-..."
```

Reference them in config:

```yaml
auth:
  providers:
    - type: jwt
      jwt_secret: "${JWT_SECRET}"
```

## Deployment Checklist

- [ ] TLS enabled (or behind TLS-terminating proxy)
- [ ] TLS minimum version set to 1.2 or 1.3
- [ ] Authentication enabled with at least one provider
- [ ] Authorization enabled with `default_policy: deny`
- [ ] Rate limiting enabled at user and/or global scope
- [ ] Sandbox enabled for untrusted tools
- [ ] PII redaction patterns configured
- [ ] CORS origins restricted (not `*`)
- [ ] Secrets in environment variables (not in config files)
- [ ] Health check paths excluded from auth and rate limiting
- [ ] Max body size set appropriately
- [ ] Shutdown timeout configured for graceful drain
- [ ] Log level set to `info` (not `debug` in production)
- [ ] Metrics endpoint protected or on internal port

## Related Guides

- [Configuration](configuration.md) — all config options
- [Architecture](architecture.md) — security component interactions
- [Getting Started](getting-started.md) — basic setup
