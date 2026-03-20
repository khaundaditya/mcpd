package engine

import (
	"context"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// Tool is the interface that all MCP tools must implement.
// Tools are registered with the Registry and invoked via tools/call.
type Tool interface {
	// Definition returns the MCP tool definition (name, description, schema).
	Definition() protocol.Tool

	// Execute runs the tool with the given validated arguments.
	// The context carries deadlines, cancellation, and request-scoped values.
	Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error)
}

// ToolFunc adapts a plain function into a Tool.
// This is the simplest way to register a tool.
type ToolFunc struct {
	Def     protocol.Tool
	Handler func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error)
}

// Definition returns the tool definition.
func (f *ToolFunc) Definition() protocol.Tool { return f.Def }

// Execute runs the handler function.
func (f *ToolFunc) Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	return f.Handler(ctx, args)
}

// TextResult is a convenience helper to create a CallToolResult containing a single text content.
func TextResult(text string) *protocol.CallToolResult {
	return &protocol.CallToolResult{
		Content: []protocol.Content{
			{Type: "text", Text: text},
		},
	}
}

// ErrorResult is a convenience helper to create a CallToolResult indicating an error.
func ErrorResult(text string) *protocol.CallToolResult {
	return &protocol.CallToolResult{
		Content: []protocol.Content{
			{Type: "text", Text: text},
		},
		IsError: true,
	}
}

// ImageResult creates a CallToolResult with image content.
func ImageResult(data, mimeType string) *protocol.CallToolResult {
	return &protocol.CallToolResult{
		Content: []protocol.Content{
			{Type: "image", Data: data, MIMEType: mimeType},
		},
	}
}

// MultiContentResult creates a CallToolResult with multiple content items.
func MultiContentResult(contents ...protocol.Content) *protocol.CallToolResult {
	return &protocol.CallToolResult{Content: contents}
}
