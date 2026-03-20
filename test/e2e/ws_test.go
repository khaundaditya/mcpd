package e2e_test

import (
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/server"
)

// ─── WebSocket Transport E2E Tests ──────────────────────────────────────────
//
// These tests exercise the complete MCP protocol lifecycle over WebSocket,
// using golang.org/x/net/websocket for client connections.

func TestWS_InitializeHandshake(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	result := client.initialize()

	if result.ProtocolVersion != protocol.LatestVersion {
		t.Errorf("protocol version = %q, want %q", result.ProtocolVersion, protocol.LatestVersion)
	}
	if result.ServerInfo.Name != "e2e-ws" {
		t.Errorf("server name = %q, want %q", result.ServerInfo.Name, "e2e-ws")
	}
	if result.Capabilities.Tools == nil {
		t.Error("expected tools capability")
	}
	if result.Capabilities.Resources == nil {
		t.Error("expected resources capability")
	}
	if result.Capabilities.Prompts == nil {
		t.Error("expected prompts capability")
	}
}

func TestWS_InitializeWithPreviousVersion(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	raw := client.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.PreviousVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "old-ws-client", Version: "0.9"},
	})
	result := requireResult(t, raw)
	var initResult protocol.InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if initResult.ProtocolVersion != protocol.PreviousVersion {
		t.Errorf("negotiated version = %q, want %q", initResult.ProtocolVersion, protocol.PreviousVersion)
	}
}

func TestWS_RequestBeforeInitialize(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	raw := client.request(protocol.MethodToolsList, nil)
	errResp := requireError(t, raw)
	if errResp.Code != protocol.CodeInvalidRequest {
		t.Errorf("error code = %d, want %d", errResp.Code, protocol.CodeInvalidRequest)
	}
}

func TestWS_Ping(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw)
}

func TestWS_ToolsList(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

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

func TestWS_ToolsCall_Echo(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "ws hello"},
	})
	result := requireResult(t, raw)

	var callResult protocol.CallToolResult
	if err := json.Unmarshal(result, &callResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if callResult.IsError {
		t.Fatal("expected success, got isError=true")
	}
	if callResult.Content[0].Text != "ws hello" {
		t.Errorf("text = %q, want %q", callResult.Content[0].Text, "ws hello")
	}
}

func TestWS_ToolsCall_Add(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "add",
		Arguments: map[string]any{"a": 100.0, "b": 42.0},
	})
	result := requireResult(t, raw)

	var callResult protocol.CallToolResult
	json.Unmarshal(result, &callResult)
	if callResult.Content[0].Text != "142" {
		t.Errorf("result = %q, want %q", callResult.Content[0].Text, "142")
	}
}

func TestWS_ToolsCall_ErrorResult(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "fail",
		Arguments: map[string]any{},
	})
	result := requireResult(t, raw)

	var callResult protocol.CallToolResult
	json.Unmarshal(result, &callResult)
	if !callResult.IsError {
		t.Error("expected isError=true")
	}
}

func TestWS_MethodNotFound(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request("nonexistent/method", nil)
	errResp := requireError(t, raw)
	if errResp.Code != protocol.CodeMethodNotFound {
		t.Errorf("error code = %d, want %d", errResp.Code, protocol.CodeMethodNotFound)
	}
}

func TestWS_ResourcesList(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodResourcesList, nil)
	result := requireResult(t, raw)

	var list protocol.ListResourcesResult
	json.Unmarshal(result, &list)
	if len(list.Resources) != 1 {
		t.Fatalf("expected 1 resource, got %d", len(list.Resources))
	}
}

func TestWS_ResourcesRead(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: "test://static",
	})
	result := requireResult(t, raw)

	var readResult protocol.ReadResourceResult
	json.Unmarshal(result, &readResult)
	if readResult.Contents[0].Text != "static content" {
		t.Errorf("text = %q", readResult.Contents[0].Text)
	}
}

func TestWS_ResourcesRead_Template(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: "test://greet/Bob",
	})
	result := requireResult(t, raw)

	var readResult protocol.ReadResourceResult
	json.Unmarshal(result, &readResult)
	if readResult.Contents[0].Text != "hello Bob" {
		t.Errorf("text = %q", readResult.Contents[0].Text)
	}
}

func TestWS_PromptsList(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodPromptsList, nil)
	result := requireResult(t, raw)

	var list protocol.ListPromptsResult
	json.Unmarshal(result, &list)
	if len(list.Prompts) != 1 {
		t.Fatalf("expected 1 prompt, got %d", len(list.Prompts))
	}
}

func TestWS_PromptsGet(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodPromptsGet, protocol.GetPromptParams{
		Name:      "summarize",
		Arguments: map[string]string{"topic": "websockets"},
	})
	result := requireResult(t, raw)

	var getResult protocol.GetPromptResult
	json.Unmarshal(result, &getResult)
	if getResult.Messages[0].Content.Text != "Summarize: websockets" {
		t.Errorf("text = %q", getResult.Messages[0].Content.Text)
	}
}

func TestWS_MultipleSessions(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	// Two independent WebSocket connections = two sessions
	c1 := newWSClient(t, addr, "/ws")
	defer c1.close()
	c2 := newWSClient(t, addr, "/ws")
	defer c2.close()

	r1 := c1.initialize()
	r2 := c2.initialize()

	if r1.ProtocolVersion == "" || r2.ProtocolVersion == "" {
		t.Fatal("expected protocol versions on both sessions")
	}

	// Each can independently call tools
	raw1 := c1.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "session-1"},
	})
	raw2 := c2.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "session-2"},
	})

	res1 := requireResult(t, raw1)
	res2 := requireResult(t, raw2)

	var cr1, cr2 protocol.CallToolResult
	json.Unmarshal(res1, &cr1)
	json.Unmarshal(res2, &cr2)

	if cr1.Content[0].Text != "session-1" {
		t.Errorf("session 1 result = %q", cr1.Content[0].Text)
	}
	if cr2.Content[0].Text != "session-2" {
		t.Errorf("session 2 result = %q", cr2.Content[0].Text)
	}
}

func TestWS_ConcurrentRequests(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	const n = 10
	var wg sync.WaitGroup
	errs := make(chan string, n)

	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := newWSClient(t, addr, "/ws")
			defer c.close()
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
		}()
	}

	wg.Wait()
	close(errs)

	for e := range errs {
		t.Errorf("unexpected result: %q", e)
	}
}

func TestWS_HealthEndpoints(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	for _, path := range []string{"/healthz", "/readyz"} {
		t.Run(path, func(t *testing.T) {
			resp, err := http.Get("http://" + addr + path)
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

func TestWS_FullWorkflow(t *testing.T) {
	_, addr, cleanup := buildWSServer(t)
	defer cleanup()

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	// 1. Initialize
	initResult := client.initialize()
	if initResult.ProtocolVersion == "" {
		t.Fatal("no protocol version")
	}

	// 2. List tools
	raw := client.request(protocol.MethodToolsList, nil)
	toolsResult := requireResult(t, raw)
	var tools protocol.ListToolsResult
	json.Unmarshal(toolsResult, &tools)
	if len(tools.Tools) == 0 {
		t.Fatal("no tools")
	}

	// 3. Call a tool
	raw = client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "ws workflow"},
	})
	callResult := requireResult(t, raw)
	var tr protocol.CallToolResult
	json.Unmarshal(callResult, &tr)
	if tr.Content[0].Text != "ws workflow" {
		t.Errorf("result = %q", tr.Content[0].Text)
	}

	// 4. List resources
	raw = client.request(protocol.MethodResourcesList, nil)
	_ = requireResult(t, raw)

	// 5. Read a resource
	raw = client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: "test://static",
	})
	_ = requireResult(t, raw)

	// 6. List prompts
	raw = client.request(protocol.MethodPromptsList, nil)
	_ = requireResult(t, raw)

	// 7. Get a prompt
	raw = client.request(protocol.MethodPromptsGet, protocol.GetPromptParams{
		Name:      "summarize",
		Arguments: map[string]string{"topic": "MCP"},
	})
	_ = requireResult(t, raw)

	// 8. Ping
	raw = client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw)
}

func TestWS_GracefulShutdown(t *testing.T) {
	srv, addr, cleanup := buildWSServer(t)

	client := newWSClient(t, addr, "/ws")
	defer client.close()

	client.initialize()

	raw := client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw)

	if !srv.IsReady() {
		t.Error("server should be ready before shutdown")
	}

	cleanup()

	if srv.ServerState() != server.StateStopped {
		t.Errorf("state = %v, want Stopped", srv.ServerState())
	}
}
