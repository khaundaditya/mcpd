package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
	"golang.org/x/net/websocket"
)

// ─── Shared test fixtures ───────────────────────────────────────────────────

// testServerCaps returns standard server capabilities with tools+resources+prompts.
func testServerCaps() protocol.ServerCapabilities {
	return protocol.ServerCapabilities{
		Tools:     &protocol.ToolsCapability{ListChanged: true},
		Resources: &protocol.ResourcesCapability{ListChanged: true},
		Prompts:   &protocol.PromptsCapability{ListChanged: true},
	}
}

// registerTestFixtures wires a standard set of tools, resources, and prompts
// onto the given server. Returns registries for inspection if needed.
func registerTestFixtures(srv *server.Server) (*engine.Registry, *engine.ResourceRegistry, *engine.PromptRegistry) {
	// Tools
	registry := engine.NewRegistry()

	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echoes the input text",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"text": {"type": "string", "description": "Text to echo"},
				},
				Required: []string{"text"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			text, _ := args["text"].(string)
			return engine.TextResult(text), nil
		},
	})

	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "add",
			Description: "Adds two numbers",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"a": {"type": "number"},
					"b": {"type": "number"},
				},
				Required: []string{"a", "b"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			a, _ := args["a"].(float64)
			b, _ := args["b"].(float64)
			return engine.TextResult(fmt.Sprintf("%g", a+b)), nil
		},
	})

	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "fail",
			Description: "Always returns an error result",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			return engine.ErrorResult("intentional failure"), nil
		},
	})

	executor := engine.NewExecutor(registry, engine.WithDefaultTimeout(5*time.Second))

	// Resources
	resourceRegistry := engine.NewResourceRegistry()

	resourceRegistry.MustRegister(&engine.ResourceFunc{
		Def: protocol.Resource{
			URI:         "test://static",
			Name:        "Static Resource",
			Description: "A static test resource",
			MIMEType:    "text/plain",
		},
		Handler: func(_ context.Context) (*protocol.ReadResourceResult, error) {
			return engine.TextResource("test://static", "text/plain", "static content"), nil
		},
	})

	resourceRegistry.MustRegisterTemplate(&engine.ResourceTemplate{
		Template: protocol.ResourceTemplate{
			URITemplate: "test://greet/{name}",
			Name:        "Greeting",
			Description: "Personalized greeting resource",
			MIMEType:    "text/plain",
		},
		Handler: func(_ context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			return engine.TextResource(uri, "text/plain", "hello "+vars["name"]), nil
		},
	})

	// Prompts
	promptRegistry := engine.NewPromptRegistry()

	promptRegistry.MustRegister(engine.TemplatePrompt(
		protocol.Prompt{
			Name:        "summarize",
			Description: "Summary prompt",
			Arguments: []protocol.PromptArgument{
				{Name: "topic", Description: "Topic", Required: true},
			},
		},
		"Summarize: {{topic}}",
	))

	// Wire handlers
	handlers := engine.NewHandlers(executor,
		engine.WithResourceRegistry(resourceRegistry),
		engine.WithPromptRegistry(promptRegistry),
	)
	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)
	srv.Handle(protocol.MethodResourcesList, handlers.HandleResourcesList)
	srv.Handle(protocol.MethodResourcesRead, handlers.HandleResourcesRead)
	srv.Handle(protocol.MethodResourcesTemplatesList, handlers.HandleResourcesTemplatesList)
	srv.Handle(protocol.MethodPromptsList, handlers.HandlePromptsList)
	srv.Handle(protocol.MethodPromptsGet, handlers.HandlePromptsGet)

	return registry, resourceRegistry, promptRegistry
}

// ─── Stdio client ───────────────────────────────────────────────────────────

// stdioClient is a lightweight MCP client that speaks newline-delimited
// JSON over an io.ReadWriter (typically backed by io.Pipe).
type stdioClient struct {
	t       testing.TB
	writer  io.Writer
	scanner *bufio.Scanner
	mu      sync.Mutex
	nextID  int64
}

// newStdioClient wraps a reader/writer pair for sending JSON-RPC messages.
func newStdioClient(t testing.TB, r io.Reader, w io.Writer) *stdioClient {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024) // 1MB
	return &stdioClient{t: t, writer: w, scanner: scanner, nextID: 1}
}

func (c *stdioClient) send(msg any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatalf("marshal: %v", err)
	}
	data = append(data, '\n')
	if _, err := c.writer.Write(data); err != nil {
		c.t.Fatalf("write: %v", err)
	}
}

func (c *stdioClient) recv() json.RawMessage {
	if !c.scanner.Scan() {
		if err := c.scanner.Err(); err != nil {
			c.t.Fatalf("scan: %v", err)
		}
		c.t.Fatal("unexpected EOF from server")
	}
	return json.RawMessage(c.scanner.Bytes())
}

func (c *stdioClient) allocID() protocol.RequestID {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextID
	c.nextID++
	return protocol.NewIntID(id)
}

// request sends a JSON-RPC request and returns the raw response.
func (c *stdioClient) request(method string, params any) json.RawMessage {
	id := c.allocID()
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		c.t.Fatalf("NewRequest(%s): %v", method, err)
	}
	c.send(req)
	return c.recv()
}

// notify sends a JSON-RPC notification (no response expected).
func (c *stdioClient) notify(method string, params any) {
	notif, err := protocol.NewNotification(method, params)
	if err != nil {
		c.t.Fatalf("NewNotification(%s): %v", method, err)
	}
	c.send(notif)
}

// initialize performs the full MCP handshake (initialize + notifications/initialized).
func (c *stdioClient) initialize() protocol.InitializeResult {
	raw := c.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "e2e-test", Version: "1.0.0"},
	})
	var resp protocol.Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		c.t.Fatalf("unmarshal init response: %v", err)
	}
	if resp.Result == nil {
		c.t.Fatalf("initialize returned error: %s", string(raw))
	}
	var result protocol.InitializeResult
	if err := json.Unmarshal(*resp.Result, &result); err != nil {
		c.t.Fatalf("unmarshal init result: %v", err)
	}
	// Send initialized notification
	c.notify(protocol.MethodInitialized, nil)
	return result
}

// decodeResponse parses a JSON-RPC response (success or error).
func decodeResponse(t testing.TB, raw json.RawMessage) (*json.RawMessage, *protocol.Error) {
	t.Helper()
	// Try as success response first
	var resp struct {
		JSONRPC string           `json:"jsonrpc"`
		ID      json.RawMessage  `json:"id"`
		Result  *json.RawMessage `json:"result,omitempty"`
		Error   *protocol.Error  `json:"error,omitempty"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatalf("decode response: %v\nraw: %s", err, string(raw))
	}
	return resp.Result, resp.Error
}

// requireResult decodes a success response, failing if it's an error.
func requireResult(t testing.TB, raw json.RawMessage) json.RawMessage {
	t.Helper()
	result, errResp := decodeResponse(t, raw)
	if errResp != nil {
		t.Fatalf("expected success, got error: code=%d message=%q", errResp.Code, errResp.Message)
	}
	if result == nil {
		t.Fatal("response has no result")
		return nil // unreachable; satisfies staticcheck SA5011
	}
	return *result
}

// requireError decodes an error response, failing if it's a success.
func requireError(t testing.TB, raw json.RawMessage) *protocol.Error {
	t.Helper()
	_, errResp := decodeResponse(t, raw)
	if errResp == nil {
		t.Fatalf("expected error, got success: %s", string(raw))
	}
	return errResp
}

// ─── HTTP client ────────────────────────────────────────────────────────────

// httpClient is a lightweight MCP client over HTTP POST.
type httpClient struct {
	t         testing.TB
	baseURL   string
	sessionID string
	client    *http.Client
	nextID    int64
	mu        sync.Mutex
}

func newHTTPClient(t testing.TB, baseURL string) *httpClient {
	return &httpClient{
		t:       t,
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 30 * time.Second},
		nextID:  1,
	}
}

func (c *httpClient) allocID() protocol.RequestID {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextID
	c.nextID++
	return protocol.NewIntID(id)
}

// request sends a JSON-RPC request via HTTP POST and returns the response body.
func (c *httpClient) request(method string, params any) json.RawMessage {
	c.t.Helper()
	id := c.allocID()
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		c.t.Fatalf("NewRequest(%s): %v", method, err)
	}
	return c.post(req)
}

// notify sends a notification via HTTP POST (expects 202).
func (c *httpClient) notify(method string, params any) {
	c.t.Helper()
	notif, err := protocol.NewNotification(method, params)
	if err != nil {
		c.t.Fatalf("NewNotification(%s): %v", method, err)
	}
	c.postNotification(notif)
}

func (c *httpClient) post(msg any) json.RawMessage {
	c.t.Helper()
	body, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatalf("marshal: %v", err)
	}
	httpReq, err := http.NewRequest("POST", c.baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		c.t.Fatalf("new HTTP request: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		c.t.Fatalf("HTTP POST: %v", err)
	}
	defer resp.Body.Close()

	// Capture session ID from response
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.sessionID = sid
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("read response body: %v", err)
	}
	return data
}

func (c *httpClient) postNotification(msg any) {
	c.t.Helper()
	body, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatalf("marshal: %v", err)
	}
	httpReq, err := http.NewRequest("POST", c.baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		c.t.Fatalf("new HTTP request: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		c.t.Fatalf("HTTP POST notification: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		c.t.Fatalf("expected 202 for notification, got %d", resp.StatusCode)
	}
}

// initialize performs the full MCP handshake over HTTP.
func (c *httpClient) initialize() protocol.InitializeResult {
	c.t.Helper()
	raw := c.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "e2e-http-test", Version: "1.0.0"},
	})
	result := requireResult(c.t, raw)
	var initResult protocol.InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		c.t.Fatalf("unmarshal init result: %v", err)
	}
	c.notify(protocol.MethodInitialized, nil)
	return initResult
}

// ─── Server builders ────────────────────────────────────────────────────────

// buildStdioServer creates a fully-wired MCP server using stdio transport
// backed by pipes. Returns the server, a client, and a cancel function.
func buildStdioServer(t testing.TB) (*server.Server, *stdioClient, context.CancelFunc) {
	t.Helper()
	cfg := config.Default()
	cfg.Server.Name = "e2e-stdio"

	srv, err := server.NewBuilder("e2e-stdio", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(testServerCaps()).
		Build()
	if err != nil {
		t.Fatalf("build server: %v", err)
	}

	registerTestFixtures(srv)

	// Create pipes: client writes to serverIn, server writes to clientIn
	serverInR, serverInW := io.Pipe()
	clientInR, clientInW := io.Pipe()

	stdioT := transport.NewStdioTransport(srv.HandleSession,
		transport.WithStdioReader(serverInR),
		transport.WithStdioWriter(clientInW),
	)
	srv.SetTransport(stdioT)

	ctx, cancel := context.WithCancel(context.Background())

	// Start server in background
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start(ctx)
	}()

	client := newStdioClient(t, clientInR, serverInW)

	cleanup := func() {
		cancel()
		serverInW.Close()
		clientInW.Close()
		// Wait for server to finish
		select {
		case <-errCh:
		case <-time.After(5 * time.Second):
		}
	}

	return srv, client, cleanup
}

// buildHTTPServer creates a fully-wired MCP server using HTTP transport
// on a random port. Returns the server, base URL, and a cancel function.
func buildHTTPServer(t testing.TB, middlewares ...transport.Middleware) (*server.Server, string, context.CancelFunc) {
	t.Helper()
	cfg := config.Default()
	cfg.Server.Name = "e2e-http"
	cfg.Server.Address = "127.0.0.1:0"

	srv, err := server.NewBuilder("e2e-http", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(testServerCaps()).
		Build()
	if err != nil {
		t.Fatalf("build server: %v", err)
	}

	registerTestFixtures(srv)

	httpT := transport.NewHTTPTransport(srv.HandleSession,
		transport.WithAddress("127.0.0.1:0"),
		transport.WithLivenessCheck(srv.IsLive),
		transport.WithReadinessCheck(srv.IsReady),
		transport.WithMiddleware(middlewares...),
	)
	srv.SetTransport(httpT)

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start(ctx)
	}()

	// Wait for the server to be ready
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

	addr := httpT.Addr()
	baseURL := "http://" + addr

	cleanup := func() {
		cancel()
		select {
		case <-errCh:
		case <-time.After(5 * time.Second):
		}
	}

	return srv, baseURL, cleanup
}

// ─── WebSocket client ───────────────────────────────────────────────────────

// wsClient is a lightweight MCP client over WebSocket.
type wsClient struct {
	t      testing.TB
	conn   *websocket.Conn
	nextID int64
	mu     sync.Mutex
}

func newWSClient(t testing.TB, addr, path string) *wsClient {
	t.Helper()
	origin := "http://" + addr
	url := "ws://" + addr + path

	conn, err := websocket.Dial(url, "", origin)
	if err != nil {
		t.Fatalf("WebSocket dial: %v", err)
	}

	return &wsClient{t: t, conn: conn, nextID: 1}
}

func (c *wsClient) close() {
	c.conn.Close()
}

func (c *wsClient) allocID() protocol.RequestID {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.nextID
	c.nextID++
	return protocol.NewIntID(id)
}

func (c *wsClient) send(msg any) {
	c.t.Helper()
	data, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatalf("marshal: %v", err)
	}
	if _, err := c.conn.Write(data); err != nil {
		c.t.Fatalf("ws write: %v", err)
	}
}

func (c *wsClient) recv() json.RawMessage {
	c.t.Helper()
	var data []byte
	if err := websocket.Message.Receive(c.conn, &data); err != nil {
		c.t.Fatalf("ws read: %v", err)
	}
	return data
}

// request sends a JSON-RPC request and returns the raw response.
func (c *wsClient) request(method string, params any) json.RawMessage {
	c.t.Helper()
	id := c.allocID()
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		c.t.Fatalf("NewRequest(%s): %v", method, err)
	}
	c.send(req)
	return c.recv()
}

// notify sends a JSON-RPC notification (no response expected).
func (c *wsClient) notify(method string, params any) {
	c.t.Helper()
	notif, err := protocol.NewNotification(method, params)
	if err != nil {
		c.t.Fatalf("NewNotification(%s): %v", method, err)
	}
	c.send(notif)
}

// initialize performs the full MCP handshake over WebSocket.
func (c *wsClient) initialize() protocol.InitializeResult {
	c.t.Helper()
	raw := c.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "e2e-ws-test", Version: "1.0.0"},
	})
	result := requireResult(c.t, raw)
	var initResult protocol.InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		c.t.Fatalf("unmarshal init result: %v", err)
	}
	c.notify(protocol.MethodInitialized, nil)
	return initResult
}

// ─── WebSocket server builder ───────────────────────────────────────────────

// buildWSServer creates a fully-wired MCP server using WebSocket transport
// on a random port. Returns the server, address, and a cancel function.
func buildWSServer(t testing.TB) (*server.Server, string, context.CancelFunc) {
	t.Helper()
	cfg := config.Default()
	cfg.Server.Name = "e2e-ws"

	srv, err := server.NewBuilder("e2e-ws", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(testServerCaps()).
		Build()
	if err != nil {
		t.Fatalf("build server: %v", err)
	}

	registerTestFixtures(srv)

	wsT := transport.NewWSTransport(srv.HandleSession,
		transport.WithWSAddress("127.0.0.1:0"),
		transport.WithWSLivenessCheck(srv.IsLive),
		transport.WithWSReadinessCheck(srv.IsReady),
	)
	srv.SetTransport(wsT)

	ctx, cancel := context.WithCancel(context.Background())

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start(ctx)
	}()

	// Wait for the server to be ready
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if srv.IsReady() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !srv.IsReady() {
		cancel()
		t.Fatal("WS server did not become ready")
	}

	addr := wsT.Addr()

	cleanup := func() {
		cancel()
		select {
		case <-errCh:
		case <-time.After(5 * time.Second):
		}
	}

	return srv, addr, cleanup
}
