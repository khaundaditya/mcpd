# Authenticated Server Example

An MCP server with JWT authentication, API key auth, and RBAC authorization.

## What It Shows

- **JWT authentication** with HS256 signing, issuer/audience validation
- **API key authentication** with SHA-256 hashed keys and prefix validation
- **RBAC authorization** with role-based tool access control
- **Rate limiting** per user (60 requests/minute)
- Two roles: `reader` (can only call `echo`) and `admin` (full access)

## Run

```bash
cd examples/authenticated-server
go run main.go
```

The server prints demo JWT tokens and API keys on startup.

## Test with curl

### Using JWT (reader role)

```bash
# Copy the "Reader JWT" printed at startup
TOKEN="<reader-jwt-from-startup>"

# Initialize
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}'

# Call echo (allowed for reader)
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"echo","arguments":{"message":"hello"}}}'

# Call admin_status (denied for reader → authorization error)
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"admin_status","arguments":{}}}'
```

### Using API Key (admin role)

```bash
# Initialize with admin API key
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "X-API-Key: mcpd_demo_admin_key_99999" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"curl","version":"1.0"}}}'

# Call admin_status (allowed for admin)
curl -s -X POST http://localhost:8080/mcp \
  -H "Content-Type: application/json" \
  -H "X-API-Key: mcpd_demo_admin_key_99999" \
  -H "Mcp-Session-Id: YOUR_SESSION_ID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"admin_status","arguments":{}}}'
```

## Authentication Flow

1. Request arrives with `Authorization: Bearer <jwt>` or `X-API-Key: <key>`
2. Auth middleware tries JWT provider first, then API key provider
3. First successful authentication sets the identity in context
4. RBAC authorizer checks if the identity's roles grant access to the requested tool
5. If authorized, the tool handler receives the authenticated context
