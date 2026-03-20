# Resilient Server Example

An MCP server that demonstrates production resilience patterns: circuit breaker, retry, and bulkhead.

## Features

| Pattern | Description |
|---|---|
| Circuit Breaker | Opens after 3 consecutive failures, half-opens after 5 s |
| Retry | Up to 3 attempts with exponential backoff + jitter |
| Bulkhead | Limits concurrent executions to 5 |
| Combined Policy | All 3 patterns composed: Bulkhead → Circuit Breaker → Retry → fn |

## Tools

| Tool | Description |
|---|---|
| `lookup` | Queries a simulated flaky service (~40% failure rate), protected by the full resilience policy |
| `resilience_status` | Reports circuit breaker state, bulkhead availability, and call counters |
| `reset_circuit` | Manually resets the circuit breaker to closed state |

## Run

```bash
cd examples/resilient-server
go run main.go
```

## Try It

### Initialize

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","clientInfo":{"name":"demo","version":"1.0"},"capabilities":{}}}'
```

### Call the flaky lookup (may succeed or fail)

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"lookup","arguments":{"query":"resilience patterns"}}}' | jq .
```

### Check resilience status

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"resilience_status","arguments":{}}}' | jq .
```

### Trip the circuit (call lookup repeatedly until it opens)

```bash
for i in $(seq 1 10); do
  curl -s http://localhost:8080/mcp \
    -d '{"jsonrpc":"2.0","id":'$i',"method":"tools/call","params":{"name":"lookup","arguments":{"query":"test"}}}' | jq -r '.result.content[0].text // .error.message'
done
```

### Reset the circuit breaker

```bash
curl -s http://localhost:8080/mcp \
  -d '{"jsonrpc":"2.0","id":99,"method":"tools/call","params":{"name":"reset_circuit","arguments":{}}}' | jq .
```

## Key Concepts

- **`resilience.Policy`** — Composes circuit breaker, retry, and bulkhead into a single `Execute(ctx, fn)` call
- **`resilience.NewCircuitBreaker`** — Three-state machine (closed → open → half-open) with configurable thresholds
- **`resilience.Retry`** — Exponential backoff with jitter and retryable-error predicate
- **`resilience.NewBulkhead`** — Semaphore-based concurrency limiter with blocking and non-blocking modes
