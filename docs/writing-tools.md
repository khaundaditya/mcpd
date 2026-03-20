# Writing Tools

Tools are the primary way MCP servers expose functionality to AI agents. This guide covers everything you need to know to write, register, and test MCP tools.

## The Tool Interface

Every tool implements the `engine.Tool` interface:

```go
type Tool interface {
    // Definition returns the MCP tool definition (name, description, schema).
    Definition() protocol.Tool

    // Execute runs the tool with validated arguments.
    Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error)
}
```

## Quick Path: ToolFunc

For most tools, use the `engine.ToolFunc` adapter — no need to define a struct:

```go
registry.MustRegister(&engine.ToolFunc{
    Def: protocol.Tool{
        Name:        "echo",
        Description: "Echoes back the input message",
        InputSchema: protocol.ToolInputSchema{
            Type: "object",
            Properties: map[string]map[string]any{
                "message": {
                    "type":        "string",
                    "description": "The message to echo",
                },
            },
            Required: []string{"message"},
        },
    },
    Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
        msg, _ := args["message"].(string)
        return engine.TextResult("echo: " + msg), nil
    },
})
```

## Struct-Based Tools

For complex tools that need state, implement the interface on a struct:

```go
type DatabaseTool struct {
    db     *sql.DB
    logger *slog.Logger
}

func (t *DatabaseTool) Definition() protocol.Tool {
    return protocol.Tool{
        Name:        "db_query",
        Description: "Run a read-only database query",
        InputSchema: protocol.ToolInputSchema{
            Type: "object",
            Properties: map[string]map[string]any{
                "query": {"type": "string", "description": "SQL SELECT query"},
                "limit": {"type": "number", "description": "Max rows (default 100)"},
            },
            Required: []string{"query"},
        },
    }
}

func (t *DatabaseTool) Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
    query, _ := args["query"].(string)
    // ... execute query with context ...
    return engine.TextResult(resultJSON), nil
}
```

Register it:

```go
registry.MustRegister(&DatabaseTool{db: db, logger: logger})
```

## Input Schema

The input schema uses JSON Schema vocabulary to describe expected arguments:

```go
InputSchema: protocol.ToolInputSchema{
    Type: "object",
    Properties: map[string]map[string]any{
        "name":      {"type": "string",  "description": "User's name"},
        "age":       {"type": "number",  "description": "User's age"},
        "active":    {"type": "boolean", "description": "Whether the user is active"},
        "tags":      {"type": "array",   "description": "List of tags"},
    },
    Required: []string{"name"},
}
```

### Supported Types

| JSON Schema Type | Go Type in `args` | Example |
|-----------------|-------------------|---------|
| `string` | `string` | `args["name"].(string)` |
| `number` | `float64` | `args["age"].(float64)` |
| `boolean` | `bool` | `args["active"].(bool)` |
| `array` | `[]any` | `args["tags"].([]any)` |
| `object` | `map[string]any` | `args["meta"].(map[string]any)` |

### Input Validation

The Executor automatically validates inputs against the schema before calling your handler:

- Required fields must be present
- Field types must match the schema type
- Unknown properties are passed through (no strict mode)

If validation fails, the Executor returns an `ErrInvalidParams` error to the client without calling your handler.

## Result Helpers

mcpd provides convenience functions for common result types:

### Text Result

```go
return engine.TextResult("Operation completed successfully"), nil
```

### Error Result

Return a result (not a Go error) to indicate a tool-level failure the client should see:

```go
if input == "" {
    return engine.ErrorResult("input must not be empty"), nil
}
```

### Image Result

```go
// base64-encoded image data
return engine.ImageResult(base64Data, "image/png"), nil
```

### Multi-Content Result

```go
return engine.MultiContentResult(
    protocol.Content{Type: "text", Text: "Analysis complete:"},
    protocol.Content{Type: "image", Data: chartData, MIMEType: "image/png"},
), nil
```

### Returning Go Errors

Return a Go `error` (second return value) for unexpected failures. These are logged server-side and returned to the client as a generic "internal server error" to avoid leaking implementation details:

```go
result, err := db.Query(ctx, query)
if err != nil {
    return nil, fmt.Errorf("database query failed: %w", err)
}
```

## Context

The `context.Context` passed to `Execute` carries:

| Value | Access | Description |
|-------|--------|-------------|
| Deadline | `ctx.Deadline()` | Per-tool timeout (default 30s) |
| Cancellation | `ctx.Done()` | Client cancelled or timeout |
| Auth identity | `auth.IdentityFromContext(ctx)` | Authenticated user (if auth enabled) |
| Tenant ID | `tenant.TenantFromContext(ctx)` | Current tenant (if tenancy enabled) |
| Correlation ID | `observability.CorrelationID(ctx)` | Request tracing ID |

Always respect context cancellation in long-running operations:

```go
func (t *MyTool) Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
    for i := 0; i < 1000; i++ {
        select {
        case <-ctx.Done():
            return nil, ctx.Err()
        default:
            // do work
        }
    }
    return engine.TextResult("done"), nil
}
```

## The Executor

The `engine.Executor` wraps tool dispatch with:

- **Input validation** — schema-based before handler is called
- **Timeout enforcement** — configurable default (30s) and per-tool overrides
- **Panic recovery** — panics in handlers are caught and returned as errors
- **Sandbox enforcement** — optional sandbox policies (network, filesystem, resources)

### Configure the Executor

```go
executor := engine.NewExecutor(registry,
    engine.WithDefaultTimeout(60*time.Second),    // global default
    engine.WithToolTimeout("slow_tool", 5*time.Minute), // per-tool override
    engine.WithSandbox(sandboxManager),            // optional sandbox
)
```

## The Registry

The `engine.Registry` provides thread-safe tool management:

```go
registry := engine.NewRegistry()

// Register (returns error if duplicate)
err := registry.Register(myTool)

// Register (panics if duplicate — for init-time registration)
registry.MustRegister(myTool)

// Unregister
removed := registry.Unregister("my_tool")

// Lookup
tool := registry.Get("my_tool")

// List all tools (for tools/list handler)
tools, nextCursor := registry.List("", 0)

// Count
count := registry.Count()
```

## Naming Conventions

- Use `snake_case` for tool names: `file_read`, `db_query`, `weather_forecast`
- Use descriptive names that indicate the action: `search_documents` not `documents`
- Prefix related tools with a common namespace: `git_commit`, `git_push`, `git_status`
- Keep descriptions concise but descriptive — they're shown to AI agents

## Testing Tools

Test tools by calling `Execute` directly:

```go
func TestCalculateTool(t *testing.T) {
    tool := &engine.ToolFunc{
        Def: protocol.Tool{Name: "calculate", ...},
        Handler: handleCalculate,
    }

    result, err := tool.Execute(context.Background(), map[string]any{
        "operation": "add",
        "a":         float64(10),
        "b":         float64(32),
    })
    if err != nil {
        t.Fatal(err)
    }
    if result.Content[0].Text != "10 add 32 = 42" {
        t.Errorf("unexpected: %s", result.Content[0].Text)
    }
}
```

Or test through the Executor for validation + timeout:

```go
func TestViaExecutor(t *testing.T) {
    registry := engine.NewRegistry()
    registry.MustRegister(myTool)
    executor := engine.NewExecutor(registry)

    result, err := executor.Execute(context.Background(), "my_tool", map[string]any{
        "input": "test",
    })
    // ...
}
```

## Registering Tools from Plugins

Plugins can provide tools via the `plugin.ToolProvider` interface. See [Writing Plugins](writing-plugins.md) for details. Plugin-provided tools are automatically registered into the tool registry during plugin initialization.

## Next Steps

- [Writing Plugins](writing-plugins.md) — extend the server with plugins
- [Configuration](configuration.md) — tool timeouts, sandbox settings
- [Security](security.md) — authorization per tool, sandbox policies
