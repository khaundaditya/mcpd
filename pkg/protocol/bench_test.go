package protocol

import (
	"encoding/json"
	"testing"
)

// ─── JSON-RPC Marshaling Benchmarks ─────────────────────────────────────────

var benchRequestJSON = []byte(`{"jsonrpc":"2.0","id":42,"method":"tools/call","params":{"name":"echo","arguments":{"message":"hello world"}}}`)

var benchResponseJSON = []byte(`{"jsonrpc":"2.0","id":42,"result":{"content":[{"type":"text","text":"echo: hello world"}]}}`)

var benchErrorJSON = []byte(`{"jsonrpc":"2.0","id":42,"error":{"code":-32601,"message":"method not found"}}`)

var benchNotificationJSON = []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)

func BenchmarkDecodeMessage_Request(b *testing.B) {
	b.SetBytes(int64(len(benchRequestJSON)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		msg, err := DecodeMessage(benchRequestJSON)
		if err != nil {
			b.Fatal(err)
		}
		if !msg.IsRequest() {
			b.Fatal("expected request")
		}
	}
}

func BenchmarkDecodeMessage_Response(b *testing.B) {
	b.SetBytes(int64(len(benchResponseJSON)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		msg, err := DecodeMessage(benchResponseJSON)
		if err != nil {
			b.Fatal(err)
		}
		if !msg.IsResponse() {
			b.Fatal("expected response")
		}
	}
}

func BenchmarkDecodeMessage_Error(b *testing.B) {
	b.SetBytes(int64(len(benchErrorJSON)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		msg, err := DecodeMessage(benchErrorJSON)
		if err != nil {
			b.Fatal(err)
		}
		if !msg.IsError() {
			b.Fatal("expected error")
		}
	}
}

func BenchmarkDecodeMessage_Notification(b *testing.B) {
	b.SetBytes(int64(len(benchNotificationJSON)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		msg, err := DecodeMessage(benchNotificationJSON)
		if err != nil {
			b.Fatal(err)
		}
		if !msg.IsNotification() {
			b.Fatal("expected notification")
		}
	}
}

func BenchmarkNewRequest(b *testing.B) {
	id := NewIntID(42)
	params := map[string]any{"name": "echo", "arguments": map[string]any{"message": "hello"}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, err := NewRequest(id, "tools/call", params)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkNewResponse(b *testing.B) {
	id := NewIntID(42)
	result := CallToolResult{
		Content: []Content{{Type: "text", Text: "echo: hello"}},
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, err := NewResponse(id, result)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkNewNotification(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, err := NewNotification("notifications/initialized", nil)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRequestID_Marshal(b *testing.B) {
	id := NewIntID(42)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, err := json.Marshal(id)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkRequestID_Unmarshal(b *testing.B) {
	data := []byte(`42`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var id RequestID
		if err := json.Unmarshal(data, &id); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkDecodeMessage_LargeParams tests parsing with a realistically large
// tool call containing many parameters.
func BenchmarkDecodeMessage_LargeParams(b *testing.B) {
	large := map[string]any{
		"name": "complex_tool",
		"arguments": map[string]any{
			"query":    "SELECT * FROM users WHERE active = true ORDER BY created_at DESC LIMIT 100",
			"database": "production",
			"timeout":  30,
			"options": map[string]any{
				"cache":    true,
				"explain":  false,
				"readonly": true,
				"format":   "json",
			},
			"filters": []any{"status:active", "role:admin", "region:us-east-1"},
		},
	}
	raw, _ := json.Marshal(large)
	msg := []byte(`{"jsonrpc":"2.0","id":99,"method":"tools/call","params":` + string(raw) + `}`)
	b.SetBytes(int64(len(msg)))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, err := DecodeMessage(msg)
		if err != nil {
			b.Fatal(err)
		}
	}
}

// ─── Parallel Benchmarks ────────────────────────────────────────────────────

func BenchmarkDecodeMessage_Parallel(b *testing.B) {
	b.SetBytes(int64(len(benchRequestJSON)))
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, err := DecodeMessage(benchRequestJSON)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}
