package authz

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// Standard authorization errors.
var (
	// ErrDenied means the request was explicitly denied by policy.
	ErrDenied = errors.New("authz: access denied")

	// ErrNoPolicy means no policy matched the request (deny-by-default).
	ErrNoPolicy = errors.New("authz: no matching policy")
)

// Decision represents the outcome of a policy evaluation.
type Decision int

const (
	// Deny explicitly denies access.
	Deny Decision = iota
	// Allow explicitly allows access.
	Allow
	// Abstain means the engine has no opinion (pass to next engine).
	Abstain
)

// String returns the string representation of a Decision.
func (d Decision) String() string {
	switch d {
	case Deny:
		return "deny"
	case Allow:
		return "allow"
	case Abstain:
		return "abstain"
	default:
		return "unknown"
	}
}

// Action represents the type of operation being authorized.
type Action string

const (
	ActionToolCall  Action = "tools/call"
	ActionToolList  Action = "tools/list"
	ActionResRead   Action = "resources/read"
	ActionResList   Action = "resources/list"
	ActionPromptGet Action = "prompts/get"
	ActionPromptLst Action = "prompts/list"
)

// Request is the authorization request evaluated by the policy engine.
type Request struct {
	// Identity is the authenticated principal making the request.
	Identity *auth.Identity

	// Action is the operation being performed (e.g. "tools/call").
	Action Action

	// Resource is the specific resource (e.g. tool name, resource URI).
	Resource string

	// Attributes are additional request-scoped attributes for ABAC evaluation.
	Attributes map[string]any

	// Time is when the request is being made (for time-based policies).
	Time time.Time

	// ClientIP is the client's IP address (for IP-based policies).
	ClientIP string

	// SessionID is the MCP session ID.
	SessionID string
}

// Result is the outcome of a policy evaluation.
type Result struct {
	// Decision is the access decision.
	Decision Decision

	// Reason explains why the decision was made.
	Reason string

	// MatchedPolicy identifies which policy or rule matched.
	MatchedPolicy string
}

// PolicyEngine evaluates authorization policies.
//
// Implementations must be safe for concurrent use.
type PolicyEngine interface {
	// Evaluate checks whether the given request should be allowed.
	Evaluate(ctx context.Context, req *Request) (*Result, error)

	// Name returns the engine's identifier (e.g. "rbac", "abac").
	Name() string
}

// ChainEngine chains multiple policy engines, returning the first non-Abstain decision.
// If all engines abstain, the result is deny-by-default.
type ChainEngine struct {
	engines []PolicyEngine
}

// NewChainEngine creates a policy engine that chains multiple engines.
// Engines are evaluated in order. The first non-Abstain decision wins.
// If all engines abstain, access is denied (deny-by-default).
func NewChainEngine(engines ...PolicyEngine) *ChainEngine {
	return &ChainEngine{engines: engines}
}

// Name returns "chain".
func (c *ChainEngine) Name() string { return "chain" }

// Evaluate runs each engine in order until a definitive decision is reached.
func (c *ChainEngine) Evaluate(ctx context.Context, req *Request) (*Result, error) {
	for _, eng := range c.engines {
		result, err := eng.Evaluate(ctx, req)
		if err != nil {
			return nil, fmt.Errorf("engine %s: %w", eng.Name(), err)
		}
		if result.Decision != Abstain {
			return result, nil
		}
	}
	// Deny-by-default: no engine made a definitive decision
	return &Result{
		Decision:      Deny,
		Reason:        "no policy matched (deny-by-default)",
		MatchedPolicy: "default-deny",
	}, nil
}

// AllowAll is a policy engine that allows everything.
// Useful for development/testing or as a fallback.
type AllowAll struct{}

func (AllowAll) Name() string { return "allow-all" }
func (AllowAll) Evaluate(_ context.Context, _ *Request) (*Result, error) {
	return &Result{
		Decision:      Allow,
		Reason:        "allow-all policy",
		MatchedPolicy: "allow-all",
	}, nil
}

// DenyAll is a policy engine that denies everything.
type DenyAll struct{}

func (DenyAll) Name() string { return "deny-all" }
func (DenyAll) Evaluate(_ context.Context, _ *Request) (*Result, error) {
	return &Result{
		Decision:      Deny,
		Reason:        "deny-all policy",
		MatchedPolicy: "deny-all",
	}, nil
}
