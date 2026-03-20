package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// testAbs returns an absolute path for a given relative test path.
// This ensures filesystem tests work on both Unix and Windows.
func testAbs(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		panic(err)
	}
	return abs
}

// ──────────────────────────────────────────────────────────────────────────────
// Policy defaults
// ──────────────────────────────────────────────────────────────────────────────

func TestDefaultPolicy(t *testing.T) {
	p := DefaultPolicy()
	if p.MaxMemoryBytes != 256<<20 {
		t.Errorf("MaxMemoryBytes = %d, want %d", p.MaxMemoryBytes, 256<<20)
	}
	if p.MaxOutputBytes != 1<<20 {
		t.Errorf("MaxOutputBytes = %d, want %d", p.MaxOutputBytes, 1<<20)
	}
	if p.AllowNetwork {
		t.Error("DefaultPolicy should not allow network")
	}
	if p.Filesystem == nil || !p.Filesystem.ReadOnly {
		t.Error("DefaultPolicy filesystem should be read-only")
	}
	if p.MaxGoroutines != 100 {
		t.Errorf("MaxGoroutines = %d, want 100", p.MaxGoroutines)
	}
}

func TestUnrestrictedPolicy(t *testing.T) {
	p := Unrestricted()
	if !p.AllowNetwork {
		t.Error("Unrestricted should allow network")
	}
	if p.MaxMemoryBytes != 0 {
		t.Errorf("MaxMemoryBytes = %d, want 0", p.MaxMemoryBytes)
	}
	if p.Filesystem != nil {
		t.Error("Unrestricted should have nil filesystem policy")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// PolicySandbox Execute
// ──────────────────────────────────────────────────────────────────────────────

func TestPolicySandbox_Execute_Success(t *testing.T) {
	sb := NewPolicySandbox(Unrestricted(), nil)
	called := false
	err := sb.Execute(context.Background(), func(ctx context.Context) error {
		called = true
		// Verify sandbox context is set.
		if PolicyFromContext(ctx) == nil {
			t.Error("policy should be in context")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Error("function was not called")
	}
}

func TestPolicySandbox_Execute_Error(t *testing.T) {
	sb := NewPolicySandbox(Unrestricted(), nil)
	want := errors.New("tool failed")
	err := sb.Execute(context.Background(), func(ctx context.Context) error {
		return want
	})
	if err != want {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func TestPolicySandbox_Execute_MaxDuration(t *testing.T) {
	p := &Policy{MaxDuration: 50 * time.Millisecond}
	sb := NewPolicySandbox(p, nil)

	err := sb.Execute(context.Background(), func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
			return nil
		}
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want DeadlineExceeded", err)
	}
}

func TestPolicySandbox_Execute_PreservesParentCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sb := NewPolicySandbox(Unrestricted(), nil)

	cancel() // Cancel before execute.

	err := sb.Execute(ctx, func(ctx context.Context) error {
		return ctx.Err()
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want Canceled", err)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Context helpers
// ──────────────────────────────────────────────────────────────────────────────

func TestPolicyFromContext_Nil(t *testing.T) {
	if PolicyFromContext(context.Background()) != nil {
		t.Error("PolicyFromContext should return nil for unmarked context")
	}
}

func TestTrackerFromContext(t *testing.T) {
	tracker := NewResourceTracker(Unrestricted())
	ctx := WithTracker(context.Background(), tracker)
	got := TrackerFromContext(ctx)
	if got != tracker {
		t.Error("TrackerFromContext returned different tracker")
	}
	if TrackerFromContext(context.Background()) != nil {
		t.Error("TrackerFromContext should return nil for unmarked context")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// NetworkChecker
// ──────────────────────────────────────────────────────────────────────────────

func TestNetworkChecker_NoNetwork(t *testing.T) {
	nc := NewNetworkChecker(&Policy{AllowNetwork: false})
	err := nc.CheckConnect("example.com:443")
	if err == nil {
		t.Fatal("expected error for blocked network")
	}
	ve := AsViolationError(err)
	if ve == nil {
		t.Fatal("expected ViolationError")
	}
	if ve.Type != ViolationNetwork {
		t.Errorf("type = %s, want %s", ve.Type, ViolationNetwork)
	}
}

func TestNetworkChecker_AllowedHosts(t *testing.T) {
	nc := NewNetworkChecker(&Policy{
		AllowNetwork: true,
		AllowedHosts: []string{"api.example.com", "*.internal.co"},
	})

	tests := []struct {
		addr    string
		wantErr bool
	}{
		{"api.example.com:443", false},
		{"svc.internal.co:8080", false},
		{"evil.com:80", true},
		{"api.example.com:80", false}, // Different port, same host.
	}

	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			err := nc.CheckConnect(tt.addr)
			if (err != nil) != tt.wantErr {
				t.Errorf("CheckConnect(%q) error = %v, wantErr = %v", tt.addr, err, tt.wantErr)
			}
		})
	}
}

func TestNetworkChecker_DeniedHosts(t *testing.T) {
	nc := NewNetworkChecker(&Policy{
		AllowNetwork: true,
		DeniedHosts:  []string{"evil.com", "*.malware.org"},
	})

	tests := []struct {
		addr    string
		wantErr bool
	}{
		{"good.com:443", false},
		{"evil.com:80", true},
		{"sub.malware.org:443", true},
	}

	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			err := nc.CheckConnect(tt.addr)
			if (err != nil) != tt.wantErr {
				t.Errorf("CheckConnect(%q) error = %v, wantErr = %v", tt.addr, err, tt.wantErr)
			}
		})
	}
}

func TestNetworkChecker_AllowedPorts(t *testing.T) {
	nc := NewNetworkChecker(&Policy{
		AllowNetwork: true,
		AllowedPorts: []int{80, 443},
	})

	tests := []struct {
		addr    string
		wantErr bool
	}{
		{"example.com:443", false},
		{"example.com:80", false},
		{"example.com:8080", true},
	}

	for _, tt := range tests {
		t.Run(tt.addr, func(t *testing.T) {
			err := nc.CheckConnect(tt.addr)
			if (err != nil) != tt.wantErr {
				t.Errorf("CheckConnect(%q) error = %v, wantErr = %v", tt.addr, err, tt.wantErr)
			}
		})
	}
}

func TestNetworkChecker_SandboxDialer(t *testing.T) {
	nc := NewNetworkChecker(&Policy{AllowNetwork: false})

	dialer := nc.SandboxDialer(nil)
	_, err := dialer(context.Background(), "tcp", "example.com:443")
	if err == nil {
		t.Fatal("expected dial error for blocked network")
	}
	if !IsViolationError(err) {
		t.Errorf("expected ViolationError, got %T: %v", err, err)
	}
}

func TestNetworkChecker_SandboxDialer_Allowed(t *testing.T) {
	// Start a local listener to verify that allowed connections succeed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	nc := NewNetworkChecker(&Policy{AllowNetwork: true})
	dialer := nc.SandboxDialer(&net.Dialer{Timeout: time.Second})

	conn, err := dialer(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatalf("dial error: %v", err)
	}
	conn.Close()
}

// ──────────────────────────────────────────────────────────────────────────────
// FilesystemChecker
// ──────────────────────────────────────────────────────────────────────────────

func TestFilesystemChecker_ReadOnly(t *testing.T) {
	fc := NewFilesystemChecker(&FilesystemPolicy{ReadOnly: true})

	tmpFile := filepath.Join(os.TempDir(), "test.txt")

	// Reads should succeed.
	if err := fc.CheckRead(tmpFile); err != nil {
		t.Errorf("CheckRead should succeed: %v", err)
	}

	// Writes should fail.
	err := fc.CheckWrite(tmpFile)
	if err == nil {
		t.Fatal("expected error for write in read-only sandbox")
	}
	ve := AsViolationError(err)
	if ve == nil || ve.Type != ViolationFilesystem {
		t.Errorf("expected filesystem violation, got %v", err)
	}
}

func TestFilesystemChecker_AllowedPaths(t *testing.T) {
	// Use absolute paths that work cross-platform.
	allowed1 := testAbs("testdata/project")
	allowed2 := os.TempDir()
	outsideDir := testAbs("testdata/other")
	etcDir := testAbs("testdata/forbidden")

	fc := NewFilesystemChecker(&FilesystemPolicy{
		AllowedPaths: []string{allowed1, allowed2},
	})

	tests := []struct {
		path    string
		wantErr bool
	}{
		{filepath.Join(allowed1, "file.txt"), false},
		{allowed1, false},
		{filepath.Join(allowed2, "scratch.txt"), false},
		{filepath.Join(etcDir, "passwd"), true},
		{outsideDir, true},
	}

	for _, tt := range tests {
		t.Run(filepath.Base(tt.path), func(t *testing.T) {
			err := fc.CheckRead(tt.path)
			if (err != nil) != tt.wantErr {
				t.Errorf("CheckRead(%q) error = %v, wantErr = %v", tt.path, err, tt.wantErr)
			}
		})
	}
}

func TestFilesystemChecker_DeniedPaths(t *testing.T) {
	denied1 := testAbs("testdata/secrets")
	denied2 := testAbs("testdata/proc")
	safeDir := testAbs("testdata/safe")

	fc := NewFilesystemChecker(&FilesystemPolicy{
		DeniedPaths: []string{denied1, denied2},
	})

	tests := []struct {
		path    string
		wantErr bool
	}{
		{filepath.Join(safeDir, "file.txt"), false},
		{filepath.Join(denied1, "passwd"), true},
		{filepath.Join(denied2, "self", "stat"), true},
		{os.TempDir(), false},
	}

	for _, tt := range tests {
		t.Run(filepath.Base(tt.path), func(t *testing.T) {
			err := fc.CheckRead(tt.path)
			if (err != nil) != tt.wantErr {
				t.Errorf("CheckRead(%q) error = %v, wantErr = %v", tt.path, err, tt.wantErr)
			}
		})
	}
}

func TestFilesystemChecker_CombinedPolicy(t *testing.T) {
	dataDir := testAbs("testdata/data")
	secretDir := testAbs("testdata/data/secret")
	outsideDir := testAbs("testdata/outside")

	fc := NewFilesystemChecker(&FilesystemPolicy{
		ReadOnly:     true,
		AllowedPaths: []string{dataDir},
		DeniedPaths:  []string{secretDir},
	})

	// Read from dataDir → OK.
	if err := fc.CheckRead(filepath.Join(dataDir, "file.txt")); err != nil {
		t.Errorf("CheckRead data/file.txt: %v", err)
	}

	// Read from secretDir → denied.
	if err := fc.CheckRead(filepath.Join(secretDir, "key.pem")); err == nil {
		t.Error("CheckRead data/secret/key.pem should fail")
	}

	// Write anywhere → denied (read-only).
	if err := fc.CheckWrite(filepath.Join(dataDir, "output.txt")); err == nil {
		t.Error("CheckWrite should fail in read-only")
	}

	// Read outside dataDir → denied (not in AllowedPaths).
	if err := fc.CheckRead(filepath.Join(outsideDir, "passwd")); err == nil {
		t.Error("CheckRead outside/passwd should fail")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// ResourceTracker
// ──────────────────────────────────────────────────────────────────────────────

func TestResourceTracker_Memory(t *testing.T) {
	tracker := NewResourceTracker(&Policy{MaxMemoryBytes: 1000})

	// Under limit.
	if err := tracker.TrackMemory(500); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Under limit (total 900).
	if err := tracker.TrackMemory(400); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Over limit (total 1100).
	err := tracker.TrackMemory(200)
	if err == nil {
		t.Fatal("expected memory limit error")
	}
	if !IsViolationError(err) {
		t.Errorf("expected ViolationError, got %T", err)
	}

	stats := tracker.Stats()
	if stats.MemoryUsed != 1100 {
		t.Errorf("MemoryUsed = %d, want 1100", stats.MemoryUsed)
	}
}

func TestResourceTracker_Output(t *testing.T) {
	tracker := NewResourceTracker(&Policy{MaxOutputBytes: 100})

	if err := tracker.TrackOutput(50); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	err := tracker.TrackOutput(60)
	if err == nil {
		t.Fatal("expected output limit error")
	}
	ve := AsViolationError(err)
	if ve == nil || ve.Type != ViolationResource {
		t.Errorf("expected resource violation, got %v", err)
	}
}

func TestResourceTracker_Goroutines(t *testing.T) {
	tracker := NewResourceTracker(&Policy{MaxGoroutines: 2})

	// First two goroutines OK.
	if err := tracker.TrackGoroutine(); err != nil {
		t.Fatalf("goroutine 1: %v", err)
	}
	if err := tracker.TrackGoroutine(); err != nil {
		t.Fatalf("goroutine 2: %v", err)
	}

	// Third exceeds limit.
	err := tracker.TrackGoroutine()
	if err == nil {
		t.Fatal("expected goroutine limit error")
	}

	// Release one. Counter back to 1.
	tracker.ReleaseGoroutine()

	// Now should succeed again.
	if err := tracker.TrackGoroutine(); err != nil {
		t.Fatalf("goroutine after release: %v", err)
	}

	stats := tracker.Stats()
	if stats.Goroutines != 2 {
		t.Errorf("Goroutines = %d, want 2", stats.Goroutines)
	}
}

func TestResourceTracker_Unlimited(t *testing.T) {
	// 0 limits = unlimited.
	tracker := NewResourceTracker(&Policy{})

	if err := tracker.TrackMemory(1 << 30); err != nil {
		t.Errorf("should not limit memory: %v", err)
	}
	if err := tracker.TrackOutput(1 << 30); err != nil {
		t.Errorf("should not limit output: %v", err)
	}
	if err := tracker.TrackGoroutine(); err != nil {
		t.Errorf("should not limit goroutines: %v", err)
	}
}

func TestResourceTracker_Violations(t *testing.T) {
	tracker := NewResourceTracker(&Policy{MaxMemoryBytes: 10, MaxOutputBytes: 10})

	tracker.TrackMemory(20)
	tracker.TrackOutput(20)

	violations := tracker.Violations()
	if len(violations) != 2 {
		t.Fatalf("len(violations) = %d, want 2", len(violations))
	}
}

func TestResourceTracker_Concurrent(t *testing.T) {
	tracker := NewResourceTracker(&Policy{MaxMemoryBytes: 1 << 30})
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tracker.TrackMemory(100)
		}()
	}
	wg.Wait()

	stats := tracker.Stats()
	if stats.MemoryUsed != 10000 {
		t.Errorf("MemoryUsed = %d, want 10000", stats.MemoryUsed)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Manager
// ──────────────────────────────────────────────────────────────────────────────

func TestManager_DefaultPolicy(t *testing.T) {
	mgr := NewManager()
	sb := mgr.SandboxFor("any_tool")
	ps, ok := sb.(*PolicySandbox)
	if !ok {
		t.Fatalf("expected *PolicySandbox, got %T", sb)
	}
	if !ps.Policy().AllowNetwork {
		t.Error("default manager should use unrestricted policy")
	}
}

func TestManager_CustomDefault(t *testing.T) {
	p := DefaultPolicy()
	mgr := NewManager(WithDefaultPolicy(p))
	sb := mgr.SandboxFor("any_tool")
	ps := sb.(*PolicySandbox)
	if ps.Policy() != p {
		t.Error("should return the custom default policy")
	}
}

func TestManager_ToolOverride(t *testing.T) {
	defPolicy := Unrestricted()
	toolPolicy := DefaultPolicy()

	mgr := NewManager(
		WithDefaultPolicy(defPolicy),
		WithToolPolicy("dangerous_tool", toolPolicy),
	)

	// Default tool uses unrestricted.
	sb := mgr.SandboxFor("safe_tool")
	ps := sb.(*PolicySandbox)
	if ps.Policy() != defPolicy {
		t.Error("safe_tool should use default policy")
	}

	// Overridden tool uses restricted.
	sb = mgr.SandboxFor("dangerous_tool")
	ps = sb.(*PolicySandbox)
	if ps.Policy() != toolPolicy {
		t.Error("dangerous_tool should use its override policy")
	}
}

func TestManager_RuntimeUpdate(t *testing.T) {
	mgr := NewManager()

	p := DefaultPolicy()
	mgr.SetToolPolicy("tool_a", p)
	if mgr.PolicyFor("tool_a") != p {
		t.Error("PolicyFor should return the set policy")
	}

	mgr.RemoveToolPolicy("tool_a")
	if mgr.PolicyFor("tool_a") != mgr.PolicyFor("nonexistent") {
		t.Error("after removal, tool should fall back to default")
	}

	newDefault := DefaultPolicy()
	mgr.SetDefaultPolicy(newDefault)
	if mgr.PolicyFor("any") != newDefault {
		t.Error("SetDefaultPolicy should update")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// ViolationError
// ──────────────────────────────────────────────────────────────────────────────

func TestViolationError(t *testing.T) {
	ve := &ViolationError{Type: ViolationNetwork, Message: "blocked"}
	if ve.Error() != "sandbox violation (network): blocked" {
		t.Errorf("Error() = %q", ve.Error())
	}

	if !IsViolationError(ve) {
		t.Error("IsViolationError should return true")
	}
	if IsViolationError(errors.New("other")) {
		t.Error("IsViolationError should return false for non-ViolationError")
	}

	got := AsViolationError(ve)
	if got != ve {
		t.Error("AsViolationError should return the error")
	}
	if AsViolationError(errors.New("other")) != nil {
		t.Error("AsViolationError should return nil for non-ViolationError")
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// matchHost helper
// ──────────────────────────────────────────────────────────────────────────────

func TestMatchHost(t *testing.T) {
	tests := []struct {
		host     string
		patterns []string
		want     bool
	}{
		{"example.com", []string{"example.com"}, true},
		{"Example.COM", []string{"example.com"}, true}, // case insensitive
		{"sub.example.com", []string{"*.example.com"}, true},
		{"example.com", []string{"*.example.com"}, false}, // wildcard requires subdomain
		{"deep.sub.example.com", []string{"*.example.com"}, true},
		{"evil.com", []string{"example.com"}, false},
	}

	for _, tt := range tests {
		name := fmt.Sprintf("%s_%v", tt.host, tt.patterns)
		t.Run(name, func(t *testing.T) {
			got := matchHost(tt.host, tt.patterns)
			if got != tt.want {
				t.Errorf("matchHost(%q, %v) = %v, want %v", tt.host, tt.patterns, got, tt.want)
			}
		})
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Integration: sandbox wrapping tool execution
// ──────────────────────────────────────────────────────────────────────────────

func TestPolicySandbox_Integration_NetworkBlock(t *testing.T) {
	p := &Policy{
		AllowNetwork: false,
		MaxDuration:  5 * time.Second,
	}
	sb := NewPolicySandbox(p, nil)

	err := sb.Execute(context.Background(), func(ctx context.Context) error {
		// Check the policy from context.
		pol := PolicyFromContext(ctx)
		if pol == nil {
			return errors.New("no policy in context")
		}
		nc := NewNetworkChecker(pol)
		return nc.CheckConnect("evil.com:443")
	})

	if err == nil {
		t.Fatal("expected network violation")
	}
	if !IsViolationError(err) {
		t.Errorf("expected ViolationError, got %T: %v", err, err)
	}
}

func TestPolicySandbox_Integration_FilesystemBlock(t *testing.T) {
	safeDir := testAbs("testdata/safe")
	secretDir := testAbs("testdata/safe/secret")

	p := &Policy{
		Filesystem: &FilesystemPolicy{
			ReadOnly:     true,
			AllowedPaths: []string{safeDir},
			DeniedPaths:  []string{secretDir},
		},
	}
	sb := NewPolicySandbox(p, nil)

	err := sb.Execute(context.Background(), func(ctx context.Context) error {
		pol := PolicyFromContext(ctx)
		fc := NewFilesystemChecker(pol.Filesystem)
		// Read from allowed path = OK.
		if err := fc.CheckRead(filepath.Join(safeDir, "data.txt")); err != nil {
			return fmt.Errorf("should allow read: %w", err)
		}
		// Read from denied subpath = blocked.
		return fc.CheckRead(filepath.Join(secretDir, "key.pem"))
	})

	if err == nil {
		t.Fatal("expected filesystem violation")
	}
	if !IsViolationError(err) {
		t.Errorf("expected ViolationError, got %T: %v", err, err)
	}
}

func TestPolicySandbox_Integration_ResourceTracking(t *testing.T) {
	p := &Policy{MaxOutputBytes: 100}
	sb := NewPolicySandbox(p, nil)

	err := sb.Execute(context.Background(), func(ctx context.Context) error {
		pol := PolicyFromContext(ctx)
		tracker := NewResourceTracker(pol)
		ctx = WithTracker(ctx, tracker)

		// Under limit.
		if err := tracker.TrackOutput(50); err != nil {
			return err
		}

		// Over limit.
		return tracker.TrackOutput(60)
	})

	if err == nil {
		t.Fatal("expected resource violation")
	}
	if !IsViolationError(err) {
		t.Errorf("expected ViolationError, got %T: %v", err, err)
	}
}
