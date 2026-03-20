package authz

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// RBACOption configures the RBAC engine.
type RBACOption func(*RBACEngine)

// WithSuperRole designates a role that has access to everything.
func WithSuperRole(role string) RBACOption {
	return func(e *RBACEngine) { e.superRoles = append(e.superRoles, role) }
}

// RolePermission maps a role to allowed actions on specific resources.
type RolePermission struct {
	// Role is the role name (e.g. "admin", "reader", "analyst").
	Role string

	// Actions are the allowed actions (e.g. "tools/call", "tools/list").
	// Use "*" to allow all actions.
	Actions []Action

	// Resources are the allowed resource names (tool names, resource URIs).
	// Use "*" to allow all resources. Use "prefix:*" for prefix matching.
	Resources []string
}

// RBACEngine implements Role-Based Access Control.
//
// Roles are extracted from the Identity's claims. The engine checks whether
// any of the identity's roles grant access to the requested action+resource.
//
// Deny-by-default: if no role grants access, the request is denied.
type RBACEngine struct {
	mu          sync.RWMutex
	permissions []RolePermission
	roleKey     string   // claim key for roles, default "roles"
	superRoles  []string // roles that bypass all checks
}

// NewRBACEngine creates an RBAC engine with the given permissions.
func NewRBACEngine(permissions []RolePermission, opts ...RBACOption) *RBACEngine {
	e := &RBACEngine{
		permissions: permissions,
		roleKey:     "roles",
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// Name returns "rbac".
func (e *RBACEngine) Name() string { return "rbac" }

// Evaluate checks if the identity's roles grant access to the action+resource.
func (e *RBACEngine) Evaluate(_ context.Context, req *Request) (*Result, error) {
	if req.Identity == nil {
		return &Result{
			Decision:      Deny,
			Reason:        "no identity",
			MatchedPolicy: "rbac:no-identity",
		}, nil
	}

	roles := extractRoles(req.Identity, e.roleKey)
	if len(roles) == 0 {
		return &Result{
			Decision:      Deny,
			Reason:        "identity has no roles",
			MatchedPolicy: "rbac:no-roles",
		}, nil
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	// Check super roles first
	for _, sr := range e.superRoles {
		if slices.Contains(roles, sr) {
			return &Result{
				Decision:      Allow,
				Reason:        fmt.Sprintf("super role %q", sr),
				MatchedPolicy: fmt.Sprintf("rbac:super:%s", sr),
			}, nil
		}
	}

	// Check each permission rule
	for _, perm := range e.permissions {
		if !slices.Contains(roles, perm.Role) {
			continue
		}
		if !matchAction(perm.Actions, req.Action) {
			continue
		}
		if !matchResource(perm.Resources, req.Resource) {
			continue
		}
		return &Result{
			Decision:      Allow,
			Reason:        fmt.Sprintf("role %q grants %s on %q", perm.Role, req.Action, req.Resource),
			MatchedPolicy: fmt.Sprintf("rbac:%s", perm.Role),
		}, nil
	}

	return &Result{
		Decision:      Deny,
		Reason:        fmt.Sprintf("no role grants %s on %q", req.Action, req.Resource),
		MatchedPolicy: "rbac:default-deny",
	}, nil
}

// SetPermissions replaces the current permission set (for hot-reload).
func (e *RBACEngine) SetPermissions(perms []RolePermission) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.permissions = perms
}

// extractRoles gets the role list from the identity's claims.
func extractRoles(identity *auth.Identity, key string) []string {
	if identity == nil {
		return nil
	}
	return identity.ClaimStrings(key)
}

// matchAction checks if the requested action is in the allowed actions list.
func matchAction(allowed []Action, requested Action) bool {
	for _, a := range allowed {
		if a == "*" || a == requested {
			return true
		}
	}
	return false
}

// matchResource checks if the requested resource matches the allowed patterns.
func matchResource(allowed []string, requested string) bool {
	if requested == "" {
		// actions like tools/list don't have a specific resource
		return true
	}
	for _, pattern := range allowed {
		if pattern == "*" {
			return true
		}
		// Prefix matching: "db:*" matches "db:query", "db:execute"
		if strings.HasSuffix(pattern, ":*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if strings.HasPrefix(requested, prefix) {
				return true
			}
		}
		// Glob suffix: "read-*" matches "read-file", "read-url"
		if strings.HasSuffix(pattern, "*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if strings.HasPrefix(requested, prefix) {
				return true
			}
		}
		if pattern == requested {
			return true
		}
	}
	return false
}
