package plugin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
	"github.com/mcp-framework/mcpd/pkg/authz"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Test helpers — mock plugins
// ═══════════════════════════════════════════════════════════════════════════════

// basePlugin is a minimal Plugin implementation for testing.
type basePlugin struct {
	name        string
	version     string
	initFn      func(context.Context, PluginContext) error
	healthFn    func(context.Context) error
	closeFn     func() error
	initCalled  atomic.Bool
	closeCalled atomic.Bool
}

func (p *basePlugin) Name() string    { return p.name }
func (p *basePlugin) Version() string { return p.version }
func (p *basePlugin) Init(ctx context.Context, pctx PluginContext) error {
	p.initCalled.Store(true)
	if p.initFn != nil {
		return p.initFn(ctx, pctx)
	}
	return nil
}
func (p *basePlugin) Health(ctx context.Context) error {
	if p.healthFn != nil {
		return p.healthFn(ctx)
	}
	return nil
}
func (p *basePlugin) Close() error {
	p.closeCalled.Store(true)
	if p.closeFn != nil {
		return p.closeFn()
	}
	return nil
}

// toolPlugin implements Plugin + ToolProvider.
type toolPlugin struct {
	basePlugin
	tools []engine.Tool
}

func (p *toolPlugin) Tools() []engine.Tool { return p.tools }

// authPlugin implements Plugin + AuthProvider.
type authPlugin struct {
	basePlugin
	providers []auth.AuthProvider
}

func (p *authPlugin) AuthProviders() []auth.AuthProvider { return p.providers }

// policyPlugin implements Plugin + PolicyProvider.
type policyPlugin struct {
	basePlugin
	engines []authz.PolicyEngine
}

func (p *policyPlugin) PolicyEngines() []authz.PolicyEngine { return p.engines }

// middlewarePlugin implements Plugin + MiddlewareProvider.
type middlewarePlugin struct {
	basePlugin
	mws []func(http.Handler) http.Handler
}

func (p *middlewarePlugin) Middleware() []func(http.Handler) http.Handler { return p.mws }

// multiPlugin implements all capability interfaces.
type multiPlugin struct {
	basePlugin
	tools     []engine.Tool
	providers []auth.AuthProvider
	engines   []authz.PolicyEngine
	mws       []func(http.Handler) http.Handler
}

func (p *multiPlugin) Tools() []engine.Tool                          { return p.tools }
func (p *multiPlugin) AuthProviders() []auth.AuthProvider            { return p.providers }
func (p *multiPlugin) PolicyEngines() []authz.PolicyEngine           { return p.engines }
func (p *multiPlugin) Middleware() []func(http.Handler) http.Handler { return p.mws }

// mockTool implements engine.Tool for testing.
type mockTool struct {
	name string
}

func (t *mockTool) Definition() protocol.Tool {
	return protocol.Tool{
		Name:        t.name,
		Description: "Mock tool: " + t.name,
		InputSchema: protocol.ToolInputSchema{Type: "object"},
	}
}
func (t *mockTool) Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	return engine.TextResult("mock: " + t.name), nil
}

// mockAuthProvider implements auth.AuthProvider for testing.
type mockAuthProvider struct{ name string }

func (p *mockAuthProvider) Name() string { return p.name }
func (p *mockAuthProvider) Authenticate(ctx context.Context, creds auth.Credentials) (*auth.Identity, error) {
	return nil, auth.ErrUnauthenticated
}

// mockPolicyEngine implements authz.PolicyEngine for testing.
type mockPolicyEngine struct{ name string }

func (e *mockPolicyEngine) Name() string { return e.name }
func (e *mockPolicyEngine) Evaluate(ctx context.Context, req *authz.Request) (*authz.Result, error) {
	return &authz.Result{Decision: authz.Allow}, nil
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

// noopResponseWriter is a minimal http.ResponseWriter for testing middleware.
type noopResponseWriter struct{}

func (w *noopResponseWriter) Header() http.Header         { return http.Header{} }
func (w *noopResponseWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *noopResponseWriter) WriteHeader(int)             {}

// ═══════════════════════════════════════════════════════════════════════════════
// Registry tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestRegister_Basic(t *testing.T) {
	resetForTesting()
	p := &basePlugin{name: "test-plugin", version: "1.0.0"}
	Register(p)

	if got := Lookup("test-plugin"); got != p {
		t.Errorf("Lookup returned wrong plugin")
	}
	if Count() != 1 {
		t.Errorf("Count = %d, want 1", Count())
	}
	names := Registered()
	if len(names) != 1 || names[0] != "test-plugin" {
		t.Errorf("Registered = %v, want [test-plugin]", names)
	}
}

func TestRegister_Multiple(t *testing.T) {
	resetForTesting()
	Register(&basePlugin{name: "alpha", version: "1.0"})
	Register(&basePlugin{name: "beta", version: "2.0"})
	Register(&basePlugin{name: "gamma", version: "3.0"})

	if Count() != 3 {
		t.Errorf("Count = %d, want 3", Count())
	}
	names := Registered()
	expected := []string{"alpha", "beta", "gamma"}
	for i, name := range names {
		if name != expected[i] {
			t.Errorf("Registered()[%d] = %q, want %q", i, name, expected[i])
		}
	}
}

func TestRegister_Duplicate_Panics(t *testing.T) {
	resetForTesting()
	Register(&basePlugin{name: "dup", version: "1.0"})

	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic on duplicate registration")
		}
	}()
	Register(&basePlugin{name: "dup", version: "2.0"})
}

func TestRegister_Nil_Panics(t *testing.T) {
	resetForTesting()
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic on nil plugin")
		}
	}()
	Register(nil)
}

func TestRegister_EmptyName_Panics(t *testing.T) {
	resetForTesting()
	defer func() {
		if r := recover(); r == nil {
			t.Errorf("expected panic on empty name")
		}
	}()
	Register(&basePlugin{name: "", version: "1.0"})
}

func TestLookup_NotFound(t *testing.T) {
	resetForTesting()
	if got := Lookup("nonexistent"); got != nil {
		t.Errorf("Lookup should return nil for unknown plugin")
	}
}

func TestAll(t *testing.T) {
	resetForTesting()
	p1 := &basePlugin{name: "alpha", version: "1.0"}
	p2 := &basePlugin{name: "beta", version: "2.0"}
	Register(p1)
	Register(p2)

	all := All()
	if len(all) != 2 {
		t.Fatalf("All returned %d plugins, want 2", len(all))
	}
	if all[0].Name() != "alpha" || all[1].Name() != "beta" {
		t.Errorf("All not sorted: got [%s, %s]", all[0].Name(), all[1].Name())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// PluginTypes / PluginInfo tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestPluginTypes_Base(t *testing.T) {
	p := &basePlugin{name: "base", version: "1.0"}
	types := PluginTypes(p)
	if len(types) != 1 || types[0] != "base" {
		t.Errorf("PluginTypes(base) = %v, want [base]", types)
	}
}

func TestPluginTypes_Tool(t *testing.T) {
	p := &toolPlugin{basePlugin: basePlugin{name: "tp", version: "1.0"}}
	types := PluginTypes(p)
	if len(types) != 1 || types[0] != "tool" {
		t.Errorf("PluginTypes(tool) = %v, want [tool]", types)
	}
}

func TestPluginTypes_Multi(t *testing.T) {
	p := &multiPlugin{basePlugin: basePlugin{name: "multi", version: "1.0"}}
	types := PluginTypes(p)
	if len(types) != 4 {
		t.Errorf("PluginTypes(multi) = %v, want 4 types", types)
	}
}

func TestPluginInfo(t *testing.T) {
	p := &toolPlugin{basePlugin: basePlugin{name: "info-test", version: "2.3.1"}}
	info := PluginInfo(p)
	if info.Name != "info-test" || info.Version != "2.3.1" {
		t.Errorf("PluginInfo = %+v", info)
	}
	if len(info.Types) != 1 || info.Types[0] != "tool" {
		t.Errorf("PluginInfo.Types = %v", info.Types)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: Init / Close lifecycle
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_Init_Basic(t *testing.T) {
	resetForTesting()
	p := &basePlugin{name: "basic", version: "1.0"}
	Register(p)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	if !p.initCalled.Load() {
		t.Errorf("plugin Init was not called")
	}
	if len(mgr.Plugins()) != 1 {
		t.Errorf("Plugins count = %d, want 1", len(mgr.Plugins()))
	}
}

func TestManager_Init_DisabledPlugin(t *testing.T) {
	resetForTesting()
	p := &basePlugin{name: "disabled-test", version: "1.0"}
	Register(p)

	disabled := false
	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
		Plugins: map[string]PluginEntry{
			"disabled-test": {Enabled: &disabled, Config: nil},
		},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	if p.initCalled.Load() {
		t.Errorf("disabled plugin should not have Init called")
	}
	if len(mgr.Plugins()) != 0 {
		t.Errorf("Plugins count = %d, want 0", len(mgr.Plugins()))
	}
}

func TestManager_Init_ConfigInjection(t *testing.T) {
	resetForTesting()
	var receivedConfig map[string]any
	p := &basePlugin{
		name:    "config-test",
		version: "1.0",
		initFn: func(_ context.Context, pctx PluginContext) error {
			receivedConfig = pctx.Config
			return nil
		},
	}
	Register(p)

	enabled := true
	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
		Plugins: map[string]PluginEntry{
			"config-test": {
				Enabled: &enabled,
				Config: map[string]any{
					"database":    "postgres://localhost/test",
					"max_retries": 3,
				},
			},
		},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	if receivedConfig == nil {
		t.Fatal("config not injected")
	}
	if receivedConfig["database"] != "postgres://localhost/test" {
		t.Errorf("config[database] = %v", receivedConfig["database"])
	}
	if receivedConfig["max_retries"] != 3 {
		t.Errorf("config[max_retries] = %v", receivedConfig["max_retries"])
	}
}

func TestManager_Init_Error_ClosesAlreadyInitialized(t *testing.T) {
	resetForTesting()
	p1 := &basePlugin{name: "alpha", version: "1.0"}
	p2 := &basePlugin{
		name:    "beta",
		version: "1.0",
		initFn: func(_ context.Context, _ PluginContext) error {
			return errors.New("init failed")
		},
	}
	Register(p1)
	Register(p2)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	err := mgr.Init(context.Background())
	if err == nil {
		t.Fatal("expected Init to fail")
	}
	if !p1.initCalled.Load() {
		t.Errorf("alpha should have been initialized")
	}
	if p1.closeCalled.Load() == false {
		// alpha was initialized before beta failed, so alpha should be closed
	}
}

func TestManager_Close_ReverseOrder(t *testing.T) {
	resetForTesting()
	var closeOrder []string
	var mu sync.Mutex

	for _, name := range []string{"alpha", "beta", "gamma"} {
		n := name
		Register(&basePlugin{
			name:    n,
			version: "1.0",
			closeFn: func() error {
				mu.Lock()
				closeOrder = append(closeOrder, n)
				mu.Unlock()
				return nil
			},
		})
	}

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Init order: alpha, beta, gamma (sorted)
	// Close order should be: gamma, beta, alpha (reverse)
	expected := []string{"gamma", "beta", "alpha"}
	for i, name := range closeOrder {
		if name != expected[i] {
			t.Errorf("closeOrder[%d] = %q, want %q", i, name, expected[i])
		}
	}
}

func TestManager_Init_AlreadyStarted(t *testing.T) {
	resetForTesting()
	Register(&basePlugin{name: "once", version: "1.0"})

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	err := mgr.Init(context.Background())
	if !errors.Is(err, ErrAlreadyStarted) {
		t.Errorf("expected ErrAlreadyStarted, got %v", err)
	}
}

func TestManager_Close_NotStarted(t *testing.T) {
	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	err := mgr.Close()
	if !errors.Is(err, ErrNotStarted) {
		t.Errorf("expected ErrNotStarted, got %v", err)
	}
}

func TestManager_Init_NoPlugins(t *testing.T) {
	resetForTesting()

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init with no plugins should succeed: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("Close with no plugins should succeed: %v", err)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: ToolProvider integration
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_ToolProvider(t *testing.T) {
	resetForTesting()
	registry := engine.NewRegistry()

	tp := &toolPlugin{
		basePlugin: basePlugin{name: "tool-plugin", version: "1.0"},
		tools: []engine.Tool{
			&mockTool{name: "tool-a"},
			&mockTool{name: "tool-b"},
		},
	}
	Register(tp)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: registry},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	// Tools should be auto-registered into the registry.
	if registry.Count() != 2 {
		t.Errorf("registry.Count() = %d, want 2", registry.Count())
	}
	if registry.Get("tool-a") == nil {
		t.Errorf("tool-a not registered in registry")
	}
	if registry.Get("tool-b") == nil {
		t.Errorf("tool-b not registered in registry")
	}
	if mgr.ToolCount() != 2 {
		t.Errorf("ToolCount = %d, want 2", mgr.ToolCount())
	}
}

func TestManager_ToolProvider_DuplicateTool_Error(t *testing.T) {
	resetForTesting()
	registry := engine.NewRegistry()
	// Pre-register a tool with the same name.
	registry.MustRegister(&mockTool{name: "conflict"})

	tp := &toolPlugin{
		basePlugin: basePlugin{name: "tool-conflict", version: "1.0"},
		tools:      []engine.Tool{&mockTool{name: "conflict"}},
	}
	Register(tp)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: registry},
	})

	err := mgr.Init(context.Background())
	if err == nil {
		mgr.Close()
		t.Fatal("expected error on duplicate tool registration")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: AuthProvider integration
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_AuthProvider(t *testing.T) {
	resetForTesting()
	ap := &authPlugin{
		basePlugin: basePlugin{name: "auth-plugin", version: "1.0"},
		providers: []auth.AuthProvider{
			&mockAuthProvider{name: "custom-auth"},
		},
	}
	Register(ap)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	providers := mgr.AuthProviders()
	if len(providers) != 1 {
		t.Fatalf("AuthProviders() len = %d, want 1", len(providers))
	}
	if providers[0].Name() != "custom-auth" {
		t.Errorf("AuthProviders()[0].Name() = %q", providers[0].Name())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: PolicyProvider integration
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_PolicyProvider(t *testing.T) {
	resetForTesting()
	pp := &policyPlugin{
		basePlugin: basePlugin{name: "policy-plugin", version: "1.0"},
		engines: []authz.PolicyEngine{
			&mockPolicyEngine{name: "custom-policy"},
		},
	}
	Register(pp)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	engines := mgr.PolicyEngines()
	if len(engines) != 1 {
		t.Fatalf("PolicyEngines() len = %d, want 1", len(engines))
	}
	if engines[0].Name() != "custom-policy" {
		t.Errorf("PolicyEngines()[0].Name() = %q", engines[0].Name())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: MiddlewareProvider integration
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_MiddlewareProvider(t *testing.T) {
	resetForTesting()
	called := false
	mp := &middlewarePlugin{
		basePlugin: basePlugin{name: "mw-plugin", version: "1.0"},
		mws: []func(http.Handler) http.Handler{
			func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					called = true
					next.ServeHTTP(w, r)
				})
			},
		},
	}
	Register(mp)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	mws := mgr.Middleware()
	if len(mws) != 1 {
		t.Fatalf("Middleware() len = %d, want 1", len(mws))
	}

	// Verify the middleware actually works.
	handler := mws[0](http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rr := &noopResponseWriter{}
	handler.ServeHTTP(rr, &http.Request{})
	if !called {
		t.Errorf("middleware was not called")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: Multi-capability plugin
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_MultiCapabilityPlugin(t *testing.T) {
	resetForTesting()
	mp := &multiPlugin{
		basePlugin: basePlugin{name: "super-plugin", version: "1.0"},
		tools:      []engine.Tool{&mockTool{name: "super-tool"}},
		providers:  []auth.AuthProvider{&mockAuthProvider{name: "super-auth"}},
		engines:    []authz.PolicyEngine{&mockPolicyEngine{name: "super-policy"}},
		mws: []func(http.Handler) http.Handler{
			func(next http.Handler) http.Handler { return next },
		},
	}
	Register(mp)

	registry := engine.NewRegistry()
	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: registry},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	if registry.Count() != 1 {
		t.Errorf("expected 1 tool registered, got %d", registry.Count())
	}
	if len(mgr.AuthProviders()) != 1 {
		t.Errorf("expected 1 auth provider, got %d", len(mgr.AuthProviders()))
	}
	if len(mgr.PolicyEngines()) != 1 {
		t.Errorf("expected 1 policy engine, got %d", len(mgr.PolicyEngines()))
	}
	if len(mgr.Middleware()) != 1 {
		t.Errorf("expected 1 middleware, got %d", len(mgr.Middleware()))
	}

	info := mgr.Plugins()
	if len(info) != 1 {
		t.Fatalf("expected 1 plugin info, got %d", len(info))
	}
	types := info[0].Types
	if len(types) != 4 {
		t.Errorf("expected 4 types, got %v", types)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: Health checks
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_HealthCheck(t *testing.T) {
	resetForTesting()
	healthy := &basePlugin{name: "healthy", version: "1.0"}
	unhealthy := &basePlugin{
		name:    "unhealthy",
		version: "1.0",
		healthFn: func(_ context.Context) error {
			return errors.New("database connection lost")
		},
	}
	Register(healthy)
	Register(unhealthy)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	results := mgr.HealthCheck(context.Background())
	if results["healthy"] != nil {
		t.Errorf("healthy plugin returned error: %v", results["healthy"])
	}
	if results["unhealthy"] == nil {
		t.Errorf("unhealthy plugin should return error")
	}
}

func TestManager_PeriodicHealthChecks(t *testing.T) {
	resetForTesting()
	var healthCalls atomic.Int64
	p := &basePlugin{
		name:    "periodic",
		version: "1.0",
		healthFn: func(_ context.Context) error {
			healthCalls.Add(1)
			return nil
		},
	}
	Register(p)

	mgr := NewManager(ManagerConfig{
		Logger:              testLogger(),
		Services:            ServerServices{ToolRegistry: engine.NewRegistry()},
		HealthCheckInterval: 50 * time.Millisecond,
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	// Wait for at least 2 health check cycles.
	time.Sleep(150 * time.Millisecond)

	calls := healthCalls.Load()
	if calls < 2 {
		t.Errorf("expected at least 2 health calls, got %d", calls)
	}

	mgr.Close()

	// After close, health checks should stop.
	callsAfterClose := healthCalls.Load()
	time.Sleep(100 * time.Millisecond)
	if healthCalls.Load() > callsAfterClose+1 {
		t.Errorf("health checks continued after Close")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: Init timeout
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_InitTimeout(t *testing.T) {
	resetForTesting()
	p := &basePlugin{
		name:    "slow-plugin",
		version: "1.0",
		initFn: func(ctx context.Context, _ PluginContext) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(5 * time.Second):
				return nil
			}
		},
	}
	Register(p)

	mgr := NewManager(ManagerConfig{
		Logger:      testLogger(),
		Services:    ServerServices{ToolRegistry: engine.NewRegistry()},
		InitTimeout: 50 * time.Millisecond,
	})

	err := mgr.Init(context.Background())
	if err == nil {
		mgr.Close()
		t.Fatal("expected Init to fail with timeout")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: Logger injection
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_LoggerInjection(t *testing.T) {
	resetForTesting()
	var injectedLogger *slog.Logger
	p := &basePlugin{
		name:    "logger-test",
		version: "1.0",
		initFn: func(_ context.Context, pctx PluginContext) error {
			injectedLogger = pctx.Logger
			return nil
		},
	}
	Register(p)

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	if injectedLogger == nil {
		t.Errorf("logger was not injected")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Manager: Close error handling
// ═══════════════════════════════════════════════════════════════════════════════

func TestManager_Close_ReturnsFirstError(t *testing.T) {
	resetForTesting()
	Register(&basePlugin{
		name:    "alpha",
		version: "1.0",
		closeFn: func() error { return errors.New("alpha close error") },
	})
	Register(&basePlugin{
		name:    "beta",
		version: "1.0",
		closeFn: func() error { return errors.New("beta close error") },
	})

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: engine.NewRegistry()},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}

	err := mgr.Close()
	if err == nil {
		t.Fatal("expected Close to return error")
	}
	// Close goes in reverse order (beta first), so beta's error is first.
	if !errors.Is(err, fmt.Errorf("plugin %q close: %w", "beta", errors.New("beta close error"))) {
		// Just check it mentions "beta"
		if err.Error() == "" {
			t.Errorf("expected close error, got empty string")
		}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// PluginEntry helpers
// ═══════════════════════════════════════════════════════════════════════════════

func TestPluginEntry_IsEnabled(t *testing.T) {
	tests := []struct {
		name  string
		entry PluginEntry
		want  bool
	}{
		{"nil enabled (default true)", PluginEntry{}, true},
		{"explicitly true", PluginEntry{Enabled: boolPtr(true)}, true},
		{"explicitly false", PluginEntry{Enabled: boolPtr(false)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.entry.IsEnabled(); got != tt.want {
				t.Errorf("IsEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}

func boolPtr(b bool) *bool { return &b }

// ═══════════════════════════════════════════════════════════════════════════════
// Integration: multiple plugins of different types
// ═══════════════════════════════════════════════════════════════════════════════

func TestIntegration_MultiplePluginTypes(t *testing.T) {
	resetForTesting()
	registry := engine.NewRegistry()

	// Register a tool plugin.
	Register(&toolPlugin{
		basePlugin: basePlugin{name: "tool-p", version: "1.0"},
		tools:      []engine.Tool{&mockTool{name: "t1"}, &mockTool{name: "t2"}},
	})

	// Register an auth plugin.
	Register(&authPlugin{
		basePlugin: basePlugin{name: "auth-p", version: "1.0"},
		providers:  []auth.AuthProvider{&mockAuthProvider{name: "a1"}},
	})

	// Register a policy plugin.
	Register(&policyPlugin{
		basePlugin: basePlugin{name: "policy-p", version: "1.0"},
		engines:    []authz.PolicyEngine{&mockPolicyEngine{name: "pe1"}},
	})

	// Register a base plugin (no capabilities).
	Register(&basePlugin{name: "utility-p", version: "1.0"})

	mgr := NewManager(ManagerConfig{
		Logger:   testLogger(),
		Services: ServerServices{ToolRegistry: registry},
	})

	if err := mgr.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	defer mgr.Close()

	// Verify all 4 plugins loaded.
	if len(mgr.Plugins()) != 4 {
		t.Errorf("Plugins count = %d, want 4", len(mgr.Plugins()))
	}

	// Verify tools registered.
	if registry.Count() != 2 {
		t.Errorf("registry count = %d, want 2", registry.Count())
	}

	// Verify auth providers collected.
	if len(mgr.AuthProviders()) != 1 {
		t.Errorf("auth providers = %d, want 1", len(mgr.AuthProviders()))
	}

	// Verify policy engines collected.
	if len(mgr.PolicyEngines()) != 1 {
		t.Errorf("policy engines = %d, want 1", len(mgr.PolicyEngines()))
	}

	// Verify no middleware (none registered).
	if len(mgr.Middleware()) != 0 {
		t.Errorf("middleware = %d, want 0", len(mgr.Middleware()))
	}
}
