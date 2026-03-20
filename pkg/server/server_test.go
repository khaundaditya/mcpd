package server

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ─── Builder pattern tests ──────────────────────────────────────────────────

func TestBuilder_MinimalValid(t *testing.T) {
	srv, err := NewBuilder("test", "1.0").Build()
	if err != nil {
		t.Fatal(err)
	}
	if srv.info.Name != "test" {
		t.Errorf("name = %q, want %q", srv.info.Name, "test")
	}
	if srv.info.Version != "1.0" {
		t.Errorf("version = %q, want %q", srv.info.Version, "1.0")
	}
	if srv.cfg == nil {
		t.Error("config should default to non-nil")
	}
}

func TestBuilder_MissingName(t *testing.T) {
	_, err := NewBuilder("", "1.0").Build()
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestBuilder_MissingVersion(t *testing.T) {
	_, err := NewBuilder("test", "").Build()
	if err == nil {
		t.Fatal("expected error for empty version")
	}
}

func TestBuilder_WithConfig(t *testing.T) {
	cfg := config.Default()
	cfg.Server.Name = "custom"
	srv, err := NewBuilder("test", "1.0").WithConfig(cfg).Build()
	if err != nil {
		t.Fatal(err)
	}
	if srv.cfg.Server.Name != "custom" {
		t.Errorf("config.server.name = %q, want %q", srv.cfg.Server.Name, "custom")
	}
}

func TestBuilder_WithCapabilities(t *testing.T) {
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}
	srv, err := NewBuilder("test", "1.0").WithCapabilities(caps).Build()
	if err != nil {
		t.Fatal(err)
	}
	if srv.capabilities.Tools == nil || !srv.capabilities.Tools.ListChanged {
		t.Error("expected tools capability with list_changed=true")
	}
}

func TestBuilder_RegistersHandler(t *testing.T) {
	h := func(ctx context.Context, params json.RawMessage) (any, error) {
		return nil, nil
	}
	srv, err := NewBuilder("test", "1.0").
		Handle("custom/method", h).
		Build()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := srv.handlers["custom/method"]; !ok {
		t.Error("handler not registered")
	}
}

func TestBuilder_PingHandlerRegisteredByDefault(t *testing.T) {
	srv, err := NewBuilder("test", "1.0").Build()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := srv.handlers[protocol.MethodPing]; !ok {
		t.Error("ping handler should be registered by default")
	}
}

// ─── Lifecycle state tests ──────────────────────────────────────────────────

func TestState_String(t *testing.T) {
	tests := []struct {
		state State
		want  string
	}{
		{StateNew, "new"},
		{StateStarting, "starting"},
		{StateReady, "ready"},
		{StateStopping, "stopping"},
		{StateStopped, "stopped"},
		{State(99), "unknown"},
	}
	for _, tt := range tests {
		got := tt.state.String()
		if got != tt.want {
			t.Errorf("State(%d).String() = %q, want %q", tt.state, got, tt.want)
		}
	}
}

func TestServer_InitialState(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").Build()
	if srv.ServerState() != StateNew {
		t.Errorf("initial state = %v, want %v", srv.ServerState(), StateNew)
	}
}

func TestServer_IsLiveAndIsReady(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").Build()

	// New state
	if srv.IsLive() {
		t.Error("should not be live in new state")
	}
	if srv.IsReady() {
		t.Error("should not be ready in new state")
	}

	// Manually set to Ready
	srv.state.Store(int32(StateReady))
	if !srv.IsLive() {
		t.Error("should be live in ready state")
	}
	if !srv.IsReady() {
		t.Error("should be ready in ready state")
	}

	// Stopping state
	srv.state.Store(int32(StateStopping))
	if !srv.IsLive() {
		t.Error("should be live in stopping state")
	}
	if srv.IsReady() {
		t.Error("should not be ready in stopping state")
	}

	// Stopped state
	srv.state.Store(int32(StateStopped))
	if srv.IsLive() {
		t.Error("should not be live in stopped state")
	}
}

// ─── Startup checks ────────────────────────────────────────────────────────

func TestServer_StartupChecks_Pass(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").
		WithStartupCheck("db", func(ctx context.Context) error { return nil }).
		WithStartupCheck("cache", func(ctx context.Context) error { return nil }).
		Build()

	err := srv.runStartupChecks(context.Background())
	if err != nil {
		t.Errorf("startup checks should pass: %v", err)
	}
}

func TestServer_StartupChecks_Fail(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").
		WithStartupCheck("db", func(ctx context.Context) error {
			return errors.New("connection refused")
		}).
		Build()

	err := srv.runStartupChecks(context.Background())
	if err == nil {
		t.Fatal("expected startup check to fail")
	}
	if !errors.Is(err, errors.Unwrap(err)) && err.Error() == "" {
		t.Error("error should contain checking details")
	}
}

func TestServer_StartupChecks_Empty(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").Build()
	err := srv.runStartupChecks(context.Background())
	if err != nil {
		t.Errorf("empty startup checks should pass: %v", err)
	}
}

// ─── Start without transport ────────────────────────────────────────────────

func TestServer_StartWithoutTransport(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").Build()
	err := srv.Start(context.Background())
	if err == nil {
		t.Fatal("expected error when starting without transport")
	}
}

// ─── Config hot-reload ──────────────────────────────────────────────────────

func TestServer_SetConfig(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").Build()

	var called bool
	srv.OnConfigChange(func(cfg *config.Config) {
		called = true
	})

	newCfg := config.Default()
	newCfg.Logging.Level = "debug"
	srv.SetConfig(newCfg)

	if !called {
		t.Error("OnConfigChange callback not called")
	}
	if srv.Config().Logging.Level != "debug" {
		t.Errorf("config.logging.level = %q, want %q", srv.Config().Logging.Level, "debug")
	}
}

func TestServer_SetConfigWithoutCallback(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").Build()
	// Should not panic when no callback is registered
	srv.SetConfig(config.Default())
}

// ─── Backwards compatibility ────────────────────────────────────────────────

func TestNew_BackwardsCompatible(t *testing.T) {
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}
	srv := New("test", "1.0", WithCapabilities(caps))

	if srv.info.Name != "test" {
		t.Errorf("name = %q, want %q", srv.info.Name, "test")
	}
	if srv.capabilities.Tools == nil {
		t.Error("capabilities should be set")
	}
	if _, ok := srv.handlers[protocol.MethodPing]; !ok {
		t.Error("ping handler should be registered")
	}
}

func TestServer_Handle(t *testing.T) {
	srv := New("test", "1.0")
	h := func(ctx context.Context, params json.RawMessage) (any, error) {
		return "ok", nil
	}
	srv.Handle("test/method", h)

	srv.handlersMu.RLock()
	_, ok := srv.handlers["test/method"]
	srv.handlersMu.RUnlock()

	if !ok {
		t.Error("Handle() did not register handler")
	}
}

// ─── Drain in-flight ────────────────────────────────────────────────────────

func TestServer_DrainInflight_Completes(t *testing.T) {
	cfg := config.Default()
	cfg.Server.ShutdownTimeout = config.Duration{Duration: 5 * time.Second}
	srv, _ := NewBuilder("test", "1.0").WithConfig(cfg).Build()

	// Add some in-flight work
	srv.inflight.Add(2)

	// Complete them async
	go func() {
		time.Sleep(50 * time.Millisecond)
		srv.inflight.Done()
		srv.inflight.Done()
	}()

	start := time.Now()
	srv.drainInflight()
	elapsed := time.Since(start)

	if elapsed > 1*time.Second {
		t.Errorf("drain took %v, should complete quickly", elapsed)
	}
}

func TestServer_DrainInflight_Timeout(t *testing.T) {
	cfg := config.Default()
	cfg.Server.ShutdownTimeout = config.Duration{Duration: 100 * time.Millisecond}
	srv, _ := NewBuilder("test", "1.0").WithConfig(cfg).Build()

	// Add work that never completes
	srv.inflight.Add(1)

	start := time.Now()
	srv.drainInflight()
	elapsed := time.Since(start)

	if elapsed < 90*time.Millisecond || elapsed > 500*time.Millisecond {
		t.Errorf("drain timeout took %v, expected ~100ms", elapsed)
	}
}

// ─── Close idempotent ───────────────────────────────────────────────────────

func TestServer_Close_Idempotent(t *testing.T) {
	srv, _ := NewBuilder("test", "1.0").Build()
	// Should not panic
	if err := srv.Close(); err != nil {
		t.Errorf("first Close() error: %v", err)
	}
	if err := srv.Close(); err != nil {
		t.Errorf("second Close() error: %v", err)
	}
}
