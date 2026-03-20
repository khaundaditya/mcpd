package engine

import (
	"fmt"
	"slices"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// PromptRegistry stores registered prompts and provides thread-safe access.
type PromptRegistry struct {
	mu      sync.RWMutex
	prompts map[string]Prompt // keyed by prompt name
}

// NewPromptRegistry creates an empty prompt registry.
func NewPromptRegistry() *PromptRegistry {
	return &PromptRegistry{
		prompts: make(map[string]Prompt),
	}
}

// Register adds a prompt to the registry. Returns an error if a prompt
// with the same name is already registered.
func (r *PromptRegistry) Register(prompt Prompt) error {
	def := prompt.Definition()
	if def.Name == "" {
		return fmt.Errorf("prompt name must not be empty")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.prompts[def.Name]; exists {
		return fmt.Errorf("prompt %q already registered", def.Name)
	}
	r.prompts[def.Name] = prompt
	return nil
}

// MustRegister is like Register but panics on error.
func (r *PromptRegistry) MustRegister(prompt Prompt) {
	if err := r.Register(prompt); err != nil {
		panic(err)
	}
}

// Unregister removes a prompt from the registry. Returns false if not found.
func (r *PromptRegistry) Unregister(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.prompts[name]; !exists {
		return false
	}
	delete(r.prompts, name)
	return true
}

// Get returns the prompt with the given name, or nil if not found.
func (r *PromptRegistry) Get(name string) Prompt {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.prompts[name]
}

// List returns MCP prompt definitions for all registered prompts, sorted by name.
// If cursor is non-empty, returns prompts starting after that name.
// pageSize 0 means return all.
func (r *PromptRegistry) List(cursor string, pageSize int) ([]protocol.Prompt, string) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.prompts))
	for name := range r.prompts {
		names = append(names, name)
	}
	slices.Sort(names)

	startIdx := 0
	if cursor != "" {
		for i, name := range names {
			if name > cursor {
				startIdx = i
				break
			}
			if i == len(names)-1 {
				startIdx = len(names)
			}
		}
	}

	remaining := names[startIdx:]
	if pageSize > 0 && len(remaining) > pageSize {
		remaining = remaining[:pageSize]
	}

	prompts := make([]protocol.Prompt, len(remaining))
	for i, name := range remaining {
		prompts[i] = r.prompts[name].Definition()
	}

	var nextCursor string
	if pageSize > 0 && startIdx+pageSize < len(names) {
		nextCursor = remaining[len(remaining)-1]
	}

	return prompts, nextCursor
}

// Count returns the number of registered prompts.
func (r *PromptRegistry) Count() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.prompts)
}

// Names returns the names of all registered prompts (sorted).
func (r *PromptRegistry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	names := make([]string, 0, len(r.prompts))
	for name := range r.prompts {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
