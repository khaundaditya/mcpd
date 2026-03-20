# Performance Guide

This document describes mcpd's performance characteristics, benchmarking infrastructure, profiling tools, and baseline targets.

## Performance Targets

| Metric | Target | Measured On |
|--------|--------|-------------|
| JSON-RPC decode latency | < 5 µs per message | Intel Ultra 7 165U |
| Tool dispatch (echo, no I/O) | < 200 µs | Intel Ultra 7 165U |
| Middleware chain (full stack) | < 5 µs overhead | Intel Ultra 7 165U |
| RBAC evaluation | < 2 µs | Intel Ultra 7 165U |
| Token bucket rate check | < 100 ns | Intel Ultra 7 165U |
| Circuit breaker (closed path) | < 60 ns | Intel Ultra 7 165U |
| JWT authentication | < 15 µs | Intel Ultra 7 165U |
| API key authentication | < 500 ns | Intel Ultra 7 165U |
| End-to-end throughput | > 1,000 req/s (20 concurrent) | Intel Ultra 7 165U |
| P99 latency (end-to-end) | < 50 ms | Intel Ultra 7 165U |
| Error rate under load | < 0.1% | Intel Ultra 7 165U |

These are baseline targets. Actual performance will vary by hardware and workload.

## Running Benchmarks

### Quick Run

```bash
# Run all benchmarks
make bench

# Run benchmarks for a specific package
go test -bench=. -benchmem -run='^$' ./pkg/protocol/
go test -bench=. -benchmem -run='^$' ./pkg/engine/
go test -bench=. -benchmem -run='^$' ./pkg/auth/
go test -bench=. -benchmem -run='^$' ./pkg/authz/
go test -bench=. -benchmem -run='^$' ./pkg/ratelimit/
go test -bench=. -benchmem -run='^$' ./pkg/resilience/
go test -bench=. -benchmem -run='^$' ./pkg/middleware/
```

### Comparison with benchstat

```bash
# Save baseline benchmarks
go test -bench=. -benchmem -count=6 -run='^$' ./... | tee bench-old.txt

# Make changes...

# Run new benchmarks
go test -bench=. -benchmem -count=6 -run='^$' ./... | tee bench-new.txt

# Compare
benchstat bench-old.txt bench-new.txt
```

Install benchstat: `go install golang.org/x/perf/cmd/benchstat@latest`

### CI Integration

The `bench` job in `.github/workflows/ci.yml` automatically:
1. Runs benchmarks on the PR branch (6x for statistical significance)
2. Checks out the base branch and runs benchmarks there
3. Compares with `benchstat` and uploads results as artifacts
4. Warns on regressions

## Benchmark Suite

### Protocol (`pkg/protocol/bench_test.go`)

| Benchmark | What it Measures |
|-----------|-----------------|
| `BenchmarkDecodeMessage_Request` | JSON-RPC request parsing |
| `BenchmarkDecodeMessage_Response` | JSON-RPC response parsing |
| `BenchmarkDecodeMessage_Error` | JSON-RPC error parsing |
| `BenchmarkDecodeMessage_Notification` | JSON-RPC notification parsing |
| `BenchmarkDecodeMessage_LargeParams` | Parsing with large parameter objects |
| `BenchmarkDecodeMessage_Parallel` | Parallel message parsing |
| `BenchmarkNewRequest` | Request construction |
| `BenchmarkNewResponse` | Response construction |
| `BenchmarkNewNotification` | Notification construction |
| `BenchmarkRequestID_Marshal` | Request ID serialization |
| `BenchmarkRequestID_Unmarshal` | Request ID deserialization |

### Engine (`pkg/engine/bench_test.go`)

| Benchmark | What it Measures |
|-----------|-----------------|
| `BenchmarkRegistry_Get` | Tool lookup by name (100 tools) |
| `BenchmarkRegistry_List` | List all tools (100 tools) |
| `BenchmarkRegistry_Get_Parallel` | Concurrent tool lookup |
| `BenchmarkExecutor_Execute` | Full tool execution (validation + dispatch) |
| `BenchmarkExecutor_Execute_Validation` | Execution with multi-field validation |
| `BenchmarkExecutor_Execute_Parallel` | Concurrent tool execution |
| `BenchmarkTextResult` | Result construction helper |

### Authentication (`pkg/auth/bench_test.go`)

| Benchmark | What it Measures |
|-----------|-----------------|
| `BenchmarkJWTProvider_Authenticate` | JWT validation (HS256) |
| `BenchmarkJWTProvider_Authenticate_Parallel` | Concurrent JWT validation |
| `BenchmarkAPIKeyProvider_Authenticate` | API key lookup + validation |

### Authorization (`pkg/authz/bench_test.go`)

| Benchmark | What it Measures |
|-----------|-----------------|
| `BenchmarkRBAC_Evaluate_Allow` | RBAC allow path (role match) |
| `BenchmarkRBAC_Evaluate_Deny` | RBAC deny path (no match) |
| `BenchmarkRBAC_Evaluate_SuperRole` | Super role fast path |
| `BenchmarkRBAC_Evaluate_ManyRoles` | 50-rule policy evaluation |
| `BenchmarkRBAC_Evaluate_Parallel` | Concurrent RBAC evaluation |

### Rate Limiting (`pkg/ratelimit/bench_test.go`)

| Benchmark | What it Measures |
|-----------|-----------------|
| `BenchmarkTokenBucket_Allow` | Token bucket single-key |
| `BenchmarkTokenBucket_Allow_MultiKey` | Token bucket 1000 distinct keys |
| `BenchmarkTokenBucket_Allow_Parallel` | Concurrent token bucket |
| `BenchmarkFixedWindow_Allow` | Fixed window rate check |
| `BenchmarkSlidingWindow_Allow` | Sliding window rate check |

### Resilience (`pkg/resilience/bench_test.go`)

| Benchmark | What it Measures |
|-----------|-----------------|
| `BenchmarkCircuitBreaker_Execute_Closed` | Circuit breaker happy path |
| `BenchmarkCircuitBreaker_Execute_Open` | Circuit breaker rejection |
| `BenchmarkCircuitBreaker_Execute_Parallel` | Concurrent circuit breaker |
| `BenchmarkCircuitBreaker_State` | State read (atomic) |

### Middleware (`pkg/middleware/bench_test.go`)

| Benchmark | What it Measures |
|-----------|-----------------|
| `BenchmarkChain_Single` | Single middleware overhead |
| `BenchmarkChain_Full` | Full middleware stack (5 middleware) |
| `BenchmarkRecovery` | Panic recovery middleware |
| `BenchmarkRequestID_Middleware` | Request ID generation |
| `BenchmarkCORS` | CORS header processing |
| `BenchmarkBodyLimit` | Body size limiting |
| `BenchmarkChain_Full_Parallel` | Concurrent full stack |

## Fuzz Testing

Fuzz tests validate that parsers never panic on arbitrary input:

```bash
# Run all fuzz tests (30s each)
make fuzz

# Run specific fuzz target
go test -fuzz=FuzzDecodeMessage -fuzztime=30s ./pkg/protocol/
go test -fuzz=FuzzRequestID -fuzztime=30s ./pkg/protocol/
```

Fuzz tests run nightly in CI via `.github/workflows/fuzz.yml`. Crash artifacts are automatically uploaded.

## Profiling with pprof

### Built-in pprof Endpoint

Enable pprof in the server:

```go
transport := transport.NewHTTPTransport(handler,
    transport.WithAddress(":8080"),
    transport.WithPprof("/debug/pprof"),
)
```

**WARNING**: pprof exposes runtime data. Only enable on internal/debug ports.

### Standalone pprof Server

For production, run pprof on a separate port:

```go
pprofMux := transport.NewPprofMux()
go http.ListenAndServe("localhost:6060", pprofMux)
```

### Collecting Profiles

```bash
# CPU profile (30 seconds)
go tool pprof http://localhost:6060/debug/pprof/profile?seconds=30

# Heap profile
go tool pprof http://localhost:6060/debug/pprof/heap

# Goroutine stacks
curl http://localhost:6060/debug/pprof/goroutine?debug=2

# Allocation profile
go tool pprof http://localhost:6060/debug/pprof/allocs

# Mutex contention
go tool pprof http://localhost:6060/debug/pprof/mutex

# Block profile
go tool pprof http://localhost:6060/debug/pprof/block
```

### From Benchmarks

```bash
# CPU profile from benchmarks
go test -bench=BenchmarkExecutor_Execute -cpuprofile=cpu.prof -run='^$' ./pkg/engine/
go tool pprof -http=:8081 cpu.prof

# Memory profile from benchmarks
go test -bench=BenchmarkDecodeMessage -memprofile=mem.prof -run='^$' ./pkg/protocol/
go tool pprof -http=:8081 mem.prof
```

### CI Memory Profiling

The `memory-profile` job in CI automatically:
1. Runs benchmarks with `-memprofile`
2. Analyzes top allocators with `go tool pprof`
3. Uploads profile artifacts for offline analysis

## Goroutine Leak Detection

### In Tests

Use the `internal/testutil` package:

```go
import "github.com/mcp-framework/mcpd/internal/testutil"

func TestFoo(t *testing.T) {
    defer testutil.VerifyNoLeaks(t)
    // ... test code — any leaked goroutines will fail the test
}
```

### In TestMain

```go
func TestMain(m *testing.M) {
    code := m.Run()
    testutil.VerifyNoLeaksMain(2 * time.Second)
    os.Exit(code)
}
```

The implementation:
- Snapshots all goroutines after test completion
- Filters out known-safe goroutines (runtime, testing, HTTP internal)
- Retries for 2 seconds to allow natural cleanup
- Reports leaked goroutines with full stack traces

### CI Integration

The `goleak` job in CI runs `go test -race -count=1 -v ./...` to detect leaks.

## Load Testing

### Harness

The load test harness is at `test/loadtest/`. It drives concurrent JSON-RPC requests against a running server and reports latency percentiles and throughput.

```bash
# Start the server
./mcpd

# Run load test
go run ./test/loadtest/ -target=http://localhost:8080/mcp -duration=30s -concurrency=50
```

### Integrated Tests

```bash
# Start server, then:
MCPD_LOADTEST=1 MCPD_LOADTEST_TARGET=http://localhost:8080/mcp \
    go test -v -count=1 -timeout=120s ./test/loadtest/
```

### Validation Targets

| Metric | Target |
|--------|--------|
| Throughput (20 concurrent) | ≥ 1,000 req/s |
| P99 latency | ≤ 50 ms |
| Error rate | ≤ 0.1% |

## Design Decisions for Performance

1. **Zero external deps for hot paths**: Protocol parsing uses only `encoding/json` from stdlib. No reflection-heavy frameworks.

2. **RWMutex for read-heavy paths**: Registry, RBAC engine, and rate limiters use `sync.RWMutex` to allow concurrent reads.

3. **Atomic state for circuit breaker**: Circuit breaker state checks use `sync/atomic` for lock-free reads.

4. **Pre-allocated buffers**: Message encoding reuses `json.RawMessage` to avoid intermediate allocations.

5. **Constant-time auth**: JWT signature verification and API key comparison both use `crypto/subtle` / `hmac.Equal` for timing-safe comparison.

6. **Connection pooling**: Load test harness (and recommended production configurations) use `http.Transport` with tuned `MaxIdleConns` and `MaxIdleConnsPerHost`.
