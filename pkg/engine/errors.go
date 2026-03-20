package engine

import (
	"fmt"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// Error codes for tool execution. These map to JSON-RPC error codes
// where applicable, and to MCP-specific codes otherwise.
const (
	// ErrToolNotFound indicates the requested tool does not exist.
	ErrToolNotFound = "tool_not_found"

	// ErrInvalidParams indicates the tool arguments failed validation.
	ErrInvalidParams = "invalid_params"

	// ErrExecutionFailed indicates the tool execution failed unexpectedly.
	ErrExecutionFailed = "execution_failed"

	// ErrTimeout indicates the tool execution exceeded its timeout.
	ErrTimeout = "timeout"

	// ErrCancelled indicates the tool execution was cancelled by the client.
	ErrCancelled = "cancelled"

	// ErrPermissionDenied indicates the caller lacks permission to invoke the tool.
	ErrPermissionDenied = "permission_denied"

	// ErrRateLimited indicates the caller has exceeded their rate limit.
	ErrRateLimited = "rate_limited"

	// ErrContentTooLarge indicates the tool result exceeds size limits.
	ErrContentTooLarge = "content_too_large"

	// ErrSandboxViolation indicates the tool violated its sandbox policy.
	ErrSandboxViolation = "sandbox_violation"
)

// ToolError is a structured error from tool execution.
// It carries a machine-readable code and a human-readable message.
type ToolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *ToolError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// ToProtocolError converts a ToolError to a JSON-RPC protocol Error.
func (e *ToolError) ToProtocolError() *protocol.Error {
	code := mapToolErrorToRPCCode(e.Code)
	return &protocol.Error{
		Code:    code,
		Message: e.Message,
		Data:    map[string]string{"toolErrorCode": e.Code},
	}
}

// mapToolErrorToRPCCode maps engine error codes to JSON-RPC error codes.
func mapToolErrorToRPCCode(code string) int {
	switch code {
	case ErrToolNotFound:
		return protocol.CodeMethodNotFound
	case ErrInvalidParams:
		return protocol.CodeInvalidParams
	case ErrTimeout:
		return protocol.CodeRequestCancelled
	case ErrCancelled:
		return protocol.CodeRequestCancelled
	case ErrContentTooLarge:
		return protocol.CodeContentTooLarge
	case ErrExecutionFailed, ErrPermissionDenied, ErrRateLimited, ErrSandboxViolation:
		return protocol.CodeInternalError
	default:
		return protocol.CodeInternalError
	}
}

// IsToolError returns true if err is a *ToolError.
func IsToolError(err error) bool {
	_, ok := err.(*ToolError)
	return ok
}

// AsToolError extracts a *ToolError from err, or returns nil.
func AsToolError(err error) *ToolError {
	if te, ok := err.(*ToolError); ok {
		return te
	}
	return nil
}
