package transport

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// httpSession implements Session for HTTP/SSE transport.
type httpSession struct {
	id string

	// incoming receives messages from HTTP POST requests
	incoming chan protocol.Message
	// responses holds pending response channels keyed by request ID
	responses   map[string]chan any
	responsesMu sync.Mutex

	// sseEvents is used to push server-initiated messages to SSE streams
	sseEvents chan any

	closed   chan struct{}
	once     sync.Once
	closedMu sync.RWMutex // guards send-after-close on incoming/sseEvents
}

func newHTTPSession(id string) *httpSession {
	if id == "" {
		id = generateSessionID()
	}
	return &httpSession{
		id:        id,
		incoming:  make(chan protocol.Message, 64),
		responses: make(map[string]chan any),
		sseEvents: make(chan any, 64),
		closed:    make(chan struct{}),
	}
}

// ID returns the session identifier.
func (s *httpSession) ID() string { return s.id }

// Send sends a message to the client.
// For request responses, it routes to the pending response channel.
// For server-initiated messages, it queues them for SSE delivery.
func (s *httpSession) Send(_ context.Context, msg any) error {
	s.closedMu.RLock()
	defer s.closedMu.RUnlock()

	select {
	case <-s.closed:
		return fmt.Errorf("session closed")
	default:
	}

	// Check if this is a response to a pending request
	switch v := msg.(type) {
	case *protocol.Response:
		s.responsesMu.Lock()
		ch, ok := s.responses[v.ID.String()]
		if ok {
			delete(s.responses, v.ID.String())
		}
		s.responsesMu.Unlock()
		if ok {
			ch <- v
			return nil
		}
	case *protocol.ErrorResponse:
		s.responsesMu.Lock()
		ch, ok := s.responses[v.ID.String()]
		if ok {
			delete(s.responses, v.ID.String())
		}
		s.responsesMu.Unlock()
		if ok {
			ch <- v
			return nil
		}
	}

	// Server-initiated message → SSE
	select {
	case s.sseEvents <- msg:
		return nil
	case <-s.closed:
		return fmt.Errorf("session closed")
	}
}

// Receive reads the next incoming message.
func (s *httpSession) Receive(ctx context.Context) (protocol.Message, error) {
	select {
	case msg, ok := <-s.incoming:
		if !ok {
			return protocol.Message{}, io.EOF
		}
		return msg, nil
	case <-ctx.Done():
		return protocol.Message{}, ctx.Err()
	case <-s.closed:
		return protocol.Message{}, io.EOF
	}
}

// Close terminates the session.
func (s *httpSession) Close() error {
	s.once.Do(func() {
		s.closedMu.Lock()
		defer s.closedMu.Unlock()
		close(s.closed)
		close(s.incoming)
		close(s.sseEvents)
	})
	return nil
}

// queueIncoming adds an incoming message to the session's receive queue.
func (s *httpSession) queueIncoming(msg protocol.Message) {
	s.closedMu.RLock()
	defer s.closedMu.RUnlock()

	select {
	case s.incoming <- msg:
	case <-s.closed:
	}
}

// responseFor creates a channel to wait for a response to the given request ID.
func (s *httpSession) responseFor(id protocol.RequestID) <-chan any {
	ch := make(chan any, 1)
	s.responsesMu.Lock()
	s.responses[id.String()] = ch
	s.responsesMu.Unlock()
	return ch
}

// cleanupResponse removes a pending response channel (e.g. when client disconnects).
func (s *httpSession) cleanupResponse(id protocol.RequestID) {
	s.responsesMu.Lock()
	delete(s.responses, id.String())
	s.responsesMu.Unlock()
}

// generateSessionID creates a unique session identifier.
func generateSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%x", b)
}
