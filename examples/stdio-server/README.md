# stdio-server Example

A minimal MCP server using the stdio transport for local/embedded use.

## Overview

This example demonstrates using the stdio transport, which communicates via
newline-delimited JSON on stdin/stdout. This is the standard transport for:

- CLI tools invoked by AI agents
- Editor/IDE integrations (e.g. VS Code, Cursor)
- Subprocess-based server embedding
- Testing and debugging

## Run

```bash
go run main.go
```

The server logs to stderr and reads/writes JSON-RPC messages on stdin/stdout.

## Test

Paste these lines one at a time into stdin:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"manual","version":"1.0"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"greet","arguments":{"name":"World"}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"uppercase","arguments":{"text":"hello mcp"}}}
{"jsonrpc":"2.0","id":5,"method":"prompts/list"}
{"jsonrpc":"2.0","id":6,"method":"prompts/get","params":{"name":"explain","arguments":{"topic":"circuit breakers"}}}
```

## Tools

| Tool | Description |
|------|-------------|
| `greet` | Returns a personalized greeting |
| `uppercase` | Converts text to uppercase |

## Prompts

| Prompt | Description |
|--------|-------------|
| `explain` | Generates an explanation prompt for a topic |
