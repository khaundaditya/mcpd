package protocol

import (
	"context"
	"encoding/json"
	"fmt"
)

// JSONRPC is the JSON-RPC version string. Always "2.0".
const JSONRPC = "2.0"

// RequestID represents a JSON-RPC request identifier.
// Per the spec, it can be a string or integer.
type RequestID struct {
	value any // string or int64
}

// NewStringID creates a RequestID from a string.
func NewStringID(s string) RequestID { return RequestID{value: s} }

// NewIntID creates a RequestID from an integer.
func NewIntID(n int64) RequestID { return RequestID{value: n} }

// String returns the string representation of the ID.
func (id RequestID) String() string {
	switch v := id.value.(type) {
	case string:
		return v
	case int64:
		return fmt.Sprintf("%d", v)
	case float64:
		return fmt.Sprintf("%d", int64(v))
	default:
		return ""
	}
}

// Value returns the underlying value (string or int64).
func (id RequestID) Value() any { return id.value }

// IsZero reports whether the ID is unset.
func (id RequestID) IsZero() bool { return id.value == nil }

// MarshalJSON implements json.Marshaler.
func (id RequestID) MarshalJSON() ([]byte, error) {
	if id.value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(id.value)
}

// UnmarshalJSON implements json.Unmarshaler.
func (id *RequestID) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch v := raw.(type) {
	case string:
		id.value = v
	case float64:
		id.value = int64(v)
	case nil:
		id.value = nil
	default:
		return fmt.Errorf("invalid request ID type: %T", raw)
	}
	return nil
}

// ProgressToken is an opaque token for progress notifications.
// Per the spec, it can be a string or integer.
type ProgressToken = RequestID

// Request is a JSON-RPC 2.0 request that expects a response.
type Request struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      RequestID        `json:"id"`
	Method  string           `json:"method"`
	Params  *json.RawMessage `json:"params,omitempty"`
}

// NewRequest creates a new JSON-RPC request.
func NewRequest(id RequestID, method string, params any) (*Request, error) {
	r := &Request{
		JSONRPC: JSONRPC,
		ID:      id,
		Method:  method,
	}
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshal params: %w", err)
		}
		raw := json.RawMessage(data)
		r.Params = &raw
	}
	return r, nil
}

// Response is a successful JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      RequestID        `json:"id"`
	Result  *json.RawMessage `json:"result"`
}

// NewResponse creates a new JSON-RPC response.
func NewResponse(id RequestID, result any) (*Response, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("marshal result: %w", err)
	}
	raw := json.RawMessage(data)
	return &Response{
		JSONRPC: JSONRPC,
		ID:      id,
		Result:  &raw,
	}, nil
}

// Error represents a JSON-RPC 2.0 error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Error implements the error interface.
func (e *Error) Error() string {
	if e.Data != nil {
		return fmt.Sprintf("jsonrpc error %d: %s (%v)", e.Code, e.Message, e.Data)
	}
	return fmt.Sprintf("jsonrpc error %d: %s", e.Code, e.Message)
}

// ErrorResponse is a JSON-RPC 2.0 error response.
type ErrorResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      RequestID `json:"id"`
	Error   Error     `json:"error"`
}

// NewErrorResponse creates a new JSON-RPC error response.
func NewErrorResponse(id RequestID, code int, message string, data any) *ErrorResponse {
	return &ErrorResponse{
		JSONRPC: JSONRPC,
		ID:      id,
		Error: Error{
			Code:    code,
			Message: message,
			Data:    data,
		},
	}
}

// Notification is a JSON-RPC 2.0 notification (no response expected).
type Notification struct {
	JSONRPC string           `json:"jsonrpc"`
	Method  string           `json:"method"`
	Params  *json.RawMessage `json:"params,omitempty"`
}

// NewNotification creates a new JSON-RPC notification.
func NewNotification(method string, params any) (*Notification, error) {
	n := &Notification{
		JSONRPC: JSONRPC,
		Method:  method,
	}
	if params != nil {
		data, err := json.Marshal(params)
		if err != nil {
			return nil, fmt.Errorf("marshal params: %w", err)
		}
		raw := json.RawMessage(data)
		n.Params = &raw
	}
	return n, nil
}

// Standard JSON-RPC 2.0 error codes.
const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternalError  = -32603
)

// MCP-specific error codes (reserved range: -32000 to -32099).
const (
	// CodeRequestCancelled indicates a request was cancelled.
	CodeRequestCancelled = -32800
	// CodeContentTooLarge indicates the content exceeds size limits.
	CodeContentTooLarge = -32801
)

// Message is a union type that can represent any JSON-RPC message.
// Use DecodeMessage to parse raw JSON into the appropriate type.
type Message struct {
	// Exactly one of these will be non-nil after decoding.
	Request       *Request
	Response      *Response
	ErrorResponse *ErrorResponse
	Notification  *Notification

	// Ctx carries per-message context values (e.g. auth identity) from the
	// transport layer through to handlers. This is not serialized.
	Ctx context.Context `json:"-"`
}

// rawMessage is used for initial JSON-RPC message detection.
type rawMessage struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  *string          `json:"method,omitempty"`
	Result  *json.RawMessage `json:"result,omitempty"`
	Error   *json.RawMessage `json:"error,omitempty"`
	Params  *json.RawMessage `json:"params,omitempty"`
}

// DecodeMessage parses a raw JSON byte slice into a Message.
// It determines the message type by inspecting the fields present.
func DecodeMessage(data []byte) (Message, error) {
	var raw rawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Message{}, fmt.Errorf("invalid JSON-RPC message: %w", err)
	}

	if raw.JSONRPC != JSONRPC {
		return Message{}, fmt.Errorf("unsupported JSON-RPC version: %q", raw.JSONRPC)
	}

	// Response or ErrorResponse: has "id" but no "method"
	if raw.ID != nil && raw.Method == nil {
		var id RequestID
		if err := json.Unmarshal(*raw.ID, &id); err != nil {
			return Message{}, fmt.Errorf("invalid request ID: %w", err)
		}

		if raw.Error != nil {
			var rpcErr Error
			if err := json.Unmarshal(*raw.Error, &rpcErr); err != nil {
				return Message{}, fmt.Errorf("invalid error object: %w", err)
			}
			return Message{ErrorResponse: &ErrorResponse{
				JSONRPC: JSONRPC,
				ID:      id,
				Error:   rpcErr,
			}}, nil
		}

		return Message{Response: &Response{
			JSONRPC: JSONRPC,
			ID:      id,
			Result:  raw.Result,
		}}, nil
	}

	// Request: has both "id" and "method"
	if raw.ID != nil && raw.Method != nil {
		var id RequestID
		if err := json.Unmarshal(*raw.ID, &id); err != nil {
			return Message{}, fmt.Errorf("invalid request ID: %w", err)
		}
		return Message{Request: &Request{
			JSONRPC: JSONRPC,
			ID:      id,
			Method:  *raw.Method,
			Params:  raw.Params,
		}}, nil
	}

	// Notification: has "method" but no "id"
	if raw.Method != nil && raw.ID == nil {
		return Message{Notification: &Notification{
			JSONRPC: JSONRPC,
			Method:  *raw.Method,
			Params:  raw.Params,
		}}, nil
	}

	return Message{}, fmt.Errorf("cannot determine JSON-RPC message type")
}

// IsRequest reports whether the message is a request.
func (m Message) IsRequest() bool { return m.Request != nil }

// IsResponse reports whether the message is a successful response.
func (m Message) IsResponse() bool { return m.Response != nil }

// IsError reports whether the message is an error response.
func (m Message) IsError() bool { return m.ErrorResponse != nil }

// IsNotification reports whether the message is a notification.
func (m Message) IsNotification() bool { return m.Notification != nil }
