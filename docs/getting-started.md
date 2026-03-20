# Getting Started

This guide walks you through building your first MCP server with mcpd.

## Prerequisites

- **Go 1.22+** — [install](https://go.dev/dl/)
- **curl** or an MCP-compatible client — for testing

## Install

### From source

```bash
git clone https://github.com/mcp-framework/mcpd.git
cd mcpd
go build -o bin/mcpd ./cmd/mcpd
```

### As a Go module

```bash
mkdir my-mcp-server && cd my-mcp-server
go mod init my-mcp-server
go get github.com/mcp-framework/mcpd
```

## Your First Server

Create `main.go`:

```go
package main

import (
    "context"
    "fmt"
    "log/slog"
    "os"
    "os/signal"
    "syscall"
    "time"

    "github.com/mcp-framework/mcpd/pkg/config"
    "github.com/mcp-framework/mcpd/pkg/engine"
    "github.com/mcp-framework/mcpd/pkg/protocol"
    "github.com/mcp-framework/mcpd/pkg/server"
    "github.com/mcp-framework/mcpd/pkg/transport"
)

func main() {
    ctx, stop := signal.NotifyContext(context.Background(),
        syscall.SIGINT, syscall.SIGTERM)
    defer stop()

    // Load default config (binds to :8080, path /mcp)
    cfg := config.Default()

    // Build the server
    srv, _ := server.NewBuilder("my-server", "0.1.0").
        WithConfig(cfg).
        WithCapabilities(protocol.ServerCapabilities{
            Tools: &protocol.ToolsCapability{ListChanged: true},
        }).
        Build()

    // Create a tool registry and register a tool
    registry := engine.NewRegistry()
    registry.MustRegister(&engine.ToolFunc{
        Def: protocol.Tool{
            Name:        "hello",
            Description: "Says hello to the given name",
            InputSchema: protocol.ToolInputSchema{
                Type: "object",
                Properties: map[string]map[string]any{
                    "name": {
                        "type":        "string",
                        "description": "Name to greet",
                    },
                },
                Required: []string{"name"},
            },
        },
        Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
            name, _ := args["name"].(string)
            return engine.TextResult(fmt.Sprintf("Hello, %s!", name)), nil
        },
    })

    // Wire the executor and handlers
    executor := engine.NewExecutor(registry,
        engine.WithDefaultTimeout(30*time.Second))

    handlers := engine.NewHandlers(executor)
    srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
    srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)

    // Set up HTTP transport and start
    httpTransport := transport.NewHTTPTransport(srv.HandleSession,
        transport.WithAddress(cfg.Server.Address),
        transport.WithPath(cfg.Transport.Path),
        transport.WithShutdownTimeout(cfg.Server.ShutdownTimeout.Duration),
        transport.WithLivenessCheck(srv.IsLive),
        transport.WithReadinessCheck(srv.IsReady),
    )
    srv.SetTransport(httpTransport)

    slog.Info("starting server", "addr", cfg.Server.Address)
    if err := srv.Start(ctx); err != nil {
        fmt.Fprintf(os.Stderr, "error: %v\n", err)
        os.Exit(1)
    }
}
```

Run it:

```bash
go run main.go
```

## Test Your Server

### Step 1: Initialize a session

```bash
curl -s -D - -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -d '{
    "jsonrpc": "2.0",
    "id": 1,
    "method": "initialize",
    "params": {
      "protocolVersion": "2025-03-26",
      "capabilities": {},
      "clientInfo": {"name": "curl", "version": "1.0"}
    }
  }'
```

Note the `Mcp-Session-Id` header in the response — you'll need it for subsequent requests.

### Step 2: List tools

```bash
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
```

### Step 3: Call your tool

```bash
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{
    "jsonrpc": "2.0",
    "id": 3,
    "method": "tools/call",
    "params": {
      "name": "hello",
      "arguments": {"name": "World"}
    }
  }'
```

Expected response:

```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "result": {
    "content": [{"type": "text", "text": "Hello, World!"}]
  }
}
```

## Health Checks

mcpd provides built-in health endpoints:

```bash
curl http://localhost:8080/healthz   # Liveness
curl http://localhost:8080/readyz    # Readiness
```

## Configuration

Create `mcpd.yaml` in the working directory for persistent configuration:

```yaml
server:
  name: my-server
  address: ":9090"
  shutdown_timeout: 30s

transport:
  type: http
  path: /mcp

logging:
  level: info
  format: json

metrics:
  enabled: true
  path: /metrics
```

Environment variables override config values:

```bash
MCPD_ADDR=:9090 go run main.go
```

See [Configuration Reference](configuration.md) for all options.

## Next Steps

| Guide | Description |
|-------|-------------|
| [Writing Tools](writing-tools.md) | Tool interface, validation, result types |
| [Writing Plugins](writing-plugins.md) | Plugin system, capability interfaces |
| [Architecture](architecture.md) | Request flow, middleware chain, components |
| [Configuration](configuration.md) | Complete config reference |
| [Security](security.md) | Auth, TLS, rate limiting, hardening |

## Examples

Working examples are in the `examples/` directory:

- [`basic-server`](../examples/basic-server/) — tools, resources, prompts
- [`authenticated-server`](../examples/authenticated-server/) — JWT auth + RBAC
- [`plugin-example`](../examples/plugin-example/) — custom plugin development
