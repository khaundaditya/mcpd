# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.0] - 2026-03-20

### Added

#### Core Server (Milestones 1–4)
- Project scaffolding: Go module, directory layout, Makefile, CI/CD pipelines
- MCP protocol implementation (JSON-RPC 2.0, version negotiation, capability exchange)
- HTTP/SSE transport with session management and graceful shutdown
- Server builder pattern (`server.NewBuilder`) with lifecycle state machine
- Tool engine: `Tool` interface, `ToolFunc` adapter, `Registry`, `Executor`
- Input validation via JSON Schema (required fields, type checking)
- Per-tool timeouts with context-based cancellation and panic recovery
- Configuration system: YAML loading, env var substitution, validation, hot-reload
- Default config with production-safe values

#### Observability (Milestone 5)
- Structured logging via `log/slog` with JSON and text formats
- Dynamic log level with hot-reload support
- PII redaction via configurable regex patterns
- Context-aware handler injecting correlation ID and tenant ID
- Prometheus-compatible metrics (request counts, latencies, active connections, errors)
- Metrics middleware and `/metrics` endpoint
- Correlation ID middleware (`X-Correlation-ID` generation/propagation)
- Audit logger with tool call, access, and event tracking

#### Authentication (Milestone 6)
- API key authentication with SHA-256 hashed keys and prefix validation
- JWT authentication (HS256) with issuer/audience validation and clock skew
- OAuth2/OIDC token introspection (RFC 7662) with result caching
- mTLS authentication with CN/OU restrictions
- Auth middleware with first-provider-wins chain, skip paths, anonymous mode
- Token revocation interface
- Identity context propagation

#### Authorization (Milestone 7)
- RBAC engine with role-to-permission mappings and super roles
- ABAC engine with attribute-based rules and 9 condition types
- Chain engine for composable policy evaluation
- Authorizer integration with tool execution handlers

#### Rate Limiting (Milestone 8)
- Token bucket algorithm with burst capacity
- Fixed window counter
- Sliding window counter
- Scoped limiting (global, per-user, per-tenant, per-tool, per-IP)
- Multi-limiter composition for layered rate limits
- Rate limiting middleware with skip paths and IP extraction

#### Plugin System (Milestone 9)
- Plugin interface with lifecycle management (init, health, close)
- `database/sql`-style registration via `plugin.Register()` in init()
- Capability interfaces: ToolProvider, ResourceProvider, PromptProvider, AuthProvider, PolicyProvider, MiddlewareProvider
- Plugin manager with ordered initialization, health checks, and reverse-order shutdown
- Per-plugin YAML configuration injection
- Built-in example plugin (`system-info`)

#### Resources & Prompts (Milestone 10)
- Resource interface with `ResourceFunc` adapter
- URI template resources with variable extraction
- Resource registry for static resources and templates
- Prompt interface with `PromptFunc` adapter
- `TemplatePrompt` for `{{arg}}` substitution
- Prompt registry with list/get operations
- Result helpers: `TextResource`, `BlobResource`, `PromptResult`, `AssistantPromptResult`, `MultiMessagePromptResult`

#### Connectors & Resilience (Milestone 11)
- HTTP connector: external API bridging with auto-generated tools
- Filesystem connector: directory access with read-only mode and extension filtering
- Credential store backed by `MCPD_CRED_*` environment variables
- Connector registry with lifecycle management
- Circuit breaker pattern (open/half-open/closed states)
- Retry strategy with exponential backoff and jitter
- Bulkhead pattern for concurrency limiting
- Composable `resilience.Policy`

#### Sandbox Execution (Milestone 12)
- Sandbox interface with policy-based enforcement
- Network access control with host/port whitelists and blacklists
- Filesystem access control with path-based allow/deny and read-only mode
- Resource tracking (memory, output size, goroutines)
- Sandbox manager with per-tool policy overrides
- Violation error types (network, filesystem, resource, policy)

#### Multi-Tenancy (Milestone 13)
- Tenant resolver: claim-based, header-based, or both
- Tenant middleware with context propagation
- Tenant registry with 3 isolation modes (shared, isolated, overlay)
- Per-tenant call quotas with windowed budgets
- Per-tenant overrides (quota, rate limit multiplier)
- Tenant ID in audit events and structured logs

#### Examples & Documentation (Milestone 14)
- Example: basic-server with tools, resources, prompts
- Example: authenticated-server with JWT, API keys, RBAC
- Example: plugin development with custom weather plugin
- Getting Started guide
- Architecture deep-dive with component diagrams and request lifecycle
- Writing Tools guide with interface, validation, result helpers, testing
- Writing Plugins guide with capability interfaces and lifecycle
- Configuration reference for all 100+ config fields
- Security hardening guide with deployment checklist
- Expanded GoDoc for all 16 packages

#### Deployment & Release (Milestone 15)
- Helm chart for Kubernetes (deploy/helm/mcpd)
- Multi-arch Docker images (amd64, arm64) via GoReleaser
- Dockerfile with multi-stage distroless build
- .dockerignore for optimized build context
- Docker Compose for local development
- GoReleaser configuration with signing and SBOM
- Cosign-signed binaries and container images
- SLSA Level 3 provenance attestation
- SPDX SBOM generation via syft
- GitHub Releases workflow with tag-based triggers
- Release process documentation (RELEASING.md)

#### Infrastructure
- CI/CD: lint, test, build (matrix), vet, vulncheck, benchmark regression, goleak
- CodeQL security scanning
- Dependency review (license + vulnerability)
- Nightly fuzz testing
- Dependabot for Go modules, GitHub Actions, Docker
- Community files (CONTRIBUTING, CODE_OF_CONDUCT, SECURITY, GOVERNANCE)

#### WebSocket Transport (Post-Plan)
- WebSocket transport (`transport.NewWSTransport`) for persistent bidirectional sessions
- Per-connection session lifecycle with server-level context (not HTTP upgrade context)
- Context-cancellable Receive via goroutine+select pattern
- Health endpoints (`/healthz`, `/readyz`) on the WebSocket listener
- Configurable shutdown timeout and max message size

#### E2E Integration Tests (Post-Plan)
- 47 E2E tests across 4 suites (HTTP, stdio, auth, lifecycle)
- 19 WebSocket E2E tests covering handshakes, tools, resources, prompts, concurrency
- Shared test helpers (`httpClient`, `stdioClient`, `wsClient`, `buildHTTPServer`, etc.)

#### Additional Examples (Post-Plan)
- Example: stdio-server with stderr logging and stdin/stdout JSON-RPC
- Example: websocket-server with WebSocket transport and health endpoints
- Example: multi-tenant-server with per-tenant tool isolation and quotas
- Example: resilient-server with circuit breaker, retry, and bulkhead patterns
- Example: connector-server with filesystem and HTTP connectors
- Example: config-file-server with YAML loading and env var substitution

#### Release Infrastructure (Post-Plan)
- Importable framework version constant (`version.Version`)
- Makefile `release` target for streamlined tagging
