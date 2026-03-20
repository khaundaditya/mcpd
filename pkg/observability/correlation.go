package observability

import (
	"net/http"

	"github.com/mcp-framework/mcpd/pkg/middleware"
)

// CorrelationMiddleware returns HTTP middleware that extracts correlation IDs
// from incoming request headers and stores them in the request context.
//
// It checks these headers in order:
//   - X-Correlation-Id
//   - X-Request-Id
//
// If no correlation ID is found, it falls back to the middleware.RequestID
// value (already set by the RequestID middleware).
//
// The correlation ID is also set on the response as X-Correlation-Id.
func CorrelationMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cid := r.Header.Get("X-Correlation-Id")
			if cid == "" {
				cid = r.Header.Get("X-Request-Id")
			}
			if cid == "" {
				cid = middleware.GetRequestID(r.Context())
			}

			ctx := WithCorrelationID(r.Context(), cid)
			w.Header().Set("X-Correlation-Id", cid)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
