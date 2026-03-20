# mcpd — MCP Server Framework for Go

[![CI](https://github.com/mcp-framework/mcpd/actions/workflows/ci.yml/badge.svg)](https://github.com/mcp-framework/mcpd/actions/workflows/ci.yml)
[![CodeQL](https://github.com/mcp-framework/mcpd/actions/workflows/codeql.yml/badge.svg)](https://github.com/mcp-framework/mcpd/actions/workflows/codeql.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/mcp-framework/mcpd)](https://goreportcard.com/report/github.com/mcp-framework/mcpd)
[![Go Reference](https://pkg.go.dev/badge/github.com/mcp-framework/mcpd.svg)](https://pkg.go.dev/github.com/mcp-framework/mcpd)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)

A **production-grade Model Context Protocol (MCP) server framework** written in Go.

Build secure, scalable, enterprise-ready MCP servers that expose tools, data sources, and workflows to AI agents.

---

## Table of Contents

- [Why mcpd?](#why-mcpd)
- [Features](#features)
- [Quick Start](#quick-start)
- [Architecture](#architecture)
- [Examples](#examples)
- [Documentation](#documentation)
- [API Reference](#api-reference)
- [Project Status](#project-status)
- [Contributing](#contributing)
- [Security](#security)
- [License](#license)

---

## Why mcpd?

| Problem | mcpd Solution |
|---------|---------------|
| MCP servers are tool-specific and fragile | Reusable framework with pluggable architecture |
| No production security controls | Built-in auth, RBAC/ABAC, rate limiting, audit logs |
| Hard to scale | Stateless design, horizontal scaling, Kubernetes-ready |
| No observability | Structured logging, Prometheus metrics, OpenTelemetry tracing |
| Language fragmentation | One Go framework — fast, safe, easy to deploy |

---

## Features

- **MCP Protocol Compliant** — JSON-RPC 2.0, tools, resources, prompts, capability negotiation, N + N-1 version support
- **Multiple Transports** — HTTP/SSE (Streamable HTTP), WebSocket, stdio
- **Security-First** — API key, JWT, OAuth2/OIDC auth; RBAC/ABAC authorization; mTLS
- **Rate Limiting** — Token bucket, fixed/sliding window; per-user, per-tenant, per-tool scopes
- **Plugin System** — Extend with custom tools, auth providers, policies, middleware
- **Observability** — `slog` structured logging, Prometheus metrics, OpenTelemetry tracing, audit logs
- **Resilience** — Circuit breakers, retries with backoff, bulkheads, graceful degradation
- **Sandbox Execution** — Process/container isolation for untrusted tools
- **Multi-Tenant** — Tenant isolation, per-tenant quotas and tool registries
- **Cloud-Native** — Docker, Helm chart, Kubernetes-ready, stateless design
- **Tested** — Unit, integration, E2E, benchmark, fuzz, and conformance tests; CI with race detection and vulnerability scanning

---

## Quick Start

### Install the binary

```bash
go install github.com/mcp-framework/mcpd/cmd/mcpd@latest
```

### Build from source

```bash
git clone https://github.com/mcp-framework/mcpd.git
cd mcpd
make build
./bin/mcpd
```

### Use as a library

```go
package main

import (
    "context"
    "fmt"
    "os"
    "os/signal"
    "syscall"

    "github.com/mcp-framework/mcpd/pkg/config"
    "github.com/mcp-framework/mcpd/pkg/engine"
    "github.com/mcp-framework/mcpd/pkg/protocol"
    "github.com/mcp-framework/mcpd/pkg/server"
    "github.com/mcp-framework/mcpd/pkg/transport"
)

func main() {
    ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    cfg := config.Default()
    srv, _ := server.NewBuilder("my-server", "0.1.0").
        WithConfig(cfg).
        WithCapabilities(protocol.ServerCapabilities{
            Tools: &protocol.ToolsCapability{ListChanged: true},
        }).
        Build()

    registry := engine.NewRegistry()
    registry.MustRegister(&engine.ToolFunc{
        Def: protocol.Tool{
            Name:        "echo",
            Description: "Echoes back the input",
            InputSchema: protocol.ToolInputSchema{
                Type: "object",
                Properties: map[string]map[string]any{
                    "message": {"type": "string", "description": "The message to echo"},
                },
                Required: []string{"message"},
            },
        },
        Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
            return engine.TextResult(fmt.Sprintf("echo: %s", args["message"])), nil
        },
    })

    executor := engine.NewExecutor(registry)
    handlers := engine.NewHandlers(executor)
    srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
    srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)

    httpTransport := transport.NewHTTPTransport(srv.HandleSession,
        transport.WithAddress(cfg.Server.Address),
    )
    srv.SetTransport(httpTransport)
    if err := srv.Start(ctx); err != nil {
        os.Exit(1)
    }
}
```

### Test it

```bash
# Initialize a session
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{
    "protocolVersion":"2025-03-26","capabilities":{},
    "clientInfo":{"name":"curl","version":"1.0"}}}'

# Call the echo tool (use the Mcp-Session-Id from the response above)
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: <session-id>" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{
    "name":"echo","arguments":{"message":"hello"}}}'
```

### Docker

```bash
docker run -p 8080:8080 ghcr.io/mcp-framework/mcpd:latest
```

---

## Architecture

```
┌──────────────────────────────────────────────────────────────┐
│                    AI Agent / MCP Client                      │
└──────────────────────────┬───────────────────────────────────┘
                           │
          ┌────────────────┼────────────────┐
          ▼                ▼                ▼
    ┌──────────┐    ┌──────────┐    ┌──────────┐
    │ HTTP/SSE │    │WebSocket │    │  stdio   │
    └────┬─────┘    └────┬─────┘    └────┬─────┘
         └───────────────┼───────────────┘
                         ▼
    ┌─────────────────────────────────────────────────────────┐
    │  Middleware: Auth → RBAC → Rate Limit → Request ID      │
    └────────────────────────┬────────────────────────────────┘
                             ▼
    ┌─────────────────────────────────────────────────────────┐
    │  Server: Session Handler → JSON-RPC Router → Dispatch   │
    └────────────────────────┬────────────────────────────────┘
                             ▼
    ┌──────────┬──────────────┬──────────────┬────────────────┐
    │ Tools    │  Resources   │   Prompts    │   Plugins      │
    │ Registry │  Registry    │   Registry   │   Manager      │
    └──────────┴──────────────┴──────────────┴────────────────┘
```

```
pkg/
├── protocol/      MCP protocol types, JSON-RPC, version negotiation
├── server/        Server lifecycle, builder, session handling
├── engine/        Tool/Resource/Prompt registries, executor, handlers
├── transport/     HTTP/SSE, WebSocket, stdio transports
├── config/        Configuration loading, validation, hot-reload
├── auth/          Authentication (API key, JWT, OAuth2, mTLS)
├── authz/         Authorization (RBAC, ABAC, composite policies)
├── middleware/     HTTP middleware (recovery, request ID, body limit)
├── ratelimit/     Rate limiting (token bucket, fixed/sliding window)
├── resilience/    Circuit breaker, retry, bulkhead
├── observability/ Logging, metrics, tracing, audit
├── plugin/        Plugin system (registry, manager, lifecycle)
├── connector/     External system connectors with resilience
├── sandbox/       Sandboxed tool execution
└── tenant/        Multi-tenancy (identification, isolation, quotas)
```

See [docs/architecture.md](docs/architecture.md) for the full design and request lifecycle.

---

## Examples

| Example | Description |
|---------|-------------|
| [basic-server](examples/basic-server/) | Tools, resources, prompts — full MCP server in ~280 lines |
| [stdio-server](examples/stdio-server/) | stdio transport for CLI tools, editor integrations, subprocess embedding |
| [websocket-server](examples/websocket-server/) | WebSocket transport for persistent bidirectional communication |
| [authenticated-server](examples/authenticated-server/) | JWT + API key auth, RBAC, rate limiting |
| [plugin-example](examples/plugin-example/) | Plugin system with weather tool plugin |
| [multi-tenant-server](examples/multi-tenant-server/) | Per-tenant tool isolation, quotas, and tenant resolution |
| [resilient-server](examples/resilient-server/) | Circuit breaker, retry with backoff, bulkhead concurrency control |
| [connector-server](examples/connector-server/) | Filesystem and HTTP connectors auto-registering tools |
| [config-file-server](examples/config-file-server/) | YAML config loading with environment variable substitution |

---

## Documentation

### Guides

| Document | Description |
|----------|-------------|
| [Getting Started](docs/getting-started.md) | Setup, first server, first tool |
| [Architecture](docs/architecture.md) | Package layout, component diagram, request lifecycle |
| [Configuration](docs/configuration.md) | All config options with YAML examples |
| [Writing Tools](docs/writing-tools.md) | Tool interface, input validation, best practices |
| [Writing Plugins](docs/writing-plugins.md) | Plugin types, lifecycle, capability interfaces |
| [Security](docs/security.md) | Auth providers, authorization, TLS, hardening |
| [Performance](docs/performance.md) | Benchmarking, profiling, optimization targets |

### Reference

| Document | Description |
|----------|-------------|
| [API Stability](docs/api-stability.md) | Package maturity levels, public API surface, type rules |
| [Wire-Format Versioning](docs/wire-format-versioning.md) | Protocol version negotiation, N + N-1 support |
| [Deprecation Policy](DEPRECATION.md) | Deprecation windows, migration process |
| [Changelog](CHANGELOG.md) | Release history |
| [Releasing](RELEASING.md) | Release process for maintainers |

---

## API Reference

Full API documentation is available at [pkg.go.dev/github.com/mcp-framework/mcpd](https://pkg.go.dev/github.com/mcp-framework/mcpd).

Key packages:

| Package | Description |
|---------|-------------|
| [`pkg/protocol`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/protocol) | MCP types, JSON-RPC, message encoding, version negotiation |
| [`pkg/server`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/server) | Server builder, lifecycle, session handling |
| [`pkg/engine`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/engine) | Tool/Resource/Prompt registries, executor, request handlers |
| [`pkg/transport`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/transport) | HTTP/SSE, WebSocket, stdio transports |
| [`pkg/config`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/config) | Configuration loading, validation, hot-reload |
| [`pkg/auth`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/auth) | JWT, API key, OAuth2, mTLS providers |
| [`pkg/authz`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/authz) | RBAC, ABAC authorization engines |
| [`pkg/middleware`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/middleware) | HTTP middleware chain |
| [`pkg/ratelimit`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/ratelimit) | Rate limiting strategies and scoping |
| [`pkg/resilience`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/resilience) | Circuit breaker, retry, bulkhead |
| [`pkg/plugin`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/plugin) | Plugin manager and capability interfaces |
| [`pkg/observability`](https://pkg.go.dev/github.com/mcp-framework/mcpd/pkg/observability) | Metrics, tracing, structured logging |

---

## Project Status

> **Pre-release** — APIs may change before v1.0. See [API Stability](docs/api-stability.md) for package maturity levels.

---

## Contributing

We welcome contributions! Please read:

- [CONTRIBUTING.md](CONTRIBUTING.md) — setup, code style, PR process
- [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) — community standards
- [GOVERNANCE.md](GOVERNANCE.md) — decision-making, maintainer ladder

All commits must include a `Signed-off-by` line ([DCO](https://developercertificate.org/)).

---

## Security

To report a vulnerability, please see [SECURITY.md](SECURITY.md).

**Do NOT open a public issue for security vulnerabilities.**

---

## License

[Apache License 2.0](LICENSE)

Copyright 2026 The mcpd Authors.
