package authz

import (
	"context"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// ─── RBAC Benchmarks ────────────────────────────────────────────────────────

func BenchmarkRBAC_Evaluate_Allow(b *testing.B) {
	engine := NewRBACEngine([]RolePermission{
		{Role: "admin", Actions: []Action{"*"}, Resources: []string{"*"}},
		{Role: "reader", Actions: []Action{ActionToolList, ActionResList}, Resources: []string{"*"}},
		{Role: "analyst", Actions: []Action{ActionToolCall}, Resources: []string{"query", "report", "export"}},
	})

	req := &Request{
		Identity: &auth.Identity{
			Subject: "bench-user",
			Claims:  map[string]any{"roles": []any{"analyst"}},
		},
		Action:   ActionToolCall,
		Resource: "report",
		Time:     time.Now(),
	}
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		result, err := engine.Evaluate(ctx, req)
		if err != nil {
			b.Fatal(err)
		}
		if result.Decision != Allow {
			b.Fatal("expected allow")
		}
	}
}

func BenchmarkRBAC_Evaluate_Deny(b *testing.B) {
	engine := NewRBACEngine([]RolePermission{
		{Role: "reader", Actions: []Action{ActionToolList}, Resources: []string{"*"}},
	})

	req := &Request{
		Identity: &auth.Identity{
			Subject: "bench-user",
			Claims:  map[string]any{"roles": []any{"reader"}},
		},
		Action:   ActionToolCall,
		Resource: "secret-tool",
		Time:     time.Now(),
	}
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		result, err := engine.Evaluate(ctx, req)
		if err != nil {
			b.Fatal(err)
		}
		if result.Decision != Deny {
			b.Fatal("expected deny")
		}
	}
}

func BenchmarkRBAC_Evaluate_SuperRole(b *testing.B) {
	engine := NewRBACEngine(
		[]RolePermission{
			{Role: "reader", Actions: []Action{ActionToolList}, Resources: []string{"*"}},
		},
		WithSuperRole("superadmin"),
	)

	req := &Request{
		Identity: &auth.Identity{
			Subject: "bench-admin",
			Claims:  map[string]any{"roles": []any{"superadmin"}},
		},
		Action:   ActionToolCall,
		Resource: "secret-tool",
		Time:     time.Now(),
	}
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		result, err := engine.Evaluate(ctx, req)
		if err != nil {
			b.Fatal(err)
		}
		if result.Decision != Allow {
			b.Fatal("expected allow")
		}
	}
}

func BenchmarkRBAC_Evaluate_ManyRoles(b *testing.B) {
	perms := make([]RolePermission, 50)
	for i := range 50 {
		perms[i] = RolePermission{
			Role:      "role-" + string(rune('a'+i%26)) + string(rune('0'+i/26)),
			Actions:   []Action{ActionToolCall},
			Resources: []string{"tool-" + string(rune('a'+i%26))},
		}
	}
	// The matching role is at position 45
	perms[45] = RolePermission{
		Role:      "target-role",
		Actions:   []Action{ActionToolCall},
		Resources: []string{"target-tool"},
	}
	engine := NewRBACEngine(perms)

	req := &Request{
		Identity: &auth.Identity{
			Subject: "bench-user",
			Claims:  map[string]any{"roles": []any{"target-role"}},
		},
		Action:   ActionToolCall,
		Resource: "target-tool",
		Time:     time.Now(),
	}
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		result, err := engine.Evaluate(ctx, req)
		if err != nil {
			b.Fatal(err)
		}
		if result.Decision != Allow {
			b.Fatal("expected allow")
		}
	}
}

func BenchmarkRBAC_Evaluate_Parallel(b *testing.B) {
	engine := NewRBACEngine([]RolePermission{
		{Role: "admin", Actions: []Action{"*"}, Resources: []string{"*"}},
	})

	req := &Request{
		Identity: &auth.Identity{
			Subject: "bench-user",
			Claims:  map[string]any{"roles": []any{"admin"}},
		},
		Action:   ActionToolCall,
		Resource: "echo",
		Time:     time.Now(),
	}
	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, err := engine.Evaluate(ctx, req)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}
