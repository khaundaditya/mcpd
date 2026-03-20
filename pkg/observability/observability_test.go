package observability

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/middleware"
)

// ─── LogLevel ───────────────────────────────────────────────────────────────

func TestLogLevel_InitialLevel(t *testing.T) {
	ll := NewLogLevel(slog.LevelWarn)
	if ll.Level() != slog.LevelWarn {
		t.Errorf("Level() = %v, want %v", ll.Level(), slog.LevelWarn)
	}
}

func TestLogLevel_Set(t *testing.T) {
	ll := NewLogLevel(slog.LevelInfo)
	ll.Set(slog.LevelDebug)
	if ll.Level() != slog.LevelDebug {
		t.Errorf("after Set(Debug), Level() = %v", ll.Level())
	}
}

func TestLogLevel_String(t *testing.T) {
	ll := NewLogLevel(slog.LevelError)
	if ll.String() != "ERROR" {
		t.Errorf("String() = %q, want %q", ll.String(), "ERROR")
	}
}

func TestParseLevel(t *testing.T) {
	tests := []struct {
		input string
		want  slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"DEBUG", slog.LevelDebug},
		{"info", slog.LevelInfo},
		{"warn", slog.LevelWarn},
		{"warning", slog.LevelWarn},
		{"error", slog.LevelError},
		{"ERROR", slog.LevelError},
		{"unknown", slog.LevelInfo}, // default
		{"", slog.LevelInfo},
	}
	for _, tt := range tests {
		got := ParseLevel(tt.input)
		if got != tt.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

// ─── Context propagation ────────────────────────────────────────────────────

func TestCorrelationID(t *testing.T) {
	ctx := context.Background()
	if id := CorrelationID(ctx); id != "" {
		t.Errorf("empty context should return empty, got %q", id)
	}

	ctx = WithCorrelationID(ctx, "abc-123")
	if id := CorrelationID(ctx); id != "abc-123" {
		t.Errorf("CorrelationID() = %q, want %q", id, "abc-123")
	}
}

func TestSessionID(t *testing.T) {
	ctx := context.Background()
	if id := SessionID(ctx); id != "" {
		t.Errorf("empty context should return empty, got %q", id)
	}

	ctx = WithSessionID(ctx, "sess-456")
	if id := SessionID(ctx); id != "sess-456" {
		t.Errorf("SessionID() = %q, want %q", id, "sess-456")
	}
}

// ─── ContextHandler ─────────────────────────────────────────────────────────

func TestContextHandler_InjectsCorrelationID(t *testing.T) {
	var buf bytes.Buffer
	inner := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	handler := NewContextHandler(inner, nil)
	logger := slog.New(handler)

	ctx := WithCorrelationID(context.Background(), "req-abc")
	ctx = WithSessionID(ctx, "sess-xyz")

	logger.InfoContext(ctx, "test message")

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["correlation_id"] != "req-abc" {
		t.Errorf("correlation_id = %v, want %q", entry["correlation_id"], "req-abc")
	}
	if entry["session_id"] != "sess-xyz" {
		t.Errorf("session_id = %v, want %q", entry["session_id"], "sess-xyz")
	}
}

func TestContextHandler_Redaction(t *testing.T) {
	var buf bytes.Buffer
	inner := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	redactor := middleware.NewRedactor([]string{`password=\S+`})
	handler := NewContextHandler(inner, redactor)
	logger := slog.New(handler)

	logger.Info("test", "data", "password=secret123")

	output := buf.String()
	if strings.Contains(output, "secret123") {
		t.Errorf("output should not contain 'secret123': %s", output)
	}
	if !strings.Contains(output, "[REDACTED]") {
		t.Errorf("output should contain '[REDACTED]': %s", output)
	}
}

func TestContextHandler_WithAttrs(t *testing.T) {
	var buf bytes.Buffer
	inner := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	handler := NewContextHandler(inner, nil)
	logger := slog.New(handler).With("component", "test")

	ctx := WithCorrelationID(context.Background(), "req-999")
	logger.InfoContext(ctx, "with attrs")

	output := buf.String()
	if !strings.Contains(output, "component") {
		t.Errorf("output should contain 'component': %s", output)
	}
	if !strings.Contains(output, "req-999") {
		t.Errorf("output should contain correlation_id: %s", output)
	}
}

func TestContextHandler_WithGroup(t *testing.T) {
	var buf bytes.Buffer
	inner := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	handler := NewContextHandler(inner, nil)

	grouped := handler.WithGroup("grp")
	logger := slog.New(grouped)
	logger.Info("grouped msg", "key", "val")

	output := buf.String()
	if !strings.Contains(output, "grp") {
		t.Errorf("output should contain group 'grp': %s", output)
	}
}

// ─── SetupLogger ────────────────────────────────────────────────────────────

func TestSetupLogger(t *testing.T) {
	var buf bytes.Buffer
	ll := SetupLogger(&buf, "json", slog.LevelInfo, false, nil)

	slog.Info("test entry")
	if buf.Len() == 0 {
		t.Error("expected log output")
	}
	if ll.Level() != slog.LevelInfo {
		t.Errorf("level = %v, want Info", ll.Level())
	}

	// Dynamic level change
	ll.Set(slog.LevelError)
	buf.Reset()
	slog.Info("should be suppressed")
	if buf.Len() != 0 {
		t.Error("info log should be suppressed at error level")
	}
}

func TestSetupLogger_TextFormat(t *testing.T) {
	var buf bytes.Buffer
	SetupLogger(&buf, "text", slog.LevelDebug, false, nil)
	slog.Debug("text format test")
	if buf.Len() == 0 {
		t.Error("expected log output")
	}
	// Text format doesn't produce JSON
	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err == nil {
		t.Error("text format should not produce valid JSON")
	}
}

// ─── Metrics ────────────────────────────────────────────────────────────────

func TestMetrics_Counter(t *testing.T) {
	m := NewMetrics()
	c := m.Counter("test_requests_total", "Total requests")
	c.Inc(map[string]string{"method": "GET"})
	c.Inc(map[string]string{"method": "GET"})
	c.Inc(map[string]string{"method": "POST"})

	body := metricsBody(t, m)
	if !strings.Contains(body, `test_requests_total{method="GET"} 2`) {
		t.Errorf("expected GET=2 in:\n%s", body)
	}
	if !strings.Contains(body, `test_requests_total{method="POST"} 1`) {
		t.Errorf("expected POST=1 in:\n%s", body)
	}
	if !strings.Contains(body, "# TYPE test_requests_total counter") {
		t.Errorf("expected TYPE line in:\n%s", body)
	}
}

func TestMetrics_Counter_Add(t *testing.T) {
	m := NewMetrics()
	c := m.Counter("test_bytes_total", "Total bytes")
	c.Add(map[string]string{}, 100)
	c.Add(map[string]string{}, 50)

	body := metricsBody(t, m)
	if !strings.Contains(body, "test_bytes_total 150") {
		t.Errorf("expected 150 in:\n%s", body)
	}
}

func TestMetrics_Gauge(t *testing.T) {
	m := NewMetrics()
	g := m.Gauge("test_connections", "Active connections")
	g.Set(nil, 42.0)

	body := metricsBody(t, m)
	if !strings.Contains(body, "test_connections 42") {
		t.Errorf("expected 42 in:\n%s", body)
	}
}

func TestMetrics_Gauge_IncDec(t *testing.T) {
	m := NewMetrics()
	g := m.Gauge("test_inflight", "In-flight")
	g.Inc(nil)
	g.Inc(nil)
	g.Dec(nil)

	body := metricsBody(t, m)
	if !strings.Contains(body, "test_inflight 1") {
		t.Errorf("expected 1 in:\n%s", body)
	}
}

func TestMetrics_Histogram(t *testing.T) {
	m := NewMetrics()
	h := m.Histogram("test_duration", "Duration", []float64{0.1, 0.5, 1.0})
	h.Observe(nil, 0.05)
	h.Observe(nil, 0.3)
	h.Observe(nil, 0.8)

	body := metricsBody(t, m)
	if !strings.Contains(body, "# TYPE test_duration histogram") {
		t.Errorf("missing TYPE line in:\n%s", body)
	}
	if !strings.Contains(body, "test_duration_count 3") {
		t.Errorf("expected count=3 in:\n%s", body)
	}
	// Bucket 0.1 should have 1 (0.05)
	if !strings.Contains(body, `le="0.1"`) {
		t.Errorf("expected le=0.1 bucket in:\n%s", body)
	}
}

func TestMetrics_Histogram_ObserveDuration(t *testing.T) {
	m := NewMetrics()
	h := m.Histogram("test_latency", "Latency", DefaultHTTPBuckets)
	h.ObserveDuration(nil, 100*time.Millisecond)
	h.ObserveDuration(nil, 500*time.Millisecond)

	body := metricsBody(t, m)
	if !strings.Contains(body, "test_latency_count 2") {
		t.Errorf("expected count=2 in:\n%s", body)
	}
}

func TestMetrics_Handler_ContentType(t *testing.T) {
	m := NewMetrics()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	ct := rec.Header().Get("Content-Type")
	if !strings.Contains(ct, "text/plain") {
		t.Errorf("Content-Type = %q, want text/plain", ct)
	}
}

func TestMetrics_NoLabels(t *testing.T) {
	m := NewMetrics()
	c := m.Counter("test_no_labels", "No labels counter")
	c.Inc(nil)

	body := metricsBody(t, m)
	if !strings.Contains(body, "test_no_labels 1") {
		t.Errorf("expected no-label counter in:\n%s", body)
	}
}

// ─── Tracing ────────────────────────────────────────────────────────────────

func TestNoopTracer(t *testing.T) {
	ctx, span := NoopTracer.StartSpan(context.Background(), "test")
	if ctx == nil {
		t.Fatal("context should not be nil")
	}
	// Should not panic
	span.SetAttribute("key", "value")
	span.SetStatus(SpanStatusOK, "ok")
	span.RecordError(nil)
	span.End()

	if span.TraceID() != "" {
		t.Error("noop trace ID should be empty")
	}
	if span.SpanID() != "" {
		t.Error("noop span ID should be empty")
	}
}

func TestSimpleTracer(t *testing.T) {
	tracer := NewSimpleTracer()

	ctx, span := tracer.StartSpan(context.Background(), "op1",
		WithSpanKind(SpanKindServer),
		WithAttributes(map[string]any{"method": "GET"}))

	span.SetAttribute("status", 200)
	span.SetStatus(SpanStatusOK, "success")
	span.End()

	if len(tracer.Spans()) != 1 {
		t.Fatalf("expected 1 span, got %d", len(tracer.Spans()))
	}

	s := tracer.Spans()[0]
	if s.Name != "op1" {
		t.Errorf("span name = %q, want %q", s.Name, "op1")
	}
	if s.Kind != SpanKindServer {
		t.Errorf("span kind = %v, want Server", s.Kind)
	}
	if s.Attributes["method"] != "GET" {
		t.Errorf("attribute method = %v, want GET", s.Attributes["method"])
	}
	if s.Attributes["status"] != 200 {
		t.Errorf("attribute status = %v, want 200", s.Attributes["status"])
	}
	if !s.Ended {
		t.Error("span should be ended")
	}
	if s.Status != SpanStatusOK {
		t.Errorf("span status = %v, want OK", s.Status)
	}

	// SpanFromContext
	extracted := SpanFromContext(ctx)
	if extracted != span {
		t.Error("SpanFromContext should return the same span")
	}
}

func TestSimpleTracer_RecordError(t *testing.T) {
	tracer := NewSimpleTracer()
	_, span := tracer.StartSpan(context.Background(), "err-op")
	err := http.ErrServerClosed
	span.RecordError(err)
	span.SetStatus(SpanStatusError, err.Error())
	span.End()

	s := tracer.Spans()[0]
	if len(s.Errors) != 1 {
		t.Fatalf("expected 1 error, got %d", len(s.Errors))
	}
	if s.Status != SpanStatusError {
		t.Errorf("span status = %v, want Error", s.Status)
	}
}

func TestSimpleTracer_Reset(t *testing.T) {
	tracer := NewSimpleTracer()
	tracer.StartSpan(context.Background(), "a")
	tracer.StartSpan(context.Background(), "b")
	if len(tracer.Spans()) != 2 {
		t.Fatalf("expected 2 spans")
	}
	tracer.Reset()
	if len(tracer.Spans()) != 0 {
		t.Errorf("after Reset, expected 0 spans, got %d", len(tracer.Spans()))
	}
}

func TestSpanFromContext_Empty(t *testing.T) {
	span := SpanFromContext(context.Background())
	// Should return noop, not panic
	span.SetAttribute("key", "val")
	span.End()
}

// ─── Audit Logger ───────────────────────────────────────────────────────────

func TestAuditLogger_LogToolCall(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	audit := NewAuditLogger(logger)

	ctx := WithCorrelationID(context.Background(), "corr-123")
	ctx = WithSessionID(ctx, "sess-456")

	audit.LogToolCall(ctx, "echo", 50*time.Millisecond, nil)

	output := buf.String()
	if !strings.Contains(output, "tool_invocation") {
		t.Errorf("expected 'tool_invocation' in: %s", output)
	}
	if !strings.Contains(output, "echo") {
		t.Errorf("expected tool name in: %s", output)
	}
	if !strings.Contains(output, "true") { // success
		t.Errorf("expected success=true in: %s", output)
	}
}

func TestAuditLogger_LogToolCall_Error(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	audit := NewAuditLogger(logger)

	audit.LogToolCall(context.Background(), "fail-tool", 0, http.ErrServerClosed)

	output := buf.String()
	if !strings.Contains(output, "false") { // success=false
		t.Errorf("expected success=false in: %s", output)
	}
}

func TestAuditLogger_LogAccess(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	audit := NewAuditLogger(logger)

	audit.LogAccess(context.Background(), "initialize", "sess-1", true, "")

	output := buf.String()
	if !strings.Contains(output, "access") {
		t.Errorf("expected 'access' in: %s", output)
	}
}

func TestAuditLogger_LogAccess_Denied(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	audit := NewAuditLogger(logger)

	audit.LogAccess(context.Background(), "tools/call", "sess-1", false, "unauthorized")

	output := buf.String()
	if !strings.Contains(output, "access_denied") {
		t.Errorf("expected 'access_denied' in: %s", output)
	}
	if !strings.Contains(output, "unauthorized") {
		t.Errorf("expected reason in: %s", output)
	}
}

func TestAuditLogger_LogEvent(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	audit := NewAuditLogger(logger)

	audit.LogEvent(context.Background(), AuditEvent{
		Action:   "custom_action",
		ToolName: "custom",
		Success:  true,
		Metadata: map[string]any{"extra": "data"},
	})

	output := buf.String()
	if !strings.Contains(output, "audit_event") {
		t.Errorf("expected 'audit_event' in: %s", output)
	}
	if !strings.Contains(output, "custom_action") {
		t.Errorf("expected action in: %s", output)
	}
}

func TestAuditLogger_NilLogger(t *testing.T) {
	// Should not panic with nil logger
	audit := NewAuditLogger(nil)
	audit.LogToolCall(context.Background(), "test", 0, nil)
}

// ─── HTTP Metrics Middleware ────────────────────────────────────────────────

func TestMetricsMiddleware(t *testing.T) {
	m := NewMetrics()
	mw := MetricsMiddleware(m)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("POST", "/mcp", nil))

	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}

	body := metricsBody(t, m)
	if !strings.Contains(body, "mcpd_http_requests_total") {
		t.Errorf("expected requests counter in:\n%s", body)
	}
	if !strings.Contains(body, "mcpd_http_request_duration_seconds") {
		t.Errorf("expected duration histogram in:\n%s", body)
	}
}

func TestMetricsMiddleware_StatusCapture(t *testing.T) {
	m := NewMetrics()
	mw := MetricsMiddleware(m)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/missing", nil))

	body := metricsBody(t, m)
	if !strings.Contains(body, `status="404"`) {
		t.Errorf("expected status=404 in:\n%s", body)
	}
}

// ─── Correlation Middleware ─────────────────────────────────────────────────

func TestCorrelationMiddleware_FromHeader(t *testing.T) {
	mw := CorrelationMiddleware()
	var gotCorrelation string

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCorrelation = CorrelationID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("X-Correlation-Id", "corr-from-header")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if gotCorrelation != "corr-from-header" {
		t.Errorf("correlation = %q, want %q", gotCorrelation, "corr-from-header")
	}
	if rec.Header().Get("X-Correlation-Id") != "corr-from-header" {
		t.Errorf("response header should reflect correlation ID")
	}
}

func TestCorrelationMiddleware_FallsBackToRequestID(t *testing.T) {
	mw := CorrelationMiddleware()
	var gotCorrelation string

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCorrelation = CorrelationID(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("X-Request-Id", "req-fallback")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if gotCorrelation != "req-fallback" {
		t.Errorf("correlation = %q, want %q", gotCorrelation, "req-fallback")
	}
}

// ─── Label helpers ──────────────────────────────────────────────────────────

func TestLabelsKey(t *testing.T) {
	// Deterministic ordering
	key := labelsKey(map[string]string{"z": "1", "a": "2"})
	if key != "a=2,z=1" {
		t.Errorf("labelsKey = %q, want %q", key, "a=2,z=1")
	}

	// Empty
	if labelsKey(nil) != "" {
		t.Error("nil labels should return empty key")
	}
}

func TestFormatLabels(t *testing.T) {
	s := formatLabels(map[string]string{"method": "GET", "path": "/mcp"})
	// Labels should be sorted
	if !strings.Contains(s, `method="GET"`) || !strings.Contains(s, `path="/mcp"`) {
		t.Errorf("formatLabels = %q", s)
	}

	if formatLabels(nil) != "" {
		t.Error("nil labels should return empty string")
	}
}

// ─── statusWriter ───────────────────────────────────────────────────────────

func TestStatusWriter_DefaultStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec, status: http.StatusOK}
	sw.Write([]byte("body"))
	if sw.status != http.StatusOK {
		t.Errorf("default status = %d, want 200", sw.status)
	}
}

func TestStatusWriter_ExplicitStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec, status: http.StatusOK}
	sw.WriteHeader(http.StatusConflict)
	if sw.status != http.StatusConflict {
		t.Errorf("status = %d, want 409", sw.status)
	}
	// Double call should not change status
	sw.WriteHeader(http.StatusOK)
	if sw.status != http.StatusConflict {
		t.Errorf("status changed on second WriteHeader: %d", sw.status)
	}
}

func TestStatusWriter_Unwrap(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	if sw.Unwrap() != rec {
		t.Error("Unwrap should return underlying ResponseWriter")
	}
}

// ─── Helpers ────────────────────────────────────────────────────────────────

func metricsBody(t *testing.T, m *Metrics) string {
	t.Helper()
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}
