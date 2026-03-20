# websocket-server Example

An MCP server using the WebSocket transport for persistent bidirectional communication.

## Overview

Each incoming WebSocket connection becomes an independent MCP session.
Messages are exchanged as JSON text frames — one JSON-RPC message per frame.

This transport is ideal for:

- Browser-based MCP clients
- Persistent bidirectional streaming
- Low-overhead high-frequency messaging
- Scenarios where HTTP/SSE polling is too expensive

## Run

```bash
go run main.go
```

The server listens on `ws://localhost:8081/ws`.

## Test

Connect with any WebSocket client:

```bash
# Using websocat (https://github.com/vi/websocat)
websocat ws://localhost:8081/ws

# Or wscat (npm install -g wscat)
wscat -c ws://localhost:8081/ws
```

Then send JSON-RPC messages:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"wscat","version":"1.0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hello from websocket"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"time","arguments":{}}}
```

## Health Endpoints

```bash
curl http://localhost:8081/healthz
curl http://localhost:8081/readyz
```

## Tools

| Tool | Description |
|------|-------------|
| `echo` | Echoes back the input text |
| `time` | Returns the current server time in RFC 3339 format |
