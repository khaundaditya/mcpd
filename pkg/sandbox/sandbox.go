package sandbox

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────────
// Core Interfaces
// ──────────────────────────────────────────────────────────────────────────────

// Sandbox wraps tool execution with security constraints.
type Sandbox interface {
	// Execute runs fn within the sandbox constraints.
	// The method, resource, and args provide context for policy decisions.
	Execute(ctx context.Context, fn func(ctx context.Context) error) error
}

// ──────────────────────────────────────────────────────────────────────────────
// Policy
// ──────────────────────────────────────────────────────────────────────────────

// Policy defines sandbox constraints for tool execution.
type Policy struct {
	// MaxMemoryBytes is the soft memory limit for the execution. 0 = unlimited.
	MaxMemoryBytes int64

	// MaxOutputBytes limits the size of tool output. 0 = unlimited.
	MaxOutputBytes int64

	// MaxDuration overrides the executor timeout. 0 = use executor default.
	MaxDuration time.Duration

	// AllowNetwork controls whether the tool can make outbound connections.
	// When false, all network access is denied (enforced via dialer hook).
	AllowNetwork bool

	// AllowedHosts is a whitelist of hostnames/IPs the tool can connect to.
	// Only effective when AllowNetwork is true. Empty = all hosts allowed.
	AllowedHosts []string

	// DeniedHosts is a blacklist of hostnames/IPs. Evaluated after AllowedHosts.
	DeniedHosts []string

	// AllowedPorts restricts which ports the tool can connect to.
	// Empty = all ports allowed.
	AllowedPorts []int

	// FilesystemPolicy controls file access.
	Filesystem *FilesystemPolicy

	// MaxGoroutines limits the number of goroutines a tool can spawn.
	// 0 = unlimited.
	MaxGoroutines int
}

// FilesystemPolicy controls filesystem access for sandboxed tools.
type FilesystemPolicy struct {
	// ReadOnly prevents any write operations. Default: false.
	ReadOnly bool

	// AllowedPaths are path prefixes the tool can access.
	// Empty = all paths allowed (subject to ReadOnly).
	AllowedPaths []string

	// DeniedPaths are path prefixes the tool cannot access.
	// Evaluated after AllowedPaths. Common: /etc, /proc, /sys.
	DeniedPaths []string

	// AllowTempDir allows access to the system temp directory.
	AllowTempDir bool
}

// DefaultPolicy returns a restrictive default policy suitable for untrusted tools.
func DefaultPolicy() *Policy {
	return &Policy{
		MaxMemoryBytes: 256 << 20, // 256MB
		MaxOutputBytes: 1 << 20,   // 1MB
		MaxDuration:    30 * time.Second,
		AllowNetwork:   false,
		MaxGoroutines:  100,
		Filesystem: &FilesystemPolicy{
			ReadOnly: true,
			DeniedPaths: []string{
				"/etc", "/proc", "/sys", "/dev",
				"C:\\Windows", "C:\\Program Files",
			},
			AllowTempDir: true,
		},
	}
}

// Unrestricted returns a fully permissive policy for trusted tools.
func Unrestricted() *Policy {
	return &Policy{
		AllowNetwork: true,
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Policy Sandbox Implementation
// ──────────────────────────────────────────────────────────────────────────────

// PolicySandbox enforces a Policy on tool execution.
type PolicySandbox struct {
	policy *Policy
	logger *slog.Logger
}

// NewPolicySandbox creates a sandbox that enforces the given policy.
func NewPolicySandbox(policy *Policy, logger *slog.Logger) *PolicySandbox {
	if logger == nil {
		logger = slog.Default()
	}
	return &PolicySandbox{policy: policy, logger: logger}
}

// Execute runs fn within the policy constraints.
func (s *PolicySandbox) Execute(ctx context.Context, fn func(ctx context.Context) error) error {
	// Apply duration override.
	if s.policy.MaxDuration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.policy.MaxDuration)
		defer cancel()
	}

	// Inject sandbox context values for policy checks in tool code.
	ctx = withSandboxContext(ctx, s.policy)

	return fn(ctx)
}

// Policy returns the sandbox policy.
func (s *PolicySandbox) Policy() *Policy { return s.policy }

// ──────────────────────────────────────────────────────────────────────────────
// Network Policy Enforcement
// ──────────────────────────────────────────────────────────────────────────────

// NetworkChecker validates network access against a policy.
type NetworkChecker struct {
	policy *Policy
}

// NewNetworkChecker creates a network checker for the given policy.
func NewNetworkChecker(policy *Policy) *NetworkChecker {
	return &NetworkChecker{policy: policy}
}

// CheckConnect determines if a connection to addr is allowed.
// addr is in the form "host:port" or "host".
func (nc *NetworkChecker) CheckConnect(addr string) error {
	if !nc.policy.AllowNetwork {
		return &ViolationError{
			Type:    ViolationNetwork,
			Message: fmt.Sprintf("network access denied: connection to %s blocked by sandbox policy", addr),
		}
	}

	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
		portStr = ""
	}

	// Check allowed hosts.
	if len(nc.policy.AllowedHosts) > 0 {
		if !matchHost(host, nc.policy.AllowedHosts) {
			return &ViolationError{
				Type:    ViolationNetwork,
				Message: fmt.Sprintf("network access denied: host %q not in allowed list", host),
			}
		}
	}

	// Check denied hosts.
	if matchHost(host, nc.policy.DeniedHosts) {
		return &ViolationError{
			Type:    ViolationNetwork,
			Message: fmt.Sprintf("network access denied: host %q is in denied list", host),
		}
	}

	// Check allowed ports.
	if len(nc.policy.AllowedPorts) > 0 && portStr != "" {
		port := 0
		if _, err := fmt.Sscanf(portStr, "%d", &port); err == nil && port > 0 && !containsInt(nc.policy.AllowedPorts, port) {
			return &ViolationError{
				Type:    ViolationNetwork,
				Message: fmt.Sprintf("network access denied: port %d not in allowed list", port),
			}
		}
	}

	return nil
}

// SandboxDialer returns a net.Dialer-compatible function that enforces network policy.
func (nc *NetworkChecker) SandboxDialer(base *net.Dialer) func(ctx context.Context, network, addr string) (net.Conn, error) {
	if base == nil {
		base = &net.Dialer{Timeout: 30 * time.Second}
	}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if err := nc.CheckConnect(addr); err != nil {
			return nil, err
		}
		return base.DialContext(ctx, network, addr)
	}
}

// ──────────────────────────────────────────────────────────────────────────────
// Filesystem Policy Enforcement
// ──────────────────────────────────────────────────────────────────────────────

// FilesystemChecker validates filesystem access against a policy.
type FilesystemChecker struct {
	policy *FilesystemPolicy
}

// NewFilesystemChecker creates a filesystem checker for the given policy.
func NewFilesystemChecker(policy *FilesystemPolicy) *FilesystemChecker {
	return &FilesystemChecker{policy: policy}
}

// CheckRead determines if reading a path is allowed.
func (fc *FilesystemChecker) CheckRead(path string) error {
	return fc.checkAccess(path, "read")
}

// CheckWrite determines if writing to a path is allowed.
func (fc *FilesystemChecker) CheckWrite(path string) error {
	if fc.policy.ReadOnly {
		return &ViolationError{
			Type:    ViolationFilesystem,
			Message: fmt.Sprintf("filesystem access denied: write to %q blocked (read-only sandbox)", path),
		}
	}
	return fc.checkAccess(path, "write")
}

func (fc *FilesystemChecker) checkAccess(path, op string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return &ViolationError{
			Type:    ViolationFilesystem,
			Message: fmt.Sprintf("filesystem access denied: cannot resolve path %q", path),
		}
	}
	normalized := filepath.Clean(abs)

	// Check allowed paths (if specified, path must match one).
	if len(fc.policy.AllowedPaths) > 0 {
		if !matchPathAbs(normalized, fc.policy.AllowedPaths) {
			return &ViolationError{
				Type:    ViolationFilesystem,
				Message: fmt.Sprintf("filesystem %s denied: %q not in allowed paths", op, path),
			}
		}
	}

	// Check denied paths.
	if matchPathAbs(normalized, fc.policy.DeniedPaths) {
		return &ViolationError{
			Type:    ViolationFilesystem,
			Message: fmt.Sprintf("filesystem %s denied: %q matches denied path", op, path),
		}
	}

	return nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Resource Tracker
// ──────────────────────────────────────────────────────────────────────────────

// ResourceTracker tracks resource usage during tool execution.
type ResourceTracker struct {
	policy       *Policy
	memoryUsed   atomic.Int64
	outputSize   atomic.Int64
	goroutines   atomic.Int32
	startTime    time.Time
	violations   []ViolationError
	violationsMu sync.Mutex
}

// NewResourceTracker creates a tracker for the given policy.
func NewResourceTracker(policy *Policy) *ResourceTracker {
	return &ResourceTracker{
		policy:    policy,
		startTime: time.Now(),
	}
}

// TrackMemory records memory allocation and checks against the limit.
func (rt *ResourceTracker) TrackMemory(bytes int64) error {
	current := rt.memoryUsed.Add(bytes)
	if rt.policy.MaxMemoryBytes > 0 && current > rt.policy.MaxMemoryBytes {
		v := ViolationError{
			Type:    ViolationResource,
			Message: fmt.Sprintf("memory limit exceeded: %d bytes used, limit %d bytes", current, rt.policy.MaxMemoryBytes),
		}
		rt.recordViolation(v)
		return &v
	}
	return nil
}

// TrackOutput records output size and checks against the limit.
func (rt *ResourceTracker) TrackOutput(bytes int64) error {
	current := rt.outputSize.Add(bytes)
	if rt.policy.MaxOutputBytes > 0 && current > rt.policy.MaxOutputBytes {
		v := ViolationError{
			Type:    ViolationResource,
			Message: fmt.Sprintf("output size limit exceeded: %d bytes, limit %d bytes", current, rt.policy.MaxOutputBytes),
		}
		rt.recordViolation(v)
		return &v
	}
	return nil
}

// TrackGoroutine records a goroutine start and checks against the limit.
func (rt *ResourceTracker) TrackGoroutine() error {
	current := rt.goroutines.Add(1)
	if rt.policy.MaxGoroutines > 0 && int(current) > rt.policy.MaxGoroutines {
		rt.goroutines.Add(-1)
		v := ViolationError{
			Type:    ViolationResource,
			Message: fmt.Sprintf("goroutine limit exceeded: %d, limit %d", current, rt.policy.MaxGoroutines),
		}
		rt.recordViolation(v)
		return &v
	}
	return nil
}

// ReleaseGoroutine decrements the goroutine counter.
func (rt *ResourceTracker) ReleaseGoroutine() {
	rt.goroutines.Add(-1)
}

// Stats returns current resource usage.
func (rt *ResourceTracker) Stats() ResourceStats {
	return ResourceStats{
		MemoryUsed: rt.memoryUsed.Load(),
		OutputSize: rt.outputSize.Load(),
		Goroutines: int(rt.goroutines.Load()),
		Duration:   time.Since(rt.startTime),
	}
}

// Violations returns all recorded violations.
func (rt *ResourceTracker) Violations() []ViolationError {
	rt.violationsMu.Lock()
	defer rt.violationsMu.Unlock()
	result := make([]ViolationError, len(rt.violations))
	copy(result, rt.violations)
	return result
}

func (rt *ResourceTracker) recordViolation(v ViolationError) {
	rt.violationsMu.Lock()
	rt.violations = append(rt.violations, v)
	rt.violationsMu.Unlock()
}

// ResourceStats holds current resource usage statistics.
type ResourceStats struct {
	MemoryUsed int64
	OutputSize int64
	Goroutines int
	Duration   time.Duration
}

// ──────────────────────────────────────────────────────────────────────────────
// Sandbox Context
// ──────────────────────────────────────────────────────────────────────────────

type sandboxContextKey struct{}

// withSandboxContext stores the sandbox policy in the context.
func withSandboxContext(ctx context.Context, policy *Policy) context.Context {
	return context.WithValue(ctx, sandboxContextKey{}, policy)
}

// PolicyFromContext retrieves the sandbox policy from the context.
// Returns nil if no sandbox is active.
func PolicyFromContext(ctx context.Context) *Policy {
	if p, ok := ctx.Value(sandboxContextKey{}).(*Policy); ok {
		return p
	}
	return nil
}

type trackerContextKey struct{}

// WithTracker stores a ResourceTracker in the context.
func WithTracker(ctx context.Context, tracker *ResourceTracker) context.Context {
	return context.WithValue(ctx, trackerContextKey{}, tracker)
}

// TrackerFromContext retrieves the ResourceTracker from the context.
func TrackerFromContext(ctx context.Context) *ResourceTracker {
	if t, ok := ctx.Value(trackerContextKey{}).(*ResourceTracker); ok {
		return t
	}
	return nil
}

// ──────────────────────────────────────────────────────────────────────────────
// Helpers
// ──────────────────────────────────────────────────────────────────────────────

func matchHost(host string, patterns []string) bool {
	host = strings.ToLower(host)
	for _, p := range patterns {
		p = strings.ToLower(p)
		if p == host {
			return true
		}
		// Wildcard subdomain matching: *.example.com matches foo.example.com.
		if strings.HasPrefix(p, "*.") && strings.HasSuffix(host, p[1:]) {
			return true
		}
	}
	return false
}

func matchPath(path string, prefixes []string) bool {
	normalized := strings.ToLower(filepath.Clean(path))
	for _, prefix := range prefixes {
		p := strings.ToLower(filepath.Clean(prefix))
		if normalized == p || strings.HasPrefix(normalized, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// matchPathAbs matches an already-absolute normalized path against prefixes,
// resolving each prefix to absolute form first.
func matchPathAbs(absPath string, prefixes []string) bool {
	normalized := strings.ToLower(absPath)
	for _, prefix := range prefixes {
		abs, err := filepath.Abs(prefix)
		if err != nil {
			continue
		}
		p := strings.ToLower(filepath.Clean(abs))
		if normalized == p || strings.HasPrefix(normalized, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func containsInt(slice []int, val int) bool {
	for _, v := range slice {
		if v == val {
			return true
		}
	}
	return false
}
