package engine

import (
	"fmt"
	"slices"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ResourceRegistry stores registered resources and resource templates,
// providing thread-safe access.
type ResourceRegistry struct {
	mu        sync.RWMutex
	resources map[string]Resource          // keyed by URI
	templates map[string]*ResourceTemplate // keyed by URI template
}

// NewResourceRegistry creates an empty resource registry.
func NewResourceRegistry() *ResourceRegistry {
	return &ResourceRegistry{
		resources: make(map[string]Resource),
		templates: make(map[string]*ResourceTemplate),
	}
}

// Register adds a resource to the registry. Returns an error if a resource
// with the same URI is already registered.
func (r *ResourceRegistry) Register(res Resource) error {
	def := res.Definition()
	if def.URI == "" {
		return fmt.Errorf("resource URI must not be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.resources[def.URI]; exists {
		return fmt.Errorf("resource %q already registered", def.URI)
	}
	r.resources[def.URI] = res
	return nil
}

// MustRegister is like Register but panics on error.
func (r *ResourceRegistry) MustRegister(res Resource) {
	if err := r.Register(res); err != nil {
		panic(err)
	}
}

// Unregister removes a resource from the registry. Returns false if not found.
func (r *ResourceRegistry) Unregister(uri string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.resources[uri]; !exists {
		return false
	}
	delete(r.resources, uri)
	return true
}

// Get returns the resource with the given URI, or nil if not found.
func (r *ResourceRegistry) Get(uri string) Resource {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.resources[uri]
}

// List returns MCP resource definitions for all registered resources, sorted by URI.
// If cursor is non-empty, returns resources starting after that URI.
// pageSize 0 means return all.
func (r *ResourceRegistry) List(cursor string, pageSize int) ([]protocol.Resource, string) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	uris := make([]string, 0, len(r.resources))
	for uri := range r.resources {
		uris = append(uris, uri)
	}
	slices.Sort(uris)

	startIdx := 0
	if cursor != "" {
		for i, uri := range uris {
			if uri > cursor {
				startIdx = i
				break
			}
			if i == len(uris)-1 {
				startIdx = len(uris)
			}
		}
	}

	remaining := uris[startIdx:]
	if pageSize > 0 && len(remaining) > pageSize {
		remaining = remaining[:pageSize]
	}

	resources := make([]protocol.Resource, len(remaining))
	for i, uri := range remaining {
		resources[i] = r.resources[uri].Definition()
	}

	var nextCursor string
	if pageSize > 0 && startIdx+pageSize < len(uris) {
		nextCursor = remaining[len(remaining)-1]
	}

	return resources, nextCursor
}

// Count returns the number of registered resources.
func (r *ResourceRegistry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.resources)
}

// ─── Resource Template Registration ─────────────────────────────────────────

// RegisterTemplate adds a resource template to the registry. Templates are
// URI patterns (RFC 6570 Level 1) that describe dynamic resources.
func (r *ResourceRegistry) RegisterTemplate(tmpl *ResourceTemplate) error {
	if tmpl.Template.URITemplate == "" {
		return fmt.Errorf("resource template URI must not be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.templates[tmpl.Template.URITemplate]; exists {
		return fmt.Errorf("resource template %q already registered", tmpl.Template.URITemplate)
	}
	r.templates[tmpl.Template.URITemplate] = tmpl
	return nil
}

// MustRegisterTemplate is like RegisterTemplate but panics on error.
func (r *ResourceRegistry) MustRegisterTemplate(tmpl *ResourceTemplate) {
	if err := r.RegisterTemplate(tmpl); err != nil {
		panic(err)
	}
}

// UnregisterTemplate removes a resource template. Returns false if not found.
func (r *ResourceRegistry) UnregisterTemplate(uriTemplate string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.templates[uriTemplate]; !exists {
		return false
	}
	delete(r.templates, uriTemplate)
	return true
}

// GetTemplate returns the resource template with the given URI template, or nil.
func (r *ResourceRegistry) GetTemplate(uriTemplate string) *ResourceTemplate {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.templates[uriTemplate]
}

// ListTemplates returns all resource template definitions, sorted by URI template.
// Supports cursor-based pagination.
func (r *ResourceRegistry) ListTemplates(cursor string, pageSize int) ([]protocol.ResourceTemplate, string) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	uris := make([]string, 0, len(r.templates))
	for uri := range r.templates {
		uris = append(uris, uri)
	}
	slices.Sort(uris)

	startIdx := 0
	if cursor != "" {
		for i, uri := range uris {
			if uri > cursor {
				startIdx = i
				break
			}
			if i == len(uris)-1 {
				startIdx = len(uris)
			}
		}
	}

	remaining := uris[startIdx:]
	if pageSize > 0 && len(remaining) > pageSize {
		remaining = remaining[:pageSize]
	}

	templates := make([]protocol.ResourceTemplate, len(remaining))
	for i, uri := range remaining {
		templates[i] = r.templates[uri].Template
	}

	var nextCursor string
	if pageSize > 0 && startIdx+pageSize < len(uris) {
		nextCursor = remaining[len(remaining)-1]
	}

	return templates, nextCursor
}

// TemplateCount returns the number of registered resource templates.
func (r *ResourceRegistry) TemplateCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.templates)
}

// Resolve attempts to match a URI against all registered templates.
// Returns the matching template and extracted variables, or nil if no match.
func (r *ResourceRegistry) Resolve(uri string) (*ResourceTemplate, map[string]string) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, tmpl := range r.templates {
		if vars, ok := tmpl.Match(uri); ok {
			return tmpl, vars
		}
	}
	return nil, nil
}
