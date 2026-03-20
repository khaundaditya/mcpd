package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// HTTPTransport implements the Streamable HTTP transport for MCP.
//
// Per the MCP spec (2025-03-26), the server exposes a single HTTP endpoint.
// Clients send JSON-RPC messages via POST. The server may respond with:
//   - A single JSON response (Content-Type: application/json)
//   - A stream of SSE events (Content-Type: text/event-stream)
//
// Clients may also send GET requests to open an SSE stream for
// server-initiated messages (notifications, requests).
type HTTPTransport struct {
	addr    string
	path    string // MCP endpoint path, default "/mcp"
	handler SessionHandler
	server  *http.Server
	mux     *http.ServeMux

	sessions   map[string]*httpSession
	sessionsMu sync.RWMutex

	middleware []Middleware

	listening chan struct{} // closed once addr is resolved and server accepts connections

	// Probe callbacks — set by the server to reflect lifecycle state.
	livenessCheck  func() bool
	readinessCheck func() bool

	// Configurable timeouts
	readTimeout     time.Duration
	idleTimeout     time.Duration
	shutdownTimeout time.Duration

	// Metrics endpoint
	metricsPath    string
	metricsHandler http.Handler

	// pprof endpoint prefix (e.g. "/debug/pprof")
	pprofPrefix string

	// baseCtx is the server-level context used for session lifecycles.
	// Individual HTTP request contexts must NOT be used for sessions
	// because they are cancelled when the HTTP handler returns.
	baseCtx context.Context
}

// HTTPOption configures an HTTPTransport.
type HTTPOption func(*HTTPTransport)

// WithAddress sets the listen address.
func WithAddress(addr string) HTTPOption {
	return func(t *HTTPTransport) { t.addr = addr }
}

// WithPath sets the MCP endpoint path. Default is "/mcp".
func WithPath(path string) HTTPOption {
	return func(t *HTTPTransport) { t.path = path }
}

// WithMiddleware adds HTTP middleware to the transport.
func WithMiddleware(mw ...Middleware) HTTPOption {
	return func(t *HTTPTransport) { t.middleware = append(t.middleware, mw...) }
}

// WithLivenessCheck sets the liveness probe callback.
func WithLivenessCheck(check func() bool) HTTPOption {
	return func(t *HTTPTransport) { t.livenessCheck = check }
}

// WithReadinessCheck sets the readiness probe callback.
func WithReadinessCheck(check func() bool) HTTPOption {
	return func(t *HTTPTransport) { t.readinessCheck = check }
}

// WithReadTimeout sets the HTTP read timeout.
func WithReadTimeout(d time.Duration) HTTPOption {
	return func(t *HTTPTransport) { t.readTimeout = d }
}

// WithIdleTimeout sets the HTTP idle timeout.
func WithIdleTimeout(d time.Duration) HTTPOption {
	return func(t *HTTPTransport) { t.idleTimeout = d }
}

// WithShutdownTimeout sets the graceful shutdown timeout.
func WithShutdownTimeout(d time.Duration) HTTPOption {
	return func(t *HTTPTransport) { t.shutdownTimeout = d }
}

// WithMetrics mounts a metrics handler at the given path (e.g. "/metrics").
func WithMetrics(path string, handler http.Handler) HTTPOption {
	return func(t *HTTPTransport) {
		t.metricsPath = path
		t.metricsHandler = handler
	}
}

// Middleware is an HTTP middleware function.
// This is compatible with the middleware.Middleware type.
type Middleware = func(http.Handler) http.Handler

// NewHTTPTransport creates a new Streamable HTTP transport.
func NewHTTPTransport(handler SessionHandler, opts ...HTTPOption) *HTTPTransport {
	t := &HTTPTransport{
		addr:            ":8080",
		path:            "/mcp",
		handler:         handler,
		sessions:        make(map[string]*httpSession),
		mux:             http.NewServeMux(),
		readTimeout:     30 * time.Second,
		idleTimeout:     120 * time.Second,
		shutdownTimeout: 30 * time.Second,
		listening:       make(chan struct{}),
	}
	for _, opt := range opts {
		opt(t)
	}
	return t
}

// Start begins listening for HTTP connections.
func (t *HTTPTransport) Start(ctx context.Context) error {
	// Build the handler chain
	var h http.Handler = t.mux
	// Apply middleware in reverse order (first added = outermost)
	for i := len(t.middleware) - 1; i >= 0; i-- {
		h = t.middleware[i](h)
	}

	// Store the base context for session lifecycles.
	// This MUST be the server context, not any per-request context.
	t.baseCtx = ctx

	t.mux.HandleFunc(t.path, t.handleMCP)
	t.mux.HandleFunc("/healthz", t.handleHealthz)
	t.mux.HandleFunc("/readyz", t.handleReadyz)
	t.mux.HandleFunc("/startupz", t.handleStartupz)
	if t.metricsHandler != nil && t.metricsPath != "" {
		t.mux.Handle(t.metricsPath, t.metricsHandler)
	}
	t.mountPprof()

	t.server = &http.Server{
		Addr:              t.addr,
		Handler:           h,
		ReadTimeout:       t.readTimeout,
		ReadHeaderTimeout: 10 * time.Second,
		WriteTimeout:      0, // SSE streams need no write timeout
		IdleTimeout:       t.idleTimeout,
		MaxHeaderBytes:    1 << 20, // 1MB
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	ln, err := net.Listen("tcp", t.addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", t.addr, err)
	}

	// Store the resolved address so Addr() returns the actual port when
	// binding to ":0" (ephemeral port).
	t.addr = ln.Addr().String()
	close(t.listening)

	slog.Info("HTTP transport listening", "addr", t.addr, "path", t.path)

	errCh := make(chan error, 1)
	go func() {
		if err := t.server.Serve(ln); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		return t.Close()
	case err := <-errCh:
		return err
	}
}

// Close gracefully shuts down the HTTP server.
func (t *HTTPTransport) Close() error {
	if t.server == nil {
		return nil
	}

	// Close all active sessions
	t.sessionsMu.Lock()
	for _, s := range t.sessions {
		s.Close()
	}
	t.sessionsMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), t.shutdownTimeout)
	defer cancel()

	slog.Info("shutting down HTTP transport")
	return t.server.Shutdown(ctx)
}

// handleMCP is the main MCP endpoint handler.
func (t *HTTPTransport) handleMCP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		t.handlePost(w, r)
	case http.MethodGet:
		t.handleSSEStream(w, r)
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// handlePost handles POST requests containing JSON-RPC messages.
func (t *HTTPTransport) handlePost(w http.ResponseWriter, r *http.Request) {
	// Validate Content-Type — allow "application/json" with optional params (e.g. charset=utf-8)
	ct := r.Header.Get("Content-Type")
	if ct != "" {
		mediaType := ct
		if idx := strings.Index(ct, ";"); idx != -1 {
			mediaType = strings.TrimSpace(ct[:idx])
		}
		if mediaType != "application/json" {
			http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
	}

	// Defense-in-depth: limit body read even if BodyLimit middleware is not chained.
	// This prevents OOM on malicious large payloads.
	const maxBodyBytes = 4 * 1024 * 1024 // 4MB
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		writeJSONRPCError(w, protocol.RequestID{}, protocol.CodeParseError, "failed to read request body")
		return
	}
	if int64(len(body)) > maxBodyBytes {
		writeJSONRPCError(w, protocol.RequestID{}, protocol.CodeContentTooLarge, "request body too large")
		return
	}

	if len(body) == 0 {
		writeJSONRPCError(w, protocol.RequestID{}, protocol.CodeInvalidRequest, "empty request body")
		return
	}

	msg, err := protocol.DecodeMessage(body)
	if err != nil {
		writeJSONRPCError(w, protocol.RequestID{}, protocol.CodeParseError, err.Error())
		return
	}

	// Get or create session
	sessionID := r.Header.Get("Mcp-Session-Id")
	session := t.getOrCreateSession(sessionID)

	// Always return the session ID so the client can reuse the session
	w.Header().Set("Mcp-Session-Id", session.ID())

	// Queue the message for the session handler
	// Attach the HTTP request context so auth identity and other values
	// are propagated to the MCP handler.
	msg.Ctx = r.Context()
	session.queueIncoming(msg)

	// For requests, wait for the response (with timeout to prevent deadlock)
	if msg.IsRequest() {
		respCh := session.responseFor(msg.Request.ID)
		select {
		case resp := <-respCh:
			w.Header().Set("Content-Type", "application/json")
			if err := json.NewEncoder(w).Encode(resp); err != nil {
				slog.Error("failed to write response", "error", err)
			}
		case <-session.closed:
			writeJSONRPCError(w, msg.Request.ID, protocol.CodeInternalError, "session closed")
		case <-r.Context().Done():
			// Client disconnected
			session.cleanupResponse(msg.Request.ID)
		}
		return
	}

	// For notifications, respond with 202 Accepted
	if msg.IsNotification() {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	writeJSONRPCError(w, protocol.RequestID{}, protocol.CodeInvalidRequest, "unexpected message type")
}

// handleSSEStream handles GET requests to establish an SSE stream.
func (t *HTTPTransport) handleSSEStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	sessionID := r.Header.Get("Mcp-Session-Id")
	session := t.getOrCreateSession(sessionID)

	w.Header().Set("Mcp-Session-Id", session.ID())

	// Stream events until context is cancelled
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-session.sseEvents:
			if !ok {
				return
			}
			data, err := json.Marshal(event)
			if err != nil {
				slog.Error("failed to marshal SSE event", "error", err)
				continue
			}
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
			flusher.Flush()
		}
	}
}

func (t *HTTPTransport) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if t.livenessCheck != nil && !t.livenessCheck() {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"status":"unavailable"}`)
		return
	}
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, `{"status":"ok"}`)
}

func (t *HTTPTransport) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if t.readinessCheck != nil && !t.readinessCheck() {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"status":"not_ready"}`)
		return
	}
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, `{"status":"ready"}`)
}

func (t *HTTPTransport) handleStartupz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if t.readinessCheck != nil && !t.readinessCheck() {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"status":"starting"}`)
		return
	}
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, `{"status":"started"}`)
}

func (t *HTTPTransport) getOrCreateSession(id string) *httpSession {
	t.sessionsMu.Lock()
	defer t.sessionsMu.Unlock()

	if id != "" {
		if s, ok := t.sessions[id]; ok {
			return s
		}
	}

	s := newHTTPSession(id)
	t.sessions[s.id] = s

	// Start session handler in background using the server-level context.
	// IMPORTANT: We use t.baseCtx (the server context), NOT an HTTP request context.
	// HTTP request contexts are cancelled when the handler returns, which would
	// kill the session after the first POST response is sent.
	go func() {
		t.handler(t.baseCtx, s)

		t.sessionsMu.Lock()
		delete(t.sessions, s.id)
		t.sessionsMu.Unlock()
	}()

	return s
}

// Addr returns the address the transport is listening on.
// Only valid after Start has been called.
// Addr returns the address the transport is listening on.
// It blocks until Start has resolved the listen address.
func (t *HTTPTransport) Addr() string {
	<-t.listening
	return t.addr
}

// writeJSONRPCError writes a JSON-RPC error response.
func writeJSONRPCError(w http.ResponseWriter, id protocol.RequestID, code int, message string) {
	resp := protocol.NewErrorResponse(id, code, message, nil)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK) // JSON-RPC errors still use 200
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		slog.Error("failed to write error response", "error", err)
	}
}
