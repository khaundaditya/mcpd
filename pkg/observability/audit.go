package observability

import (
	"context"
	"log/slog"
	"time"
)

// AuditEvent represents an auditable action.
type AuditEvent struct {
	Timestamp     time.Time      `json:"timestamp"`
	Action        string         `json:"action"` // e.g. "tools/call", "initialize"
	SessionID     string         `json:"session_id"`
	CorrelationID string         `json:"correlation_id"`
	TenantID      string         `json:"tenant_id,omitempty"`
	ToolName      string         `json:"tool_name,omitempty"`
	Duration      time.Duration  `json:"duration,omitempty"`
	Success       bool           `json:"success"`
	ErrorMessage  string         `json:"error,omitempty"`
	Metadata      map[string]any `json:"metadata,omitempty"`
}

// AuditLogger logs security-relevant events (tool invocations, auth, etc.).
// It writes to a dedicated slog.Logger to allow separate routing/storage.
type AuditLogger struct {
	logger *slog.Logger
}

// NewAuditLogger creates an AuditLogger. If logger is nil, uses slog.Default()
// with an "audit" group.
func NewAuditLogger(logger *slog.Logger) *AuditLogger {
	if logger == nil {
		logger = slog.Default().WithGroup("audit")
	}
	return &AuditLogger{logger: logger}
}

// LogToolCall logs a tool invocation event.
func (a *AuditLogger) LogToolCall(ctx context.Context, toolName string, duration time.Duration, err error) {
	event := AuditEvent{
		Timestamp:     time.Now(),
		Action:        "tools/call",
		SessionID:     SessionID(ctx),
		CorrelationID: CorrelationID(ctx),
		TenantID:      TenantID(ctx),
		ToolName:      toolName,
		Duration:      duration,
		Success:       err == nil,
	}
	if err != nil {
		event.ErrorMessage = err.Error()
	}

	attrs := []any{
		"action", event.Action,
		"tool", event.ToolName,
		"duration", event.Duration,
		"success", event.Success,
	}
	if event.SessionID != "" {
		attrs = append(attrs, "session_id", event.SessionID)
	}
	if event.CorrelationID != "" {
		attrs = append(attrs, "correlation_id", event.CorrelationID)
	}
	if event.TenantID != "" {
		attrs = append(attrs, "tenant_id", event.TenantID)
	}
	if event.ErrorMessage != "" {
		attrs = append(attrs, "error", event.ErrorMessage)
	}

	a.logger.InfoContext(ctx, "tool_invocation", attrs...)
}

// LogAccess logs an access/auth event (initialize, method call, etc.).
func (a *AuditLogger) LogAccess(ctx context.Context, method string, sessionID string, success bool, reason string) {
	attrs := []any{
		"action", method,
		"session_id", sessionID,
		"success", success,
	}
	if cid := CorrelationID(ctx); cid != "" {
		attrs = append(attrs, "correlation_id", cid)
	}
	if tid := TenantID(ctx); tid != "" {
		attrs = append(attrs, "tenant_id", tid)
	}
	if reason != "" {
		attrs = append(attrs, "reason", reason)
	}

	if success {
		a.logger.InfoContext(ctx, "access", attrs...)
	} else {
		a.logger.WarnContext(ctx, "access_denied", attrs...)
	}
}

// LogEvent logs a generic audit event.
func (a *AuditLogger) LogEvent(ctx context.Context, event AuditEvent) {
	attrs := []any{
		"action", event.Action,
		"success", event.Success,
	}
	if event.SessionID != "" {
		attrs = append(attrs, "session_id", event.SessionID)
	}
	if event.CorrelationID != "" {
		attrs = append(attrs, "correlation_id", event.CorrelationID)
	}
	if event.TenantID != "" {
		attrs = append(attrs, "tenant_id", event.TenantID)
	}
	if event.ToolName != "" {
		attrs = append(attrs, "tool", event.ToolName)
	}
	if event.Duration > 0 {
		attrs = append(attrs, "duration", event.Duration)
	}
	if event.ErrorMessage != "" {
		attrs = append(attrs, "error", event.ErrorMessage)
	}
	for k, v := range event.Metadata {
		attrs = append(attrs, k, v)
	}

	a.logger.InfoContext(ctx, "audit_event", attrs...)
}
