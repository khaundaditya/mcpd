package ratelimit

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// MiddlewareOption configures the rate limiting middleware.
type MiddlewareOption func(*middlewareConfig)

type middlewareConfig struct {
	skipPaths   map[string]bool
	keyFunc     KeyFunc
	scope       Scope
	onLimited   func(w http.ResponseWriter, r *http.Request, result Result)
	extractIP   bool
	extractTool bool // not used at HTTP level; tool is extracted at MCP handler level
}

// SkipPaths configures paths that bypass rate limiting.
func SkipPaths(paths ...string) MiddlewareOption {
	return func(c *middlewareConfig) {
		for _, p := range paths {
			c.skipPaths[p] = true
		}
	}
}

// WithScope overrides the default key extraction scope.
func WithScope(scope Scope) MiddlewareOption {
	return func(c *middlewareConfig) { c.scope = scope }
}

// WithKeyFunc sets a custom key extraction function.
func WithKeyFunc(fn KeyFunc) MiddlewareOption {
	return func(c *middlewareConfig) { c.keyFunc = fn }
}

// OnLimited sets a custom handler for rate-limited requests.
func OnLimited(fn func(w http.ResponseWriter, r *http.Request, result Result)) MiddlewareOption {
	return func(c *middlewareConfig) { c.onLimited = fn }
}

// WithIPExtraction enables automatic client IP extraction from requests
// and injection into context for per-IP scoping.
func WithIPExtraction() MiddlewareOption {
	return func(c *middlewareConfig) { c.extractIP = true }
}

// Middleware returns HTTP middleware that enforces rate limits.
//
// When a request exceeds the limit, it returns a 429 Too Many Requests response
// with a JSON-RPC-compatible error body and a Retry-After header.
//
// Rate limit headers are added to all responses:
//   - X-RateLimit-Limit: the maximum number of requests
//   - X-RateLimit-Remaining: remaining requests in the current window
//   - X-RateLimit-Reset: Unix timestamp when the limit resets
//   - Retry-After: seconds until the client should retry (only on 429)
func Middleware(limiter Limiter, opts ...MiddlewareOption) func(http.Handler) http.Handler {
	cfg := &middlewareConfig{
		skipPaths: make(map[string]bool),
		onLimited: defaultLimitedHandler,
		extractIP: true,
	}
	for _, opt := range opts {
		opt(cfg)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip rate limiting for configured paths
			if cfg.skipPaths[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}

			ctx := r.Context()

			// Extract and inject client IP if enabled
			if cfg.extractIP {
				clientIP := extractClientIP(r)
				if clientIP != "" {
					ctx = WithClientIP(ctx, clientIP)
				}
			}

			// Determine the rate limit key
			var key string
			if cfg.keyFunc != nil {
				key = cfg.keyFunc(ctx)
			} else {
				// Default: derive key from identity (user scope)
				key = defaultKey(r)
			}

			result := limiter.Allow(ctx, key)

			// Always set rate limit headers
			setRateLimitHeaders(w, result)

			if !result.Allowed {
				// Log the rate limit event
				id := auth.IdentityFromContext(ctx)
				subject := "<anonymous>"
				if id != nil {
					subject = id.Subject
				}
				slog.WarnContext(ctx, "rate limit exceeded",
					"limiter", limiter.Name(),
					"key", key,
					"subject", subject,
					"retry_after", result.RetryAfter.String(),
					"remote_addr", r.RemoteAddr,
				)

				cfg.onLimited(w, r, result)
				return
			}

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// setRateLimitHeaders adds standard rate limit headers to the response.
func setRateLimitHeaders(w http.ResponseWriter, result Result) {
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(result.Limit))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(result.Remaining))
	if !result.ResetAt.IsZero() {
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(result.ResetAt.Unix(), 10))
	}
}

// defaultLimitedHandler sends a JSON-RPC-compatible 429 response.
func defaultLimitedHandler(w http.ResponseWriter, _ *http.Request, result Result) {
	retrySeconds := int(math.Ceil(result.RetryAfter.Seconds()))
	if retrySeconds < 1 {
		retrySeconds = 1
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", strconv.Itoa(retrySeconds))
	w.WriteHeader(http.StatusTooManyRequests)

	resp := map[string]any{
		"jsonrpc": "2.0",
		"error": map[string]any{
			"code":    -32029,
			"message": fmt.Sprintf("rate limit exceeded, retry after %d seconds", retrySeconds),
			"data": map[string]any{
				"retry_after": retrySeconds,
				"limit":       result.Limit,
				"remaining":   result.Remaining,
				"reset_at":    result.ResetAt.Unix(),
			},
		},
		"id": nil,
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// defaultKey derives a rate limit key from the request.
// Priority: authenticated subject > X-Forwarded-For > RemoteAddr
func defaultKey(r *http.Request) string {
	id := auth.IdentityFromContext(r.Context())
	if id != nil && id.Subject != "" {
		return "user:" + id.Subject
	}
	return "ip:" + extractClientIP(r)
}

// extractClientIP gets the real client IP from the request,
// respecting X-Forwarded-For and X-Real-IP headers.
func extractClientIP(r *http.Request) string {
	// Check X-Forwarded-For first (may contain "client, proxy1, proxy2")
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take the first (leftmost) IP — the original client
		parts := splitCSV(xff)
		if len(parts) > 0 && parts[0] != "" {
			return parts[0]
		}
	}

	// Check X-Real-IP
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return xri
	}

	// Fall back to RemoteAddr
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return ip
}

// splitCSV splits a comma-separated string and trims whitespace.
func splitCSV(s string) []string {
	var result []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == ',' {
			v := trimSpace(s[start:i])
			if v != "" {
				result = append(result, v)
			}
			start = i + 1
		}
	}
	v := trimSpace(s[start:])
	if v != "" {
		result = append(result, v)
	}
	return result
}

// trimSpace trims ASCII whitespace (avoids strings import for a trivial helper).
func trimSpace(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}
	return s
}
