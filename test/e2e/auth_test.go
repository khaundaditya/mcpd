package e2e_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

// ─── Authentication E2E Tests ───────────────────────────────────────────────
//
// These tests exercise JWT and API key authentication over HTTP transport,
// verifying that the auth middleware correctly protects the MCP endpoint.

var jwtSecret = []byte("e2e-test-secret-key-256-bits!!!!")

// buildAuthHTTPServer creates an HTTP E2E server with JWT auth middleware.
func buildAuthHTTPServer(t testing.TB) (string, *auth.JWTProvider, func()) {
	t.Helper()
	jwtProvider := auth.NewJWTProvider(jwtSecret)

	authMW := auth.Middleware(
		[]auth.AuthProvider{jwtProvider},
		auth.SkipPaths("/healthz", "/readyz", "/startupz"),
	)

	_, baseURL, cleanup := buildHTTPServer(t, authMW)
	return baseURL, jwtProvider, cleanup
}

// buildAPIKeyHTTPServer creates an HTTP E2E server with API key auth.
func buildAPIKeyHTTPServer(t testing.TB) (string, func()) {
	t.Helper()
	store := auth.NewMemoryKeyStore()
	store.AddKey("test-api-key-123", "test-user", map[string]any{"role": "admin"}, time.Time{})

	apiKeyProvider := auth.NewAPIKeyProvider(store)

	authMW := auth.Middleware(
		[]auth.AuthProvider{apiKeyProvider},
		auth.SkipPaths("/healthz", "/readyz", "/startupz"),
	)

	_, baseURL, cleanup := buildHTTPServer(t, authMW)
	return baseURL, cleanup
}

// authenticatedHTTPClient is an httpClient that adds an Authorization header.
type authenticatedHTTPClient struct {
	*httpClient
	authHeader string
}

func newAuthenticatedHTTPClient(t testing.TB, baseURL, authHeader string) *authenticatedHTTPClient {
	return &authenticatedHTTPClient{
		httpClient: newHTTPClient(t, baseURL),
		authHeader: authHeader,
	}
}

func (c *authenticatedHTTPClient) post(msg any) json.RawMessage {
	c.t.Helper()
	body, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatalf("marshal: %v", err)
	}
	httpReq, err := http.NewRequest("POST", c.baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		c.t.Fatalf("new request: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", c.authHeader)
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		c.t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		c.sessionID = sid
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("read: %v", err)
	}
	return data
}

func (c *authenticatedHTTPClient) request(method string, params any) json.RawMessage {
	c.t.Helper()
	id := c.allocID()
	req, err := protocol.NewRequest(id, method, params)
	if err != nil {
		c.t.Fatalf("NewRequest(%s): %v", method, err)
	}
	return c.post(req)
}

func (c *authenticatedHTTPClient) postNotification(msg any) {
	c.t.Helper()
	body, err := json.Marshal(msg)
	if err != nil {
		c.t.Fatalf("marshal: %v", err)
	}
	httpReq, err := http.NewRequest("POST", c.baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		c.t.Fatalf("new request: %v", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", c.authHeader)
	if c.sessionID != "" {
		httpReq.Header.Set("Mcp-Session-Id", c.sessionID)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		c.t.Fatalf("POST notification: %v", err)
	}
	resp.Body.Close()
}

func (c *authenticatedHTTPClient) initialize() protocol.InitializeResult {
	c.t.Helper()
	raw := c.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "e2e-auth-test", Version: "1.0.0"},
	})
	result := requireResult(c.t, raw)
	var initResult protocol.InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		c.t.Fatalf("unmarshal init result: %v", err)
	}
	notif, _ := protocol.NewNotification(protocol.MethodInitialized, nil)
	c.postNotification(notif)
	return initResult
}

// ─── JWT Tests ──────────────────────────────────────────────────────────────

func TestAuth_JWT_Authenticated(t *testing.T) {
	baseURL, jwtProvider, cleanup := buildAuthHTTPServer(t)
	defer cleanup()

	token, err := jwtProvider.SignToken(map[string]any{
		"sub": "test-user",
		"iss": "e2e-test",
		"exp": time.Now().Add(1 * time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}

	client := newAuthenticatedHTTPClient(t, baseURL, "Bearer "+token)
	result := client.initialize()

	if result.ProtocolVersion != protocol.LatestVersion {
		t.Errorf("protocol version = %q", result.ProtocolVersion)
	}

	// Call a tool
	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "authed"},
	})
	r := requireResult(t, raw)
	var callResult protocol.CallToolResult
	json.Unmarshal(r, &callResult)
	if callResult.Content[0].Text != "authed" {
		t.Errorf("result = %q", callResult.Content[0].Text)
	}
}

func TestAuth_JWT_FullWorkflow(t *testing.T) {
	baseURL, jwtProvider, cleanup := buildAuthHTTPServer(t)
	defer cleanup()

	token, _ := jwtProvider.SignToken(map[string]any{
		"sub": "workflow-user",
		"exp": time.Now().Add(1 * time.Hour).Unix(),
	})

	client := newAuthenticatedHTTPClient(t, baseURL, "Bearer "+token)
	client.initialize()

	// List tools
	raw := client.request(protocol.MethodToolsList, nil)
	result := requireResult(t, raw)
	var tools protocol.ListToolsResult
	json.Unmarshal(result, &tools)
	if len(tools.Tools) == 0 {
		t.Fatal("no tools")
	}

	// Call tool
	raw = client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name: "add", Arguments: map[string]any{"a": 5.0, "b": 3.0},
	})
	result = requireResult(t, raw)
	var callResult protocol.CallToolResult
	json.Unmarshal(result, &callResult)
	if callResult.Content[0].Text != "8" {
		t.Errorf("5+3 = %q", callResult.Content[0].Text)
	}

	// List & read resources
	raw = client.request(protocol.MethodResourcesList, nil)
	_ = requireResult(t, raw)

	raw = client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{URI: "test://static"})
	_ = requireResult(t, raw)

	// List & get prompts
	raw = client.request(protocol.MethodPromptsList, nil)
	_ = requireResult(t, raw)

	raw = client.request(protocol.MethodPromptsGet, protocol.GetPromptParams{
		Name: "summarize", Arguments: map[string]string{"topic": "auth"},
	})
	_ = requireResult(t, raw)
}

func TestAuth_JWT_Unauthenticated(t *testing.T) {
	baseURL, _, cleanup := buildAuthHTTPServer(t)
	defer cleanup()

	// No auth header — should get 401
	resp, err := http.Post(baseURL+"/mcp", "application/json",
		bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`)))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestAuth_JWT_InvalidToken(t *testing.T) {
	baseURL, _, cleanup := buildAuthHTTPServer(t)
	defer cleanup()

	// This should fail at the HTTP layer (middleware), not at MCP layer
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	})
	httpReq, _ := http.NewRequest("POST", baseURL+"/mcp", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer invalid.token.here")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestAuth_JWT_ExpiredToken(t *testing.T) {
	baseURL, jwtProvider, cleanup := buildAuthHTTPServer(t)
	defer cleanup()

	// Create an already-expired token
	token, _ := jwtProvider.SignToken(map[string]any{
		"sub": "expired-user",
		"exp": time.Now().Add(-1 * time.Hour).Unix(),
	})

	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	})
	httpReq, _ := http.NewRequest("POST", baseURL+"/mcp", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

func TestAuth_HealthBypassesAuth(t *testing.T) {
	baseURL, _, cleanup := buildAuthHTTPServer(t)
	defer cleanup()

	// Health endpoints should not require auth
	for _, path := range []string{"/healthz", "/readyz", "/startupz"} {
		t.Run(path, func(t *testing.T) {
			resp, err := http.Get(baseURL + path)
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("status = %d, want 200", resp.StatusCode)
			}
		})
	}
}

// ─── API Key Tests ──────────────────────────────────────────────────────────

func TestAuth_APIKey_Authenticated(t *testing.T) {
	baseURL, cleanup := buildAPIKeyHTTPServer(t)
	defer cleanup()

	client := newAuthenticatedHTTPClient(t, baseURL, "Bearer test-api-key-123")
	result := client.initialize()

	if result.ProtocolVersion != protocol.LatestVersion {
		t.Errorf("protocol version = %q", result.ProtocolVersion)
	}

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "apikey auth"},
	})
	r := requireResult(t, raw)
	var callResult protocol.CallToolResult
	json.Unmarshal(r, &callResult)
	if callResult.Content[0].Text != "apikey auth" {
		t.Errorf("result = %q", callResult.Content[0].Text)
	}
}

func TestAuth_APIKey_InvalidKey(t *testing.T) {
	baseURL, cleanup := buildAPIKeyHTTPServer(t)
	defer cleanup()

	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "test", "version": "1.0"},
		},
	})
	httpReq, _ := http.NewRequest("POST", baseURL+"/mcp", bytes.NewReader(body))
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer wrong-key")

	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

// Ensure unused import of transport is valid
var _ transport.Middleware = func(next http.Handler) http.Handler { return next }
