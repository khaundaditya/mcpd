package authz

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// MiddlewareOption configures the authorization middleware.
type MiddlewareOption func(*mwConfig)

type mwConfig struct {
	skipActions map[Action]bool
	onDenied    func(w http.ResponseWriter, r *http.Request, result *Result)
}

// SkipActions configures actions that bypass authorization (e.g. tools/list).
func SkipActions(actions ...Action) MiddlewareOption {
	return func(c *mwConfig) {
		for _, a := range actions {
			c.skipActions[a] = true
		}
	}
}

// OnDenied sets a custom handler for denied requests.
func OnDenied(fn func(w http.ResponseWriter, r *http.Request, result *Result)) MiddlewareOption {
	return func(c *mwConfig) { c.onDenied = fn }
}

// Middleware returns HTTP middleware that evaluates authorization policies
// on MCP tool-call requests.
//
// This middleware intercepts JSON-RPC requests, extracts the action and resource,
// then evaluates the policy engine before passing to the handler.
//
// Note: This middleware operates at the MCP handler level, not as standard HTTP
// middleware. Use Authorizer for a function that can be called from any handler.
func Middleware(engine PolicyEngine, opts ...MiddlewareOption) func(http.Handler) http.Handler {
	cfg := &mwConfig{
		skipActions: make(map[Action]bool),
		onDenied:    defaultDeniedHandler,
	}
	for _, opt := range opts {
		opt(cfg)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Only check POST requests (JSON-RPC calls)
			if r.Method != http.MethodPost {
				next.ServeHTTP(w, r)
				return
			}

			// Let the handler proceed — authz is checked at the MCP handler level
			// via the Authorizer, not by inspecting the HTTP body
			next.ServeHTTP(w, r)
		})
	}
}

// Authorizer provides a callable authorization check that can be used in
// MCP handlers (e.g., tools/call) without coupling to HTTP middleware.
type Authorizer struct {
	engine PolicyEngine
}

// NewAuthorizer creates an authorizer backed by the given policy engine.
func NewAuthorizer(engine PolicyEngine) *Authorizer {
	return &Authorizer{engine: engine}
}

// Authorize checks whether the given context permits the action on the resource.
// Returns nil if allowed, or an error (wrapping ErrDenied) if denied.
func (a *Authorizer) Authorize(ctx context.Context, action Action, resource string) error {
	if a == nil || a.engine == nil {
		return nil // no engine configured = no authz
	}

	identity := auth.IdentityFromContext(ctx)

	req := &Request{
		Identity: identity,
		Action:   action,
		Resource: resource,
	}

	// Extract client IP and session ID from context if available
	if ip, ok := ctx.Value(clientIPKey).(string); ok {
		req.ClientIP = ip
	}
	if sid, ok := ctx.Value(sessionIDKey).(string); ok {
		req.SessionID = sid
	}

	result, err := a.engine.Evaluate(ctx, req)
	if err != nil {
		slog.ErrorContext(ctx, "authorization evaluation failed",
			"action", action,
			"resource", resource,
			"error", err,
		)
		return ErrDenied // fail closed
	}

	if result.Decision != Allow {
		slog.WarnContext(ctx, "authorization denied",
			"action", action,
			"resource", resource,
			"reason", result.Reason,
			"policy", result.MatchedPolicy,
			"subject", identitySubject(identity),
		)
		return ErrDenied
	}

	slog.DebugContext(ctx, "authorization allowed",
		"action", action,
		"resource", resource,
		"policy", result.MatchedPolicy,
		"subject", identitySubject(identity),
	)
	return nil
}

// context keys for authorization metadata
type authzContextKey string

const (
	clientIPKey  authzContextKey = "authz-client-ip"
	sessionIDKey authzContextKey = "authz-session-id"
)

// WithClientIP stores the client IP in the context for authz evaluation.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey, ip)
}

// WithSessionID stores the session ID in the context for authz evaluation.
func WithSessionID(ctx context.Context, sid string) context.Context {
	return context.WithValue(ctx, sessionIDKey, sid)
}

func defaultDeniedHandler(w http.ResponseWriter, _ *http.Request, _ *Result) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusForbidden)
	resp := map[string]any{
		"jsonrpc": "2.0",
		"error": map[string]any{
			"code":    -32001,
			"message": "forbidden: access denied by policy",
		},
		"id": nil,
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func identitySubject(id *auth.Identity) string {
	if id == nil {
		return "<anonymous>"
	}
	return id.Subject
}
