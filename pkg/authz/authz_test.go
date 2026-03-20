package authz

import (
	"context"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Decision & types tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestDecision_String(t *testing.T) {
	tests := []struct {
		d    Decision
		want string
	}{
		{Allow, "allow"},
		{Deny, "deny"},
		{Abstain, "abstain"},
		{Decision(99), "unknown"},
	}
	for _, tt := range tests {
		if got := tt.d.String(); got != tt.want {
			t.Errorf("Decision(%d).String() = %q, want %q", tt.d, got, tt.want)
		}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// ChainEngine tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestChainEngine_DenyByDefault(t *testing.T) {
	chain := NewChainEngine() // no engines
	result, err := chain.Evaluate(context.Background(), &Request{Action: ActionToolCall})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Decision != Deny {
		t.Errorf("empty chain: got %v, want Deny", result.Decision)
	}
}

func TestChainEngine_FirstNonAbstainWins(t *testing.T) {
	// First engine abstains, second allows
	abstainer := &ABACEngine{rules: nil} // no rules → abstain
	allower := AllowAll{}

	chain := NewChainEngine(abstainer, allower)
	result, err := chain.Evaluate(context.Background(), &Request{Action: ActionToolCall})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Decision != Allow {
		t.Errorf("chain: got %v, want Allow", result.Decision)
	}
}

func TestChainEngine_DenyBeatsSubsequentAllow(t *testing.T) {
	denier := DenyAll{}
	allower := AllowAll{}

	chain := NewChainEngine(denier, allower)
	result, err := chain.Evaluate(context.Background(), &Request{Action: ActionToolCall})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Decision != Deny {
		t.Errorf("chain: got %v, want Deny (deny-all first)", result.Decision)
	}
}

func TestChainEngine_Name(t *testing.T) {
	c := NewChainEngine()
	if c.Name() != "chain" {
		t.Errorf("Name() = %q, want chain", c.Name())
	}
}

func TestAllowAll(t *testing.T) {
	a := AllowAll{}
	if a.Name() != "allow-all" {
		t.Errorf("Name() = %q", a.Name())
	}
	r, _ := a.Evaluate(context.Background(), &Request{})
	if r.Decision != Allow {
		t.Errorf("Decision = %v, want Allow", r.Decision)
	}
}

func TestDenyAll(t *testing.T) {
	d := DenyAll{}
	if d.Name() != "deny-all" {
		t.Errorf("Name() = %q", d.Name())
	}
	r, _ := d.Evaluate(context.Background(), &Request{})
	if r.Decision != Deny {
		t.Errorf("Decision = %v, want Deny", r.Decision)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// RBAC engine tests
// ═══════════════════════════════════════════════════════════════════════════════

func identity(sub string, roles []string) *auth.Identity {
	return &auth.Identity{
		Subject:    sub,
		AuthMethod: "test",
		Claims:     map[string]any{"roles": roles},
	}
}

func TestRBAC_BasicAllow(t *testing.T) {
	perms := []RolePermission{
		{Role: "admin", Actions: []Action{"*"}, Resources: []string{"*"}},
		{Role: "reader", Actions: []Action{ActionToolList}, Resources: []string{"*"}},
	}
	eng := NewRBACEngine(perms)

	req := &Request{
		Identity: identity("alice", []string{"admin"}),
		Action:   ActionToolCall,
		Resource: "echo",
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("admin tools/call: got %v, want Allow", r.Decision)
	}
}

func TestRBAC_BasicDeny(t *testing.T) {
	perms := []RolePermission{
		{Role: "reader", Actions: []Action{ActionToolList}, Resources: []string{"*"}},
	}
	eng := NewRBACEngine(perms)

	// reader trying to call a tool — should be denied
	req := &Request{
		Identity: identity("bob", []string{"reader"}),
		Action:   ActionToolCall,
		Resource: "echo",
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("reader tools/call: got %v, want Deny", r.Decision)
	}
}

func TestRBAC_NoIdentity(t *testing.T) {
	eng := NewRBACEngine(nil)
	r, _ := eng.Evaluate(context.Background(), &Request{})
	if r.Decision != Deny {
		t.Errorf("no identity: got %v, want Deny", r.Decision)
	}
}

func TestRBAC_NoRoles(t *testing.T) {
	eng := NewRBACEngine(nil)
	req := &Request{Identity: &auth.Identity{Subject: "empty", Claims: map[string]any{}}}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("no roles: got %v, want Deny", r.Decision)
	}
}

func TestRBAC_SuperRole(t *testing.T) {
	perms := []RolePermission{
		{Role: "reader", Actions: []Action{ActionToolList}, Resources: []string{"*"}},
	}
	eng := NewRBACEngine(perms, WithSuperRole("superadmin"))

	req := &Request{
		Identity: identity("root", []string{"superadmin"}),
		Action:   ActionToolCall,
		Resource: "dangerous-tool",
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("super role: got %v, want Allow", r.Decision)
	}
}

func TestRBAC_ResourcePatterns(t *testing.T) {
	perms := []RolePermission{
		{Role: "analyst", Actions: []Action{ActionToolCall}, Resources: []string{"db:*"}},
	}
	eng := NewRBACEngine(perms)

	tests := []struct {
		resource string
		want     Decision
	}{
		{"db:query", Allow},
		{"db:execute", Allow},
		{"file:read", Deny},
	}
	for _, tt := range tests {
		req := &Request{
			Identity: identity("ana", []string{"analyst"}),
			Action:   ActionToolCall,
			Resource: tt.resource,
		}
		r, _ := eng.Evaluate(context.Background(), req)
		if r.Decision != tt.want {
			t.Errorf("resource %q: got %v, want %v", tt.resource, r.Decision, tt.want)
		}
	}
}

func TestRBAC_MultipleRoles(t *testing.T) {
	perms := []RolePermission{
		{Role: "reader", Actions: []Action{ActionToolList}, Resources: []string{"*"}},
		{Role: "writer", Actions: []Action{ActionToolCall}, Resources: []string{"echo"}},
	}
	eng := NewRBACEngine(perms)

	req := &Request{
		Identity: identity("bob", []string{"reader", "writer"}),
		Action:   ActionToolCall,
		Resource: "echo",
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("multi role: got %v, want Allow", r.Decision)
	}
}

func TestRBAC_EmptyResourceForList(t *testing.T) {
	perms := []RolePermission{
		{Role: "reader", Actions: []Action{ActionToolList}, Resources: []string{"*"}},
	}
	eng := NewRBACEngine(perms)

	req := &Request{
		Identity: identity("bob", []string{"reader"}),
		Action:   ActionToolList,
		Resource: "", // list has no specific resource
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("list with empty resource: got %v, want Allow", r.Decision)
	}
}

func TestRBAC_SetPermissions(t *testing.T) {
	eng := NewRBACEngine(nil) // empty
	req := &Request{
		Identity: identity("alice", []string{"admin"}),
		Action:   ActionToolCall,
		Resource: "echo",
	}

	// Initially denied
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("before set: got %v, want Deny", r.Decision)
	}

	// Hot-reload permissions
	eng.SetPermissions([]RolePermission{
		{Role: "admin", Actions: []Action{"*"}, Resources: []string{"*"}},
	})

	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("after set: got %v, want Allow", r.Decision)
	}
}

func TestRBAC_Name(t *testing.T) {
	e := NewRBACEngine(nil)
	if e.Name() != "rbac" {
		t.Errorf("Name() = %q, want rbac", e.Name())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// ABAC engine tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestABAC_BasicAllow(t *testing.T) {
	rules := []Rule{
		{
			Name:   "allow-admin-everything",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondRole, Value: "admin"},
			},
		},
	}
	eng := NewABACEngine(rules)

	req := &Request{Identity: identity("alice", []string{"admin"}), Action: ActionToolCall, Resource: "echo"}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("admin: got %v, want Allow", r.Decision)
	}
}

func TestABAC_BasicDeny(t *testing.T) {
	rules := []Rule{
		{
			Name:   "deny-external",
			Effect: Deny,
			Conditions: []Condition{
				{Type: CondClaim, Key: "group", Operator: OpEquals, Value: "external"},
			},
		},
	}
	eng := NewABACEngine(rules)

	req := &Request{
		Identity: &auth.Identity{
			Subject: "ext-usr",
			Claims:  map[string]any{"group": "external", "roles": []string{"reader"}},
		},
		Action:   ActionToolCall,
		Resource: "echo",
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("external: got %v, want Deny", r.Decision)
	}
}

func TestABAC_Abstain(t *testing.T) {
	rules := []Rule{
		{
			Name:   "allow-admin",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondRole, Value: "admin"},
			},
		},
	}
	eng := NewABACEngine(rules)

	// Non-admin → no rule matches → Abstain
	req := &Request{Identity: identity("bob", []string{"reader"}), Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("non-admin: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_PriorityOrder(t *testing.T) {
	rules := []Rule{
		{
			Name:     "deny-dangerous",
			Effect:   Deny,
			Priority: 0,
			Conditions: []Condition{
				{Type: CondResource, Value: "dangerous"},
			},
		},
		{
			Name:     "allow-admin",
			Effect:   Allow,
			Priority: 1,
			Conditions: []Condition{
				{Type: CondRole, Value: "admin"},
			},
		},
	}
	eng := NewABACEngine(rules)

	// Admin calling dangerous → deny wins because of priority
	req := &Request{
		Identity: identity("alice", []string{"admin"}),
		Action:   ActionToolCall,
		Resource: "dangerous",
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("priority: got %v, want Deny (deny has higher priority)", r.Decision)
	}
}

func TestABAC_MultipleConditions_AND(t *testing.T) {
	rules := []Rule{
		{
			Name:   "allow-admin-toolcall",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondRole, Value: "admin"},
				{Type: CondAction, Operator: OpEquals, Value: "tools/call"},
			},
		},
	}
	eng := NewABACEngine(rules)

	// Both conditions met
	req := &Request{Identity: identity("alice", []string{"admin"}), Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("both conditions: got %v, want Allow", r.Decision)
	}

	// Only role condition met (wrong action)
	req = &Request{Identity: identity("alice", []string{"admin"}), Action: ActionToolList}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("partial conditions: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_IPCondition(t *testing.T) {
	rules := []Rule{
		{
			Name:   "allow-internal",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondIP, Operator: OpEquals, Value: "10.0.0.0/8"},
			},
		},
	}
	eng := NewABACEngine(rules)

	tests := []struct {
		ip   string
		want Decision
	}{
		{"10.1.2.3", Allow},
		{"10.0.0.1:8080", Allow},
		{"192.168.1.1", Abstain},
	}
	for _, tt := range tests {
		req := &Request{ClientIP: tt.ip, Action: ActionToolCall}
		r, _ := eng.Evaluate(context.Background(), req)
		if r.Decision != tt.want {
			t.Errorf("IP %q: got %v, want %v", tt.ip, r.Decision, tt.want)
		}
	}
}

func TestABAC_TimeCondition(t *testing.T) {
	rules := []Rule{
		{
			Name:   "business-hours",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondTime, Operator: OpEquals, Value: "09:00-17:00"},
			},
		},
	}
	eng := NewABACEngine(rules)

	// Within window
	noon := time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)
	req := &Request{Action: ActionToolCall, Time: noon}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("noon: got %v, want Allow", r.Decision)
	}

	// Outside window
	midnight := time.Date(2026, 3, 18, 2, 0, 0, 0, time.UTC)
	req = &Request{Action: ActionToolCall, Time: midnight}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("midnight: got %v, want Abstain (no match)", r.Decision)
	}
}

func TestABAC_TenantCondition(t *testing.T) {
	rules := []Rule{
		{
			Name:   "acme-only",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondTenant, Operator: OpEquals, Value: "acme"},
			},
		},
	}
	eng := NewABACEngine(rules)

	acme := &auth.Identity{Subject: "u1", Claims: map[string]any{"tenant": "acme", "roles": []string{"user"}}}
	other := &auth.Identity{Subject: "u2", Claims: map[string]any{"tenant": "other", "roles": []string{"user"}}}

	req := &Request{Identity: acme, Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("acme: got %v, want Allow", r.Decision)
	}

	req = &Request{Identity: other, Action: ActionToolCall}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("other: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_AuthMethodCondition(t *testing.T) {
	rules := []Rule{
		{
			Name:   "require-jwt",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondAuthMethod, Operator: OpEquals, Value: "jwt"},
			},
		},
	}
	eng := NewABACEngine(rules)

	jwtID := &auth.Identity{Subject: "u1", AuthMethod: "jwt", Claims: map[string]any{"roles": []string{"user"}}}
	apiID := &auth.Identity{Subject: "u2", AuthMethod: "apikey", Claims: map[string]any{"roles": []string{"user"}}}

	req := &Request{Identity: jwtID, Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("jwt: got %v, want Allow", r.Decision)
	}

	req = &Request{Identity: apiID, Action: ActionToolCall}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("apikey: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_AttributeCondition(t *testing.T) {
	rules := []Rule{
		{
			Name:   "require-flag",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondAttribute, Key: "env", Operator: OpEquals, Value: "production"},
			},
		},
	}
	eng := NewABACEngine(rules)

	req := &Request{
		Action:     ActionToolCall,
		Attributes: map[string]any{"env": "production"},
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("production: got %v, want Allow", r.Decision)
	}

	req = &Request{
		Action:     ActionToolCall,
		Attributes: map[string]any{"env": "staging"},
	}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("staging: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_InOperator(t *testing.T) {
	rules := []Rule{
		{
			Name:   "allow-safe-tools",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondResource, Operator: OpIn, Values: []string{"echo", "ping", "status"}},
			},
		},
	}
	eng := NewABACEngine(rules)

	for _, tool := range []string{"echo", "ping", "status"} {
		req := &Request{Action: ActionToolCall, Resource: tool}
		r, _ := eng.Evaluate(context.Background(), req)
		if r.Decision != Allow {
			t.Errorf("tool %q: got %v, want Allow", tool, r.Decision)
		}
	}

	req := &Request{Action: ActionToolCall, Resource: "dangerous"}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("dangerous: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_ContainsOperator_Claim(t *testing.T) {
	// OpContains is supported on claim-based conditions (string contains)
	rules := []Rule{
		{
			Name:   "deny-external-group",
			Effect: Deny,
			Conditions: []Condition{
				{Type: CondClaim, Key: "department", Operator: OpContains, Value: "external"},
			},
		},
	}
	eng := NewABACEngine(rules)

	req := &Request{
		Identity: &auth.Identity{
			Subject: "u1",
			Claims:  map[string]any{"department": "external-contractors", "roles": []string{"user"}},
		},
		Action: ActionToolCall,
	}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("external department: got %v, want Deny", r.Decision)
	}

	req = &Request{
		Identity: &auth.Identity{
			Subject: "u2",
			Claims:  map[string]any{"department": "engineering", "roles": []string{"user"}},
		},
		Action: ActionToolCall,
	}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("engineering: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_ResourceGlobPattern(t *testing.T) {
	// Resource matching via OpMatches (glob) pattern
	rules := []Rule{
		{
			Name:   "deny-delete-tools",
			Effect: Deny,
			Conditions: []Condition{
				{Type: CondResource, Operator: OpMatches, Value: "delete*"},
			},
		},
	}
	eng := NewABACEngine(rules)

	req := &Request{Action: ActionToolCall, Resource: "delete-file"}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("delete-file: got %v, want Deny", r.Decision)
	}

	req = &Request{Action: ActionToolCall, Resource: "read-file"}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("read-file: got %v, want Abstain", r.Decision)
	}
}

func TestABAC_SetRules(t *testing.T) {
	eng := NewABACEngine(nil)
	req := &Request{Identity: identity("a", []string{"admin"}), Action: ActionToolCall}

	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("empty rules: got %v, want Abstain", r.Decision)
	}

	eng.SetRules([]Rule{
		{Name: "allow-all", Effect: Allow, Conditions: []Condition{{Type: CondRole, Value: "admin"}}},
	})

	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("after set: got %v, want Allow", r.Decision)
	}
}

func TestABAC_Name(t *testing.T) {
	e := NewABACEngine(nil)
	if e.Name() != "abac" {
		t.Errorf("Name() = %q, want abac", e.Name())
	}
}

func TestABAC_RoleNotEquals(t *testing.T) {
	rules := []Rule{
		{
			Name:   "deny-non-internal",
			Effect: Deny,
			Conditions: []Condition{
				{Type: CondRole, Operator: OpNotContains, Value: "internal"},
			},
		},
	}
	eng := NewABACEngine(rules)

	// User without "internal" role → condition true → deny
	req := &Request{Identity: identity("ext", []string{"external"}), Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("external: got %v, want Deny", r.Decision)
	}

	// User with "internal" role → condition false → no match → abstain
	req = &Request{Identity: identity("int", []string{"internal"}), Action: ActionToolCall}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("internal: got %v, want Abstain", r.Decision)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Authorizer tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestAuthorizer_Allowed(t *testing.T) {
	a := NewAuthorizer(AllowAll{})
	ctx := auth.WithIdentity(context.Background(), identity("alice", []string{"admin"}))

	if err := a.Authorize(ctx, ActionToolCall, "echo"); err != nil {
		t.Errorf("expected no error, got %v", err)
	}
}

func TestAuthorizer_Denied(t *testing.T) {
	a := NewAuthorizer(DenyAll{})
	ctx := auth.WithIdentity(context.Background(), identity("alice", []string{"admin"}))

	if err := a.Authorize(ctx, ActionToolCall, "echo"); err == nil {
		t.Error("expected error for denied request")
	}
}

func TestAuthorizer_NilEngine(t *testing.T) {
	a := NewAuthorizer(nil)
	if err := a.Authorize(context.Background(), ActionToolCall, "echo"); err != nil {
		t.Errorf("nil engine should allow: %v", err)
	}
}

func TestAuthorizer_NilAuthorizer(t *testing.T) {
	var a *Authorizer
	if err := a.Authorize(context.Background(), ActionToolCall, "echo"); err != nil {
		t.Errorf("nil authorizer should allow: %v", err)
	}
}

func TestAuthorizer_WithContextData(t *testing.T) {
	// ABAC rule that checks client IP
	rules := []Rule{
		{
			Name:   "allow-internal-ip",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondIP, Operator: OpEquals, Value: "192.168.0.0/16"},
			},
		},
	}
	chain := NewChainEngine(NewABACEngine(rules))
	a := NewAuthorizer(chain)

	ctx := WithClientIP(context.Background(), "192.168.1.100")
	if err := a.Authorize(ctx, ActionToolCall, "echo"); err != nil {
		t.Errorf("internal IP should be allowed: %v", err)
	}

	ctx = WithClientIP(context.Background(), "10.0.0.1")
	if err := a.Authorize(ctx, ActionToolCall, "echo"); err == nil {
		t.Error("external IP should be denied")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// RBAC + ABAC chain integration
// ═══════════════════════════════════════════════════════════════════════════════

func TestChain_RBAC_ABAC(t *testing.T) {
	rbac := NewRBACEngine([]RolePermission{
		{Role: "admin", Actions: []Action{"*"}, Resources: []string{"*"}},
	})

	abac := NewABACEngine([]Rule{
		{
			Name:     "deny-after-hours",
			Effect:   Deny,
			Priority: 0,
			Conditions: []Condition{
				{Type: CondTime, Operator: OpNotEquals, Value: "09:00-17:00"},
			},
		},
	})

	// ABAC first (deny after hours), then RBAC
	chain := NewChainEngine(abac, rbac)

	// During business hours (admin) → ABAC abstains, RBAC allows
	noon := time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)
	req := &Request{
		Identity: identity("alice", []string{"admin"}),
		Action:   ActionToolCall,
		Resource: "echo",
		Time:     noon,
	}
	r, _ := chain.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("business hours admin: got %v, want Allow", r.Decision)
	}

	// After hours → ABAC denies (time condition not-equals business hours = match at 2am)
	afterHours := time.Date(2026, 3, 18, 2, 0, 0, 0, time.UTC)
	req.Time = afterHours
	r, _ = chain.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("after hours admin: got %v, want Deny", r.Decision)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Helper function tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestMatchResource(t *testing.T) {
	tests := []struct {
		patterns []string
		resource string
		want     bool
	}{
		{[]string{"*"}, "anything", true},
		{[]string{"echo"}, "echo", true},
		{[]string{"echo"}, "ping", false},
		{[]string{"db:*"}, "db:query", true},
		{[]string{"db:*"}, "file:read", false},
		{[]string{"read-*"}, "read-file", true},
		{[]string{"read-*"}, "write-file", false},
		{[]string{"*"}, "", true}, // empty resource with wildcard
	}
	for _, tt := range tests {
		got := matchResource(tt.patterns, tt.resource)
		if got != tt.want {
			t.Errorf("matchResource(%v, %q) = %v, want %v", tt.patterns, tt.resource, got, tt.want)
		}
	}
}

func TestMatchAction(t *testing.T) {
	tests := []struct {
		allowed   []Action
		requested Action
		want      bool
	}{
		{[]Action{"*"}, ActionToolCall, true},
		{[]Action{ActionToolCall}, ActionToolCall, true},
		{[]Action{ActionToolList}, ActionToolCall, false},
		{[]Action{ActionToolCall, ActionToolList}, ActionToolList, true},
	}
	for _, tt := range tests {
		got := matchAction(tt.allowed, tt.requested)
		if got != tt.want {
			t.Errorf("matchAction(%v, %q) = %v, want %v", tt.allowed, tt.requested, got, tt.want)
		}
	}
}

func TestInTimeWindow(t *testing.T) {
	tests := []struct {
		t      time.Time
		window string
		want   bool
	}{
		{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), "09:00-17:00", true},
		{time.Date(2026, 1, 1, 8, 59, 0, 0, time.UTC), "09:00-17:00", false},
		{time.Date(2026, 1, 1, 17, 0, 0, 0, time.UTC), "09:00-17:00", false},
		// Midnight-crossing window
		{time.Date(2026, 1, 1, 23, 0, 0, 0, time.UTC), "22:00-06:00", true},
		{time.Date(2026, 1, 1, 3, 0, 0, 0, time.UTC), "22:00-06:00", true},
		{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), "22:00-06:00", false},
		// Invalid window
		{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), "invalid", false},
	}
	for _, tt := range tests {
		got := inTimeWindow(tt.t, tt.window)
		if got != tt.want {
			t.Errorf("inTimeWindow(%v, %q) = %v, want %v", tt.t.Format("15:04"), tt.window, got, tt.want)
		}
	}
}

func TestSortRules(t *testing.T) {
	rules := []Rule{
		{Name: "c", Priority: 3},
		{Name: "a", Priority: 1},
		{Name: "b", Priority: 2},
	}
	sortRules(rules)
	if rules[0].Name != "a" || rules[1].Name != "b" || rules[2].Name != "c" {
		t.Errorf("sort order wrong: %v", rules)
	}
}

func TestRoleIn_CommaSeparated(t *testing.T) {
	rules := []Rule{
		{
			Name:   "in-test",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondRole, Operator: OpIn, Value: "admin,editor"},
			},
		},
	}
	eng := NewABACEngine(rules)

	req := &Request{Identity: identity("u", []string{"editor"}), Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("editor in comma list: got %v, want Allow", r.Decision)
	}
}

func TestIP_ExactMatch(t *testing.T) {
	rules := []Rule{
		{
			Name:   "exact-ip",
			Effect: Allow,
			Conditions: []Condition{
				{Type: CondIP, Operator: OpEquals, Value: "127.0.0.1"},
			},
		},
	}
	eng := NewABACEngine(rules)

	req := &Request{ClientIP: "127.0.0.1", Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Allow {
		t.Errorf("exact IP: got %v, want Allow", r.Decision)
	}

	req = &Request{ClientIP: "192.168.1.1", Action: ActionToolCall}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("different IP: got %v, want Abstain", r.Decision)
	}
}

func TestIP_NotEqualsOperator(t *testing.T) {
	rules := []Rule{
		{
			Name:   "deny-external-cidr",
			Effect: Deny,
			Conditions: []Condition{
				{Type: CondIP, Operator: OpNotEquals, Value: "10.0.0.0/8"},
			},
		},
	}
	eng := NewABACEngine(rules)

	// External IP → not in 10.0.0.0/8 → match → deny
	req := &Request{ClientIP: "192.168.1.1", Action: ActionToolCall}
	r, _ := eng.Evaluate(context.Background(), req)
	if r.Decision != Deny {
		t.Errorf("external IP: got %v, want Deny", r.Decision)
	}

	// Internal IP → in 10.0.0.0/8 → no match → abstain
	req = &Request{ClientIP: "10.1.2.3", Action: ActionToolCall}
	r, _ = eng.Evaluate(context.Background(), req)
	if r.Decision != Abstain {
		t.Errorf("internal IP: got %v, want Abstain", r.Decision)
	}
}
