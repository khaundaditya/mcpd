package protocol_test

import (
	"encoding/json"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ─── Backwards Compatibility Tests ──────────────────────────────────────────
// These tests verify that the server correctly handles clients using both
// the current (N) and previous (N-1) protocol versions.

func TestNegotiate_CurrentVersion(t *testing.T) {
	got := protocol.NegotiateVersion(protocol.LatestVersion)
	if got != protocol.LatestVersion {
		t.Errorf("NegotiateVersion(%q) = %q, want %q", protocol.LatestVersion, got, protocol.LatestVersion)
	}
}

func TestNegotiate_PreviousVersion(t *testing.T) {
	got := protocol.NegotiateVersion(protocol.PreviousVersion)
	if got != protocol.PreviousVersion {
		t.Errorf("NegotiateVersion(%q) = %q, want %q", protocol.PreviousVersion, got, protocol.PreviousVersion)
	}
}

func TestNegotiate_UnknownVersion_FallsBackToLatest(t *testing.T) {
	got := protocol.NegotiateVersion("1999-01-01")
	if got != protocol.LatestVersion {
		t.Errorf("NegotiateVersion(%q) = %q, want %q", "1999-01-01", got, protocol.LatestVersion)
	}
}

func TestNegotiate_FutureVersion_FallsBackToLatest(t *testing.T) {
	got := protocol.NegotiateVersion("2099-12-31")
	if got != protocol.LatestVersion {
		t.Errorf("NegotiateVersion(%q) = %q, want %q", "2099-12-31", got, protocol.LatestVersion)
	}
}

func TestNegotiate_EmptyVersion_FallsBackToLatest(t *testing.T) {
	got := protocol.NegotiateVersion("")
	if got != protocol.LatestVersion {
		t.Errorf("NegotiateVersion(%q) = %q, want %q", "", got, protocol.LatestVersion)
	}
}

func TestSupportedVersions_ContainsNAndNMinus1(t *testing.T) {
	if len(protocol.SupportedVersions) < 2 {
		t.Fatalf("SupportedVersions should have at least 2 entries (N and N-1), got %d", len(protocol.SupportedVersions))
	}
	if protocol.SupportedVersions[0] != protocol.LatestVersion {
		t.Errorf("SupportedVersions[0] = %q, want %q", protocol.SupportedVersions[0], protocol.LatestVersion)
	}
	if protocol.SupportedVersions[1] != protocol.PreviousVersion {
		t.Errorf("SupportedVersions[1] = %q, want %q", protocol.SupportedVersions[1], protocol.PreviousVersion)
	}
}

func TestFeatures_CurrentVersion(t *testing.T) {
	f := protocol.FeaturesForVersion(protocol.LatestVersion)
	if !f.Tools {
		t.Error("current version should support tools")
	}
	if !f.Resources {
		t.Error("current version should support resources")
	}
	if !f.Prompts {
		t.Error("current version should support prompts")
	}
	if !f.Logging {
		t.Error("current version should support logging")
	}
	if !f.Completions {
		t.Error("current version should support completions")
	}
}

func TestFeatures_PreviousVersion(t *testing.T) {
	f := protocol.FeaturesForVersion(protocol.PreviousVersion)
	if !f.Tools {
		t.Error("previous version should support tools")
	}
	if !f.Resources {
		t.Error("previous version should support resources")
	}
	if !f.Prompts {
		t.Error("previous version should support prompts")
	}
	if !f.Logging {
		t.Error("previous version should support logging")
	}
	if f.Completions {
		t.Error("previous version should NOT support completions")
	}
}

func TestFeatures_UnknownVersion_DefaultsToLatest(t *testing.T) {
	f := protocol.FeaturesForVersion("unknown")
	latest := protocol.FeaturesForVersion(protocol.LatestVersion)
	if f != latest {
		t.Errorf("unknown version features = %+v, want %+v", f, latest)
	}
}

func TestVersionFeatures_ConsistentWithSupported(t *testing.T) {
	for _, v := range protocol.SupportedVersions {
		if _, ok := protocol.VersionFeatures[v]; !ok {
			t.Errorf("SupportedVersions contains %q but VersionFeatures does not", v)
		}
	}
}

// ─── Initialize Handshake Compatibility ─────────────────────────────────────
// Verify that the initialize request/response structures are wire-compatible
// across both supported protocol versions.

func TestInitialize_CurrentVersion_WireFormat(t *testing.T) {
	params := protocol.InitializeParams{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "test-client", Version: "1.0"},
	}

	// Marshal and verify it produces valid JSON
	data, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal InitializeParams: %v", err)
	}

	// Unmarshal back and verify round-trip
	var decoded protocol.InitializeParams
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal InitializeParams: %v", err)
	}
	if decoded.ProtocolVersion != protocol.LatestVersion {
		t.Errorf("round-trip protocolVersion = %q, want %q", decoded.ProtocolVersion, protocol.LatestVersion)
	}
}

func TestInitialize_PreviousVersion_WireFormat(t *testing.T) {
	params := protocol.InitializeParams{
		ProtocolVersion: protocol.PreviousVersion,
		Capabilities:    protocol.ClientCapabilities{},
		ClientInfo:      protocol.Implementation{Name: "legacy-client", Version: "0.9"},
	}

	data, err := json.Marshal(params)
	if err != nil {
		t.Fatalf("marshal InitializeParams: %v", err)
	}

	var decoded protocol.InitializeParams
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal InitializeParams: %v", err)
	}
	if decoded.ProtocolVersion != protocol.PreviousVersion {
		t.Errorf("round-trip protocolVersion = %q, want %q", decoded.ProtocolVersion, protocol.PreviousVersion)
	}
}

func TestInitializeResult_WireFormat(t *testing.T) {
	result := protocol.InitializeResult{
		ProtocolVersion: protocol.LatestVersion,
		Capabilities: protocol.ServerCapabilities{
			Tools:     &protocol.ToolsCapability{ListChanged: true},
			Resources: &protocol.ResourcesCapability{Subscribe: true},
			Prompts:   &protocol.PromptsCapability{ListChanged: true},
		},
		ServerInfo: protocol.Implementation{Name: "mcpd", Version: "1.0.0"},
	}

	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal InitializeResult: %v", err)
	}

	var decoded protocol.InitializeResult
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal InitializeResult: %v", err)
	}

	if decoded.ProtocolVersion != protocol.LatestVersion {
		t.Errorf("protocolVersion = %q, want %q", decoded.ProtocolVersion, protocol.LatestVersion)
	}
	if decoded.ServerInfo.Name != "mcpd" {
		t.Errorf("serverInfo.name = %q, want %q", decoded.ServerInfo.Name, "mcpd")
	}
	if decoded.Capabilities.Tools == nil || !decoded.Capabilities.Tools.ListChanged {
		t.Error("expected tools.listChanged = true")
	}
}

// ─── Unknown Fields Forward Compatibility ───────────────────────────────────
// Per JSON-RPC convention, unknown fields must be silently ignored.

func TestDecodeMessage_UnknownFields_Ignored(t *testing.T) {
	// A request with extra unknown fields should decode successfully
	raw := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{},"futureField":"foo","anotherNew":42}`
	msg, err := protocol.DecodeMessage([]byte(raw))
	if err != nil {
		t.Fatalf("DecodeMessage with unknown fields: %v", err)
	}
	if !msg.IsRequest() {
		t.Error("expected request message")
	}
	if msg.Request.Method != "tools/call" {
		t.Errorf("method = %q, want tools/call", msg.Request.Method)
	}
}

func TestInitializeParams_UnknownFields_Ignored(t *testing.T) {
	raw := `{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"test","version":"1.0"},"experimental":{"newThing":true},"futureCapability":"yes"}`
	var params protocol.InitializeParams
	if err := json.Unmarshal([]byte(raw), &params); err != nil {
		t.Fatalf("unmarshal with unknown fields: %v", err)
	}
	if params.ProtocolVersion != "2025-03-26" {
		t.Errorf("protocolVersion = %q, want 2025-03-26", params.ProtocolVersion)
	}
}

func TestInitializeResult_UnknownFields_Ignored(t *testing.T) {
	raw := `{"protocolVersion":"2025-03-26","capabilities":{"newCap":true},"serverInfo":{"name":"test","version":"1.0"},"futureField":42}`
	var result protocol.InitializeResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatalf("unmarshal with unknown fields: %v", err)
	}
	if result.ProtocolVersion != "2025-03-26" {
		t.Errorf("protocolVersion = %q, want 2025-03-26", result.ProtocolVersion)
	}
}

// ─── Tool Wire Format Compatibility ─────────────────────────────────────────

func TestToolDefinition_WireFormat(t *testing.T) {
	tool := protocol.Tool{
		Name:        "echo",
		Description: "Echoes the message",
		InputSchema: protocol.ToolInputSchema{
			Type: "object",
			Properties: map[string]map[string]any{
				"message": {"type": "string", "description": "Message to echo"},
			},
			Required: []string{"message"},
		},
	}

	data, err := json.Marshal(tool)
	if err != nil {
		t.Fatalf("marshal Tool: %v", err)
	}

	var decoded protocol.Tool
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal Tool: %v", err)
	}
	if decoded.Name != "echo" {
		t.Errorf("name = %q, want echo", decoded.Name)
	}
	if len(decoded.InputSchema.Required) != 1 || decoded.InputSchema.Required[0] != "message" {
		t.Errorf("required = %v, want [message]", decoded.InputSchema.Required)
	}
}

func TestCallToolResult_WireFormat(t *testing.T) {
	result := protocol.CallToolResult{
		Content: []protocol.Content{
			{Type: "text", Text: "hello world"},
		},
	}

	data, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal CallToolResult: %v", err)
	}

	var decoded protocol.CallToolResult
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal CallToolResult: %v", err)
	}
	if len(decoded.Content) != 1 || decoded.Content[0].Text != "hello world" {
		t.Error("round-trip content mismatch")
	}
}

// ─── Error Code Stability ───────────────────────────────────────────────────
// Error codes are part of the wire format and must be stable.

func TestErrorCodes_Stable(t *testing.T) {
	codes := map[string]int{
		"ParseError":       protocol.CodeParseError,
		"InvalidRequest":   protocol.CodeInvalidRequest,
		"MethodNotFound":   protocol.CodeMethodNotFound,
		"InvalidParams":    protocol.CodeInvalidParams,
		"InternalError":    protocol.CodeInternalError,
		"RequestCancelled": protocol.CodeRequestCancelled,
		"ContentTooLarge":  protocol.CodeContentTooLarge,
	}

	expected := map[string]int{
		"ParseError":       -32700,
		"InvalidRequest":   -32600,
		"MethodNotFound":   -32601,
		"InvalidParams":    -32602,
		"InternalError":    -32603,
		"RequestCancelled": -32800,
		"ContentTooLarge":  -32801,
	}

	for name, code := range codes {
		if code != expected[name] {
			t.Errorf("error code %s = %d, want %d", name, code, expected[name])
		}
	}
}

// ─── Method Constant Stability ──────────────────────────────────────────────

func TestMethodConstants_Stable(t *testing.T) {
	methods := map[string]string{
		"initialize":                protocol.MethodInitialize,
		"ping":                      protocol.MethodPing,
		"tools/list":                protocol.MethodToolsList,
		"tools/call":                protocol.MethodToolsCall,
		"resources/list":            protocol.MethodResourcesList,
		"resources/read":            protocol.MethodResourcesRead,
		"prompts/list":              protocol.MethodPromptsList,
		"prompts/get":               protocol.MethodPromptsGet,
		"notifications/initialized": protocol.MethodInitialized,
	}

	for expected, actual := range methods {
		if actual != expected {
			t.Errorf("method constant for %q = %q", expected, actual)
		}
	}
}
