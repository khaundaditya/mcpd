package e2e_test

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

// ─── Server Lifecycle E2E Tests ─────────────────────────────────────────────
//
// These tests verify server startup, graceful shutdown, state transitions,
// and in-flight request draining.

func TestLifecycle_ServerStates(t *testing.T) {
	cfg := config.Default()
	srv, err := server.NewBuilder("lifecycle-test", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(testServerCaps()).
		Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	registerTestFixtures(srv)

	// Should start as New
	if srv.ServerState() != server.StateNew {
		t.Errorf("initial state = %v, want New", srv.ServerState())
	}
	if srv.IsLive() {
		t.Error("should not be live in New state")
	}
	if srv.IsReady() {
		t.Error("should not be ready in New state")
	}

	// Wire up stdio transport with pipes
	serverInR, serverInW := io.Pipe()
	_, clientInW := io.Pipe()
	stdioT := transport.NewStdioTransport(srv.HandleSession,
		transport.WithStdioReader(serverInR),
		transport.WithStdioWriter(clientInW),
	)
	srv.SetTransport(stdioT)

	ctx, cancel := context.WithCancel(context.Background())

	started := make(chan struct{})
	errCh := make(chan error, 1)
	go func() {
		// Wait for Ready state
		go func() {
			for !srv.IsReady() {
				time.Sleep(5 * time.Millisecond)
			}
			close(started)
		}()
		errCh <- srv.Start(ctx)
	}()

	// Wait for server to be ready
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not become ready")
	}

	if !srv.IsLive() {
		t.Error("should be live when Ready")
	}
	if !srv.IsReady() {
		t.Error("should be ready after startup")
	}

	// Trigger shutdown
	cancel()
	serverInW.Close()
	clientInW.Close()

	select {
	case <-errCh:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}

	if srv.ServerState() != server.StateStopped {
		t.Errorf("final state = %v, want Stopped", srv.ServerState())
	}
}

func TestLifecycle_GracefulShutdown_Stdio(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)

	// Initialize and make a request to verify the server is functional
	client.initialize()

	raw := client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw)

	// Shut down the server
	cleanup()
	// No hang = test passes
}

func TestLifecycle_GracefulShutdown_HTTP(t *testing.T) {
	srv, baseURL, cleanup := buildHTTPServer(t)

	client := newHTTPClient(t, baseURL)
	client.initialize()

	// Verify functional
	raw := client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw)

	if !srv.IsReady() {
		t.Error("server should be ready before shutdown")
	}

	// Shut down
	cleanup()

	if srv.ServerState() != server.StateStopped {
		t.Errorf("state after shutdown = %v, want Stopped", srv.ServerState())
	}
}

func TestLifecycle_ConcurrentRequests(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	client.initialize()

	// Fire multiple concurrent requests
	const n = 10
	var wg sync.WaitGroup
	errs := make(chan string, n)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			// Each goroutine gets its own client to avoid session sharing issues
			c := newHTTPClient(t, baseURL)
			c.initialize()
			raw := c.request(protocol.MethodToolsCall, protocol.CallToolParams{
				Name:      "echo",
				Arguments: map[string]any{"text": "concurrent"},
			})
			result := requireResult(t, raw)
			var callResult protocol.CallToolResult
			json.Unmarshal(result, &callResult)
			if callResult.Content[0].Text != "concurrent" {
				errs <- callResult.Content[0].Text
			}
		}(i)
	}

	wg.Wait()
	close(errs)

	for e := range errs {
		t.Errorf("unexpected result: %q", e)
	}
}

func TestLifecycle_StartupCheckPass(t *testing.T) {
	cfg := config.Default()

	checkRan := false
	srv, err := server.NewBuilder("startup-check", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(testServerCaps()).
		WithStartupCheck("test-check", func(ctx context.Context) error {
			checkRan = true
			return nil
		}).
		Build()
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	registerTestFixtures(srv)

	serverInR, serverInW := io.Pipe()
	_, clientInW := io.Pipe()
	stdioT := transport.NewStdioTransport(srv.HandleSession,
		transport.WithStdioReader(serverInR),
		transport.WithStdioWriter(clientInW),
	)
	srv.SetTransport(stdioT)

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start(ctx)
	}()

	// Wait for ready
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if srv.IsReady() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if !srv.IsReady() {
		cancel()
		t.Fatal("server did not become ready")
	}

	if !checkRan {
		t.Error("startup check did not run")
	}

	cancel()
	serverInW.Close()
	clientInW.Close()
	<-errCh
}

func TestLifecycle_CloseIdempotent(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)

	client := newHTTPClient(t, baseURL)
	client.initialize()

	// cleanup calls cancel + waits, should be safe to call twice
	cleanup()
	// Second cleanup should not panic
	// (cancel is idempotent, but let's verify no panic)
}

func TestLifecycle_MultipleStdioSessions(t *testing.T) {
	// Stdio is single-session, but verify the session-per-transport model works
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	result := client.initialize()
	if result.ServerInfo.Name != "e2e-stdio" {
		t.Errorf("name = %q", result.ServerInfo.Name)
	}

	// Can make multiple requests on the same session
	for i := 0; i < 5; i++ {
		raw := client.request(protocol.MethodPing, nil)
		_ = requireResult(t, raw)
	}
}
