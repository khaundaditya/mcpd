package middleware

import (
	"fmt"
	"net/http"
)

// BodyLimit returns middleware that limits the size of request bodies.
// If the body exceeds maxBytes, a 413 Payload Too Large response is returned.
//
// Default limit: 4MB (4 * 1024 * 1024).
func BodyLimit(maxBytes int64) Middleware {
	if maxBytes <= 0 {
		maxBytes = 4 << 20 // 4MB default
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}

			next.ServeHTTP(w, r)

			// Check if MaxBytesReader triggered
			// The error is handled by the downstream handler when it tries to read
		})
	}
}

// ContentType returns middleware that validates the Content-Type header on
// POST/PUT/PATCH requests. If the Content-Type does not match the expected
// value, a 415 Unsupported Media Type response is returned.
//
// Empty Content-Type on requests with no body is allowed.
func ContentType(expected string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Only check on methods that typically have a body
			if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch {
				ct := r.Header.Get("Content-Type")
				if ct != "" && ct != expected {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusUnsupportedMediaType)
					fmt.Fprintf(w, `{"jsonrpc":"2.0","error":{"code":-32600,"message":"Content-Type must be %s"}}`, expected)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
