// Package ratelimit provides production-grade rate limiting for MCP servers.
//
// The package implements three rate limiting algorithms:
//
//   - Token bucket: smooth rate limiting with burst capacity
//   - Fixed window: simple counter-based limiting per time window
//   - Sliding window: weighted approximation for smoother rate limiting
//
// Rate limiters support multiple scoping strategies (global, per-user,
// per-tenant, per-tool) and can be composed via a multi-limiter that
// evaluates multiple limiters in sequence.
//
// The HTTP middleware integrates with the MCP server middleware chain,
// returning JSON-RPC error responses with 429 status and Retry-After headers.
//
// # Example (Token Bucket)
//
//	limiter := ratelimit.NewTokenBucket(100, 10) // 100 req/s, burst of 10
//	result := limiter.Allow("user-123")
//	if !result.Allowed {
//	    // Retry after result.RetryAfter
//	}
//
// # Example (HTTP Middleware)
//
//	rl := ratelimit.NewScopedLimiter(
//	    ratelimit.ScopeUser,
//	    ratelimit.NewTokenBucket(50, 5),
//	)
//	mw := ratelimit.NewMiddleware(rl)
//	httpTransport := transport.NewHTTPTransport(srv.HandleSession,
//	    transport.WithMiddleware(mw.Handler),
//	)
package ratelimit
