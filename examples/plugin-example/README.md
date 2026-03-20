# Plugin Example

Demonstrates building a custom MCP plugin and loading it into a server.

## What It Shows

- Implementing `plugin.Plugin` + `plugin.ToolProvider` interfaces
- Registering a plugin via `plugin.Register()` in `init()`
- Reading per-plugin configuration
- Plugin lifecycle: `Init` → `Health` → `Close`
- Plugin manager wiring with `plugin.NewManager()`

## Project Structure

```
plugin-example/
├── main.go              # Server that loads the weather plugin
├── weather/
│   └── plugin.go        # The weather plugin implementation
└── README.md
```

## Run

```bash
cd examples/plugin-example
go run main.go
```

## Test with curl

```bash
# Initialize
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}'

# List tools (should show weather_current, weather_forecast)
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'

# Get current weather
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"weather_current","arguments":{"city":"London"}}}'

# Get forecast
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"weather_forecast","arguments":{"city":"Tokyo","days":5}}}'
```

## Writing Your Own Plugin

1. Create a package (e.g., `myplugin/`)
2. Implement `plugin.Plugin` (required) and capability interfaces (`plugin.ToolProvider`, etc.)
3. Call `plugin.Register(&MyPlugin{})` in `init()`
4. Import the package anonymously in your server: `import _ "path/to/myplugin"`
5. Configure the plugin in the plugin manager entries

See [Writing Plugins](../../docs/writing-plugins.md) for the full guide.
