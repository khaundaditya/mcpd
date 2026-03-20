# API Stability

This document defines the public API surface of mcpd, package maturity levels,
and the export policy for all Go packages.

## Versioning

mcpd follows [Semantic Versioning 2.0.0](https://semver.org/). See [DEPRECATION.md](../DEPRECATION.md)
for the deprecation timeline and migration process.

## Package Maturity Levels

| Level | Symbol | Meaning |
|-------|--------|---------|
| **Stable** | `🟢` | Public API. Covered by semver. Breaking changes only in major releases. |
| **Beta** | `🟡` | Functional and tested but API may change in minor releases with deprecation notice. |
| **Experimental** | `🔴` | May change or be removed without notice. Not covered by stability guarantees. |

## Public API Surface

### Stable Packages (`pkg/`)

These packages form the public Go API. All exported symbols are part of the
supported API surface unless documented otherwise.

| Package | Level | Description |
|---------|-------|-------------|
| `pkg/protocol` | 🟢 Stable | MCP protocol types, JSON-RPC codec, version negotiation |
| `pkg/server` | 🟢 Stable | Server builder, handler registration, lifecycle |
| `pkg/engine` | 🟢 Stable | Tool/Resource/Prompt interfaces and registry |
| `pkg/config` | 🟢 Stable | Configuration loading, validation, hot-reload |
| `pkg/transport` | 🟢 Stable | Transport interface, HTTP transport, options |
| `pkg/auth` | 🟢 Stable | Authentication providers (JWT, API key, OAuth2, mTLS) |
| `pkg/authz` | 🟢 Stable | Authorization engines (RBAC, ABAC), policy interface |
| `pkg/middleware` | 🟢 Stable | HTTP middleware (recovery, CORS, request ID, body limit) |
| `pkg/ratelimit` | 🟢 Stable | Rate limiter interface and implementations |
| `pkg/resilience` | 🟢 Stable | Circuit breaker, retry, bulkhead |
| `pkg/observability` | 🟡 Beta | Logging, metrics, tracing (metrics API may evolve) |
| `pkg/plugin` | 🟡 Beta | Plugin system (loader interface may evolve) |
| `pkg/connector` | 🟡 Beta | External connector framework |
| `pkg/sandbox` | 🟡 Beta | Sandbox execution (OS-specific behavior) |
| `pkg/tenant` | 🟡 Beta | Multi-tenancy (isolation model may evolve) |

### Internal Packages (`internal/`)

| Package | Level | Description |
|---------|-------|-------------|
| `internal/util` | 🔴 Internal | Shared utilities — not importable by external code |
| `internal/testutil` | 🔴 Internal | Test utilities (goroutine leak detection) |

Internal packages use Go's `internal/` convention and **cannot** be imported by
external modules. They have **no stability guarantees**.

### Binaries (`cmd/`)

| Binary | Level | Description |
|--------|-------|-------------|
| `cmd/mcpd` | 🟡 Beta | Server binary — CLI flags and config format are beta |

### Examples (`examples/`)

Examples are **not** part of the API surface. They may change without notice.

## Export Policy

### What Is Covered

The **public API** consists of:

1. All exported types, functions, methods, constants, and variables in `pkg/*` packages
2. The `Config` struct fields and YAML tag names in `pkg/config`
3. The JSON wire format of MCP protocol messages in `pkg/protocol`
4. Method constants (`MethodToolsList`, etc.) and error codes

### What Is NOT Covered

The following are explicitly **not** part of the public API:

1. Anything in `internal/` packages
2. Unexported (lowercase) symbols in any package
3. The order of fields in structs (only names and types are stable)
4. Log message text and format
5. Exact error message strings (use `errors.Is` / `errors.As` instead)
6. Metric names and label values (beta — may change in minor releases)
7. Benchmark function names
8. The `_test.go` file contents

### Adding New Public API

All new exports must:

1. Have a GoDoc comment explaining purpose, usage, and any caveats
2. Have unit tests covering the new functionality
3. Have benchmarks if the symbol is on a hot path
4. Be reviewed for consistency with existing naming conventions
5. Not break existing callers — additive changes only (in non-major releases)

### Removing or Changing Public API

See [DEPRECATION.md](../DEPRECATION.md) for the full process. Summary:

1. Add `// Deprecated: use X instead.` GoDoc comment
2. Log a runtime warning when the deprecated API is called
3. Maintain for at least 2 minor releases
4. Remove only in a major version release
5. Include a migration guide in `docs/migrations/`

## Type Stability Rules

| Change Type | Minor Release | Major Release |
|-------------|:------------:|:------------:|
| Add new exported function/type | ✅ | ✅ |
| Add new method to an interface | ❌ | ✅ |
| Add new field to a struct | ✅ (with zero-value default) | ✅ |
| Remove exported symbol | ❌ | ✅ |
| Change function signature | ❌ | ✅ |
| Change struct field type | ❌ | ✅ |
| Change constant value | ❌ | ✅ |
| Rename exported symbol | ❌ | ✅ |
| Change error types/sentinels | ❌ | ✅ |
| Add new option function | ✅ | ✅ |

## Wire Format Stability

The JSON-RPC wire format is governed by the MCP specification version.
See [Wire-Format Versioning](wire-format-versioning.md) for the full strategy.

Key guarantees:
- Server supports protocol versions N and N-1 simultaneously
- New fields in messages are additive (existing clients can ignore them)
- Unknown JSON fields are silently ignored per JSON-RPC convention
- Error codes are stable once assigned
