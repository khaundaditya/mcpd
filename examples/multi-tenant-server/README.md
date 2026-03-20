# Multi-Tenant Server Example

An MCP server that isolates tools and enforces quotas per tenant.

## Features

| Feature | Description |
|---|---|
| Tenant resolution | Identifies tenant from `X-Tenant-Id` HTTP header |
| Overlay isolation | All tenants see global tools plus their own extensions |
| Per-tenant tools | `acme` tenant gets an exclusive `acme_report` tool |
| Tool denial | `restricted` tenant is blocked from the `status` tool |
| Quota enforcement | Per-tenant call limits with tenant-specific overrides |

## Run

```bash
cd examples/multi-tenant-server
go run main.go
```

## Try It

### Initialize (default tenant — no header)

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"demo","version":"1.0"},"capabilities":{}}}'
```

### List tools — default tenant

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' | jq .
```

Returns: `echo`, `status`

### List tools — acme tenant (sees extra tool)

```bash
curl -s http://localhost:8080/mcp \
  -H "X-Tenant-Id: acme" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}' | jq .
```

Returns: `echo`, `status`, `acme_report`

### Call tenant-scoped tool

```bash
curl -s http://localhost:8080/mcp \
  -H "X-Tenant-Id: acme" \
  -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"acme_report","arguments":{"period":"weekly"}}}' | jq .
```

### Denied tool (restricted tenant)

```bash
curl -s http://localhost:8080/mcp \
  -H "X-Tenant-Id: restricted" \
  -d '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"status","arguments":{}}}' | jq .
```

Returns an error — `status` is denied for the `restricted` tenant.

## Tenant Configuration

| Tenant | Visible Tools | Quota |
|---|---|---|
| `default` | echo, status | 100 calls/hr |
| `acme` | echo, status, acme_report | 500 calls/hr |
| `restricted` | echo | 10 calls/hr |

## Key Concepts

- **`tenant.NewResolver`** — Resolves tenant identity from request context (header, JWT claim, or both)
- **`tenant.NewTenantRegistry`** — Manages per-tenant tool visibility with shared/isolated/overlay modes
- **`tenant.NewQuota`** — Enforces per-tenant call quotas with tenant-specific overrides
- **`tenant.Middleware`** — HTTP middleware that injects tenant ID into the request context
