// Package auth provides authentication providers for the MCP server.
//
// The package implements a pluggable authentication framework with the following
// components:
//
// # AuthProvider Interface
//
// The core [AuthProvider] interface defines how credentials are verified.
// Multiple providers can be chained — the first to succeed authenticates the request.
//
// # Built-in Providers
//
//   - [APIKeyProvider] — SHA-256 hashed API key authentication with prefix validation
//   - [JWTProvider] — HS256 JWT token verification with issuer, audience, and expiry checks
//   - [OAuth2Provider] — OAuth2/OIDC token introspection (RFC 7662) with result caching
//   - [MTLSProvider] — Mutual TLS client certificate authentication with CN/OU restrictions
//
// # Middleware
//
// [Middleware] returns HTTP middleware that authenticates requests before they reach
// the MCP handler. It supports skip paths, anonymous access, and custom error handling.
//
// # Token Revocation
//
// The [TokenRevoker] interface and [MemoryRevoker] implementation provide token
// revocation checking, integrated with the JWT provider.
//
// # Identity & Context
//
// Authenticated identities are stored in the request context via [WithIdentity]
// and retrieved with [IdentityFromContext].
package auth
