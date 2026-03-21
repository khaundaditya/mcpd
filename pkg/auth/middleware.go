package auth

import (
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
)

// MiddlewareOption configures the authentication middleware.
type MiddlewareOption func(*middlewareConfig)

type middlewareConfig struct {
	skipPaths         map[string]bool
	allowAnonymous    bool
	onUnauthenticated func(w http.ResponseWriter, r *http.Request, err error)
}

// SkipPaths configures paths that bypass authentication (e.g. health checks, metrics).
func SkipPaths(paths ...string) MiddlewareOption {
	return func(c *middlewareConfig) {
		for _, p := range paths {
			c.skipPaths[p] = true
		}
	}
}

// AllowAnonymous allows requests without credentials to pass through.
// The identity will be nil in the context, but the request won't be rejected.
// Useful for endpoints that have optional authentication.
func AllowAnonymous() MiddlewareOption {
	return func(c *middlewareConfig) { c.allowAnonymous = true }
}

// OnUnauthenticated sets a custom handler for authentication failures.
// By default, the middleware returns a JSON-RPC-style error response.
func OnUnauthenticated(fn func(w http.ResponseWriter, r *http.Request, err error)) MiddlewareOption {
	return func(c *middlewareConfig) { c.onUnauthenticated = fn }
}

// Middleware returns HTTP middleware that authenticates incoming requests.
//
// The middleware:
//  1. Extracts credentials from the request (Bearer token, API key header, or TLS certs)
//  2. Tries each provider in order until one succeeds
//  3. Stores the authenticated Identity in the request context
//  4. Rejects unauthenticated requests with 401 Unauthorized
//
// Usage:
//
//	authMW := auth.Middleware(
//	    []auth.AuthProvider{jwtProvider, apiKeyProvider},
//	    auth.SkipPaths("/healthz", "/readyz", "/metrics"),
//	)
//	handler = authMW(handler)
func Middleware(providers []AuthProvider, opts ...MiddlewareOption) func(http.Handler) http.Handler {
	cfg := &middlewareConfig{
		skipPaths:         make(map[string]bool),
		onUnauthenticated: defaultUnauthorizedHandler,
	}
	for _, opt := range opts {
		opt(cfg)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Skip authentication for configured paths
			if cfg.skipPaths[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}

			// Extract credentials from the request
			creds := extractHTTPCredentials(r)

			if creds == nil {
				if cfg.allowAnonymous {
					next.ServeHTTP(w, r)
					return
				}
				cfg.onUnauthenticated(w, r, ErrUnauthenticated)
				return
			}

			// Try each provider
			var lastErr error
			for _, provider := range providers {
				identity, err := provider.Authenticate(r.Context(), *creds)
				if err == nil && identity != nil {
					// Authentication succeeded — store identity in context
					ctx := WithIdentity(r.Context(), identity)
					slog.DebugContext(r.Context(), "authenticated",
						"provider", provider.Name(),
						"subject", identity.Subject,
						"method", identity.AuthMethod,
					)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
				lastErr = err
			}

			// All providers failed
			if cfg.allowAnonymous {
				next.ServeHTTP(w, r)
				return
			}

			slog.WarnContext(r.Context(), "authentication failed",
				"error", lastErr,
				"remote_addr", r.RemoteAddr,
			)
			cfg.onUnauthenticated(w, r, lastErr)
		})
	}
}

// extractHTTPCredentials extracts credentials from an HTTP request.
// It checks (in order):
//  1. Authorization header (Bearer token)
//  2. X-API-Key header
//  3. TLS client certificate (mTLS)
func extractHTTPCredentials(r *http.Request) *Credentials {
	// Check Authorization header
	if auth := r.Header.Get("Authorization"); auth != "" {
		parts := strings.SplitN(auth, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			return &Credentials{
				Type:  "bearer",
				Token: strings.TrimSpace(parts[1]),
			}
		}
		// Basic auth is not directly supported as a token type
		// but could be added via a custom provider
	}

	// Check X-API-Key header
	if key := r.Header.Get("X-API-Key"); key != "" {
		return &Credentials{
			Type:  "apikey",
			Token: key,
		}
	}

	// Check TLS client certificate
	if r.TLS != nil && len(r.TLS.PeerCertificates) > 0 {
		return &Credentials{
			Type: "mtls",
			Extra: map[string]any{
				"peer_certificates": r.TLS.PeerCertificates,
			},
		}
	}

	return nil
}

// ExtractPeerCertificates is a helper to get peer certificates from credentials.
func ExtractPeerCertificates(creds Credentials) []*x509.Certificate {
	if creds.Extra == nil {
		return nil
	}
	certs, _ := creds.Extra["peer_certificates"].([]*x509.Certificate)
	return certs
}

func defaultUnauthorizedHandler(w http.ResponseWriter, _ *http.Request, _ error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("WWW-Authenticate", `Bearer realm="mcpd"`)
	w.WriteHeader(http.StatusUnauthorized)

	// Return a JSON-RPC-compatible error for MCP clients
	resp := map[string]any{
		"jsonrpc": "2.0",
		"error": map[string]any{
			"code":    -32001,
			"message": "unauthorized: valid credentials required",
		},
		"id": nil,
	}
	_ = json.NewEncoder(w).Encode(resp)
}

// RequireAuth returns middleware that requires a specific auth method.
// Requests authenticated with a different method are rejected with 403 Forbidden.
func RequireAuth(method string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := IdentityFromContext(r.Context())
			if id == nil {
				defaultUnauthorizedHandler(w, r, ErrUnauthenticated)
				return
			}
			if id.AuthMethod != method {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				resp := map[string]any{
					"jsonrpc": "2.0",
					"error": map[string]any{
						"code":    -32001,
						"message": fmt.Sprintf("forbidden: auth method %q required", method),
					},
					"id": nil,
				}
				_ = json.NewEncoder(w).Encode(resp)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
