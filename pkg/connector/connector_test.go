package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/resilience"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Credential Store
// ═══════════════════════════════════════════════════════════════════════════════

func TestEnvCredentialStore(t *testing.T) {
	store := NewEnvCredentialStore(map[string]string{"KEY1": "val1"})

	v, err := store.Get("KEY1")
	if err != nil || v != "val1" {
		t.Errorf("Get(KEY1) = %q, %v", v, err)
	}

	_, err = store.Get("MISSING")
	if err == nil {
		t.Error("expected error for missing key")
	}

	store.Set("KEY2", "val2")
	v, err = store.Get("KEY2")
	if err != nil || v != "val2" {
		t.Errorf("Get(KEY2) = %q, %v", v, err)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Registry
// ═══════════════════════════════════════════════════════════════════════════════

type stubConnector struct {
	name      string
	initErr   error
	healthErr error
	closeErr  error
}

func (s *stubConnector) Name() string                   { return s.name }
func (s *stubConnector) Init(_ context.Context) error   { return s.initErr }
func (s *stubConnector) Health(_ context.Context) error { return s.healthErr }
func (s *stubConnector) Close() error                   { return s.closeErr }

func TestRegistry_RegisterAndGet(t *testing.T) {
	reg := NewRegistry()
	c := &stubConnector{name: "test"}

	if err := reg.Register(c); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if reg.Count() != 1 {
		t.Errorf("Count = %d", reg.Count())
	}
	if got := reg.Get("test"); got == nil {
		t.Error("Get returned nil")
	}
	if got := reg.Get("nope"); got != nil {
		t.Error("Get returned non-nil for missing")
	}
}

func TestRegistry_DuplicateRegister(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&stubConnector{name: "a"})
	err := reg.Register(&stubConnector{name: "a"})
	if err == nil {
		t.Error("expected error on duplicate register")
	}
}

func TestRegistry_EmptyName(t *testing.T) {
	reg := NewRegistry()
	err := reg.Register(&stubConnector{name: ""})
	if err == nil {
		t.Error("expected error on empty name")
	}
}

func TestRegistry_All(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&stubConnector{name: "b"})
	reg.Register(&stubConnector{name: "a"})

	all := reg.All()
	if len(all) != 2 {
		t.Fatalf("len = %d", len(all))
	}
	// Insertion order preserved.
	if all[0].Name() != "b" || all[1].Name() != "a" {
		t.Errorf("order = %s, %s", all[0].Name(), all[1].Name())
	}
}

func TestRegistry_InitAll(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&stubConnector{name: "ok"})
	reg.Register(&stubConnector{name: "fail", initErr: fmt.Errorf("boom")})

	err := reg.InitAll(context.Background())
	if err == nil {
		t.Error("expected error from failing connector")
	}
}

func TestRegistry_HealthAll(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&stubConnector{name: "healthy"})
	reg.Register(&stubConnector{name: "sick", healthErr: fmt.Errorf("down")})

	results := reg.HealthAll(context.Background())
	if results["healthy"] != nil {
		t.Errorf("healthy = %v", results["healthy"])
	}
	if results["sick"] == nil {
		t.Error("sick should have error")
	}
}

func TestRegistry_CloseAll(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&stubConnector{name: "a"})
	reg.Register(&stubConnector{name: "b", closeErr: fmt.Errorf("oops")})

	err := reg.CloseAll()
	if err == nil {
		t.Error("expected error from failing close")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Resilient Connector
// ═══════════════════════════════════════════════════════════════════════════════

func TestResilientConnector(t *testing.T) {
	inner := &stubConnector{name: "inner"}
	policy := &resilience.Policy{
		Bulkhead: resilience.NewBulkhead(5),
	}
	rc := NewResilientConnector(inner, policy)

	if rc.Name() != "inner" {
		t.Errorf("Name = %q", rc.Name())
	}
	if rc.Inner() != inner {
		t.Error("Inner() mismatch")
	}
	if rc.Policy() != policy {
		t.Error("Policy() mismatch")
	}

	if err := rc.Init(context.Background()); err != nil {
		t.Errorf("Init: %v", err)
	}
	if err := rc.Health(context.Background()); err != nil {
		t.Errorf("Health: %v", err)
	}
	if err := rc.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// HTTP Connector
// ═══════════════════════════════════════════════════════════════════════════════

func TestHTTPConnector_Init(t *testing.T) {
	c := NewHTTPConnector(HTTPConnectorConfig{Name: "api", BaseURL: "https://example.com"})
	if err := c.Init(context.Background()); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Missing base URL.
	c2 := NewHTTPConnector(HTTPConnectorConfig{Name: "bad"})
	if err := c2.Init(context.Background()); err == nil {
		t.Error("expected error for missing base URL")
	}
}

func TestHTTPConnector_Tools(t *testing.T) {
	c := NewHTTPConnector(HTTPConnectorConfig{Name: "myapi", BaseURL: "https://example.com"})
	tools := c.Tools()
	if len(tools) != 1 {
		t.Fatalf("tools len = %d", len(tools))
	}
	if tools[0].Definition().Name != "myapi_request" {
		t.Errorf("tool name = %q", tools[0].Definition().Name)
	}
}

func TestHTTPConnector_Execute(t *testing.T) {
	// Set up a test HTTP server.
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{
			"method": r.Method,
			"path":   r.URL.Path,
		})
	})
	srv := httptest.NewServer(handler)
	defer srv.Close()

	c := NewHTTPConnector(HTTPConnectorConfig{
		Name:    "test",
		BaseURL: srv.URL,
	})
	c.Init(context.Background())

	tool := c.Tools()[0]
	result, err := tool.Execute(context.Background(), map[string]any{
		"method": "GET",
		"path":   "/hello",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(result.Content) == 0 {
		t.Fatal("empty content")
	}
	text := result.Content[0].Text
	if text == "" {
		t.Error("empty response text")
	}
}

func TestHTTPConnector_MethodNotAllowed(t *testing.T) {
	c := NewHTTPConnector(HTTPConnectorConfig{
		Name:           "test",
		BaseURL:        "https://example.com",
		AllowedMethods: []string{"GET"},
	})
	c.Init(context.Background())

	tool := c.Tools()[0]
	result, err := tool.Execute(context.Background(), map[string]any{
		"method": "DELETE",
		"path":   "/resource",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError for disallowed method")
	}
}

func TestHTTPConnector_ServerError_WithResilience(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal error"))
	}))
	defer srv.Close()

	c := NewHTTPConnector(HTTPConnectorConfig{
		Name:    "retry-test",
		BaseURL: srv.URL,
		Resilience: &resilience.Policy{
			Retry: &resilience.RetryConfig{
				MaxAttempts:    3,
				InitialBackoff: 1, // 1ns — instant for testing
			},
		},
	})
	c.Init(context.Background())

	tool := c.Tools()[0]
	_, _ = tool.Execute(context.Background(), map[string]any{
		"method": "GET",
		"path":   "/fail",
	})

	if calls != 3 {
		t.Errorf("calls = %d, want 3 (should retry on 5xx)", calls)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// FileSystem Connector
// ═══════════════════════════════════════════════════════════════════════════════

func TestFileSystemConnector_Init(t *testing.T) {
	dir := t.TempDir()
	c := NewFileSystemConnector(FileSystemConnectorConfig{
		Name:    "fs",
		RootDir: dir,
	})
	if err := c.Init(context.Background()); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Missing root.
	c2 := NewFileSystemConnector(FileSystemConnectorConfig{Name: "bad"})
	if err := c2.Init(context.Background()); err == nil {
		t.Error("expected error for missing root")
	}
}

func TestFileSystemConnector_Tools_ReadWrite(t *testing.T) {
	dir := t.TempDir()
	c := NewFileSystemConnector(FileSystemConnectorConfig{
		Name:    "fs",
		RootDir: dir,
	})
	c.Init(context.Background())

	tools := c.Tools()
	if len(tools) != 3 {
		t.Fatalf("tools len = %d, want 3 (read, list, write)", len(tools))
	}

	// Write a file.
	for _, tool := range tools {
		if tool.Definition().Name == "fs_write" {
			result, err := tool.Execute(context.Background(), map[string]any{
				"path":    "test.txt",
				"content": "hello world",
			})
			if err != nil {
				t.Fatalf("Write: %v", err)
			}
			if result.IsError {
				t.Errorf("Write error: %s", result.Content[0].Text)
			}
		}
	}

	// Read it back.
	for _, tool := range tools {
		if tool.Definition().Name == "fs_read" {
			result, err := tool.Execute(context.Background(), map[string]any{
				"path": "test.txt",
			})
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if result.Content[0].Text != "hello world" {
				t.Errorf("Read = %q", result.Content[0].Text)
			}
		}
	}

	// List directory.
	for _, tool := range tools {
		if tool.Definition().Name == "fs_list" {
			result, err := tool.Execute(context.Background(), map[string]any{
				"path": ".",
			})
			if err != nil {
				t.Fatalf("List: %v", err)
			}
			if result.Content[0].Text == "" {
				t.Error("empty list result")
			}
		}
	}
}

func TestFileSystemConnector_ReadOnly(t *testing.T) {
	dir := t.TempDir()
	c := NewFileSystemConnector(FileSystemConnectorConfig{
		Name:     "fs",
		RootDir:  dir,
		ReadOnly: true,
	})
	c.Init(context.Background())

	tools := c.Tools()
	if len(tools) != 2 {
		t.Errorf("read-only tools len = %d, want 2 (no write)", len(tools))
	}
	for _, tool := range tools {
		if tool.Definition().Name == "fs_write" {
			t.Error("write tool should not exist in read-only mode")
		}
	}
}

func TestFileSystemConnector_PathEscape(t *testing.T) {
	dir := t.TempDir()
	c := NewFileSystemConnector(FileSystemConnectorConfig{
		Name:    "fs",
		RootDir: dir,
	})
	c.Init(context.Background())

	_, err := c.resolvePath("../../etc/passwd")
	if err == nil {
		t.Error("expected error for path escape")
	}
}

func TestFileSystemConnector_ExtensionFilter(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "allowed.txt"), []byte("ok"), 0644)
	os.WriteFile(filepath.Join(dir, "blocked.exe"), []byte("bad"), 0644)

	c := NewFileSystemConnector(FileSystemConnectorConfig{
		Name:              "fs",
		RootDir:           dir,
		AllowedExtensions: []string{".txt"},
	})
	c.Init(context.Background())

	// Allowed.
	_, err := c.resolvePath("allowed.txt")
	if err != nil {
		t.Errorf("allowed.txt should be accessible: %v", err)
	}

	// Blocked.
	_, err = c.resolvePath("blocked.exe")
	if err == nil {
		t.Error("blocked.exe should not be accessible")
	}
}

func TestFileSystemConnector_MaxFileSize(t *testing.T) {
	dir := t.TempDir()
	// Create a file larger than the limit.
	data := make([]byte, 100)
	os.WriteFile(filepath.Join(dir, "big.txt"), data, 0644)

	c := NewFileSystemConnector(FileSystemConnectorConfig{
		Name:        "fs",
		RootDir:     dir,
		MaxFileSize: 50,
	})
	c.Init(context.Background())

	for _, tool := range c.Tools() {
		if tool.Definition().Name == "fs_read" {
			result, err := tool.Execute(context.Background(), map[string]any{
				"path": "big.txt",
			})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if !result.IsError {
				t.Error("expected error for oversized file")
			}
		}
	}
}
