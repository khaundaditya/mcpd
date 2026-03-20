package protocol

import (
	"encoding/json"
	"testing"
)

// FuzzDecodeMessage tests the JSON-RPC message decoder with arbitrary input.
// Run: go test -fuzz=FuzzDecodeMessage -fuzztime=30s ./pkg/protocol/
func FuzzDecodeMessage(f *testing.F) {
	// Seed corpus: valid messages of each type
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"echo"}}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"not found"}}`))
	f.Add([]byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":"abc","method":"initialize"}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}`))

	// Edge cases
	f.Add([]byte(`{}`))
	f.Add([]byte(`[]`))
	f.Add([]byte(`null`))
	f.Add([]byte(``))
	f.Add([]byte(`{"jsonrpc":"1.0"}`))
	f.Add([]byte(`{"jsonrpc":"2.0"}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":true,"method":"test"}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"method":"test","params":null}`))
	f.Add([]byte(`{"jsonrpc":"2.0","id":-999999999,"method":"test"}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		// DecodeMessage must never panic, regardless of input.
		msg, err := DecodeMessage(data)
		if err != nil {
			return // errors are fine — panics are not
		}

		// If parsing succeeded, exactly one message type should be set.
		count := 0
		if msg.IsRequest() {
			count++
		}
		if msg.IsResponse() {
			count++
		}
		if msg.IsError() {
			count++
		}
		if msg.IsNotification() {
			count++
		}
		if count != 1 {
			t.Errorf("decoded message has %d types set, want exactly 1", count)
		}
	})
}

// FuzzRequestID tests RequestID (un)marshaling with arbitrary JSON input.
func FuzzRequestID(f *testing.F) {
	f.Add([]byte(`42`))
	f.Add([]byte(`"abc"`))
	f.Add([]byte(`null`))
	f.Add([]byte(`0`))
	f.Add([]byte(`-1`))
	f.Add([]byte(`999999999`))
	f.Add([]byte(`""`))
	f.Add([]byte(`1.5`))
	f.Add([]byte(`true`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var id RequestID
		err := json.Unmarshal(data, &id)
		if err != nil {
			return
		}

		// If unmarshal succeeded, re-marshal should not panic.
		out, err := json.Marshal(id)
		if err != nil {
			t.Errorf("Marshal after Unmarshal failed: %v", err)
		}

		// Round-trip: unmarshal the re-marshaled value.
		var id2 RequestID
		if err := json.Unmarshal(out, &id2); err != nil {
			t.Errorf("round-trip Unmarshal failed: %v", err)
		}
	})
}
