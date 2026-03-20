package ratelimit

import (
	"context"
	"strings"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// ScopedLimiter wraps a Limiter with a key extraction function that derives
// rate limit keys from request context based on the configured scope.
//
// This enables the same base limiter to be used with different scoping
// strategies. For example:
//
//	userLimiter := NewScopedLimiter(tokenBucket, ScopeUser)
//	toolLimiter := NewScopedLimiter(fixedWindow, ScopeTool)
//	multi := NewMultiLimiter(userLimiter, toolLimiter)
type ScopedLimiter struct {
	limiter Limiter
	keyFunc KeyFunc
	scope   Scope
}

// NewScopedLimiter creates a scoped limiter that derives keys using the
// specified scope. The scope determines what the rate limit is applied to:
//
//   - ScopeGlobal: single shared limit for all requests
//   - ScopeUser: per-authenticated-user limit (by subject)
//   - ScopeTenant: per-tenant limit (by "tenant" claim)
//   - ScopeTool: per-tool limit (by tool name in context)
//   - ScopeIP: per-IP limit (by client IP in context)
func NewScopedLimiter(limiter Limiter, scope Scope) *ScopedLimiter {
	return &ScopedLimiter{
		limiter: limiter,
		keyFunc: scopeKeyFunc(scope),
		scope:   scope,
	}
}

// NewCustomScopedLimiter creates a scoped limiter with a custom key function.
func NewCustomScopedLimiter(limiter Limiter, keyFunc KeyFunc) *ScopedLimiter {
	return &ScopedLimiter{
		limiter: limiter,
		keyFunc: keyFunc,
		scope:   "custom",
	}
}

// Allow extracts the key from context and delegates to the wrapped limiter.
func (sl *ScopedLimiter) Allow(ctx context.Context, _ string) Result {
	key := sl.keyFunc(ctx)
	return sl.limiter.Allow(ctx, key)
}

// Name returns "scoped:<scope>:<limiter>".
func (sl *ScopedLimiter) Name() string {
	return "scoped:" + string(sl.scope) + ":" + sl.limiter.Name()
}

// scopeKeyFunc returns a KeyFunc for the given scope.
func scopeKeyFunc(scope Scope) KeyFunc {
	switch scope {
	case ScopeGlobal:
		return func(_ context.Context) string {
			return "_global_"
		}
	case ScopeUser:
		return func(ctx context.Context) string {
			id := auth.IdentityFromContext(ctx)
			if id != nil && id.Subject != "" {
				return "user:" + id.Subject
			}
			return "user:_anonymous_"
		}
	case ScopeTenant:
		return func(ctx context.Context) string {
			id := auth.IdentityFromContext(ctx)
			if id != nil {
				if t := id.ClaimString("tenant"); t != "" {
					return "tenant:" + t
				}
			}
			return "tenant:_default_"
		}
	case ScopeTool:
		return func(ctx context.Context) string {
			if tool, ok := ctx.Value(toolNameKey).(string); ok && tool != "" {
				return "tool:" + tool
			}
			return "tool:_unknown_"
		}
	case ScopeIP:
		return func(ctx context.Context) string {
			if ip, ok := ctx.Value(clientIPKey).(string); ok && ip != "" {
				// Strip port if present
				if idx := strings.LastIndex(ip, ":"); idx > 0 {
					// Only strip if it looks like host:port (not IPv6 without brackets)
					if strings.Count(ip, ":") == 1 { // IPv4:port
						ip = ip[:idx]
					}
				}
				return "ip:" + ip
			}
			return "ip:_unknown_"
		}
	default:
		return func(_ context.Context) string {
			return "_global_"
		}
	}
}

// ── Context keys for tool name and client IP ──────────────────────────────

type contextKey string

const (
	toolNameKey contextKey = "ratelimit.tool_name"
	clientIPKey contextKey = "ratelimit.client_ip"
)

// WithToolName attaches the tool name to the context for per-tool scoping.
func WithToolName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, toolNameKey, name)
}

// WithClientIP attaches the client IP to the context for per-IP scoping.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey, ip)
}

// ToolNameFromContext retrieves the tool name from context.
func ToolNameFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(toolNameKey).(string); ok {
		return v
	}
	return ""
}

// ClientIPFromContext retrieves the client IP from context.
func ClientIPFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(clientIPKey).(string); ok {
		return v
	}
	return ""
}
