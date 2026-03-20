package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ─── MCP Spec Conformance Tests ─────────────────────────────────────────────
// These tests validate that mcpd's protocol implementation conforms to
// the MCP specification (2025-03-26). Each test corresponds to specific
// spec requirements for message structure, lifecycle, and wire format.

// --- JSON-RPC 2.0 Conformance ---

func TestConformance_JSONRPC_Version(t *testing.T) {
	if protocol.JSONRPC != "2.0" {
		t.Errorf("JSONRPC = %q, spec requires \"2.0\"", protocol.JSONRPC)
	}
}

func TestConformance_Request_HasRequiredFields(t *testing.T) {
	req, err := protocol.NewRequest(protocol.NewIntID(1), "tools/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(req)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	// JSON-RPC 2.0 requires: jsonrpc, id, method
	for _, field := range []string{"jsonrpc", "id", "method"} {
		if _, ok := raw[field]; !ok {
			t.Errorf("request missing required field %q", field)
		}
	}
	if raw["jsonrpc"] != "2.0" {
		t.Errorf("jsonrpc = %v, want \"2.0\"", raw["jsonrpc"])
	}
}

func TestConformance_Response_HasRequiredFields(t *testing.T) {
	resp, err := protocol.NewResponse(protocol.NewIntID(1), map[string]any{"ok": true})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(resp)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	for _, field := range []string{"jsonrpc", "id", "result"} {
		if _, ok := raw[field]; !ok {
			t.Errorf("response missing required field %q", field)
		}
	}
}

func TestConformance_ErrorResponse_HasRequiredFields(t *testing.T) {
	resp := protocol.NewErrorResponse(protocol.NewIntID(1), protocol.CodeMethodNotFound, "not found", nil)
	data, _ := json.Marshal(resp)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	for _, field := range []string{"jsonrpc", "id", "error"} {
		if _, ok := raw[field]; !ok {
			t.Errorf("error response missing required field %q", field)
		}
	}
	errObj := raw["error"].(map[string]any)
	if _, ok := errObj["code"]; !ok {
		t.Error("error object missing 'code'")
	}
	if _, ok := errObj["message"]; !ok {
		t.Error("error object missing 'message'")
	}
}

func TestConformance_Notification_NoID(t *testing.T) {
	notif, err := protocol.NewNotification("notifications/initialized", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(notif)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	if _, hasID := raw["id"]; hasID {
		t.Error("notification must NOT have an id field")
	}
	if _, hasMethod := raw["method"]; !hasMethod {
		t.Error("notification must have a method field")
	}
}

// --- Message Decoding ---

func TestConformance_DecodeMessage_Request(t *testing.T) {
	data := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	msg, err := protocol.DecodeMessage([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if !msg.IsRequest() {
		t.Error("expected request")
	}
	if msg.Request.Method != "tools/list" {
		t.Errorf("method = %q", msg.Request.Method)
	}
}

func TestConformance_DecodeMessage_Response(t *testing.T) {
	data := `{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`
	msg, err := protocol.DecodeMessage([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if !msg.IsResponse() {
		t.Error("expected response")
	}
}

func TestConformance_DecodeMessage_ErrorResponse(t *testing.T) {
	data := `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`
	msg, err := protocol.DecodeMessage([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if !msg.IsError() {
		t.Error("expected error response")
	}
	if msg.ErrorResponse.Error.Code != -32601 {
		t.Errorf("error code = %d, want -32601", msg.ErrorResponse.Error.Code)
	}
}

func TestConformance_DecodeMessage_Notification(t *testing.T) {
	data := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	msg, err := protocol.DecodeMessage([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if !msg.IsNotification() {
		t.Error("expected notification")
	}
}

func TestConformance_DecodeMessage_RejectsWrongVersion(t *testing.T) {
	data := `{"jsonrpc":"1.0","id":1,"method":"ping"}`
	_, err := protocol.DecodeMessage([]byte(data))
	if err == nil {
		t.Error("should reject non-2.0 JSON-RPC version")
	}
}

func TestConformance_DecodeMessage_StringID(t *testing.T) {
	data := `{"jsonrpc":"2.0","id":"abc-123","method":"ping"}`
	msg, err := protocol.DecodeMessage([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Request.ID.String() != "abc-123" {
		t.Errorf("id = %q, want abc-123", msg.Request.ID.String())
	}
}

func TestConformance_DecodeMessage_IntID(t *testing.T) {
	data := `{"jsonrpc":"2.0","id":42,"method":"ping"}`
	msg, err := protocol.DecodeMessage([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Request.ID.String() != "42" {
		t.Errorf("id = %q, want 42", msg.Request.ID.String())
	}
}

// --- Initialize Lifecycle ---

func TestConformance_Initialize_RequestFormat(t *testing.T) {
	params := protocol.InitializeParams{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "test-client", Version: "1.0.0"},
	}
	data, _ := json.Marshal(params)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	if raw["protocolVersion"] != protocol.LatestVersion {
		t.Errorf("protocolVersion = %v", raw["protocolVersion"])
	}
	ci := raw["clientInfo"].(map[string]any)
	if ci["name"] != "test-client" {
		t.Errorf("clientInfo.name = %v", ci["name"])
	}
}

func TestConformance_Initialize_ResultFormat(t *testing.T) {
	result := protocol.InitializeResult{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities: protocol.ServerCapabilities{
			Tools: &protocol.ToolsCapability{ListChanged: true},
		},
		ServerInfo: protocol.Implementation{Name: "mcpd", Version: "0.1.0"},
	}
	data, _ := json.Marshal(result)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	if raw["protocolVersion"] != protocol.LatestVersion {
		t.Errorf("protocolVersion = %v", raw["protocolVersion"])
	}
	si := raw["serverInfo"].(map[string]any)
	if si["name"] != "mcpd" {
		t.Errorf("serverInfo.name = %v", si["name"])
	}
	caps := raw["capabilities"].(map[string]any)
	if caps["tools"] == nil {
		t.Error("capabilities.tools should be present")
	}
}

// --- Tools ---

func TestConformance_Tool_Schema(t *testing.T) {
	tool := protocol.Tool{
		Name:        "get_weather",
		Description: "Get current weather",
		InputSchema: protocol.ToolInputSchema{
			Type: "object",
			Properties: map[string]map[string]any{
				"location": {"type": "string", "description": "City name"},
			},
			Required: []string{"location"},
		},
	}
	data, _ := json.Marshal(tool)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	schema := raw["inputSchema"].(map[string]any)
	if schema["type"] != "object" {
		t.Errorf("inputSchema.type = %v, want object", schema["type"])
	}
}

func TestConformance_CallToolParams(t *testing.T) {
	params := protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hello"},
	}
	data, _ := json.Marshal(params)
	var decoded protocol.CallToolParams
	json.Unmarshal(data, &decoded)

	if decoded.Name != "echo" {
		t.Errorf("name = %q", decoded.Name)
	}
	if decoded.Arguments["message"] != "hello" {
		t.Error("arguments.message mismatch")
	}
}

func TestConformance_CallToolResult_TextContent(t *testing.T) {
	result := protocol.CallToolResult{
		Content: []protocol.Content{{Type: "text", Text: "result"}},
	}
	data, _ := json.Marshal(result)
	var decoded protocol.CallToolResult
	json.Unmarshal(data, &decoded)

	if len(decoded.Content) != 1 || decoded.Content[0].Type != "text" {
		t.Error("expected single text content")
	}
}

func TestConformance_CallToolResult_ErrorFlag(t *testing.T) {
	result := protocol.CallToolResult{
		Content: []protocol.Content{{Type: "text", Text: "failed"}},
		IsError: true,
	}
	data, _ := json.Marshal(result)
	var raw map[string]any
	json.Unmarshal(data, &raw)

	if raw["isError"] != true {
		t.Error("isError should be true")
	}
}

// --- Resources ---

func TestConformance_Resource_Schema(t *testing.T) {
	res := protocol.Resource{
		URI:         "file:///data.csv",
		Name:        "data.csv",
		Description: "A CSV file",
		MIMEType:    "text/csv",
	}
	data, _ := json.Marshal(res)
	var decoded protocol.Resource
	json.Unmarshal(data, &decoded)

	if decoded.URI != "file:///data.csv" {
		t.Errorf("uri = %q", decoded.URI)
	}
}

func TestConformance_ReadResourceResult(t *testing.T) {
	result := protocol.ReadResourceResult{
		Contents: []protocol.ResourceContents{
			{URI: "file:///test.txt", MIMEType: "text/plain", Text: "hello"},
		},
	}
	data, _ := json.Marshal(result)
	var decoded protocol.ReadResourceResult
	json.Unmarshal(data, &decoded)

	if len(decoded.Contents) != 1 || decoded.Contents[0].Text != "hello" {
		t.Error("resource contents mismatch")
	}
}

// --- Prompts ---

func TestConformance_Prompt_Schema(t *testing.T) {
	prompt := protocol.Prompt{
		Name:        "summarize",
		Description: "Summarize text",
		Arguments: []protocol.PromptArgument{
			{Name: "text", Description: "Text to summarize", Required: true},
		},
	}
	data, _ := json.Marshal(prompt)
	var decoded protocol.Prompt
	json.Unmarshal(data, &decoded)

	if decoded.Name != "summarize" {
		t.Errorf("name = %q", decoded.Name)
	}
	if len(decoded.Arguments) != 1 || !decoded.Arguments[0].Required {
		t.Error("arguments mismatch")
	}
}

func TestConformance_GetPromptResult(t *testing.T) {
	result := protocol.GetPromptResult{
		Messages: []protocol.PromptMessage{
			{
				Role:    protocol.RoleUser,
				Content: protocol.Content{Type: "text", Text: "Summarize this."},
			},
		},
	}
	data, _ := json.Marshal(result)
	var decoded protocol.GetPromptResult
	json.Unmarshal(data, &decoded)

	if len(decoded.Messages) != 1 || decoded.Messages[0].Role != "user" {
		t.Error("messages mismatch")
	}
}

// --- Content Types ---

func TestConformance_Content_TextType(t *testing.T) {
	c := protocol.Content{Type: "text", Text: "hello"}
	data, _ := json.Marshal(c)
	var raw map[string]any
	json.Unmarshal(data, &raw)
	if raw["type"] != "text" {
		t.Error("type should be text")
	}
}

func TestConformance_Content_ImageType(t *testing.T) {
	c := protocol.Content{Type: "image", Data: "base64data", MIMEType: "image/png"}
	data, _ := json.Marshal(c)
	var raw map[string]any
	json.Unmarshal(data, &raw)
	if raw["type"] != "image" {
		t.Error("type should be image")
	}
	if raw["mimeType"] != "image/png" {
		t.Error("mimeType should be image/png")
	}
}

// --- Progress & Cancellation ---

func TestConformance_ProgressParams(t *testing.T) {
	total := 100.0
	p := protocol.ProgressParams{
		ProgressToken: protocol.NewIntID(1),
		Progress:      50,
		Total:         &total,
		Message:       "halfway",
	}
	data, _ := json.Marshal(p)
	var decoded protocol.ProgressParams
	json.Unmarshal(data, &decoded)

	if decoded.Progress != 50 {
		t.Errorf("progress = %v", decoded.Progress)
	}
	if decoded.Total == nil || *decoded.Total != 100 {
		t.Error("total mismatch")
	}
}

func TestConformance_CancelledParams(t *testing.T) {
	p := protocol.CancelledParams{
		RequestID: protocol.NewIntID(42),
		Reason:    "user cancelled",
	}
	data, _ := json.Marshal(p)
	var decoded protocol.CancelledParams
	json.Unmarshal(data, &decoded)

	if decoded.RequestID.String() != "42" {
		t.Errorf("requestId = %q", decoded.RequestID.String())
	}
	if decoded.Reason != "user cancelled" {
		t.Errorf("reason = %q", decoded.Reason)
	}
}

// --- Pagination ---

func TestConformance_ListToolsResult_Pagination(t *testing.T) {
	result := protocol.ListToolsResult{
		Tools: []protocol.Tool{
			{Name: "tool1", InputSchema: protocol.ToolInputSchema{Type: "object"}},
		},
		NextCursor: "cursor-abc",
	}
	data, _ := json.Marshal(result)
	var decoded protocol.ListToolsResult
	json.Unmarshal(data, &decoded)

	if len(decoded.Tools) != 1 {
		t.Error("expected 1 tool")
	}
	if decoded.NextCursor != "cursor-abc" {
		t.Errorf("nextCursor = %q", decoded.NextCursor)
	}
}

// --- Logging ---

func TestConformance_LoggingLevels(t *testing.T) {
	levels := []protocol.LoggingLevel{
		protocol.LogLevelDebug, protocol.LogLevelInfo,
		protocol.LogLevelNotice, protocol.LogLevelWarning,
		protocol.LogLevelError, protocol.LogLevelCritical,
		protocol.LogLevelAlert, protocol.LogLevelEmergency,
	}
	expected := []string{"debug", "info", "notice", "warning", "error", "critical", "alert", "emergency"}
	for i, level := range levels {
		if string(level) != expected[i] {
			t.Errorf("level[%d] = %q, want %q", i, level, expected[i])
		}
	}
}

// --- Completion ---

func TestConformance_CompleteParams(t *testing.T) {
	p := protocol.CompleteParams{
		Ref:      protocol.CompletionRef{Type: "ref/prompt", Name: "summarize"},
		Argument: protocol.CompletionArgument{Name: "text", Value: "hel"},
	}
	data, _ := json.Marshal(p)
	var decoded protocol.CompleteParams
	json.Unmarshal(data, &decoded)

	if decoded.Ref.Type != "ref/prompt" {
		t.Errorf("ref.type = %q", decoded.Ref.Type)
	}
}

// --- Roles ---

func TestConformance_Roles(t *testing.T) {
	if protocol.RoleUser != "user" {
		t.Errorf("RoleUser = %q", protocol.RoleUser)
	}
	if protocol.RoleAssistant != "assistant" {
		t.Errorf("RoleAssistant = %q", protocol.RoleAssistant)
	}
}
