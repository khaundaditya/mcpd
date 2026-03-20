package transport

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/mcp-framework/mcpd/pkg/protocol"
	"golang.org/x/net/websocket"
)

// WSTransport implements the WebSocket transport for MCP.
//
// Each incoming WebSocket connection becomes an independent MCP session.
// Messages are exchanged as JSON text frames — one JSON-RPC message per frame.
// This transport is suitable for browser-based clients and scenarios requiring
// persistent, bidirectional communication with lower overhead than HTTP/SSE.
type WSTransport struct {
	addr            string
	path            string
	handler         SessionHandler
	server          *http.Server
	middleware      []Middleware
	shutdownTimeout time.Duration
	maxMessageSize  int64

	listening chan struct{} // closed once addr is resolved and server accepts connections

	// baseCtx is the server-level context used for session lifecycles.
	baseCtx context.Context

	// Probe callbacks for health endpoints.
	livenessCheck  func() bool
	readinessCheck func() bool
}

// WSOption configures a WSTransport.
type WSOption func(*WSTransport)

// WithWSAddress sets the listen address. Default is ":8081".
func WithWSAddress(addr string) WSOption {
	return func(t *WSTransport) { t.addr = addr }
}

// WithWSPath sets the WebSocket endpoint path. Default is "/ws".
func WithWSPath(path string) WSOption {
	return func(t *WSTransport) { t.path = path }
}

// WithWSMiddleware adds HTTP middleware to the WebSocket transport.
func WithWSMiddleware(mw ...Middleware) WSOption {
	return func(t *WSTransport) { t.middleware = append(t.middleware, mw...) }
}

// WithWSShutdownTimeout sets the graceful shutdown timeout. Default is 30s.
func WithWSShutdownTimeout(d time.Duration) WSOption {
	return func(t *WSTransport) { t.shutdownTimeout = d }
}

// WithWSMaxMessageSize sets the maximum allowed message size in bytes.
// Default is 4 MB.
func WithWSMaxMessageSize(n int64) WSOption {
	return func(t *WSTransport) { t.maxMessageSize = n }
}

// WithWSLivenessCheck sets the liveness probe callback.
func WithWSLivenessCheck(check func() bool) WSOption {
	return func(t *WSTransport) { t.livenessCheck = check }
}

// WithWSReadinessCheck sets the readiness probe callback.
func WithWSReadinessCheck(check func() bool) WSOption {
	return func(t *WSTransport) { t.readinessCheck = check }
}

// NewWSTransport creates a new WebSocket transport.
func NewWSTransport(handler SessionHandler, opts ...WSOption) *WSTransport {
	t := &WSTransport{
		addr:            ":8081",
		path:            "/ws",
		handler:         handler,
		shutdownTimeout: 30 * time.Second,
		maxMessageSize:  4 * 1024 * 1024, // 4MB
		listening:       make(chan struct{}),
	}
	for _, opt := range opts {
		opt(t)
	}
	return t
}

// Start begins listening for WebSocket connections.
func (t *WSTransport) Start(ctx context.Context) error {
	t.baseCtx = ctx

	mux := http.NewServeMux()

	wsHandler := websocket.Handler(func(conn *websocket.Conn) {
		conn.MaxPayloadBytes = int(t.maxMessageSize)
		session := newWSSession(conn)
		defer session.Close()

		// Use the server-level context, NOT the HTTP upgrade request context.
		// The upgrade request context is cancelled after the handshake handler
		// returns, which would immediately kill the session.
		t.handler(t.baseCtx, session)
	})

	mux.Handle(t.path, wsHandler)

	// Health endpoints
	mux.HandleFunc("/healthz", t.handleHealthz)
	mux.HandleFunc("/readyz", t.handleReadyz)

	var h http.Handler = mux
	for i := len(t.middleware) - 1; i >= 0; i-- {
		h = t.middleware[i](h)
	}

	t.server = &http.Server{
		Addr:              t.addr,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	ln, err := net.Listen("tcp", t.addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", t.addr, err)
	}

	// Store the resolved address so Addr() works with ephemeral port (:0).
	t.addr = ln.Addr().String()
	close(t.listening)

	slog.Info("WebSocket transport listening", "addr", t.addr, "path", t.path)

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

// Close gracefully shuts down the WebSocket server.
func (t *WSTransport) Close() error {
	if t.server == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), t.shutdownTimeout)
	defer cancel()
	slog.Info("shutting down WebSocket transport")
	return t.server.Shutdown(ctx)
}

// Addr returns the address the transport is listening on.
// It blocks until Start has resolved the listen address.
func (t *WSTransport) Addr() string {
	<-t.listening
	return t.addr
}

func (t *WSTransport) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if t.livenessCheck != nil && !t.livenessCheck() {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"status":"unavailable"}`)
		return
	}
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, `{"status":"ok"}`)
}

func (t *WSTransport) handleReadyz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if t.readinessCheck != nil && !t.readinessCheck() {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `{"status":"not_ready"}`)
		return
	}
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, `{"status":"ready"}`)
}

// ─── WebSocket Session ──────────────────────────────────────────────────────

// wsSession implements Session for WebSocket connections.
type wsSession struct {
	id   string
	conn *websocket.Conn
	mu   sync.Mutex
	done chan struct{}
	once sync.Once
}

func newWSSession(conn *websocket.Conn) *wsSession {
	return &wsSession{
		id:   generateSessionID(),
		conn: conn,
		done: make(chan struct{}),
	}
}

func (s *wsSession) ID() string { return s.id }

func (s *wsSession) Send(_ context.Context, msg any) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	if _, err := s.conn.Write(data); err != nil {
		return fmt.Errorf("write websocket: %w", err)
	}
	return nil
}

func (s *wsSession) Receive(ctx context.Context) (protocol.Message, error) {
	// Use a goroutine to make WebSocket reads cancellable via context.
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)

	go func() {
		var data []byte
		err := websocket.Message.Receive(s.conn, &data)
		ch <- result{data, err}
	}()

	select {
	case <-ctx.Done():
		// Close the connection to unblock the read goroutine.
		s.conn.Close()
		return protocol.Message{}, ctx.Err()
	case <-s.done:
		return protocol.Message{}, io.EOF
	case r := <-ch:
		if r.err != nil {
			if r.err == io.EOF {
				return protocol.Message{}, io.EOF
			}
			return protocol.Message{}, fmt.Errorf("read websocket: %w", r.err)
		}
		msg, err := protocol.DecodeMessage(r.data)
		if err != nil {
			return protocol.Message{}, fmt.Errorf("decode message: %w", err)
		}
		return msg, nil
	}
}

func (s *wsSession) Close() error {
	s.once.Do(func() {
		close(s.done)
		s.conn.Close()
	})
	return nil
}
