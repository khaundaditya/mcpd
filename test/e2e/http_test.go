package e2e_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ─── HTTP Transport E2E Tests ───────────────────────────────────────────────
//
// These tests exercise the complete MCP protocol lifecycle over Streamable HTTP.

func TestHTTP_InitializeHandshake(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	result := client.initialize()

	if result.ProtocolVersion != protocol.LatestVersion {
		t.Errorf("protocol version = %q, want %q", result.ProtocolVersion, protocol.LatestVersion)
	}
	if result.ServerInfo.Name != "e2e-http" {
		t.Errorf("server name = %q, want %q", result.ServerInfo.Name, "e2e-http")
	}
	if result.Capabilities.Tools == nil {
		t.Error("expected tools capability")
	}
}

func TestHTTP_SessionID(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	client.initialize()

	if client.sessionID == "" {
		t.Fatal("expected session ID to be set after initialize")
	}

	// Subsequent requests should carry the same session
	savedID := client.sessionID
	client.request(protocol.MethodPing, nil)
	if client.sessionID != savedID {
		t.Errorf("session ID changed: %q → %q", savedID, client.sessionID)
	}
}

func TestHTTP_ToolsList(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	client.initialize()

	raw := client.request(protocol.MethodToolsList, nil)
	result := requireResult(t, raw)

	var list protocol.ListToolsResult
	if err := json.Unmarshal(result, &list); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(list.Tools) != 3 {
		t.Fatalf("expected 3 tools, got %d", len(list.Tools))
	}
}

func TestHTTP_ToolsCall(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "http echo"},
	})
	result := requireResult(t, raw)

	var callResult protocol.CallToolResult
	json.Unmarshal(result, &callResult)
	if callResult.Content[0].Text != "http echo" {
		t.Errorf("result = %q, want %q", callResult.Content[0].Text, "http echo")
	}
}

func TestHTTP_ResourcesRead(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	client.initialize()

	raw := client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: "test://static",
	})
	result := requireResult(t, raw)

	var readResult protocol.ReadResourceResult
	json.Unmarshal(result, &readResult)
	if readResult.Contents[0].Text != "static content" {
		t.Errorf("content = %q", readResult.Contents[0].Text)
	}
}

func TestHTTP_PromptsGet(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	client.initialize()

	raw := client.request(protocol.MethodPromptsGet, protocol.GetPromptParams{
		Name:      "summarize",
		Arguments: map[string]string{"topic": "http test"},
	})
	result := requireResult(t, raw)

	var getResult protocol.GetPromptResult
	json.Unmarshal(result, &getResult)
	if getResult.Messages[0].Content.Text != "Summarize: http test" {
		t.Errorf("prompt = %q", getResult.Messages[0].Content.Text)
	}
}

func TestHTTP_MethodNotFound(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)
	client.initialize()

	raw := client.request("bogus/method", nil)
	errResp := requireError(t, raw)
	if errResp.Code != protocol.CodeMethodNotFound {
		t.Errorf("error code = %d, want %d", errResp.Code, protocol.CodeMethodNotFound)
	}
}

func TestHTTP_EmptyBody(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	resp, err := http.Post(baseURL+"/mcp", "application/json", strings.NewReader(""))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var errResp struct {
		Error *protocol.Error `json:"error"`
	}
	json.Unmarshal(body, &errResp)
	if errResp.Error == nil {
		t.Fatal("expected error for empty body")
	}
	if errResp.Error.Code != protocol.CodeInvalidRequest {
		t.Errorf("error code = %d, want %d", errResp.Error.Code, protocol.CodeInvalidRequest)
	}
}

func TestHTTP_InvalidContentType(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	resp, err := http.Post(baseURL+"/mcp", "text/plain", strings.NewReader(`{"jsonrpc":"2.0"}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusUnsupportedMediaType)
	}
}

func TestHTTP_InvalidJSON(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	resp, err := http.Post(baseURL+"/mcp", "application/json", strings.NewReader("not json"))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	var errResp struct {
		Error *protocol.Error `json:"error"`
	}
	json.Unmarshal(body, &errResp)
	if errResp.Error == nil {
		t.Fatal("expected error for invalid JSON")
	}
	if errResp.Error.Code != protocol.CodeParseError {
		t.Errorf("error code = %d, want %d", errResp.Error.Code, protocol.CodeParseError)
	}
}

func TestHTTP_MethodNotAllowed(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	resp, err := http.Head(baseURL + "/mcp")
	if err != nil {
		t.Fatalf("HEAD: %v", err)
	}
	resp.Body.Close()

	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", resp.StatusCode, http.StatusMethodNotAllowed)
	}
}

func TestHTTP_HealthEndpoints(t *testing.T) {
	srv, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	_ = srv // used by the liveness/readiness checks

	tests := []struct {
		path string
		want string
	}{
		{"/healthz", "ok"},
		{"/readyz", "ready"},
		{"/startupz", "started"},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			resp, err := http.Get(baseURL + tt.path)
			if err != nil {
				t.Fatalf("GET %s: %v", tt.path, err)
			}
			defer resp.Body.Close()

			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			body, _ := io.ReadAll(resp.Body)
			var result struct {
				Status string `json:"status"`
			}
			json.Unmarshal(body, &result)
			if result.Status != tt.want {
				t.Errorf("status = %q, want %q", result.Status, tt.want)
			}
		})
	}
}

func TestHTTP_MultipleSessions(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	// Two independent clients with separate sessions
	c1 := newHTTPClient(t, baseURL)
	c2 := newHTTPClient(t, baseURL)

	c1.initialize()
	c2.initialize()

	if c1.sessionID == c2.sessionID {
		t.Fatal("expected different session IDs for different clients")
	}

	// Both can independently call tools
	raw1 := c1.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "client1"},
	})
	raw2 := c2.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "client2"},
	})

	result1 := requireResult(t, raw1)
	result2 := requireResult(t, raw2)

	var r1, r2 protocol.CallToolResult
	json.Unmarshal(result1, &r1)
	json.Unmarshal(result2, &r2)

	if r1.Content[0].Text != "client1" {
		t.Errorf("client1 result = %q", r1.Content[0].Text)
	}
	if r2.Content[0].Text != "client2" {
		t.Errorf("client2 result = %q", r2.Content[0].Text)
	}
}

func TestHTTP_FullWorkflow(t *testing.T) {
	_, baseURL, cleanup := buildHTTPServer(t)
	defer cleanup()

	client := newHTTPClient(t, baseURL)

	// 1. Initialize
	initResult := client.initialize()
	if initResult.ProtocolVersion == "" {
		t.Fatal("no protocol version")
	}

	// 2. List tools
	raw := client.request(protocol.MethodToolsList, nil)
	result := requireResult(t, raw)
	var tools protocol.ListToolsResult
	json.Unmarshal(result, &tools)
	if len(tools.Tools) == 0 {
		t.Fatal("no tools")
	}

	// 3. Call tool
	raw = client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "add",
		Arguments: map[string]any{"a": 10.0, "b": 32.0},
	})
	result = requireResult(t, raw)
	var callResult protocol.CallToolResult
	json.Unmarshal(result, &callResult)
	if callResult.Content[0].Text != "42" {
		t.Errorf("10+32 = %q", callResult.Content[0].Text)
	}

	// 4. List resources
	raw = client.request(protocol.MethodResourcesList, nil)
	result = requireResult(t, raw)
	var resources protocol.ListResourcesResult
	json.Unmarshal(result, &resources)
	if len(resources.Resources) == 0 {
		t.Fatal("no resources")
	}

	// 5. Read resource
	raw = client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: "test://static",
	})
	_ = requireResult(t, raw)

	// 6. List & get prompts
	raw = client.request(protocol.MethodPromptsList, nil)
	result = requireResult(t, raw)
	var prompts protocol.ListPromptsResult
	json.Unmarshal(result, &prompts)
	if len(prompts.Prompts) == 0 {
		t.Fatal("no prompts")
	}

	raw = client.request(protocol.MethodPromptsGet, protocol.GetPromptParams{
		Name:      "summarize",
		Arguments: map[string]string{"topic": "E2E"},
	})
	_ = requireResult(t, raw)

	// 7. Ping
	raw = client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw)
}
