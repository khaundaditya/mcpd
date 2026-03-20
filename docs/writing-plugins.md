# Writing Plugins

Plugins are self-contained extensions that add capabilities to an mcpd server. This guide covers how to build, register, configure, and test plugins.

## Plugin Architecture

The plugin system follows Go's `database/sql` driver pattern:

1. **Define** a struct implementing `plugin.Plugin` (and capability interfaces)
2. **Register** it via `plugin.Register()` in an `init()` function
3. **Import** the package anonymously in your server binary
4. **Configure** it via YAML config or `plugin.PluginEntry`

The plugin manager discovers, initializes, and manages plugin lifecycle automatically.

## The Plugin Interface

Every plugin must implement:

```go
type Plugin interface {
    // Name returns the unique identifier (used as YAML config key).
    Name() string

    // Version returns the semantic version (e.g. "1.2.3").
    Version() string

    // Init initializes the plugin. Called once at startup.
    // Returning an error aborts server startup.
    Init(ctx context.Context, pctx PluginContext) error

    // Health returns nil if the plugin is operating normally.
    // Called periodically by the health check system.
    Health(ctx context.Context) error

    // Close performs graceful shutdown. Release resources here.
    Close() error
}
```

## Capability Interfaces

Implement one or more to declare what your plugin provides:

| Interface | Method | Description |
|-----------|--------|-------------|
| `ToolProvider` | `Tools() []engine.Tool` | Provides MCP tools |
| `ResourceProvider` | `Resources() []engine.Resource` | Provides MCP resources |
| `PromptProvider` | `Prompts() []engine.Prompt` | Provides MCP prompts |
| `AuthProvider` | `AuthProviders() []auth.AuthProvider` | Provides auth backends |
| `PolicyProvider` | `PolicyEngines() []authz.PolicyEngine` | Provides authz policies |
| `MiddlewareProvider` | `Middleware() []func(http.Handler) http.Handler` | Provides HTTP middleware |

The manager auto-registers tools, resources, and prompts into their respective registries.

## PluginContext

Plugins receive a `PluginContext` during `Init`:

```go
type PluginContext struct {
    // Logger is a structured logger scoped to this plugin.
    Logger *slog.Logger

    // Config is the per-plugin YAML configuration (map[string]any).
    Config map[string]any

    // Server provides access to registries for dynamic registration.
    Server ServerServices
}
```

`ServerServices` exposes:

```go
type ServerServices struct {
    ToolRegistry     *engine.Registry
    ResourceRegistry *engine.ResourceRegistry
    PromptRegistry   *engine.PromptRegistry
}
```

## Complete Example

### 1. Define the plugin

```go
// Package myplugin provides an example plugin.
package myplugin

import (
    "context"
    "fmt"
    "log/slog"

    "github.com/mcp-framework/mcpd/pkg/engine"
    "github.com/mcp-framework/mcpd/pkg/plugin"
    "github.com/mcp-framework/mcpd/pkg/protocol"
)

func init() {
    plugin.Register(&MyPlugin{})
}

type MyPlugin struct {
    logger  *slog.Logger
    prefix  string
}

func (p *MyPlugin) Name() string    { return "my-plugin" }
func (p *MyPlugin) Version() string { return "1.0.0" }

func (p *MyPlugin) Init(_ context.Context, pctx plugin.PluginContext) error {
    p.logger = pctx.Logger

    // Read config with a default.
    p.prefix = "default"
    if v, ok := pctx.Config["prefix"].(string); ok {
        p.prefix = v
    }

    p.logger.Info("initialized", "prefix", p.prefix)
    return nil
}

func (p *MyPlugin) Health(_ context.Context) error { return nil }

func (p *MyPlugin) Close() error {
    p.logger.Info("closing")
    return nil
}

// Tools implements plugin.ToolProvider.
func (p *MyPlugin) Tools() []engine.Tool {
    return []engine.Tool{
        &engine.ToolFunc{
            Def: protocol.Tool{
                Name:        fmt.Sprintf("%s_hello", p.prefix),
                Description: "Says hello with a configurable prefix",
                InputSchema: protocol.ToolInputSchema{
                    Type: "object",
                    Properties: map[string]map[string]any{
                        "name": {"type": "string", "description": "Name to greet"},
                    },
                    Required: []string{"name"},
                },
            },
            Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
                name, _ := args["name"].(string)
                return engine.TextResult(fmt.Sprintf("[%s] Hello, %s!", p.prefix, name)), nil
            },
        },
    }
}
```

### 2. Import and configure

In your server's `main.go`:

```go
import (
    _ "path/to/myplugin"  // registers via init()
)
```

Configure in YAML:

```yaml
plugins:
  entries:
    my-plugin:
      enabled: true
      config:
        prefix: "custom"
```

Or programmatically:

```go
mgr := plugin.NewManager(plugin.ManagerConfig{
    Plugins: map[string]plugin.PluginEntry{
        "my-plugin": {
            Config: map[string]any{"prefix": "custom"},
        },
    },
    Logger: slog.Default(),
    Services: plugin.ServerServices{
        ToolRegistry: registry,
    },
})
err := mgr.Init(ctx)
defer mgr.Close()
```

## Configuration

Plugin configuration is a free-form `map[string]any` — plugins parse their own config:

```yaml
plugins:
  enabled: true          # global toggle (default: true)
  health_check_interval: 30s   # periodic health check frequency
  init_timeout: 30s            # max time for each plugin's Init()
  entries:
    my-plugin:
      enabled: true       # per-plugin toggle
      config:
        api_url: "https://api.example.com"
        timeout: "10s"
        retries: 3
```

### Config Helpers

Use type assertions with defaults:

```go
func configString(cfg map[string]any, key, def string) string {
    if v, ok := cfg[key].(string); ok {
        return v
    }
    return def
}

func configBool(cfg map[string]any, key string, def bool) bool {
    if v, ok := cfg[key].(bool); ok {
        return v
    }
    return def
}

func configInt(cfg map[string]any, key string, def int) int {
    if v, ok := cfg[key].(float64); ok { // YAML numbers decode as float64
        return int(v)
    }
    return def
}
```

## Plugin Lifecycle

```
Register() ──► Manager.Init() ──► Plugin.Init() ──► Tools()/Resources()/Prompts()
                                       │
                                       ▼
                              Health checks (periodic)
                                       │
                                       ▼
                              Manager.Close() ──► Plugin.Close() (reverse order)
```

1. **Registration**: `plugin.Register()` is called in `init()`. This only stores the plugin in a global registry.
2. **Discovery**: `Manager.Init()` reads the global registry, filters by config (enabled/disabled).
3. **Initialization**: `Plugin.Init()` is called with context, logger, config, and server services.
4. **Auto-registration**: Tools, resources, and prompts are registered into their respective registries.
5. **Health checks**: If configured, health is checked periodically; warnings are logged for unhealthy plugins.
6. **Shutdown**: `Plugin.Close()` is called in reverse initialization order during server shutdown.

## Multi-Capability Plugins

A single plugin can implement multiple capability interfaces:

```go
type FullPlugin struct { /* ... */ }

// Core plugin interface
func (p *FullPlugin) Name() string    { return "full-plugin" }
func (p *FullPlugin) Version() string { return "1.0.0" }
func (p *FullPlugin) Init(ctx context.Context, pctx plugin.PluginContext) error { /* ... */ }
func (p *FullPlugin) Health(ctx context.Context) error { return nil }
func (p *FullPlugin) Close() error { return nil }

// Provides tools
func (p *FullPlugin) Tools() []engine.Tool { /* ... */ }

// Provides auth
func (p *FullPlugin) AuthProviders() []auth.AuthProvider { /* ... */ }

// Provides middleware
func (p *FullPlugin) Middleware() []func(http.Handler) http.Handler { /* ... */ }
```

## Testing Plugins

Test plugins by calling their methods directly:

```go
func TestMyPlugin(t *testing.T) {
    p := &MyPlugin{}

    // Test initialization
    err := p.Init(context.Background(), plugin.PluginContext{
        Logger: slog.Default(),
        Config: map[string]any{"prefix": "test"},
        Server: plugin.ServerServices{
            ToolRegistry: engine.NewRegistry(),
        },
    })
    if err != nil {
        t.Fatal(err)
    }

    // Test health
    if err := p.Health(context.Background()); err != nil {
        t.Fatal(err)
    }

    // Test tools
    tools := p.Tools()
    if len(tools) != 1 {
        t.Fatalf("expected 1 tool, got %d", len(tools))
    }
    if tools[0].Definition().Name != "test_hello" {
        t.Errorf("unexpected tool name: %s", tools[0].Definition().Name)
    }

    // Test tool execution
    result, err := tools[0].Execute(context.Background(), map[string]any{"name": "World"})
    if err != nil {
        t.Fatal(err)
    }
    if result.Content[0].Text != "[test] Hello, World!" {
        t.Errorf("unexpected result: %s", result.Content[0].Text)
    }

    // Test cleanup
    if err := p.Close(); err != nil {
        t.Fatal(err)
    }
}
```

## Built-in Example

See `pkg/plugin/example/system_info.go` for a production-quality example that provides `system_uptime` and `system_runtime` tools.

## Next Steps

- [Writing Tools](writing-tools.md) — tool interface deep-dive
- [Configuration](configuration.md) — plugin config section reference
- [Architecture](architecture.md) — how plugins fit into the request lifecycle
