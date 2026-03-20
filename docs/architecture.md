# Architecture

Deep-dive into mcpd's internal architecture, request lifecycle, and component interactions.

## Package Overview

```
cmd/mcpd/           Server binary entrypoint
pkg/
├── auth/            Authentication providers (API key, JWT, OAuth2, mTLS)
├── authz/           Authorization engines (RBAC, ABAC, chain, composite)
├── config/          Configuration loading, validation, hot-reload, env substitution
├── connector/       External system connectors (HTTP, filesystem) with resilience
├── engine/          Tool/Resource/Prompt registries, executor, handlers, validation
├── middleware/       HTTP middleware (recovery, request ID, body limit)
├── observability/   Logging, metrics, tracing, audit, correlation IDs
├── plugin/          Plugin system (registry, manager, capability interfaces)
├── protocol/        MCP protocol types, JSON-RPC, version negotiation
├── ratelimit/       Rate limiting (token bucket, fixed/sliding window, scoped)
├── resilience/      Resilience patterns (circuit breaker, retry, bulkhead)
├── sandbox/         Sandbox execution (policy enforcement, resource tracking)
├── server/          Server lifecycle, builder, session handling, state machine
├── tenant/          Multi-tenancy (identification, isolation, quotas)
└── transport/       HTTP/SSE transport, middleware chain, health endpoints
internal/
└── util/            Internal utilities
```

## Component Diagram

```
┌─────────────────────────────────────────────────────────────────┐
│                         HTTP Client / AI Agent                   │
└─────────────────────────────┬───────────────────────────────────┘
                              │ HTTP POST /mcp
                              ▼
┌─────────────────────────────────────────────────────────────────┐
│                      Transport Layer                             │
│  ┌──────────┐ ┌──────────┐ ┌──────────┐ ┌────────────────────┐ │
│  │ HTTP/SSE │ │WebSocket │ │  stdio   │ │ Health Endpoints   │ │
│  └────┬─────┘ └────┬─────┘ └────┬─────┘ │ /healthz /readyz  │ │
│       └─────────────┴────────────┘       └────────────────────┘ │
└─────────────────────────┬───────────────────────────────────────┘
                          │
                          ▼
┌─────────────────────────────────────────────────────────────────┐
│                    Middleware Chain (ordered)                     │
│  metrics → correlation → auth → tenant → ratelimit →            │
│  recovery → requestID → bodyLimit                                │
└─────────────────────────┬───────────────────────────────────────┘
                          │
                          ▼
┌─────────────────────────────────────────────────────────────────┐
│                       Server (session handler)                   │
│  ┌─────────────┐  ┌──────────────┐  ┌──────────────────────┐   │
│  │  Initialize  │  │ Ping/Notify  │  │  Method Dispatch     │   │
│  │  Handshake   │  │              │  │  (tools, resources,  │   │
│  │              │  │              │  │   prompts)            │   │
│  └─────────────┘  └──────────────┘  └──────────┬───────────┘   │
└──────────────────────────────────────────────────┼──────────────┘
                                                   │
                          ┌────────────────────────┤
                          │                        │
                          ▼                        ▼
┌──────────────────────────────┐  ┌────────────────────────────────┐
│        Engine Layer          │  │       Authorization            │
│  ┌────────┐ ┌──────┐        │  │  ┌──────┐  ┌──────┐  ┌─────┐  │
│  │Registry│ │Prompt │        │  │  │ RBAC │  │ ABAC │  │Chain│  │
│  │        │ │Registry│       │  │  └──────┘  └──────┘  └─────┘  │
│  └───┬────┘ └───┬───┘       │  └────────────────────────────────┘
│      │   ┌──────┘           │
│      ▼   ▼                  │
│  ┌──────────────┐           │
│  │   Executor    │           │
│  │ ┌──────────┐ │           │
│  │ │Validator │ │           │
│  │ │Timeout   │ │           │
│  │ │Sandbox   │ │           │
│  │ │Recovery  │ │           │
│  │ └──────────┘ │           │
│  └──────┬───────┘           │
│         │                   │
│  ┌──────▼───────┐           │
│  │  Tool.Execute │           │
│  └──────────────┘           │
└──────────────────────────────┘
```

## Request Lifecycle

A tool call request flows through these stages:

### 1. Transport Reception

The HTTP transport receives a `POST /mcp` request. The request body contains a JSON-RPC 2.0 message. The `Mcp-Session-Id` header identifies the session.

### 2. Middleware Chain

Middleware executes in order:

| Order | Middleware | Purpose |
|-------|-----------|---------|
| 1 | `MetricsMiddleware` | Increment request counters, record latency |
| 2 | `CorrelationMiddleware` | Generate/propagate `X-Correlation-ID` |
| 3 | `auth.Middleware` | Extract credentials, authenticate, set identity in context |
| 4 | `tenant.Middleware` | Resolve tenant from claims/headers, set in context |
| 5 | `ratelimit.Middleware` | Check rate limits by scope (user/tenant/IP/tool) |
| 6 | `Recovery` | Catch panics, return 500 |
| 7 | `RequestID` | Set `X-Request-ID` header |
| 8 | `BodyLimit` | Enforce `max_body_size` |

### 3. Session Handling

`Server.HandleSession` manages the session loop:

1. Parse JSON-RPC message
2. If `initialize` — perform protocol handshake (version negotiation, capability exchange)
3. If request — dispatch to registered method handler
4. If notification — handle (e.g., `cancelled`)

### 4. Method Dispatch

The `engine.Handlers` routes MCP methods:

| Method | Handler | Registry |
|--------|---------|----------|
| `tools/list` | `HandleToolsList` | ToolRegistry |
| `tools/call` | `HandleToolsCall` | Executor → ToolRegistry |
| `resources/list` | `HandleResourcesList` | ResourceRegistry |
| `resources/read` | `HandleResourcesRead` | ResourceRegistry |
| `resources/templates/list` | `HandleResourcesTemplatesList` | ResourceRegistry |
| `prompts/list` | `HandlePromptsList` | PromptRegistry |
| `prompts/get` | `HandlePromptsGet` | PromptRegistry |

### 5. Authorization Check

For `tools/call`, the handler optionally checks authorization:

```
authorizer.Authorize(ctx, "tools/call", toolName)
```

The RBAC engine checks if the identity's roles grant the action on the resource. The ABAC engine evaluates attribute-based rules. Engines are composable via `ChainEngine`.

### 6. Tool Execution

The `Executor` orchestrates:

1. **Lookup** — find tool in registry by name
2. **Validate** — check input against JSON Schema
3. **Timeout** — create context with per-tool deadline
4. **Sandbox** — wrap execution in sandbox policy (if configured)
5. **Execute** — call `tool.Execute(ctx, args)` in a goroutine
6. **Recovery** — catch panics in the goroutine
7. **Result** — return `CallToolResult` or error

### 7. Response

The server serializes the result as a JSON-RPC 2.0 response and sends it back through the session.

## Server Builder Pattern

```go
srv, err := server.NewBuilder("my-server", "1.0.0").
    WithConfig(cfg).
    WithCapabilities(caps).
    Build()
```

The builder validates required fields and creates the `Server` with:
- Protocol handler map
- Lifecycle state machine
- In-flight request tracking
- Config hot-reload support
- Health check probes

## Server State Machine

```
StateNew → StateStarting → StateReady → StateStopping → StateStopped
```

- **New**: Created, not started
- **Starting**: Running startup checks
- **Ready**: Accepting traffic (`/readyz` returns 200)
- **Stopping**: Graceful shutdown, draining in-flight requests
- **Stopped**: Fully stopped

`/healthz` (liveness) returns 200 for Starting, Ready, and Stopping.
`/readyz` (readiness) returns 200 only for Ready.

## Configuration Flow

```
config.Load(path)
    │
    ├─ Read YAML file
    ├─ Substitute ${ENV_VAR:-default} values
    ├─ Unmarshal into Config struct
    ├─ Validate (config.Validate)
    │   ├─ validateServer()
    │   ├─ validateTransport()
    │   ├─ validateAuth()
    │   ├─ validateAuthz()
    │   ├─ validateRateLimit()
    │   ├─ validateTenancy()
    │   └─ ... per-section validators
    └─ Return *Config

config.NewWatcher(path, callback)
    │
    ├─ Watch file for changes (fsnotify)
    ├─ On change: Load → Validate → callback(newCfg)
    └─ Hot-reload: log level adjusted dynamically
```

## Plugin System

```
init() → plugin.Register(&MyPlugin{})   # stored in global registry
                    │
plugin.NewManager(cfg)
                    │
     Manager.Init(ctx)
        │
        ├─ Discover: plugin.All()        # read global registry
        ├─ Filter: by config (enabled/disabled)
        ├─ For each plugin:
        │   ├─ Plugin.Init(ctx, PluginContext)
        │   ├─ ToolProvider.Tools() → registry.Register()
        │   ├─ ResourceProvider.Resources() → resourceRegistry.Register()
        │   ├─ PromptProvider.Prompts() → promptRegistry.Register()
        │   └─ AuthProvider/PolicyProvider/MiddlewareProvider → collected
        └─ Start health check goroutine
                    │
     Manager.Close()
        │
        └─ Plugin.Close() in reverse order
```

## Connector System

Connectors bridge external systems into the MCP server:

```
ConnectorEntryConfig (YAML)
    │
    ├─ HTTPConnector: HTTP API → MCP tools
    │   ├─ Auto-generates tools: <name>_get, <name>_post, etc.
    │   ├─ Credential injection via MCPD_CRED_* env vars
    │   └─ Resilience: retry + circuit breaker + bulkhead
    │
    └─ FileSystemConnector: Directory → MCP tools + resources
        ├─ Tools: <name>_read, <name>_write, <name>_list
        ├─ Resources: file://<root_dir>/<path>
        └─ Guards: max size, allowed extensions, read-only
```

## Resilience Patterns

Applied to connectors and available for custom code:

| Pattern | Purpose | Config |
|---------|---------|--------|
| **Retry** | Retry failed operations with exponential backoff | `max_attempts`, `initial_backoff`, `max_backoff`, `multiplier` |
| **Circuit Breaker** | Stop calling failing services (open → half-open → closed) | `failure_threshold`, `success_threshold`, `open_timeout` |
| **Bulkhead** | Limit concurrent operations to prevent cascade failures | `max_concurrency` |

Patterns compose via `resilience.Policy`:

```go
policy := resilience.Policy{
    Retry:          retryConfig,
    CircuitBreaker: circuitBreaker,
    Bulkhead:       bulkhead,
}
result, err := policy.Execute(ctx, func(ctx context.Context) error {
    // operation
})
```

## Observability Stack

```
┌─────────────────────────────────────────────────┐
│                Observability                     │
│  ┌───────────┐  ┌─────────┐  ┌──────────────┐  │
│  │  Logging   │  │ Metrics │  │  Audit Log   │  │
│  │  (slog)    │  │ (prom)  │  │              │  │
│  │            │  │         │  │  TenantID    │  │
│  │ JSON/text  │  │ counters│  │  ToolCall    │  │
│  │ redaction  │  │ histos  │  │  Access      │  │
│  │ context    │  │ gauges  │  │  Events      │  │
│  └───────────┘  └─────────┘  └──────────────┘  │
│  ┌──────────────────────────────────────────┐   │
│  │         Correlation IDs                   │   │
│  │  X-Correlation-ID propagated through ctx  │   │
│  └──────────────────────────────────────────┘   │
└─────────────────────────────────────────────────┘
```

## Dependencies

mcpd has minimal external dependencies:

| Dependency | Purpose |
|-----------|---------|
| `gopkg.in/yaml.v3` | YAML config parsing |
| `github.com/fsnotify/fsnotify` | Config file watching |
| `golang.org/x/net` | HTTP/2 support |

All other functionality is built with Go's standard library (`net/http`, `log/slog`, `crypto/*`, `encoding/json`, etc.).

## Related Guides

- [Getting Started](getting-started.md) — build your first server
- [Configuration](configuration.md) — all config options
- [Writing Tools](writing-tools.md) — tool interface details
- [Writing Plugins](writing-plugins.md) — plugin system guide
- [Security](security.md) — auth, authz, TLS hardening
