# Config-File Server Example

An MCP server that loads all configuration from a YAML file, demonstrating the `config.Load()` pipeline with environment variable substitution.

## Features

| Feature | Description |
|---|---|
| YAML loading | All config driven by `mcpd.yaml` — no hardcoded values |
| Env var substitution | `${MCPD_ADDR:-:8080}` expands at load time |
| Config validation | `config.Load()` validates all fields automatically |
| Rate limiting | Configured via YAML (120 req/min global) |
| CORS | Configured via YAML |
| Structured logging | Level and format driven by config |

## Files

| File | Description |
|---|---|
| `main.go` | Server code that loads config and wires everything |
| `mcpd.yaml` | YAML configuration file with all settings |

## Run

```bash
cd examples/config-file-server
go run main.go
```

### Override via environment variables

```bash
# Custom address
MCPD_ADDR=:9090 go run main.go

# Warning-only logging
MCPD_LOG_LEVEL=warn go run main.go

# Both
MCPD_ADDR=:9090 MCPD_LOG_LEVEL=error go run main.go
```

## Try It

### Initialize

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"demo","version":"1.0"},"capabilities":{}}}'
```

### View current config

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"config_info","arguments":{}}}' | jq .
```

### Echo (rate-limited to 120 req/min)

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"message":"hello from config"}}}' | jq .
```

## Configuration Reference

The `mcpd.yaml` file supports all config sections. This example uses:

```yaml
server:       # name, address, timeouts, body size
transport:    # type, path, CORS
logging:      # level, format, source location
metrics:      # enabled, path
rate_limit:   # enabled, strategy, limits[]
```

See [configs/default.yaml](../../configs/default.yaml) for the full reference with all available fields.

## Key Concepts

- **`config.Load(path)`** — Reads YAML, expands `${ENV:-default}` placeholders, merges with production defaults, validates
- **`config.LoadBytes(data)`** — Same pipeline from raw bytes (useful for embedded configs or tests)
- **`config.Validate(cfg)`** — Returns `*ValidationError` listing all invalid fields
- **`config.Default()`** — Returns a `*Config` with production-safe defaults (used as merge base)
