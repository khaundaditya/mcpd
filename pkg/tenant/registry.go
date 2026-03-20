package tenant

import (
	"slices"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ──────────────────────────────────────────────────────────────────────────────
// Isolation mode
// ──────────────────────────────────────────────────────────────────────────────

// IsolationMode controls how tool visibility is scoped per tenant.
type IsolationMode string

const (
	// IsolationShared means all tenants see all tools. Default, backward-compatible.
	IsolationShared IsolationMode = "shared"

	// IsolationIsolated means tenants only see tools explicitly assigned to them.
	IsolationIsolated IsolationMode = "isolated"

	// IsolationOverlay means tenants see global tools plus their own overlay.
	IsolationOverlay IsolationMode = "overlay"
)

// ──────────────────────────────────────────────────────────────────────────────
// Tool interface (copied shape to avoid import cycle with engine)
// ──────────────────────────────────────────────────────────────────────────────

// ToolDef is the minimal interface needed from an engine.Tool for registry purposes.
type ToolDef interface {
	Definition() protocol.Tool
}

// ──────────────────────────────────────────────────────────────────────────────
// TenantRegistry — tenant-aware tool visibility
// ──────────────────────────────────────────────────────────────────────────────

// ToolEntry tracks a tool's tenant assignments.
type ToolEntry struct {
	Name    string
	Tool    ToolDef
	Tenants []string // empty = global (visible to all in shared/overlay mode)
}

// TenantRegistry wraps tool visibility with tenant isolation.
// It works as a filter layer over the global tool set.
type TenantRegistry struct {
	mu            sync.RWMutex
	mode          IsolationMode
	tools         map[string]*ToolEntry      // name → entry
	tenantTools   map[string]map[string]bool // tenant → set of tool names
	tenantAllowed map[string]map[string]bool // tenant → allowed tool names (for isolated mode)
}

// NewTenantRegistry creates a tenant registry with the given isolation mode.
func NewTenantRegistry(mode IsolationMode) *TenantRegistry {
	if mode == "" {
		mode = IsolationShared
	}
	return &TenantRegistry{
		mode:          mode,
		tools:         make(map[string]*ToolEntry),
		tenantTools:   make(map[string]map[string]bool),
		tenantAllowed: make(map[string]map[string]bool),
	}
}

// RegisterGlobal registers a tool visible to all tenants (shared/overlay).
func (tr *TenantRegistry) RegisterGlobal(name string, tool ToolDef) {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	tr.tools[name] = &ToolEntry{Name: name, Tool: tool}
}

// RegisterForTenant registers a tool visible only to the specified tenant.
func (tr *TenantRegistry) RegisterForTenant(name string, tool ToolDef, tenantID string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	tr.tools[name] = &ToolEntry{Name: name, Tool: tool, Tenants: []string{tenantID}}

	if tr.tenantTools[tenantID] == nil {
		tr.tenantTools[tenantID] = make(map[string]bool)
	}
	tr.tenantTools[tenantID][name] = true
}

// AllowTool grants a tenant access to an existing tool (for isolated mode).
func (tr *TenantRegistry) AllowTool(tenantID, toolName string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	if tr.tenantAllowed[tenantID] == nil {
		tr.tenantAllowed[tenantID] = make(map[string]bool)
	}
	tr.tenantAllowed[tenantID][toolName] = true
}

// DenyTool revokes a tenant's access to a tool.
func (tr *TenantRegistry) DenyTool(tenantID, toolName string) {
	tr.mu.Lock()
	defer tr.mu.Unlock()

	if m := tr.tenantAllowed[tenantID]; m != nil {
		delete(m, toolName)
	}
}

// Get returns the tool definition if the tenant is allowed to see it.
// Returns nil if not found or not visible to the tenant.
func (tr *TenantRegistry) Get(tenantID, name string) ToolDef {
	tr.mu.RLock()
	defer tr.mu.RUnlock()

	entry := tr.tools[name]
	if entry == nil {
		return nil
	}

	if tr.isVisible(tenantID, entry) {
		return entry.Tool
	}
	return nil
}

// List returns tool definitions visible to the tenant, sorted by name.
func (tr *TenantRegistry) List(tenantID string) []protocol.Tool {
	tr.mu.RLock()
	defer tr.mu.RUnlock()

	var names []string
	for name, entry := range tr.tools {
		if tr.isVisible(tenantID, entry) {
			names = append(names, name)
		}
	}
	slices.Sort(names)

	tools := make([]protocol.Tool, len(names))
	for i, name := range names {
		tools[i] = tr.tools[name].Tool.Definition()
	}
	return tools
}

// Mode returns the isolation mode.
func (tr *TenantRegistry) Mode() IsolationMode { return tr.mode }

// isVisible determines if a tool entry is visible to a tenant.
// Must be called under at least RLock.
func (tr *TenantRegistry) isVisible(tenantID string, entry *ToolEntry) bool {
	switch tr.mode {
	case IsolationShared:
		return true

	case IsolationIsolated:
		// Tenant-specific tool: only visible to its tenants.
		if len(entry.Tenants) > 0 {
			for _, t := range entry.Tenants {
				if t == tenantID {
					return true
				}
			}
			return false
		}
		// Global tool: only visible if explicitly allowed.
		if m := tr.tenantAllowed[tenantID]; m != nil {
			return m[entry.Name]
		}
		return false

	case IsolationOverlay:
		// Global tools are always visible.
		if len(entry.Tenants) == 0 {
			return true
		}
		// Tenant-specific tools only visible to their tenants.
		for _, t := range entry.Tenants {
			if t == tenantID {
				return true
			}
		}
		return false

	default:
		return true // fallback to shared
	}
}
