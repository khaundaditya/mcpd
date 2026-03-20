package tenant

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ──────────────────────────────────────────────────────────────────────────────
// Context propagation
// ──────────────────────────────────────────────────────────────────────────────

func TestWithTenantID_TenantFromContext(t *testing.T) {
	ctx := WithTenantID(context.Background(), "acme")
	if got := TenantFromContext(ctx); got != "acme" {
		t.Errorf("TenantFromContext = %q, want %q", got, "acme")
	}
}

func TestTenantFromContext_Empty(t *testing.T) {
	if got := TenantFromContext(context.Background()); got != "" {
		t.Errorf("TenantFromContext = %q, want empty", got)
	}
}

func TestWithTenantID_SetsObservabilityKey(t *testing.T) {
	ctx := WithTenantID(context.Background(), "acme")
	// The observability key should also be set.
	if id, ok := ctx.Value(obsTenantKey).(string); !ok || id != "acme" {
		t.Errorf("observability tenant key = %q, want %q", id, "acme")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Resolver
// ──────────────────────────────────────────────────────────────────────────────

func TestResolver_Default(t *testing.T) {
	r := NewResolver()
	got := r.Resolve(context.Background(), nil)
	if got != DefaultTenant {
		t.Errorf("Resolve = %q, want %q", got, DefaultTenant)
	}
}

func TestResolver_FromClaim(t *testing.T) {
	r := NewResolver(WithMethod(IdentClaim))
	id := &auth.Identity{Claims: map[string]any{"tenant": "acme"}}
	ctx := auth.WithIdentity(context.Background(), id)
	got := r.Resolve(ctx, nil)
	if got != "acme" {
		t.Errorf("Resolve = %q, want %q", got, "acme")
	}
}

func TestResolver_FromClaim_CustomKey(t *testing.T) {
	r := NewResolver(WithMethod(IdentClaim), WithClaimKey("org"))
	id := &auth.Identity{Claims: map[string]any{"org": "bigco"}}
	ctx := auth.WithIdentity(context.Background(), id)
	got := r.Resolve(ctx, nil)
	if got != "bigco" {
		t.Errorf("Resolve = %q, want %q", got, "bigco")
	}
}

func TestResolver_FromHeader(t *testing.T) {
	r := NewResolver(WithMethod(IdentHeader))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Tenant-Id", "tenantA")
	got := r.Resolve(req.Context(), req)
	if got != "tenantA" {
		t.Errorf("Resolve = %q, want %q", got, "tenantA")
	}
}

func TestResolver_FromHeader_CustomName(t *testing.T) {
	r := NewResolver(WithMethod(IdentHeader), WithHeaderName("X-Org"))
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Org", "orgB")
	got := r.Resolve(req.Context(), req)
	if got != "orgB" {
		t.Errorf("Resolve = %q, want %q", got, "orgB")
	}
}

func TestResolver_Both_ClaimFirst(t *testing.T) {
	r := NewResolver(WithMethod(IdentBoth))
	id := &auth.Identity{Claims: map[string]any{"tenant": "claim-tenant"}}
	ctx := auth.WithIdentity(context.Background(), id)
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Tenant-Id", "header-tenant")
	got := r.Resolve(ctx, req)
	if got != "claim-tenant" {
		t.Errorf("Resolve = %q, want %q (claim takes priority)", got, "claim-tenant")
	}
}

func TestResolver_Both_FallsBackToHeader(t *testing.T) {
	r := NewResolver(WithMethod(IdentBoth))
	// No identity in context.
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Tenant-Id", "header-tenant")
	got := r.Resolve(context.Background(), req)
	if got != "header-tenant" {
		t.Errorf("Resolve = %q, want %q (fallback to header)", got, "header-tenant")
	}
}

func TestResolver_Fallback(t *testing.T) {
	r := NewResolver(WithDefaultTenant("fallback"))
	got := r.Resolve(context.Background(), nil)
	if got != "fallback" {
		t.Errorf("Resolve = %q, want %q", got, "fallback")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Middleware
// ──────────────────────────────────────────────────────────────────────────────

func TestMiddleware_InjectsContext(t *testing.T) {
	resolver := NewResolver(WithMethod(IdentHeader))
	mw := Middleware(resolver)

	var gotTenant string
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTenant = TenantFromContext(r.Context())
	}))

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Tenant-Id", "test-tenant")
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if gotTenant != "test-tenant" {
		t.Errorf("tenant = %q, want %q", gotTenant, "test-tenant")
	}
}

func TestMiddleware_DefaultWhenMissing(t *testing.T) {
	resolver := NewResolver(WithDefaultTenant("default"))
	mw := Middleware(resolver)

	var gotTenant string
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTenant = TenantFromContext(r.Context())
	}))

	req := httptest.NewRequest("GET", "/", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)

	if gotTenant != "default" {
		t.Errorf("tenant = %q, want %q", gotTenant, "default")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// TenantRegistry
// ──────────────────────────────────────────────────────────────────────────────

// mockTool implements ToolDef for testing.
type mockTool struct {
	name string
}

func (m *mockTool) Definition() protocol.Tool {
	return protocol.Tool{Name: m.name, Description: "test tool " + m.name}
}

func TestTenantRegistry_SharedMode(t *testing.T) {
	tr := NewTenantRegistry(IsolationShared)
	tr.RegisterGlobal("echo", &mockTool{"echo"})
	tr.RegisterGlobal("calc", &mockTool{"calc"})

	// All tenants see all tools.
	tools := tr.List("any-tenant")
	if len(tools) != 2 {
		t.Fatalf("List = %d tools, want 2", len(tools))
	}
	if tr.Get("any-tenant", "echo") == nil {
		t.Error("Get(echo) = nil, want non-nil")
	}
}

func TestTenantRegistry_IsolatedMode(t *testing.T) {
	tr := NewTenantRegistry(IsolationIsolated)
	tr.RegisterGlobal("echo", &mockTool{"echo"})
	tr.RegisterGlobal("calc", &mockTool{"calc"})
	tr.RegisterForTenant("secret", &mockTool{"secret"}, "acme")

	// Tenant "acme" has not been allowed access to global tools.
	tools := tr.List("acme")
	if len(tools) != 1 { // only "secret"
		t.Fatalf("acme List = %d tools, want 1 (secret)", len(tools))
	}

	// Allow "acme" to see "echo".
	tr.AllowTool("acme", "echo")
	tools = tr.List("acme")
	if len(tools) != 2 {
		t.Fatalf("acme List = %d tools, want 2 (echo + secret)", len(tools))
	}

	// "other" tenant sees nothing.
	tools = tr.List("other")
	if len(tools) != 0 {
		t.Fatalf("other List = %d tools, want 0", len(tools))
	}

	// Deny "acme" access to "echo".
	tr.DenyTool("acme", "echo")
	tools = tr.List("acme")
	if len(tools) != 1 {
		t.Fatalf("after deny, acme List = %d tools, want 1", len(tools))
	}
}

func TestTenantRegistry_OverlayMode(t *testing.T) {
	tr := NewTenantRegistry(IsolationOverlay)
	tr.RegisterGlobal("echo", &mockTool{"echo"})
	tr.RegisterForTenant("acme_tool", &mockTool{"acme_tool"}, "acme")
	tr.RegisterForTenant("other_tool", &mockTool{"other_tool"}, "other")

	// "acme" sees global + own tool.
	tools := tr.List("acme")
	if len(tools) != 2 {
		t.Fatalf("acme List = %d tools, want 2 (echo + acme_tool)", len(tools))
	}

	// "other" sees global + own tool.
	tools = tr.List("other")
	if len(tools) != 2 {
		t.Fatalf("other List = %d tools, want 2 (echo + other_tool)", len(tools))
	}

	// "external" sees only global tools.
	tools = tr.List("external")
	if len(tools) != 1 {
		t.Fatalf("external List = %d tools, want 1 (echo)", len(tools))
	}

	// "acme" cannot see "other"'s tool.
	if tr.Get("acme", "other_tool") != nil {
		t.Error("acme should not see other_tool")
	}
}

func TestTenantRegistry_Get_NotFound(t *testing.T) {
	tr := NewTenantRegistry(IsolationShared)
	if tr.Get("any", "nonexistent") != nil {
		t.Error("Get nonexistent should return nil")
	}
}

func TestTenantRegistry_List_Sorted(t *testing.T) {
	tr := NewTenantRegistry(IsolationShared)
	tr.RegisterGlobal("zebra", &mockTool{"zebra"})
	tr.RegisterGlobal("alpha", &mockTool{"alpha"})
	tr.RegisterGlobal("mid", &mockTool{"mid"})

	tools := tr.List("any")
	names := make([]string, len(tools))
	for i, t := range tools {
		names[i] = t.Name
	}
	if names[0] != "alpha" || names[1] != "mid" || names[2] != "zebra" {
		t.Errorf("List not sorted: %v", names)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Quota
// ──────────────────────────────────────────────────────────────────────────────

func TestQuota_UnderLimit(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 5,
		Window:            time.Hour,
	})

	for i := 0; i < 5; i++ {
		if err := q.Allow(context.Background(), "acme"); err != nil {
			t.Fatalf("call %d: unexpected error: %v", i, err)
		}
	}
}

func TestQuota_ExceedsLimit(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 3,
		Window:            time.Hour,
	})

	for i := 0; i < 3; i++ {
		q.Allow(context.Background(), "acme")
	}

	err := q.Allow(context.Background(), "acme")
	if err == nil {
		t.Fatal("expected quota exceeded error")
	}
	if !IsQuotaExceeded(err) {
		t.Errorf("expected QuotaExceededError, got %T: %v", err, err)
	}
}

func TestQuota_WindowReset(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 2,
		Window:            time.Minute,
	})

	now := time.Now()
	q.resetFn = func() time.Time { return now }

	// Exhaust quota.
	q.Allow(context.Background(), "acme")
	q.Allow(context.Background(), "acme")

	// Should fail.
	if err := q.Allow(context.Background(), "acme"); err == nil {
		t.Fatal("expected quota exceeded")
	}

	// Advance past window.
	q.resetFn = func() time.Time { return now.Add(2 * time.Minute) }

	// Should succeed (new window).
	if err := q.Allow(context.Background(), "acme"); err != nil {
		t.Fatalf("after reset: %v", err)
	}
}

func TestQuota_TenantOverride(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 2,
		Window:            time.Hour,
		TenantOverrides: map[string]TenantQuotaOverride{
			"premium": {MaxCallsPerWindow: 100},
			"free":    {MaxCallsPerWindow: 1},
		},
	})

	// "premium" gets 100 calls.
	for i := 0; i < 10; i++ {
		if err := q.Allow(context.Background(), "premium"); err != nil {
			t.Fatalf("premium call %d: %v", i, err)
		}
	}

	// "free" gets only 1.
	q.Allow(context.Background(), "free")
	if err := q.Allow(context.Background(), "free"); err == nil {
		t.Fatal("free: expected quota exceeded")
	}

	// Unknown tenant uses global (2).
	q.Allow(context.Background(), "unknown")
	q.Allow(context.Background(), "unknown")
	if err := q.Allow(context.Background(), "unknown"); err == nil {
		t.Fatal("unknown: expected quota exceeded")
	}
}

func TestQuota_UnlimitedOverride(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 1,
		Window:            time.Hour,
		TenantOverrides: map[string]TenantQuotaOverride{
			"admin": {MaxCallsPerWindow: -1}, // -1 = unlimited
		},
	})

	// Admin has unlimited.
	for i := 0; i < 100; i++ {
		if err := q.Allow(context.Background(), "admin"); err != nil {
			t.Fatalf("admin call %d: %v", i, err)
		}
	}
}

func TestQuota_Unlimited_Global(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 0, // 0 = unlimited
		Window:            time.Hour,
	})

	for i := 0; i < 100; i++ {
		if err := q.Allow(context.Background(), "any"); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
}

func TestQuota_Usage(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 10,
		Window:            time.Hour,
	})

	q.Allow(context.Background(), "acme")
	q.Allow(context.Background(), "acme")
	q.Allow(context.Background(), "acme")

	calls, limit, remaining := q.Usage("acme")
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
	if limit != 10 {
		t.Errorf("limit = %d, want 10", limit)
	}
	if remaining <= 0 {
		t.Errorf("remaining = %v, want >0", remaining)
	}
}

func TestQuota_RateLimitMultiplier(t *testing.T) {
	q := NewQuota(QuotaConfig{
		TenantOverrides: map[string]TenantQuotaOverride{
			"premium": {RateLimitMultiplier: 2.0},
			"basic":   {RateLimitMultiplier: 0.5},
		},
	})

	if m := q.RateLimitMultiplier("premium"); m != 2.0 {
		t.Errorf("premium multiplier = %f, want 2.0", m)
	}
	if m := q.RateLimitMultiplier("basic"); m != 0.5 {
		t.Errorf("basic multiplier = %f, want 0.5", m)
	}
	if m := q.RateLimitMultiplier("unknown"); m != 1.0 {
		t.Errorf("unknown multiplier = %f, want 1.0", m)
	}
}

func TestQuota_Concurrent(t *testing.T) {
	q := NewQuota(QuotaConfig{
		MaxCallsPerWindow: 1000,
		Window:            time.Hour,
	})

	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(tid string) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				q.Allow(context.Background(), tid)
			}
		}("tenant-" + string(rune('A' + i%10)))
	}
	wg.Wait()
}

// ──────────────────────────────────────────────────────────────────────────────
// QuotaExceededError
// ──────────────────────────────────────────────────────────────────────────────

func TestQuotaExceededError(t *testing.T) {
	err := &QuotaExceededError{
		TenantID: "acme",
		Limit:    100,
		Used:     100,
		ResetIn:  30 * time.Minute,
	}
	msg := err.Error()
	if msg == "" {
		t.Error("Error() should not be empty")
	}
	if !IsQuotaExceeded(err) {
		t.Error("IsQuotaExceeded should return true")
	}
}
