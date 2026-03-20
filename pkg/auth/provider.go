package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Standard authentication errors. Providers should return these (or wrap them)
// so middleware and callers can inspect with errors.Is.
var (
	// ErrUnauthenticated means no credentials were supplied.
	ErrUnauthenticated = errors.New("auth: unauthenticated")

	// ErrInvalidCredentials means credentials were supplied but are invalid.
	ErrInvalidCredentials = errors.New("auth: invalid credentials")

	// ErrTokenExpired means the credential has expired.
	ErrTokenExpired = errors.New("auth: token expired")

	// ErrTokenRevoked means the credential has been revoked.
	ErrTokenRevoked = errors.New("auth: token revoked")

	// ErrInsufficientScope means the credential is valid but lacks required scope.
	ErrInsufficientScope = errors.New("auth: insufficient scope")
)

// Identity represents an authenticated principal.
type Identity struct {
	// Subject is the unique identifier for the principal (e.g. user ID, service account).
	Subject string `json:"sub"`

	// Issuer identifies the authentication provider that verified this identity.
	Issuer string `json:"iss,omitempty"`

	// Audiences the identity is valid for.
	Audiences []string `json:"aud,omitempty"`

	// Claims holds arbitrary provider-specific claims (roles, tenant, email, etc.).
	Claims map[string]any `json:"claims,omitempty"`

	// ExpiresAt is when the credential expires. Zero means no expiry.
	ExpiresAt time.Time `json:"exp,omitempty"`

	// IssuedAt is when the credential was issued.
	IssuedAt time.Time `json:"iat,omitempty"`

	// AuthMethod describes how the identity was verified (e.g. "apikey", "jwt", "mtls").
	AuthMethod string `json:"auth_method,omitempty"`
}

// HasClaim returns true if the identity has a claim with the given key.
func (id *Identity) HasClaim(key string) bool {
	if id == nil || id.Claims == nil {
		return false
	}
	_, ok := id.Claims[key]
	return ok
}

// ClaimString returns a string claim value, or "" if not found or not a string.
func (id *Identity) ClaimString(key string) string {
	if id == nil || id.Claims == nil {
		return ""
	}
	v, _ := id.Claims[key].(string)
	return v
}

// ClaimStrings returns a []string claim value. It handles both []string and
// []any with string elements.
func (id *Identity) ClaimStrings(key string) []string {
	if id == nil || id.Claims == nil {
		return nil
	}
	switch v := id.Claims[key].(type) {
	case []string:
		return v
	case []any:
		ss := make([]string, 0, len(v))
		for _, elem := range v {
			if s, ok := elem.(string); ok {
				ss = append(ss, s)
			}
		}
		return ss
	}
	return nil
}

// IsExpired reports whether the identity's credential has expired.
func (id *Identity) IsExpired() bool {
	if id == nil || id.ExpiresAt.IsZero() {
		return false
	}
	return time.Now().After(id.ExpiresAt)
}

// String returns a human-readable representation.
func (id *Identity) String() string {
	if id == nil {
		return "<nil identity>"
	}
	return fmt.Sprintf("Identity{sub=%s, iss=%s, method=%s}", id.Subject, id.Issuer, id.AuthMethod)
}

// Credentials represents extracted credentials from an incoming request.
type Credentials struct {
	// Type identifies the credential type: "bearer", "apikey", "mtls", "basic".
	Type string

	// Token is the raw credential value (bearer token, API key, etc.).
	Token string

	// Extra holds provider-specific data (e.g. TLS peer certificates).
	Extra map[string]any
}

// AuthProvider authenticates incoming requests.
//
// Implementations must be safe for concurrent use.
type AuthProvider interface {
	// Name returns the provider's identifier (e.g. "apikey", "jwt", "oauth2", "mtls").
	Name() string

	// Authenticate verifies credentials and returns the authenticated identity.
	// Returns ErrUnauthenticated if no credentials are present,
	// ErrInvalidCredentials if credentials are present but invalid.
	Authenticate(ctx context.Context, creds Credentials) (*Identity, error)
}

// CredentialExtractor extracts credentials from a request context or headers.
// Different transports may supply credentials differently.
type CredentialExtractor interface {
	// Extract pulls credentials from the given context (which may carry HTTP
	// request information such as headers, TLS state, etc.).
	Extract(ctx context.Context) (*Credentials, error)
}

// TokenRevoker supports checking if a token has been revoked.
type TokenRevoker interface {
	// IsRevoked returns true if the given token identifier has been revoked.
	IsRevoked(ctx context.Context, tokenID string) (bool, error)

	// Revoke marks a token as revoked.
	Revoke(ctx context.Context, tokenID string) error
}

// context keys for identity propagation
type contextKey string

const identityKey contextKey = "auth-identity"

// WithIdentity stores an Identity in the context.
func WithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, identityKey, id)
}

// IdentityFromContext retrieves the Identity from the context.
// Returns nil if no identity is present.
func IdentityFromContext(ctx context.Context) *Identity {
	id, _ := ctx.Value(identityKey).(*Identity)
	return id
}
