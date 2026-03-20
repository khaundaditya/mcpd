package engine

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/sandbox"
)

// DefaultTimeout is the default per-tool execution timeout.
const DefaultTimeout = 30 * time.Second

// Executor dispatches tool calls to the appropriate tool in the registry.
// It handles input validation, timeout enforcement, and structured errors.
type Executor struct {
	registry       *Registry
	validator      *Validator
	defaultTimeout time.Duration
	toolTimeouts   map[string]time.Duration // per-tool overrides
	sandboxMgr     *sandbox.Manager         // nil = no sandbox
}

// ExecutorOption configures an Executor.
type ExecutorOption func(*Executor)

// WithDefaultTimeout sets the default execution timeout.
func WithDefaultTimeout(d time.Duration) ExecutorOption {
	return func(e *Executor) { e.defaultTimeout = d }
}

// WithToolTimeout sets a per-tool timeout override.
func WithToolTimeout(name string, d time.Duration) ExecutorOption {
	return func(e *Executor) { e.toolTimeouts[name] = d }
}

// WithSandbox sets the sandbox manager for the executor.
// When set, all tool executions are wrapped with sandbox policies.
func WithSandbox(mgr *sandbox.Manager) ExecutorOption {
	return func(e *Executor) { e.sandboxMgr = mgr }
}

// NewExecutor creates a new Executor.
func NewExecutor(registry *Registry, opts ...ExecutorOption) *Executor {
	e := &Executor{
		registry:       registry,
		validator:      NewValidator(),
		defaultTimeout: DefaultTimeout,
		toolTimeouts:   make(map[string]time.Duration),
	}
	for _, opt := range opts {
		opt(e)
	}
	return e
}

// Execute runs a tool by name with the given arguments.
// It validates inputs, enforces timeouts, and returns a structured result.
func (e *Executor) Execute(ctx context.Context, name string, args map[string]any) (*protocol.CallToolResult, error) {
	tool := e.registry.Get(name)
	if tool == nil {
		return nil, &ToolError{
			Code:    ErrToolNotFound,
			Message: fmt.Sprintf("tool %q not found", name),
		}
	}

	// Validate inputs
	if err := e.validator.Validate(tool.Definition(), args); err != nil {
		return nil, &ToolError{
			Code:    ErrInvalidParams,
			Message: err.Error(),
		}
	}

	// Determine timeout
	timeout := e.defaultTimeout
	if t, ok := e.toolTimeouts[name]; ok {
		timeout = t
	}

	// Create timeout context
	execCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	logger := slog.With("tool", name)

	// Execute with panic recovery
	resultCh := make(chan *protocol.CallToolResult, 1)
	errCh := make(chan error, 1)

	go func() {
		defer func() {
			if r := recover(); r != nil {
				errCh <- &ToolError{
					Code:    ErrExecutionFailed,
					Message: fmt.Sprintf("tool %q panicked: %v", name, r),
				}
			}
		}()

		// Wrap execution in sandbox if configured.
		if e.sandboxMgr != nil {
			sb := e.sandboxMgr.SandboxFor(name)
			var result *protocol.CallToolResult
			sandboxErr := sb.Execute(execCtx, func(sctx context.Context) error {
				r, err := tool.Execute(sctx, args)
				if err != nil {
					return err
				}
				result = r
				return nil
			})
			if sandboxErr != nil {
				if sandbox.IsViolationError(sandboxErr) {
					errCh <- &ToolError{
						Code:    ErrSandboxViolation,
						Message: sandboxErr.Error(),
					}
				} else {
					errCh <- sandboxErr
				}
				return
			}
			resultCh <- result
			return
		}

		result, err := tool.Execute(execCtx, args)
		if err != nil {
			errCh <- err
		} else {
			resultCh <- result
		}
	}()

	select {
	case result := <-resultCh:
		logger.Info("tool executed",
			"duration", time.Since(start),
		)
		return result, nil

	case err := <-errCh:
		logger.Error("tool execution failed",
			"duration", time.Since(start),
			"error", err,
		)
		return nil, err

	case <-execCtx.Done():
		if ctx.Err() != nil {
			// Parent context cancelled (client cancellation)
			return nil, &ToolError{
				Code:    ErrCancelled,
				Message: fmt.Sprintf("tool %q cancelled", name),
			}
		}
		// Timeout
		logger.Warn("tool execution timed out",
			"duration", time.Since(start),
			"timeout", timeout,
		)
		return nil, &ToolError{
			Code:    ErrTimeout,
			Message: fmt.Sprintf("tool %q timed out after %s", name, timeout),
		}
	}
}

// ListTools returns the tool definitions from the registry.
func (e *Executor) ListTools(cursor string, pageSize int) ([]protocol.Tool, string) {
	return e.registry.List(cursor, pageSize)
}
