package observability

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"

	"github.com/mcp-framework/mcpd/pkg/middleware"
)

// contextKey is a private type for context keys in this package.
type contextKey string

const (
	// correlationIDKey stores the correlation/request ID in context.
	correlationIDKey contextKey = "correlation_id"
	// sessionIDKey stores the MCP session ID in context.
	sessionIDKey contextKey = "session_id"
	// tenantIDKey stores the tenant ID in context (set by tenant middleware).
	tenantIDKey contextKey = "tenant_id"
)

// WithCorrelationID returns a context with the given correlation ID.
func WithCorrelationID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, correlationIDKey, id)
}

// CorrelationID extracts the correlation ID from context.
// Falls back to the middleware request ID if not explicitly set.
func CorrelationID(ctx context.Context) string {
	if id, ok := ctx.Value(correlationIDKey).(string); ok && id != "" {
		return id
	}
	return middleware.GetRequestID(ctx)
}

// WithSessionID returns a context with the given session ID.
func WithSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionIDKey, id)
}

// SessionID extracts the session ID from context.
func SessionID(ctx context.Context) string {
	if id, ok := ctx.Value(sessionIDKey).(string); ok {
		return id
	}
	return ""
}

// TenantID extracts the tenant ID from context.
// It delegates to the tenant package's context key via a well-known context key.
func TenantID(ctx context.Context) string {
	if id, ok := ctx.Value(tenantIDKey).(string); ok {
		return id
	}
	return ""
}

// LogLevel is an atomically adjustable log level that implements slog.Leveler.
// This allows runtime log level changes without restarting the server.
type LogLevel struct {
	val atomic.Int64
}

// NewLogLevel creates a LogLevel set to the given initial level.
func NewLogLevel(level slog.Level) *LogLevel {
	l := &LogLevel{}
	l.val.Store(int64(level))
	return l
}

// Level implements slog.Leveler.
func (l *LogLevel) Level() slog.Level {
	return slog.Level(l.val.Load())
}

// Set atomically changes the log level.
func (l *LogLevel) Set(level slog.Level) {
	l.val.Store(int64(level))
}

// String returns the current level name.
func (l *LogLevel) String() string {
	return l.Level().String()
}

// ParseLevel converts a string to slog.Level.
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// ContextHandler wraps an slog.Handler to automatically inject
// contextual attributes (correlation_id, session_id) from the context
// into every log record.
type ContextHandler struct {
	inner    slog.Handler
	redactor *middleware.Redactor
}

// NewContextHandler creates a ContextHandler wrapping the given handler.
// If redactor is non-nil, string attribute values are redacted.
func NewContextHandler(inner slog.Handler, redactor *middleware.Redactor) *ContextHandler {
	return &ContextHandler{inner: inner, redactor: redactor}
}

// Enabled delegates to the inner handler.
func (h *ContextHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

// Handle injects contextual attributes and optionally redacts.
func (h *ContextHandler) Handle(ctx context.Context, r slog.Record) error {
	// Inject correlation ID
	if cid := CorrelationID(ctx); cid != "" {
		r.AddAttrs(slog.String("correlation_id", cid))
	}
	// Inject session ID
	if sid := SessionID(ctx); sid != "" {
		r.AddAttrs(slog.String("session_id", sid))
	}
	// Inject tenant ID
	if tid := TenantID(ctx); tid != "" {
		r.AddAttrs(slog.String("tenant_id", tid))
	}

	// Redact sensitive values if a redactor is configured
	if h.redactor != nil {
		var redacted []slog.Attr
		r.Attrs(func(a slog.Attr) bool {
			if a.Value.Kind() == slog.KindString {
				a.Value = slog.StringValue(h.redactor.Redact(a.Value.String()))
			}
			redacted = append(redacted, a)
			return true
		})
		// Build a new record with redacted attrs
		nr := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
		nr.AddAttrs(redacted...)
		return h.inner.Handle(ctx, nr)
	}

	return h.inner.Handle(ctx, r)
}

// WithAttrs returns a new handler with the given attributes.
func (h *ContextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &ContextHandler{
		inner:    h.inner.WithAttrs(attrs),
		redactor: h.redactor,
	}
}

// WithGroup returns a new handler with the given group name.
func (h *ContextHandler) WithGroup(name string) slog.Handler {
	return &ContextHandler{
		inner:    h.inner.WithGroup(name),
		redactor: h.redactor,
	}
}

// SetupLogger creates and installs a global structured logger with:
// - Dynamic log level (via LogLevel)
// - Context injection (correlation_id, session_id)
// - Optional PII redaction
// Returns the LogLevel for runtime adjustment.
func SetupLogger(w io.Writer, format string, initialLevel slog.Level, addSource bool, redactPatterns []string) *LogLevel {
	level := NewLogLevel(initialLevel)

	opts := &slog.HandlerOptions{
		Level:     level,
		AddSource: addSource,
	}

	var baseHandler slog.Handler
	switch strings.ToLower(format) {
	case "text":
		baseHandler = slog.NewTextHandler(w, opts)
	default:
		baseHandler = slog.NewJSONHandler(w, opts)
	}

	var redactor *middleware.Redactor
	if len(redactPatterns) > 0 {
		redactor = middleware.NewRedactor(redactPatterns)
	}

	handler := NewContextHandler(baseHandler, redactor)
	slog.SetDefault(slog.New(handler))

	return level
}
