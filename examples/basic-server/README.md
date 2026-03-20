# Basic Server Example

A minimal MCP server that demonstrates tools, resources, and prompts.

## What It Shows

- **3 Tools**: `calculate`, `greet`, `current_time`
- **2 Resources**: `info://server` (static), `greeting://{name}` (template)
- **2 Prompts**: `summarize` (template), `code-review` (function)
- Builder pattern for server construction
- `ToolFunc`, `ResourceFunc`, `PromptFunc`, and `TemplatePrompt` adapters

## Run

```bash
cd examples/basic-server
go run main.go
```

The server starts on `http://localhost:8080/mcp`.

## Test with curl

### Initialize a session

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

Copy the `Mcp-Session-Id` header from the response.

### List tools

```bash
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
```

### Call the calculator

```bash
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{
    "jsonrpc": "2.0",
    "id": 3,
    "method": "tools/call",
    "params": {
      "name": "calculate",
      "arguments": {"operation": "multiply", "a": 6, "b": 7}
    }
  }'
```

### Read a resource

```bash
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"info://server"}}'
```

### Get a prompt

```bash
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{
    "jsonrpc": "2.0",
    "id": 5,
    "method": "prompts/get",
    "params": {
      "name": "summarize",
      "arguments": {"topic": "quantum computing", "style": "brief"}
    }
  }'
```
