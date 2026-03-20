// Package sandbox provides sandboxed execution environments for untrusted tools.
//
// The sandbox system enforces security constraints on tool execution:
//
//   - Resource Limits: Memory usage caps, CPU time limits, output size limits
//   - Filesystem Controls: Read-only roots, allowed/denied path patterns
//   - Network Restrictions: Allow/deny outbound connections by host/port
//   - Execution Policies: Per-tool sandbox configuration with inheritance
//
// The primary integration point is the [Sandbox] interface, which wraps
// tool execution. The [Manager] assigns sandbox policies to tools and
// integrates with the engine's Executor.
//
// Isolation strategies:
//
//   - In-process sandbox (default): Enforces resource tracking and policy
//     checks within the same process using Go runtime controls.
//   - Process isolation (P2): Runs tools in child processes with OS-level
//     resource limits (cgroups, rlimit).
//   - Container isolation (P2): Runs tools inside Docker containers.
package sandbox
