// Package middleware provides composable HTTP middleware for the mcpd
// request pipeline.
//
// # Available Middleware
//
//   - [Recovery] — catches panics in downstream handlers and returns HTTP 500.
//     Logs the panic with stack context for debugging.
//
//   - [RequestID] — generates a unique X-Request-ID for each request and
//     adds it to the response headers and request context.
//
//   - [BodyLimit] — enforces a maximum request body size. Requests exceeding
//     the limit receive HTTP 413 (Request Entity Too Large).
//
// # Middleware Chain
//
// Middleware is applied via the transport layer. The standard chain in mcpd is:
//
//	metrics → correlation → auth → tenant → ratelimit → recovery → requestID → bodyLimit
//
// Each middleware wraps the next handler in the chain. Order matters:
// auth must run before tenant (identity needed for claim extraction),
// and rate limiting should run after auth (for per-user scoping).
//
// # Usage
//
//	mw := []transport.Middleware{
//	    middleware.Recovery(),
//	    middleware.RequestID(),
//	    middleware.BodyLimit(4 << 20), // 4MB
//	}
package middleware
