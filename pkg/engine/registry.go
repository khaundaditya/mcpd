package engine

import (
	"fmt"
	"slices"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// Registry stores registered tools and provides thread-safe access.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool // keyed by tool name
}

// NewRegistry creates an empty tool registry.
func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]Tool),
	}
}

// Register adds a tool to the registry. Returns an error if a tool with the
// same name is already registered.
func (r *Registry) Register(tool Tool) error {
	def := tool.Definition()
	if def.Name == "" {
		return fmt.Errorf("tool name must not be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.tools[def.Name]; exists {
		return fmt.Errorf("tool %q already registered", def.Name)
	}
	r.tools[def.Name] = tool
	return nil
}

// MustRegister is like Register but panics on error.
func (r *Registry) MustRegister(tool Tool) {
	if err := r.Register(tool); err != nil {
		panic(err)
	}
}

// Unregister removes a tool from the registry. Returns false if it wasn't found.
func (r *Registry) Unregister(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.tools[name]; !exists {
		return false
	}
	delete(r.tools, name)
	return true
}

// Get returns the tool with the given name, or nil if not found.
func (r *Registry) Get(name string) Tool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.tools[name]
}

// List returns MCP tool definitions for all registered tools, sorted by name.
// If cursor is non-empty, returns tools starting after that name.
// pageSize 0 means return all.
func (r *Registry) List(cursor string, pageSize int) ([]protocol.Tool, string) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Collect and sort names for stable ordering
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	slices.Sort(names)

	// Apply cursor (skip until we pass the cursor value)
	startIdx := 0
	if cursor != "" {
		for i, name := range names {
			if name > cursor {
				startIdx = i
				break
			}
			// If we reach end without finding it, start from 0
			if i == len(names)-1 {
				startIdx = len(names) // empty result
			}
		}
	}

	// Slice the page
	remaining := names[startIdx:]
	if pageSize > 0 && len(remaining) > pageSize {
		remaining = remaining[:pageSize]
	}

	// Build results
	tools := make([]protocol.Tool, len(remaining))
	for i, name := range remaining {
		tools[i] = r.tools[name].Definition()
	}

	// Compute next cursor
	var nextCursor string
	if pageSize > 0 && startIdx+pageSize < len(names) {
		nextCursor = remaining[len(remaining)-1]
	}

	return tools, nextCursor
}

// Count returns the number of registered tools.
func (r *Registry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.tools)
}

// Names returns the names of all registered tools (sorted).
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
