// Package observability provides structured logging, metrics, audit trails,
// and request correlation for mcpd.
//
// # Logging
//
// [SetupLogger] configures the global slog.Default with:
//   - JSON or text format
//   - Dynamic log level via [LogLevel]
//   - PII redaction via regex patterns ([RedactHandler])
//   - Context injection via [ContextHandler] (correlation ID, tenant ID)
//   - Source file attribution
//
// # Log Level
//
// [LogLevel] supports hot-reload:
//
//	level := observability.SetupLogger(os.Stdout, "json", slog.LevelInfo, false, nil)
//	level.Set(slog.LevelDebug) // change at runtime
//
// # Correlation IDs
//
// [CorrelationMiddleware] generates or propagates X-Correlation-ID headers.
// [WithCorrelationID] / [CorrelationID] manage IDs in context.
//
// # Metrics
//
// [Metrics] tracks request counts, latencies, active connections, and errors.
// [MetricsMiddleware] wraps HTTP handlers to collect metrics automatically.
// [Metrics.Handler] returns an http.Handler for Prometheus-compatible scraping.
//
// # Audit Log
//
// [AuditLogger] emits structured audit events:
//   - [AuditLogger.LogToolCall] — tool executions with identity and tenant
//   - [AuditLogger.LogAccess] — access events (auth success/failure)
//   - [AuditLogger.LogEvent] — generic audit events
//
// [AuditEvent] carries Subject, Action, Resource, TenantID, and metadata.
//
// # Context Helpers
//
//   - [TenantID](ctx) — extract tenant ID from context
//   - [CorrelationID](ctx) — extract correlation ID from context
package observability
