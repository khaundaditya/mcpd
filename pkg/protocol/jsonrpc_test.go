package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// --- RequestID Tests ---

func TestRequestID_String(t *testing.T) {
	tests := []struct {
		name string
		id   protocol.RequestID
		want string
	}{
		{"string id", protocol.NewStringID("abc-123"), "abc-123"},
		{"int id", protocol.NewIntID(42), "42"},
		{"zero value", protocol.RequestID{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.id.String(); got != tt.want {
				t.Errorf("String() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRequestID_JSON_Roundtrip(t *testing.T) {
	tests := []struct {
		name string
		id   protocol.RequestID
		json string
	}{
		{"string", protocol.NewStringID("req-1"), `"req-1"`},
		{"integer", protocol.NewIntID(42), `42`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.id)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(data) != tt.json {
				t.Errorf("Marshal = %s, want %s", data, tt.json)
			}

			var got protocol.RequestID
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got.String() != tt.id.String() {
				t.Errorf("Unmarshal round-trip: got %q, want %q", got.String(), tt.id.String())
			}
		})
	}
}

func TestRequestID_IsZero(t *testing.T) {
	var zero protocol.RequestID
	if !zero.IsZero() {
		t.Error("zero value should be zero")
	}
	if protocol.NewStringID("x").IsZero() {
		t.Error("non-empty string should not be zero")
	}
	if protocol.NewIntID(0).IsZero() {
		t.Error("int 0 should not be zero (it's a valid ID)")
	}
}

// --- DecodeMessage Tests ---

func TestDecodeMessage_Request(t *testing.T) {
	raw := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`
	msg, err := protocol.DecodeMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsRequest() {
		t.Fatal("expected request")
	}
	if msg.Request.Method != "initialize" {
		t.Errorf("method = %q, want %q", msg.Request.Method, "initialize")
	}
	if msg.Request.ID.String() != "1" {
		t.Errorf("id = %q, want %q", msg.Request.ID.String(), "1")
	}
}

func TestDecodeMessage_RequestStringID(t *testing.T) {
	raw := `{"jsonrpc":"2.0","id":"req-abc","method":"tools/list"}`
	msg, err := protocol.DecodeMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsRequest() {
		t.Fatal("expected request")
	}
	if msg.Request.ID.String() != "req-abc" {
		t.Errorf("id = %q, want %q", msg.Request.ID.String(), "req-abc")
	}
}

func TestDecodeMessage_Response(t *testing.T) {
	raw := `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26"}}`
	msg, err := protocol.DecodeMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsResponse() {
		t.Fatal("expected response")
	}
	if msg.Response.ID.String() != "1" {
		t.Errorf("id = %q, want %q", msg.Response.ID.String(), "1")
	}
}

func TestDecodeMessage_ErrorResponse(t *testing.T) {
	raw := `{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"method not found"}}`
	msg, err := protocol.DecodeMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsError() {
		t.Fatal("expected error response")
	}
	if msg.ErrorResponse.Error.Code != protocol.CodeMethodNotFound {
		t.Errorf("code = %d, want %d", msg.ErrorResponse.Error.Code, protocol.CodeMethodNotFound)
	}
	if msg.ErrorResponse.Error.Message != "method not found" {
		t.Errorf("message = %q, want %q", msg.ErrorResponse.Error.Message, "method not found")
	}
}

func TestDecodeMessage_Notification(t *testing.T) {
	raw := `{"jsonrpc":"2.0","method":"notifications/initialized"}`
	msg, err := protocol.DecodeMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsNotification() {
		t.Fatal("expected notification")
	}
	if msg.Notification.Method != protocol.MethodInitialized {
		t.Errorf("method = %q, want %q", msg.Notification.Method, protocol.MethodInitialized)
	}
}

func TestDecodeMessage_NotificationWithParams(t *testing.T) {
	raw := `{"jsonrpc":"2.0","method":"notifications/progress","params":{"progressToken":"tok-1","progress":0.5}}`
	msg, err := protocol.DecodeMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsNotification() {
		t.Fatal("expected notification")
	}
	if msg.Notification.Params == nil {
		t.Fatal("expected params")
	}
}

func TestDecodeMessage_InvalidJSON(t *testing.T) {
	_, err := protocol.DecodeMessage([]byte(`{invalid}`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}

func TestDecodeMessage_WrongVersion(t *testing.T) {
	_, err := protocol.DecodeMessage([]byte(`{"jsonrpc":"1.0","id":1,"method":"ping"}`))
	if err == nil {
		t.Fatal("expected error for wrong version")
	}
}

func TestDecodeMessage_EmptyObject(t *testing.T) {
	_, err := protocol.DecodeMessage([]byte(`{"jsonrpc":"2.0"}`))
	if err == nil {
		t.Fatal("expected error for empty object")
	}
}

// --- NewRequest / NewResponse / NewNotification ---

func TestNewRequest(t *testing.T) {
	params := protocol.InitializeParams{
		ProtocolVersion: "2025-03-26",
		ClientInfo:      protocol.Implementation{Name: "test", Version: "1.0"},
	}
	req, err := protocol.NewRequest(protocol.NewIntID(1), protocol.MethodInitialize, params)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if req.JSONRPC != "2.0" {
		t.Errorf("jsonrpc = %q, want %q", req.JSONRPC, "2.0")
	}
	if req.Method != protocol.MethodInitialize {
		t.Errorf("method = %q, want %q", req.Method, protocol.MethodInitialize)
	}
	if req.Params == nil {
		t.Fatal("expected params")
	}

	// Verify params roundtrip
	data, _ := json.Marshal(req)
	msg, err := protocol.DecodeMessage(data)
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsRequest() {
		t.Fatal("expected request after roundtrip")
	}
}

func TestNewResponse(t *testing.T) {
	result := protocol.InitializeResult{
		ProtocolVersion: "2025-03-26",
		ServerInfo:      protocol.Implementation{Name: "mcpd", Version: "0.1.0"},
		Capabilities:    protocol.ServerCapabilities{},
	}
	resp, err := protocol.NewResponse(protocol.NewIntID(1), result)
	if err != nil {
		t.Fatalf("NewResponse: %v", err)
	}
	if resp.JSONRPC != "2.0" {
		t.Errorf("jsonrpc = %q, want %q", resp.JSONRPC, "2.0")
	}

	data, _ := json.Marshal(resp)
	msg, err := protocol.DecodeMessage(data)
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsResponse() {
		t.Fatal("expected response after roundtrip")
	}
}

func TestNewNotification(t *testing.T) {
	notif, err := protocol.NewNotification(protocol.MethodInitialized, nil)
	if err != nil {
		t.Fatalf("NewNotification: %v", err)
	}
	if notif.Method != protocol.MethodInitialized {
		t.Errorf("method = %q, want %q", notif.Method, protocol.MethodInitialized)
	}

	data, _ := json.Marshal(notif)
	msg, err := protocol.DecodeMessage(data)
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsNotification() {
		t.Fatal("expected notification after roundtrip")
	}
}

func TestNewErrorResponse(t *testing.T) {
	resp := protocol.NewErrorResponse(protocol.NewIntID(1), protocol.CodeMethodNotFound, "not found", nil)
	if resp.Error.Code != protocol.CodeMethodNotFound {
		t.Errorf("code = %d, want %d", resp.Error.Code, protocol.CodeMethodNotFound)
	}
	if resp.Error.Error() != "jsonrpc error -32601: not found" {
		t.Errorf("Error() = %q", resp.Error.Error())
	}

	data, _ := json.Marshal(resp)
	msg, err := protocol.DecodeMessage(data)
	if err != nil {
		t.Fatalf("DecodeMessage: %v", err)
	}
	if !msg.IsError() {
		t.Fatal("expected error after roundtrip")
	}
}

// --- Error type ---

func TestError_WithData(t *testing.T) {
	e := &protocol.Error{Code: -32600, Message: "bad request", Data: "extra info"}
	got := e.Error()
	want := "jsonrpc error -32600: bad request (extra info)"
	if got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

// --- MCP Message Types Serialization ---

func TestCallToolParams_JSON(t *testing.T) {
	params := protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hello"},
	}
	data, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.CallToolParams
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Name != "echo" {
		t.Errorf("Name = %q, want %q", got.Name, "echo")
	}
	if got.Arguments["message"] != "hello" {
		t.Errorf("Arguments[message] = %v, want %q", got.Arguments["message"], "hello")
	}
}

func TestCallToolResult_JSON(t *testing.T) {
	result := protocol.CallToolResult{
		Content: []protocol.Content{
			{Type: "text", Text: "hello world"},
		},
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.CallToolResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(got.Content) != 1 {
		t.Fatalf("len(Content) = %d, want 1", len(got.Content))
	}
	if got.Content[0].Text != "hello world" {
		t.Errorf("Content[0].Text = %q, want %q", got.Content[0].Text, "hello world")
	}
}

func TestCallToolResult_WithError(t *testing.T) {
	result := protocol.CallToolResult{
		Content: []protocol.Content{
			{Type: "text", Text: "file not found"},
		},
		IsError: true,
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.CallToolResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !got.IsError {
		t.Error("IsError should be true")
	}
}

func TestTool_JSON(t *testing.T) {
	tool := protocol.Tool{
		Name:        "calculator",
		Description: "Performs math",
		InputSchema: protocol.ToolInputSchema{
			Type: "object",
			Properties: map[string]map[string]any{
				"expression": {"type": "string", "description": "Math expression"},
			},
			Required: []string{"expression"},
		},
	}
	data, err := json.Marshal(tool)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.Tool
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Name != "calculator" {
		t.Errorf("Name = %q, want %q", got.Name, "calculator")
	}
	if got.InputSchema.Type != "object" {
		t.Errorf("InputSchema.Type = %q, want %q", got.InputSchema.Type, "object")
	}
	if len(got.InputSchema.Required) != 1 || got.InputSchema.Required[0] != "expression" {
		t.Errorf("InputSchema.Required = %v, want [expression]", got.InputSchema.Required)
	}
}

func TestToolAnnotations_JSON(t *testing.T) {
	readOnly := true
	tool := protocol.Tool{
		Name:        "list_files",
		InputSchema: protocol.ToolInputSchema{Type: "object"},
		Annotations: &protocol.ToolAnnotations{
			Title:        "List Files",
			ReadOnlyHint: &readOnly,
		},
	}
	data, err := json.Marshal(tool)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.Tool
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.Annotations == nil {
		t.Fatal("Annotations should not be nil")
	}
	if got.Annotations.Title != "List Files" {
		t.Errorf("Title = %q, want %q", got.Annotations.Title, "List Files")
	}
	if got.Annotations.ReadOnlyHint == nil || !*got.Annotations.ReadOnlyHint {
		t.Error("ReadOnlyHint should be true")
	}
}

func TestInitializeParams_JSON(t *testing.T) {
	params := protocol.InitializeParams{
		ProtocolVersion: "2025-03-26",
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "test-client", Version: "1.0.0"},
	}
	data, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.InitializeParams
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.ProtocolVersion != "2025-03-26" {
		t.Errorf("ProtocolVersion = %q, want %q", got.ProtocolVersion, "2025-03-26")
	}
	if got.ClientInfo.Name != "test-client" {
		t.Errorf("ClientInfo.Name = %q, want %q", got.ClientInfo.Name, "test-client")
	}
}

func TestInitializeResult_JSON(t *testing.T) {
	result := protocol.InitializeResult{
		ProtocolVersion: "2025-03-26",
		Capabilities: protocol.ServerCapabilities{
			Tools: &protocol.ToolsCapability{ListChanged: true},
		},
		ServerInfo:   protocol.Implementation{Name: "mcpd", Version: "0.1.0"},
		Instructions: "Use tools to interact with the system",
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.InitializeResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if got.ProtocolVersion != "2025-03-26" {
		t.Errorf("ProtocolVersion = %q", got.ProtocolVersion)
	}
	if got.Capabilities.Tools == nil || !got.Capabilities.Tools.ListChanged {
		t.Error("Tools.ListChanged should be true")
	}
	if got.Instructions != "Use tools to interact with the system" {
		t.Errorf("Instructions = %q", got.Instructions)
	}
}

func TestListToolsResult_JSON(t *testing.T) {
	result := protocol.ListToolsResult{
		Tools: []protocol.Tool{
			{
				Name:        "echo",
				Description: "Echoes input",
				InputSchema: protocol.ToolInputSchema{Type: "object"},
			},
		},
		NextCursor: "cursor-abc",
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got protocol.ListToolsResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(got.Tools) != 1 || got.Tools[0].Name != "echo" {
		t.Errorf("Tools: %+v", got.Tools)
	}
	if got.NextCursor != "cursor-abc" {
		t.Errorf("NextCursor = %q", got.NextCursor)
	}
}

// --- Full Request/Response Cycle Serialization ---

func TestFullInitializeHandshake_Serialization(t *testing.T) {
	// Client sends initialize request
	initParams := protocol.InitializeParams{
		ProtocolVersion: "2025-03-26",
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "test-client", Version: "1.0"},
	}
	req, err := protocol.NewRequest(protocol.NewIntID(1), protocol.MethodInitialize, initParams)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}

	reqData, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("Marshal request: %v", err)
	}

	// Decode as wire message
	msg, err := protocol.DecodeMessage(reqData)
	if err != nil {
		t.Fatalf("DecodeMessage request: %v", err)
	}
	if !msg.IsRequest() || msg.Request.Method != "initialize" {
		t.Fatalf("expected initialize request, got %+v", msg)
	}

	// Parse params
	var gotParams protocol.InitializeParams
	if err := json.Unmarshal(*msg.Request.Params, &gotParams); err != nil {
		t.Fatalf("Unmarshal params: %v", err)
	}
	if gotParams.ProtocolVersion != "2025-03-26" {
		t.Errorf("ProtocolVersion = %q", gotParams.ProtocolVersion)
	}

	// Server sends response
	initResult := protocol.InitializeResult{
		ProtocolVersion: protocol.NegotiateVersion(gotParams.ProtocolVersion),
		Capabilities: protocol.ServerCapabilities{
			Tools: &protocol.ToolsCapability{ListChanged: true},
		},
		ServerInfo: protocol.Implementation{Name: "mcpd", Version: "0.1.0"},
	}
	resp, err := protocol.NewResponse(msg.Request.ID, initResult)
	if err != nil {
		t.Fatalf("NewResponse: %v", err)
	}

	respData, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("Marshal response: %v", err)
	}

	respMsg, err := protocol.DecodeMessage(respData)
	if err != nil {
		t.Fatalf("DecodeMessage response: %v", err)
	}
	if !respMsg.IsResponse() {
		t.Fatal("expected response")
	}

	var gotResult protocol.InitializeResult
	if err := json.Unmarshal(*respMsg.Response.Result, &gotResult); err != nil {
		t.Fatalf("Unmarshal result: %v", err)
	}
	if gotResult.ProtocolVersion != "2025-03-26" {
		t.Errorf("negotiated version = %q", gotResult.ProtocolVersion)
	}
}

func TestFullToolsFlow_Serialization(t *testing.T) {
	// tools/list request
	listReq, _ := protocol.NewRequest(protocol.NewIntID(2), protocol.MethodToolsList, protocol.ListToolsParams{})
	listData, _ := json.Marshal(listReq)
	listMsg, err := protocol.DecodeMessage(listData)
	if err != nil {
		t.Fatalf("DecodeMessage tools/list: %v", err)
	}
	if listMsg.Request.Method != "tools/list" {
		t.Fatalf("method = %q", listMsg.Request.Method)
	}

	// tools/list response
	listResult := protocol.ListToolsResult{
		Tools: []protocol.Tool{
			{
				Name:        "echo",
				Description: "Echo tool",
				InputSchema: protocol.ToolInputSchema{
					Type: "object",
					Properties: map[string]map[string]any{
						"message": {"type": "string"},
					},
					Required: []string{"message"},
				},
			},
		},
	}
	listResp, _ := protocol.NewResponse(protocol.NewIntID(2), listResult)
	listRespData, _ := json.Marshal(listResp)
	listRespMsg, _ := protocol.DecodeMessage(listRespData)
	if !listRespMsg.IsResponse() {
		t.Fatal("expected tools/list response")
	}

	// tools/call request
	callParams := protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hello"},
	}
	callReq, _ := protocol.NewRequest(protocol.NewIntID(3), protocol.MethodToolsCall, callParams)
	callData, _ := json.Marshal(callReq)
	callMsg, _ := protocol.DecodeMessage(callData)
	if callMsg.Request.Method != "tools/call" {
		t.Fatalf("method = %q", callMsg.Request.Method)
	}

	// tools/call response
	callResult := protocol.CallToolResult{
		Content: []protocol.Content{{Type: "text", Text: "hello"}},
	}
	callResp, _ := protocol.NewResponse(protocol.NewIntID(3), callResult)
	callRespData, _ := json.Marshal(callResp)
	callRespMsg, _ := protocol.DecodeMessage(callRespData)
	if !callRespMsg.IsResponse() {
		t.Fatal("expected tools/call response")
	}
}
