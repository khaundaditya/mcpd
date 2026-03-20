package transport

import (
	"context"
	"io"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// Transport defines the interface that all MCP transports must implement.
// A transport handles the low-level communication between MCP clients and servers.
type Transport interface {
	// Start begins listening for connections. It blocks until the context is
	// cancelled or a fatal error occurs.
	Start(ctx context.Context) error

	// Close gracefully shuts down the transport, closing all active sessions.
	Close() error
}

// Session represents a single client connection.
// Each session can send and receive JSON-RPC messages.
type Session interface {
	// Send sends a JSON-RPC message to the client.
	Send(ctx context.Context, msg any) error

	// Receive reads the next message from the client.
	// Returns io.EOF when the session is closed.
	Receive(ctx context.Context) (protocol.Message, error)

	// Close terminates the session.
	Close() error

	// ID returns a unique identifier for this session.
	ID() string
}

// SessionHandler is called when a new session is established.
// The handler is responsible for processing messages on the session.
// It should return when the session ends (either normally or due to error).
type SessionHandler func(ctx context.Context, session Session)

// MessageHandler processes a single incoming JSON-RPC message and returns a response.
// For notifications, the response may be nil.
type MessageHandler func(ctx context.Context, session Session, msg protocol.Message) (any, error)

// ensure io.EOF is usable for Receive contract
var _ error = io.EOF
