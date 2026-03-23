package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

// State represents the server lifecycle state.
type State int32

const (
	StateNew      State = iota // Created, not started
	StateStarting              // Starting up, not ready yet
	StateReady                 // Accepting traffic
	StateStopping              // Graceful shutdown in progress
	StateStopped               // Fully stopped
)

func (s State) String() string {
	switch s {
	case StateNew:
		return "new"
	case StateStarting:
		return "starting"
	case StateReady:
		return "ready"
	case StateStopping:
		return "stopping"
	case StateStopped:
		return "stopped"
	default:
		return "unknown"
	}
}

// Handler processes an incoming JSON-RPC request and returns a result or error.
type Handler func(ctx context.Context, params json.RawMessage) (any, error)

// Server is the MCP server. It manages the protocol lifecycle, routes
// incoming JSON-RPC messages, and coordinates graceful shutdown.
type Server struct {
	cfg          *config.Config
	info         protocol.Implementation
	capabilities protocol.ServerCapabilities
	transport    transport.Transport

	// Method handlers
	handlers   map[string]Handler
	handlersMu sync.RWMutex

	// Lifecycle state
	state atomic.Int32

	// In-flight request tracking for graceful shutdown
	inflight sync.WaitGroup

	// Startup probes: functions that must all return nil before
	// the server transitions to StateReady.
	startupChecks []StartupCheck

	// Shutdown coordination
	done chan struct{}

	// onConfigChange is called when hot-reload delivers new config.
	onConfigChange func(*config.Config)
}

// StartupCheck is a function that verifies a subsystem is ready.
type StartupCheck struct {
	Name  string
	Check func(ctx context.Context) error
}

// Builder provides a fluent API for constructing a Server.
type Builder struct {
	cfg           *config.Config
	name          string
	version       string
	capabilities  protocol.ServerCapabilities
	transport     transport.Transport
	handlers      map[string]Handler
	startupChecks []StartupCheck
}

// NewBuilder creates a server builder.
func NewBuilder(name, version string) *Builder {
	return &Builder{
		name:     name,
		version:  version,
		handlers: make(map[string]Handler),
	}
}

// WithConfig sets the full configuration.
func (b *Builder) WithConfig(cfg *config.Config) *Builder {
	b.cfg = cfg
	return b
}

// WithCapabilities sets server capabilities.
func (b *Builder) WithCapabilities(caps protocol.ServerCapabilities) *Builder {
	b.capabilities = caps
	return b
}

// WithTransport sets the transport.
func (b *Builder) WithTransport(t transport.Transport) *Builder {
	b.transport = t
	return b
}

// Handle registers a method handler.
func (b *Builder) Handle(method string, h Handler) *Builder {
	b.handlers[method] = h
	return b
}

// WithStartupCheck adds a startup readiness check.
func (b *Builder) WithStartupCheck(name string, check func(ctx context.Context) error) *Builder {
	b.startupChecks = append(b.startupChecks, StartupCheck{Name: name, Check: check})
	return b
}

// Build creates the Server. Returns an error if required fields are missing.
func (b *Builder) Build() (*Server, error) {
	if b.name == "" {
		return nil, fmt.Errorf("server name is required")
	}
	if b.version == "" {
		return nil, fmt.Errorf("server version is required")
	}
	if b.cfg == nil {
		b.cfg = config.Default()
	}

	s := &Server{
		cfg: b.cfg,
		info: protocol.Implementation{
			Name:    b.name,
			Version: b.version,
		},
		capabilities:  b.capabilities,
		handlers:      b.handlers,
		startupChecks: b.startupChecks,
		done:          make(chan struct{}),
	}
	s.state.Store(int32(StateNew))

	if b.transport != nil {
		s.transport = b.transport
	}

	// Register built-in handlers
	if _, ok := s.handlers[protocol.MethodPing]; !ok {
		s.handlers[protocol.MethodPing] = s.handlePing
	}

	return s, nil
}

// === Backwards-compatible constructors ===

// Option configures a Server (backwards compatibility).
type Option func(*Server)

// WithCapabilities sets the server capabilities (option form).
func WithCapabilities(caps protocol.ServerCapabilities) Option {
	return func(s *Server) { s.capabilities = caps }
}

// New creates a new MCP server (backwards compatible).
// For new code, prefer NewBuilder().
func New(name, version string, opts ...Option) *Server {
	s := &Server{
		cfg: config.Default(),
		info: protocol.Implementation{
			Name:    name,
			Version: version,
		},
		handlers: make(map[string]Handler),
		done:     make(chan struct{}),
	}
	s.state.Store(int32(StateNew))

	for _, opt := range opts {
		opt(s)
	}

	// Register built-in handlers
	s.Handle(protocol.MethodPing, s.handlePing)
	return s
}

// Handle registers a method handler.
func (s *Server) Handle(method string, h Handler) {
	s.handlersMu.Lock()
	defer s.handlersMu.Unlock()
	s.handlers[method] = h
}

// SetTransport sets the transport for the server.
func (s *Server) SetTransport(t transport.Transport) {
	s.transport = t
}

// Config returns the current configuration.
func (s *Server) Config() *config.Config {
	return s.cfg
}

// SetConfig replaces the config (used during hot-reload).
func (s *Server) SetConfig(cfg *config.Config) {
	s.cfg = cfg
	if s.onConfigChange != nil {
		s.onConfigChange(cfg)
	}
}

// OnConfigChange registers a callback for config hot-reload.
func (s *Server) OnConfigChange(fn func(*config.Config)) {
	s.onConfigChange = fn
}

// State returns the current lifecycle state.
func (s *Server) ServerState() State {
	return State(s.state.Load())
}

// IsReady returns true if the server is in the Ready state.
func (s *Server) IsReady() bool {
	return s.ServerState() == StateReady
}

// IsLive returns true if the server is running (starting, ready, or stopping).
func (s *Server) IsLive() bool {
	st := s.ServerState()
	return st == StateStarting || st == StateReady || st == StateStopping
}

// Start begins serving using the configured transport.
// It runs startup checks, transitions to Ready, and blocks until the
// context is cancelled or a fatal error occurs.
func (s *Server) Start(ctx context.Context) error {
	if s.transport == nil {
		return fmt.Errorf("no transport configured")
	}

	s.state.Store(int32(StateStarting))

	slog.Info("starting MCP server",
		"name", s.info.Name,
		"version", s.info.Version,
		"protocol", protocol.LatestVersion,
	)

	// Run startup checks
	if err := s.runStartupChecks(ctx); err != nil {
		s.state.Store(int32(StateStopped))
		return fmt.Errorf("startup check failed: %w", err)
	}

	s.state.Store(int32(StateReady))
	slog.Info("server ready")

	// Start transport (blocks until context done or error)
	err := s.transport.Start(ctx)

	// Begin graceful shutdown
	s.state.Store(int32(StateStopping))
	slog.Info("server stopping, draining in-flight requests")

	s.drainInflight()

	s.state.Store(int32(StateStopped))
	slog.Info("server stopped")

	return err
}

// runStartupChecks executes all registered startup checks with a timeout.
func (s *Server) runStartupChecks(ctx context.Context) error {
	if len(s.startupChecks) == 0 {
		return nil
	}

	timeout := 60 * time.Second
	if s.cfg != nil && s.cfg.Server.ShutdownTimeout.Duration > 0 {
		timeout = 2 * s.cfg.Server.ShutdownTimeout.Duration
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for _, sc := range s.startupChecks {
		slog.Info("running startup check", "name", sc.Name)
		if err := sc.Check(ctx); err != nil {
			slog.Error("startup check failed", "name", sc.Name, "error", err)
			return fmt.Errorf("check %q: %w", sc.Name, err)
		}
		slog.Info("startup check passed", "name", sc.Name)
	}

	return nil
}

// drainInflight waits for in-flight requests to complete, up to
// the configured shutdown timeout.
func (s *Server) drainInflight() {
	timeout := 30 * time.Second
	if s.cfg != nil && s.cfg.Server.ShutdownTimeout.Duration > 0 {
		timeout = s.cfg.Server.ShutdownTimeout.Duration
	}

	done := make(chan struct{})
	go func() {
		s.inflight.Wait()
		close(done)
	}()

	select {
	case <-done:
		slog.Info("all in-flight requests completed")
	case <-time.After(timeout):
		slog.Warn("shutdown timeout reached, some requests may be dropped",
			"timeout", timeout)
	}
}

// Close gracefully shuts down the server.
func (s *Server) Close() error {
	select {
	case <-s.done:
		return nil // already closed
	default:
		close(s.done)
	}
	if s.transport != nil {
		return s.transport.Close()
	}
	return nil
}

// HandleSession implements transport.SessionHandler.
// This is the main loop for a single client session.
func (s *Server) HandleSession(ctx context.Context, sess transport.Session) {
	slog.Info("new session", "session_id", sess.ID())
	defer func() {
		sess.Close()
		slog.Info("session ended", "session_id", sess.ID())
	}()

	initialized := false

	for {
		msg, err := sess.Receive(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("receive error", "session_id", sess.ID(), "error", err)
			return
		}

		if msg.IsRequest() {
			s.inflight.Add(1)
			s.handleRequest(ctx, sess, msg, &initialized)
			s.inflight.Done()
		} else if msg.IsNotification() {
			s.handleNotification(ctx, sess, msg, &initialized)
		} else {
			slog.Warn("unexpected message type", "session_id", sess.ID())
		}
	}
}

func (s *Server) handleRequest(ctx context.Context, sess transport.Session, msg protocol.Message, initialized *bool) {
	req := msg.Request
	logger := slog.With("session_id", sess.ID(), "method", req.Method, "id", req.ID.String())

	// Use the per-request context (carrying auth identity etc.) if available,
	// falling back to the session context. This bridges the HTTP middleware
	// context to the MCP handler dispatch.
	handlerCtx := ctx
	if msg.Ctx != nil {
		handlerCtx = msg.Ctx
	}

	// Initialize must be the first request
	if req.Method == protocol.MethodInitialize {
		if *initialized {
			resp := protocol.NewErrorResponse(req.ID, protocol.CodeInvalidRequest, "server already initialized", nil)
			if err := sess.Send(ctx, resp); err != nil {
				logger.Error("send error", "error", err)
			}
			return
		}
		s.handleInitialize(ctx, sess, req)
		*initialized = true
		return
	}

	if !*initialized {
		resp := protocol.NewErrorResponse(req.ID, protocol.CodeInvalidRequest, "server not initialized", nil)
		if err := sess.Send(ctx, resp); err != nil {
			logger.Error("send error", "error", err)
		}
		return
	}

	// Dispatch to registered handler
	s.handlersMu.RLock()
	h, ok := s.handlers[req.Method]
	s.handlersMu.RUnlock()

	if !ok {
		resp := protocol.NewErrorResponse(req.ID, protocol.CodeMethodNotFound,
			fmt.Sprintf("method %q not found", req.Method), nil)
		if err := sess.Send(ctx, resp); err != nil {
			logger.Error("send error", "error", err)
		}
		return
	}

	start := time.Now()
	var params json.RawMessage
	if req.Params != nil {
		params = *req.Params
	}

	result, err := h(handlerCtx, params)
	duration := time.Since(start)
	logger.Info("method handled", "duration", duration)

	if err != nil {
		// Check if it's already a protocol error
		if pe, ok := err.(*protocol.Error); ok {
			resp := protocol.NewErrorResponse(req.ID, pe.Code, pe.Message, pe.Data)
			if sendErr := sess.Send(ctx, resp); sendErr != nil {
				logger.Error("send error", "error", sendErr)
			}
			return
		}
		// Sanitize: do NOT send raw internal error messages to clients.
		logger.Error("handler error", "error", err)
		resp := protocol.NewErrorResponse(req.ID, protocol.CodeInternalError, "internal server error", nil)
		if sendErr := sess.Send(ctx, resp); sendErr != nil {
			logger.Error("send error", "error", sendErr)
		}
		return
	}

	resp, marshalErr := protocol.NewResponse(req.ID, result)
	if marshalErr != nil {
		errResp := protocol.NewErrorResponse(req.ID, protocol.CodeInternalError, "failed to marshal result", nil)
		if sendErr := sess.Send(ctx, errResp); sendErr != nil {
			logger.Error("send error", "error", sendErr)
		}
		return
	}

	if sendErr := sess.Send(ctx, resp); sendErr != nil {
		logger.Error("send error", "error", sendErr)
	}
}

func (s *Server) handleNotification(_ context.Context, sess transport.Session, msg protocol.Message, _ *bool) {
	notif := msg.Notification
	logger := slog.With("session_id", sess.ID(), "method", notif.Method)

	switch notif.Method {
	case protocol.MethodInitialized:
		logger.Info("client initialized")
	case protocol.MethodCancelled:
		logger.Info("client cancelled request")
	default:
		logger.Warn("unhandled notification")
	}
}

func (s *Server) handleInitialize(ctx context.Context, sess transport.Session, req *protocol.Request) {
	logger := slog.With("session_id", sess.ID())

	var params protocol.InitializeParams
	if req.Params != nil {
		if err := json.Unmarshal(*req.Params, &params); err != nil {
			resp := protocol.NewErrorResponse(req.ID, protocol.CodeInvalidParams, "invalid initialize params", nil)
			_ = sess.Send(ctx, resp)
			return
		}
	}

	logger.Info("client initializing",
		"client_name", params.ClientInfo.Name,
		"client_version", params.ClientInfo.Version,
		"protocol_version", params.ProtocolVersion,
	)

	negotiated := protocol.NegotiateVersion(params.ProtocolVersion)

	result := protocol.InitializeResult{
		ProtocolVersion: negotiated,
		Capabilities:    s.capabilities,
		ServerInfo:      s.info,
	}

	resp, err := protocol.NewResponse(req.ID, result)
	if err != nil {
		errResp := protocol.NewErrorResponse(req.ID, protocol.CodeInternalError, "failed to marshal initialize result", nil)
		_ = sess.Send(ctx, errResp)
		return
	}

	if err := sess.Send(ctx, resp); err != nil {
		logger.Error("failed to send initialize response", "error", err)
	}
}

func (s *Server) handlePing(_ context.Context, _ json.RawMessage) (any, error) {
	return struct{}{}, nil
}
