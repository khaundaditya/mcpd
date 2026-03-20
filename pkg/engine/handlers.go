package engine

import (
	"context"
	"encoding/json"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// AuthorizeFunc is a function that checks whether the current context permits
// the given action on the specified resource. Returns nil if allowed, or an
// error if denied. This is used to integrate with the authz package without
// creating a direct dependency.
type AuthorizeFunc func(ctx context.Context, action string, resource string) error

// Handlers returns MCP method handlers that can be registered on a Server.
// This wires the engine to the JSON-RPC dispatch layer.
type Handlers struct {
	executor         *Executor
	authorize        AuthorizeFunc
	resourceRegistry *ResourceRegistry
	promptRegistry   *PromptRegistry
}

// HandlersOption configures the Handlers.
type HandlersOption func(*Handlers)

// WithAuthorizer sets an authorization function for tool-call checks.
func WithAuthorizer(fn AuthorizeFunc) HandlersOption {
	return func(h *Handlers) { h.authorize = fn }
}

// WithResourceRegistry sets the resource registry for resource handlers.
func WithResourceRegistry(r *ResourceRegistry) HandlersOption {
	return func(h *Handlers) { h.resourceRegistry = r }
}

// WithPromptRegistry sets the prompt registry for prompt handlers.
func WithPromptRegistry(r *PromptRegistry) HandlersOption {
	return func(h *Handlers) { h.promptRegistry = r }
}

// NewHandlers creates engine handlers backed by the given executor.
func NewHandlers(executor *Executor, opts ...HandlersOption) *Handlers {
	h := &Handlers{executor: executor}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// HandleToolsList is the handler for "tools/list".
func (h *Handlers) HandleToolsList(_ context.Context, raw json.RawMessage) (any, error) {
	var params protocol.ListToolsParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidParams,
				Message: "invalid tools/list params",
			}
		}
	}

	tools, nextCursor := h.executor.ListTools(params.Cursor, 0)
	return protocol.ListToolsResult{
		Tools:      tools,
		NextCursor: nextCursor,
	}, nil
}

// HandleToolsCall is the handler for "tools/call".
func (h *Handlers) HandleToolsCall(ctx context.Context, raw json.RawMessage) (any, error) {
	var params protocol.CallToolParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "invalid tools/call params",
		}
	}

	if params.Name == "" {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "tool name is required",
		}
	}

	// Authorization check: verify the caller has permission to invoke this tool
	if h.authorize != nil {
		if err := h.authorize(ctx, "tools/call", params.Name); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidRequest,
				Message: "access denied: not authorized to call tool " + params.Name,
			}
		}
	}

	args := params.Arguments
	if args == nil {
		args = make(map[string]any)
	}

	result, err := h.executor.Execute(ctx, params.Name, args)
	if err != nil {
		// Convert ToolError to a tool-level error result (not a protocol error)
		// Per MCP spec, tool errors should be returned as isError=true in the result,
		// not as JSON-RPC errors (which indicate protocol-level failures).
		if te := AsToolError(err); te != nil {
			return ErrorResult(te.Message), nil
		}
		// Unknown error — return as protocol error
		return nil, &protocol.Error{
			Code:    protocol.CodeInternalError,
			Message: err.Error(),
		}
	}

	return result, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Resource handlers
// ═══════════════════════════════════════════════════════════════════════════════

// HandleResourcesList is the handler for "resources/list".
func (h *Handlers) HandleResourcesList(_ context.Context, raw json.RawMessage) (any, error) {
	if h.resourceRegistry == nil {
		return protocol.ListResourcesResult{Resources: []protocol.Resource{}}, nil
	}

	var params protocol.ListResourcesParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidParams,
				Message: "invalid resources/list params",
			}
		}
	}

	resources, nextCursor := h.resourceRegistry.List(params.Cursor, 0)
	return protocol.ListResourcesResult{
		Resources:  resources,
		NextCursor: nextCursor,
	}, nil
}

// HandleResourcesRead is the handler for "resources/read".
func (h *Handlers) HandleResourcesRead(ctx context.Context, raw json.RawMessage) (any, error) {
	var params protocol.ReadResourceParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "invalid resources/read params",
		}
	}

	if params.URI == "" {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "resource URI is required",
		}
	}

	// Authorization check
	if h.authorize != nil {
		if err := h.authorize(ctx, "resources/read", params.URI); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidRequest,
				Message: "access denied: not authorized to read resource " + params.URI,
			}
		}
	}

	if h.resourceRegistry == nil {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "resource not found: " + params.URI,
		}
	}

	// Try direct resource lookup first.
	if res := h.resourceRegistry.Get(params.URI); res != nil {
		result, err := res.Read(ctx)
		if err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInternalError,
				Message: err.Error(),
			}
		}
		return result, nil
	}

	// Try matching against resource templates.
	if tmpl, vars := h.resourceRegistry.Resolve(params.URI); tmpl != nil {
		result, err := tmpl.Read(ctx, params.URI, vars)
		if err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInternalError,
				Message: err.Error(),
			}
		}
		return result, nil
	}

	return nil, &protocol.Error{
		Code:    protocol.CodeInvalidParams,
		Message: "resource not found: " + params.URI,
	}
}

// HandleResourcesTemplatesList is the handler for "resources/templates/list".
func (h *Handlers) HandleResourcesTemplatesList(_ context.Context, raw json.RawMessage) (any, error) {
	if h.resourceRegistry == nil {
		return protocol.ListResourceTemplatesResult{ResourceTemplates: []protocol.ResourceTemplate{}}, nil
	}

	var params protocol.ListResourceTemplatesParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidParams,
				Message: "invalid resources/templates/list params",
			}
		}
	}

	templates, nextCursor := h.resourceRegistry.ListTemplates(params.Cursor, 0)
	return protocol.ListResourceTemplatesResult{
		ResourceTemplates: templates,
		NextCursor:        nextCursor,
	}, nil
}

// ═══════════════════════════════════════════════════════════════════════════════
// Prompt handlers
// ═══════════════════════════════════════════════════════════════════════════════

// HandlePromptsList is the handler for "prompts/list".
func (h *Handlers) HandlePromptsList(_ context.Context, raw json.RawMessage) (any, error) {
	if h.promptRegistry == nil {
		return protocol.ListPromptsResult{Prompts: []protocol.Prompt{}}, nil
	}

	var params protocol.ListPromptsParams
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidParams,
				Message: "invalid prompts/list params",
			}
		}
	}

	prompts, nextCursor := h.promptRegistry.List(params.Cursor, 0)
	return protocol.ListPromptsResult{
		Prompts:    prompts,
		NextCursor: nextCursor,
	}, nil
}

// HandlePromptsGet is the handler for "prompts/get".
func (h *Handlers) HandlePromptsGet(ctx context.Context, raw json.RawMessage) (any, error) {
	var params protocol.GetPromptParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "invalid prompts/get params",
		}
	}

	if params.Name == "" {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "prompt name is required",
		}
	}

	// Authorization check
	if h.authorize != nil {
		if err := h.authorize(ctx, "prompts/get", params.Name); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidRequest,
				Message: "access denied: not authorized to get prompt " + params.Name,
			}
		}
	}

	if h.promptRegistry == nil {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "prompt not found: " + params.Name,
		}
	}

	prompt := h.promptRegistry.Get(params.Name)
	if prompt == nil {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: "prompt not found: " + params.Name,
		}
	}

	args := params.Arguments
	if args == nil {
		args = make(map[string]string)
	}

	result, err := prompt.Get(ctx, args)
	if err != nil {
		return nil, &protocol.Error{
			Code:    protocol.CodeInvalidParams,
			Message: err.Error(),
		}
	}

	return result, nil
}
