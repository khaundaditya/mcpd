package transport

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// StdioTransport implements the stdio transport for MCP.
// Messages are newline-delimited JSON on stdin/stdout.
// This transport is used for local/embedded servers.
type StdioTransport struct {
	handler SessionHandler
	in      io.Reader
	out     io.Writer
}

// StdioOption configures a StdioTransport.
type StdioOption func(*StdioTransport)

// WithStdioReader sets the input reader (default: os.Stdin).
func WithStdioReader(r io.Reader) StdioOption {
	return func(t *StdioTransport) { t.in = r }
}

// WithStdioWriter sets the output writer (default: os.Stdout).
func WithStdioWriter(w io.Writer) StdioOption {
	return func(t *StdioTransport) { t.out = w }
}

// NewStdioTransport creates a new stdio transport.
func NewStdioTransport(handler SessionHandler, opts ...StdioOption) *StdioTransport {
	t := &StdioTransport{
		handler: handler,
		in:      os.Stdin,
		out:     os.Stdout,
	}
	for _, opt := range opts {
		opt(t)
	}
	return t
}

// Start begins reading from stdin and processing messages.
func (t *StdioTransport) Start(ctx context.Context) error {
	slog.Info("stdio transport started")

	session := newStdioSession(t.in, t.out)
	defer session.Close()

	// Run the session handler
	t.handler(ctx, session)
	return nil
}

// Close is a no-op for stdio (the process exits).
func (t *StdioTransport) Close() error {
	return nil
}

// stdioSession implements Session for stdio transport.
type stdioSession struct {
	id      string
	scanner *bufio.Scanner
	writer  io.Writer
	mu      sync.Mutex
	done    chan struct{}
	once    sync.Once
}

func newStdioSession(in io.Reader, out io.Writer) *stdioSession {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 4*1024*1024), 4*1024*1024) // 4MB buffer
	return &stdioSession{
		id:      "stdio",
		scanner: scanner,
		writer:  out,
		done:    make(chan struct{}),
	}
}

func (s *stdioSession) ID() string { return s.id }

func (s *stdioSession) Send(_ context.Context, msg any) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}

	// Write as newline-delimited JSON
	data = append(data, '\n')
	if _, err := s.writer.Write(data); err != nil {
		return fmt.Errorf("write stdio: %w", err)
	}
	return nil
}

func (s *stdioSession) Receive(ctx context.Context) (protocol.Message, error) {
	// Use a goroutine to make scanning cancellable
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)

	go func() {
		if s.scanner.Scan() {
			// Copy the bytes since scanner reuses the buffer
			data := make([]byte, len(s.scanner.Bytes()))
			copy(data, s.scanner.Bytes())
			ch <- result{data: data}
		} else {
			err := s.scanner.Err()
			if err == nil {
				err = io.EOF
			}
			ch <- result{err: err}
		}
	}()

	select {
	case r := <-ch:
		if r.err != nil {
			return protocol.Message{}, r.err
		}
		msg, err := protocol.DecodeMessage(r.data)
		if err != nil {
			return protocol.Message{}, fmt.Errorf("decode message: %w", err)
		}
		return msg, nil
	case <-ctx.Done():
		return protocol.Message{}, ctx.Err()
	case <-s.done:
		return protocol.Message{}, io.EOF
	}
}

func (s *stdioSession) Close() error {
	s.once.Do(func() {
		close(s.done)
	})
	return nil
}
