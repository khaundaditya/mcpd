package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestWatcher_DetectsFileChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	initial := `
server:
  name: before
  address: ":8080"
transport:
  type: http
  path: /mcp
`
	if err := os.WriteFile(path, []byte(initial), 0644); err != nil {
		t.Fatal(err)
	}

	var (
		mu     sync.Mutex
		gotCfg *Config
		gotErr error
		called bool
		callCh = make(chan struct{}, 1)
	)

	w, err := NewWatcher(path, func(cfg *Config, err error) {
		mu.Lock()
		defer mu.Unlock()
		gotCfg = cfg
		gotErr = err
		called = true
		select {
		case callCh <- struct{}{}:
		default:
		}
	}, WithDebounce(50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// Modify the file
	updated := `
server:
  name: after
  address: ":9090"
transport:
  type: http
  path: /mcp
`
	time.Sleep(100 * time.Millisecond) // let watcher settle
	if err := os.WriteFile(path, []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}

	// Wait for callback
	select {
	case <-callCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for watcher callback")
	}

	mu.Lock()
	defer mu.Unlock()

	if !called {
		t.Fatal("callback was not called")
	}
	if gotErr != nil {
		t.Fatalf("callback error: %v", gotErr)
	}
	if gotCfg.Server.Name != "after" {
		t.Errorf("server.name = %q, want %q", gotCfg.Server.Name, "after")
	}
	if gotCfg.Server.Address != ":9090" {
		t.Errorf("server.address = %q, want %q", gotCfg.Server.Address, ":9090")
	}
}

func TestWatcher_InvalidFileReportsError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	valid := `
server:
  name: test
  address: ":8080"
transport:
  type: http
  path: /mcp
`
	if err := os.WriteFile(path, []byte(valid), 0644); err != nil {
		t.Fatal(err)
	}

	var (
		mu     sync.Mutex
		gotErr error
		callCh = make(chan struct{}, 1)
	)

	w, err := NewWatcher(path, func(cfg *Config, err error) {
		mu.Lock()
		defer mu.Unlock()
		gotErr = err
		select {
		case callCh <- struct{}{}:
		default:
		}
	}, WithDebounce(50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	// Write invalid YAML
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(path, []byte("{{invalid"), 0644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-callCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for watcher callback")
	}

	mu.Lock()
	defer mu.Unlock()

	if gotErr == nil {
		t.Error("expected error for invalid YAML, got nil")
	}
}

func TestWatcher_NonexistentFile(t *testing.T) {
	_, err := NewWatcher("/nonexistent/file.yaml", func(*Config, error) {})
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestWatcher_Close(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("server:\n  name: x\n  address: ':8080'\ntransport:\n  type: http\n  path: /mcp\n"), 0644); err != nil {
		t.Fatal(err)
	}

	w, err := NewWatcher(path, func(*Config, error) {}, WithDebounce(50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}

	// Close should not panic and should be idempotent
	if err := w.Close(); err != nil {
		t.Errorf("Close() error: %v", err)
	}
	// Double close
	if err := w.Close(); err != nil {
		t.Errorf("second Close() error: %v", err)
	}
}

func TestWatcher_DebounceCoalesces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	base := "server:\n  name: v%d\n  address: ':8080'\ntransport:\n  type: http\n  path: /mcp\n"
	if err := os.WriteFile(path, []byte("server:\n  name: v0\n  address: ':8080'\ntransport:\n  type: http\n  path: /mcp\n"), 0644); err != nil {
		t.Fatal(err)
	}

	var (
		mu        sync.Mutex
		callCount int
		callCh    = make(chan struct{}, 10)
	)

	w, err := NewWatcher(path, func(cfg *Config, err error) {
		mu.Lock()
		callCount++
		mu.Unlock()
		callCh <- struct{}{}
	}, WithDebounce(200*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	time.Sleep(100 * time.Millisecond) // let watcher settle

	// Write 5 rapid changes within the debounce window
	for i := 1; i <= 5; i++ {
		if err := os.WriteFile(path, []byte(fmt.Sprintf(base, i)), 0644); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Wait for callback(s) — should be coalesced
	select {
	case <-callCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timeout waiting for callback")
	}

	// Wait a bit more to see if more callbacks come
	time.Sleep(500 * time.Millisecond)

	mu.Lock()
	count := callCount
	mu.Unlock()

	// Debounce should coalesce 5 writes into 1-2 callbacks
	if count > 2 {
		t.Errorf("expected 1-2 callbacks (debounced), got %d", count)
	}
}
