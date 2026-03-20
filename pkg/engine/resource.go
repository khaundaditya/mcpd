package engine

import (
	"context"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// Resource is the interface that all MCP resources must implement.
// Resources are registered with the ResourceRegistry and read via resources/read.
type Resource interface {
	// Definition returns the MCP resource definition (URI, name, description, MIME type).
	Definition() protocol.Resource

	// Read returns the contents of this resource.
	// The context carries deadlines, cancellation, and request-scoped values.
	Read(ctx context.Context) (*protocol.ReadResourceResult, error)
}

// ResourceFunc adapts a plain function into a Resource.
// This is the simplest way to register a static resource.
type ResourceFunc struct {
	Def     protocol.Resource
	Handler func(ctx context.Context) (*protocol.ReadResourceResult, error)
}

// Definition returns the resource definition.
func (f *ResourceFunc) Definition() protocol.Resource { return f.Def }

// Read returns the resource contents.
func (f *ResourceFunc) Read(ctx context.Context) (*protocol.ReadResourceResult, error) {
	return f.Handler(ctx)
}

// TextResource is a convenience helper to create a ReadResourceResult containing
// a single text content.
func TextResource(uri, mimeType, text string) *protocol.ReadResourceResult {
	return &protocol.ReadResourceResult{
		Contents: []protocol.ResourceContents{
			{URI: uri, MIMEType: mimeType, Text: text},
		},
	}
}

// BlobResource is a convenience helper to create a ReadResourceResult containing
// a single base64-encoded blob.
func BlobResource(uri, mimeType, blob string) *protocol.ReadResourceResult {
	return &protocol.ReadResourceResult{
		Contents: []protocol.ResourceContents{
			{URI: uri, MIMEType: mimeType, Blob: blob},
		},
	}
}
