package e2e_test

import (
	"encoding/json"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ─── Stdio Transport E2E Tests ──────────────────────────────────────────────
//
// These tests exercise the complete MCP protocol lifecycle over stdio transport,
// using io.Pipe for in-process client↔server communication.

func TestStdio_InitializeHandshake(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	result := client.initialize()

	if result.ProtocolVersion != protocol.LatestVersion {
		t.Errorf("protocol version = %q, want %q", result.ProtocolVersion, protocol.LatestVersion)
	}
	if result.ServerInfo.Name != "e2e-stdio" {
		t.Errorf("server name = %q, want %q", result.ServerInfo.Name, "e2e-stdio")
	}
	if result.ServerInfo.Version != "1.0.0" {
		t.Errorf("server version = %q, want %q", result.ServerInfo.Version, "1.0.0")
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

func TestStdio_InitializeWithPreviousVersion(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	// Client requests N-1 version
	raw := client.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.PreviousVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "old-client", Version: "0.9"},
	})
	result := requireResult(t, raw)
	var initResult protocol.InitializeResult
	if err := json.Unmarshal(result, &initResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Server should negotiate to the client's version (N-1)
	if initResult.ProtocolVersion != protocol.PreviousVersion {
		t.Errorf("negotiated version = %q, want %q", initResult.ProtocolVersion, protocol.PreviousVersion)
	}
}

func TestStdio_RequestBeforeInitialize(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	// Send a tools/list without initializing first
	raw := client.request(protocol.MethodToolsList, nil)
	errResp := requireError(t, raw)
	if errResp.Code != protocol.CodeInvalidRequest {
		t.Errorf("error code = %d, want %d", errResp.Code, protocol.CodeInvalidRequest)
	}
	if errResp.Message != "server not initialized" {
		t.Errorf("error message = %q, want %q", errResp.Message, "server not initialized")
	}
}

func TestStdio_DoubleInitialize(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	// Second initialize should fail
	raw := client.request(protocol.MethodInitialize, protocol.InitializeParams{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "test", Version: "1.0"},
	})
	errResp := requireError(t, raw)
	if errResp.Code != protocol.CodeInvalidRequest {
		t.Errorf("error code = %d, want %d", errResp.Code, protocol.CodeInvalidRequest)
	}
}

func TestStdio_Ping(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw) // ping returns empty object
}

func TestStdio_ToolsList(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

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

	// Verify tool names (sorted)
	names := make(map[string]bool)
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	for _, expected := range []string{"echo", "add", "fail"} {
		if !names[expected] {
			t.Errorf("missing tool %q", expected)
		}
	}
}

func TestStdio_ToolsCall_Echo(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "hello world"},
	})
	result := requireResult(t, raw)

	var callResult protocol.CallToolResult
	if err := json.Unmarshal(result, &callResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if callResult.IsError {
		t.Fatal("expected success, got isError=true")
	}
	if len(callResult.Content) != 1 {
		t.Fatalf("expected 1 content item, got %d", len(callResult.Content))
	}
	if callResult.Content[0].Text != "hello world" {
		t.Errorf("text = %q, want %q", callResult.Content[0].Text, "hello world")
	}
}

func TestStdio_ToolsCall_Add(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "add",
		Arguments: map[string]any{"a": 17.0, "b": 25.0},
	})
	result := requireResult(t, raw)

	var callResult protocol.CallToolResult
	if err := json.Unmarshal(result, &callResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if callResult.Content[0].Text != "42" {
		t.Errorf("result = %q, want %q", callResult.Content[0].Text, "42")
	}
}

func TestStdio_ToolsCall_ErrorResult(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "fail",
		Arguments: map[string]any{},
	})
	result := requireResult(t, raw)

	var callResult protocol.CallToolResult
	if err := json.Unmarshal(result, &callResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !callResult.IsError {
		t.Error("expected isError=true")
	}
	if callResult.Content[0].Text != "intentional failure" {
		t.Errorf("error text = %q", callResult.Content[0].Text)
	}
}

func TestStdio_ToolsCall_NotFound(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "nonexistent",
		Arguments: map[string]any{},
	})
	result := requireResult(t, raw)

	// Tool not found is returned as isError=true result (not protocol error)
	var callResult protocol.CallToolResult
	if err := json.Unmarshal(result, &callResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !callResult.IsError {
		t.Error("expected isError=true for unknown tool")
	}
}

func TestStdio_MethodNotFound(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request("nonexistent/method", nil)
	errResp := requireError(t, raw)
	if errResp.Code != protocol.CodeMethodNotFound {
		t.Errorf("error code = %d, want %d", errResp.Code, protocol.CodeMethodNotFound)
	}
}

func TestStdio_ResourcesList(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodResourcesList, nil)
	result := requireResult(t, raw)

	var list protocol.ListResourcesResult
	if err := json.Unmarshal(result, &list); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(list.Resources) != 1 {
		t.Fatalf("expected 1 resource, got %d", len(list.Resources))
	}
	if list.Resources[0].URI != "test://static" {
		t.Errorf("resource URI = %q", list.Resources[0].URI)
	}
}

func TestStdio_ResourcesRead_Static(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: "test://static",
	})
	result := requireResult(t, raw)

	var readResult protocol.ReadResourceResult
	if err := json.Unmarshal(result, &readResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(readResult.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(readResult.Contents))
	}
	if readResult.Contents[0].Text != "static content" {
		t.Errorf("text = %q, want %q", readResult.Contents[0].Text, "static content")
	}
}

func TestStdio_ResourcesRead_Template(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: "test://greet/Alice",
	})
	result := requireResult(t, raw)

	var readResult protocol.ReadResourceResult
	if err := json.Unmarshal(result, &readResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if readResult.Contents[0].Text != "hello Alice" {
		t.Errorf("text = %q, want %q", readResult.Contents[0].Text, "hello Alice")
	}
}

func TestStdio_ResourcesTemplatesList(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodResourcesTemplatesList, nil)
	result := requireResult(t, raw)

	var list protocol.ListResourceTemplatesResult
	if err := json.Unmarshal(result, &list); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(list.ResourceTemplates) != 1 {
		t.Fatalf("expected 1 template, got %d", len(list.ResourceTemplates))
	}
	if list.ResourceTemplates[0].URITemplate != "test://greet/{name}" {
		t.Errorf("template = %q", list.ResourceTemplates[0].URITemplate)
	}
}

func TestStdio_PromptsList(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodPromptsList, nil)
	result := requireResult(t, raw)

	var list protocol.ListPromptsResult
	if err := json.Unmarshal(result, &list); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(list.Prompts) != 1 {
		t.Fatalf("expected 1 prompt, got %d", len(list.Prompts))
	}
	if list.Prompts[0].Name != "summarize" {
		t.Errorf("prompt name = %q", list.Prompts[0].Name)
	}
}

func TestStdio_PromptsGet(t *testing.T) {
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	client.initialize()

	raw := client.request(protocol.MethodPromptsGet, protocol.GetPromptParams{
		Name:      "summarize",
		Arguments: map[string]string{"topic": "testing"},
	})
	result := requireResult(t, raw)

	var getResult protocol.GetPromptResult
	if err := json.Unmarshal(result, &getResult); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(getResult.Messages) == 0 {
		t.Fatal("expected messages in prompt result")
	}
	if getResult.Messages[0].Content.Text != "Summarize: testing" {
		t.Errorf("prompt text = %q, want %q", getResult.Messages[0].Content.Text, "Summarize: testing")
	}
}

func TestStdio_FullWorkflow(t *testing.T) {
	// Tests a realistic multi-step client workflow:
	// initialize → list tools → call tool → list resources → read resource → list prompts → get prompt
	_, client, cleanup := buildStdioServer(t)
	defer cleanup()

	// 1. Initialize
	initResult := client.initialize()
	if initResult.ProtocolVersion == "" {
		t.Fatal("no protocol version in init result")
	}

	// 2. Discover tools
	raw := client.request(protocol.MethodToolsList, nil)
	toolsResult := requireResult(t, raw)
	var tools protocol.ListToolsResult
	json.Unmarshal(toolsResult, &tools)
	if len(tools.Tools) == 0 {
		t.Fatal("no tools found")
	}

	// 3. Call a tool
	raw = client.request(protocol.MethodToolsCall, protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"text": "workflow test"},
	})
	callResult := requireResult(t, raw)
	var toolResult protocol.CallToolResult
	json.Unmarshal(callResult, &toolResult)
	if toolResult.Content[0].Text != "workflow test" {
		t.Errorf("tool result = %q", toolResult.Content[0].Text)
	}

	// 4. Discover resources
	raw = client.request(protocol.MethodResourcesList, nil)
	resourcesResult := requireResult(t, raw)
	var resources protocol.ListResourcesResult
	json.Unmarshal(resourcesResult, &resources)
	if len(resources.Resources) == 0 {
		t.Fatal("no resources found")
	}

	// 5. Read a resource
	raw = client.request(protocol.MethodResourcesRead, protocol.ReadResourceParams{
		URI: resources.Resources[0].URI,
	})
	readResult := requireResult(t, raw)
	var resRead protocol.ReadResourceResult
	json.Unmarshal(readResult, &resRead)
	if len(resRead.Contents) == 0 {
		t.Fatal("no resource content")
	}

	// 6. Discover prompts
	raw = client.request(protocol.MethodPromptsList, nil)
	promptsResult := requireResult(t, raw)
	var prompts protocol.ListPromptsResult
	json.Unmarshal(promptsResult, &prompts)
	if len(prompts.Prompts) == 0 {
		t.Fatal("no prompts found")
	}

	// 7. Get a prompt
	raw = client.request(protocol.MethodPromptsGet, protocol.GetPromptParams{
		Name:      prompts.Prompts[0].Name,
		Arguments: map[string]string{"topic": "MCP"},
	})
	getResult := requireResult(t, raw)
	var promptGet protocol.GetPromptResult
	json.Unmarshal(getResult, &promptGet)
	if len(promptGet.Messages) == 0 {
		t.Fatal("no prompt messages")
	}

	// 8. Ping for good measure
	raw = client.request(protocol.MethodPing, nil)
	_ = requireResult(t, raw)
}
