package observability

import (
	"context"
	"time"
)

// Tracer provides a minimal distributed tracing interface.
// Implementations can bridge to OpenTelemetry, Jaeger, Zipkin, etc.
// The default NoopTracer is safe for use when no tracing backend is configured.
type Tracer interface {
	// StartSpan begins a new span. The returned context carries the span.
	StartSpan(ctx context.Context, name string, opts ...SpanOption) (context.Context, Span)
}

// Span represents a unit of work in a distributed trace.
type Span interface {
	// End finishes the span. Must be called exactly once.
	End()

	// SetAttribute adds a key-value attribute to the span.
	SetAttribute(key string, value any)

	// SetStatus sets the span status.
	SetStatus(code SpanStatus, description string)

	// RecordError records an error on the span.
	RecordError(err error)

	// TraceID returns the trace ID for propagation.
	TraceID() string

	// SpanID returns the span ID.
	SpanID() string
}

// SpanStatus represents the completion status of a span.
type SpanStatus int

const (
	SpanStatusUnset SpanStatus = iota
	SpanStatusOK
	SpanStatusError
)

// SpanOption configures a span at creation time.
type SpanOption func(*spanConfig)

type spanConfig struct {
	kind       SpanKind
	attributes map[string]any
}

// SpanKind describes the relationship of a span to its parent.
type SpanKind int

const (
	SpanKindInternal SpanKind = iota
	SpanKindServer
	SpanKindClient
)

// WithSpanKind sets the span kind.
func WithSpanKind(kind SpanKind) SpanOption {
	return func(c *spanConfig) { c.kind = kind }
}

// WithAttributes sets initial attributes on the span.
func WithAttributes(attrs map[string]any) SpanOption {
	return func(c *spanConfig) { c.attributes = attrs }
}

// ─── Noop implementation ────────────────────────────────────────────────────

// NoopTracer is a tracer that does nothing. Use when tracing is disabled.
var NoopTracer Tracer = &noopTracer{}

type noopTracer struct{}

func (t *noopTracer) StartSpan(ctx context.Context, name string, _ ...SpanOption) (context.Context, Span) {
	return ctx, &noopSpan{}
}

type noopSpan struct{}

func (s *noopSpan) End()                                         {}
func (s *noopSpan) SetAttribute(_ string, _ any)                 {}
func (s *noopSpan) SetStatus(_ SpanStatus, _ string)             {}
func (s *noopSpan) RecordError(_ error)                          {}
func (s *noopSpan) TraceID() string                              { return "" }
func (s *noopSpan) SpanID() string                               { return "" }

// ─── Simple in-process tracer (for dev/testing) ─────────────────────────────

// SimpleTracer records spans in memory for testing and development.
type SimpleTracer struct {
	spans []*SimpleSpan
}

// NewSimpleTracer creates a SimpleTracer.
func NewSimpleTracer() *SimpleTracer {
	return &SimpleTracer{}
}

// StartSpan creates a new SimpleSpan.
func (t *SimpleTracer) StartSpan(ctx context.Context, name string, opts ...SpanOption) (context.Context, Span) {
	cfg := &spanConfig{}
	for _, o := range opts {
		o(cfg)
	}
	s := &SimpleSpan{
		Name:       name,
		StartTime:  time.Now(),
		Attributes: make(map[string]any),
		Kind:       cfg.kind,
	}
	for k, v := range cfg.attributes {
		s.Attributes[k] = v
	}
	t.spans = append(t.spans, s)
	return context.WithValue(ctx, spanContextKey, s), s
}

// Spans returns all recorded spans.
func (t *SimpleTracer) Spans() []*SimpleSpan {
	return t.spans
}

// Reset clears all recorded spans.
func (t *SimpleTracer) Reset() {
	t.spans = nil
}

// SimpleSpan is an in-memory span for testing.
type SimpleSpan struct {
	Name       string
	Kind       SpanKind
	StartTime  time.Time
	EndTime    time.Time
	Attributes map[string]any
	Status     SpanStatus
	StatusDesc string
	Errors     []error
	Ended      bool
}

func (s *SimpleSpan) End() {
	s.EndTime = time.Now()
	s.Ended = true
}

func (s *SimpleSpan) SetAttribute(key string, value any) {
	s.Attributes[key] = value
}

func (s *SimpleSpan) SetStatus(code SpanStatus, description string) {
	s.Status = code
	s.StatusDesc = description
}

func (s *SimpleSpan) RecordError(err error) {
	s.Errors = append(s.Errors, err)
}

func (s *SimpleSpan) TraceID() string { return "" }
func (s *SimpleSpan) SpanID() string  { return "" }

// spanContextKey stores the current span in context.
const spanContextKey contextKey = "span"

// SpanFromContext extracts the current span from context.
func SpanFromContext(ctx context.Context) Span {
	if s, ok := ctx.Value(spanContextKey).(Span); ok {
		return s
	}
	return &noopSpan{}
}
