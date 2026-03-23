package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// JWTAlgorithm represents a supported JWT signing algorithm.
type JWTAlgorithm string

const (
	// HS256 is HMAC-SHA256.
	HS256 JWTAlgorithm = "HS256"
)

// JWTOption configures the JWT provider.
type JWTOption func(*JWTProvider)

// WithJWTIssuer requires the "iss" claim to match the given issuer.
func WithJWTIssuer(iss string) JWTOption {
	return func(p *JWTProvider) { p.requiredIssuer = iss }
}

// WithJWTAudience requires the "aud" claim to contain the given audience.
func WithJWTAudience(aud string) JWTOption {
	return func(p *JWTProvider) { p.requiredAudience = aud }
}

// WithJWTClockSkew sets the allowed clock skew for expiry/not-before checks.
// Default is 30 seconds.
func WithJWTClockSkew(d time.Duration) JWTOption {
	return func(p *JWTProvider) { p.clockSkew = d }
}

// WithJWTRevoker configures token revocation checking.
func WithJWTRevoker(r TokenRevoker) JWTOption {
	return func(p *JWTProvider) { p.revoker = r }
}

// JWTProvider authenticates requests using JWT tokens.
//
// This is a minimal, zero-dependency JWT implementation supporting HS256.
// For production RS256/ES256/JWKS, integrate with a full JWT library
// (e.g. golang-jwt/jwt) via the AuthProvider interface.
//
// This provider validates:
//   - Signature (HS256)
//   - Expiry (exp) with configurable clock skew
//   - Not-before (nbf) with configurable clock skew
//   - Issuer (iss) if configured
//   - Audience (aud) if configured
//   - Token revocation if a TokenRevoker is configured
type JWTProvider struct {
	secret           []byte
	requiredIssuer   string
	requiredAudience string
	clockSkew        time.Duration
	revoker          TokenRevoker
}

// NewJWTProvider creates a JWT authentication provider using the given secret for HS256.
func NewJWTProvider(secret []byte, opts ...JWTOption) *JWTProvider {
	p := &JWTProvider{
		secret:    secret,
		clockSkew: 30 * time.Second,
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Name returns "jwt".
func (p *JWTProvider) Name() string { return "jwt" }

// Authenticate verifies a JWT token.
func (p *JWTProvider) Authenticate(ctx context.Context, creds Credentials) (*Identity, error) {
	token := creds.Token
	if token == "" {
		return nil, ErrUnauthenticated
	}

	// Parse: header.payload.signature
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: malformed JWT", ErrInvalidCredentials)
	}

	headerB64, payloadB64, signatureB64 := parts[0], parts[1], parts[2]

	// Decode and validate header
	headerJSON, err := base64URLDecode(headerB64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid JWT header encoding", ErrInvalidCredentials)
	}

	var header jwtHeader
	if unmarshalErr := json.Unmarshal(headerJSON, &header); unmarshalErr != nil {
		return nil, fmt.Errorf("%w: invalid JWT header", ErrInvalidCredentials)
	}

	if header.Alg != string(HS256) {
		return nil, fmt.Errorf("%w: unsupported algorithm %q (only HS256 supported)", ErrInvalidCredentials, header.Alg)
	}
	if header.Typ != "" && header.Typ != "JWT" {
		return nil, fmt.Errorf("%w: unsupported type %q", ErrInvalidCredentials, header.Typ)
	}

	// Verify signature (constant-time comparison)
	signingInput := headerB64 + "." + payloadB64
	expectedSig := computeHS256([]byte(signingInput), p.secret)
	actualSig, err := base64URLDecode(signatureB64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid JWT signature encoding", ErrInvalidCredentials)
	}

	if !hmac.Equal(expectedSig, actualSig) {
		return nil, fmt.Errorf("%w: signature verification failed", ErrInvalidCredentials)
	}

	// Decode payload
	payloadJSON, err := base64URLDecode(payloadB64)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid JWT payload encoding", ErrInvalidCredentials)
	}

	var claims jwtClaims
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, fmt.Errorf("%w: invalid JWT payload", ErrInvalidCredentials)
	}

	now := time.Now()

	// Validate expiry
	if claims.Exp != 0 {
		expTime := time.Unix(claims.Exp, 0)
		if now.After(expTime.Add(p.clockSkew)) {
			return nil, ErrTokenExpired
		}
	}

	// Validate not-before
	if claims.Nbf != 0 {
		nbfTime := time.Unix(claims.Nbf, 0)
		if now.Before(nbfTime.Add(-p.clockSkew)) {
			return nil, fmt.Errorf("%w: token not yet valid", ErrInvalidCredentials)
		}
	}

	// Validate issuer
	if p.requiredIssuer != "" && claims.Iss != p.requiredIssuer {
		return nil, fmt.Errorf("%w: issuer mismatch (got %q, want %q)", ErrInvalidCredentials, claims.Iss, p.requiredIssuer)
	}

	// Validate audience
	if p.requiredAudience != "" {
		if !containsString(claims.Aud, p.requiredAudience) {
			return nil, fmt.Errorf("%w: audience mismatch", ErrInvalidCredentials)
		}
	}

	// Check revocation
	if p.revoker != nil && claims.Jti != "" {
		revoked, err := p.revoker.IsRevoked(ctx, claims.Jti)
		if err != nil {
			return nil, fmt.Errorf("revocation check: %w", err)
		}
		if revoked {
			return nil, ErrTokenRevoked
		}
	}

	// Build identity
	identity := &Identity{
		Subject:    claims.Sub,
		Issuer:     claims.Iss,
		AuthMethod: "jwt",
	}

	if claims.Exp != 0 {
		identity.ExpiresAt = time.Unix(claims.Exp, 0)
	}
	if claims.Iat != 0 {
		identity.IssuedAt = time.Unix(claims.Iat, 0)
	}

	// Extract audiences
	if len(claims.Aud) > 0 {
		identity.Audiences = claims.Aud
	}

	// Copy extra claims
	identity.Claims = make(map[string]any)
	for k, v := range claims.Extra {
		identity.Claims[k] = v
	}

	// Include standard claims in the claims map for uniform access
	if claims.Jti != "" {
		identity.Claims["jti"] = claims.Jti
	}

	return identity, nil
}

// SignToken creates a signed JWT token string (HS256). This is primarily for
// testing, but can also be used for simple token issuance scenarios.
func (p *JWTProvider) SignToken(claims map[string]any) (string, error) {
	header := `{"alg":"HS256","typ":"JWT"}`
	headerB64 := base64URLEncode([]byte(header))

	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("marshal claims: %w", err)
	}
	payloadB64 := base64URLEncode(payloadJSON)

	signingInput := headerB64 + "." + payloadB64
	signature := computeHS256([]byte(signingInput), p.secret)
	signatureB64 := base64URLEncode(signature)

	return signingInput + "." + signatureB64, nil
}

// --- internal types ---

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

// jwtClaims uses custom unmarshalling for the "aud" field which can be a string
// or an array of strings per RFC 7519.
type jwtClaims struct {
	Sub   string         `json:"sub"`
	Iss   string         `json:"iss"`
	Aud   audience       `json:"aud"`
	Exp   int64          `json:"exp"`
	Nbf   int64          `json:"nbf"`
	Iat   int64          `json:"iat"`
	Jti   string         `json:"jti"`
	Extra map[string]any `json:"-"`
}

// UnmarshalJSON implements json.Unmarshaler for jwtClaims.
// It captures registered claims and stores all other claims in Extra.
func (c *jwtClaims) UnmarshalJSON(data []byte) error {
	// First pass: unmarshal known fields via an alias to avoid infinite recursion
	type Alias jwtClaims
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*c = jwtClaims(a)

	// Second pass: capture all fields into a generic map for extra claims
	var all map[string]any
	if err := json.Unmarshal(data, &all); err != nil {
		return err
	}
	registered := map[string]bool{
		"sub": true, "iss": true, "aud": true,
		"exp": true, "nbf": true, "iat": true, "jti": true,
	}
	c.Extra = make(map[string]any)
	for k, v := range all {
		if !registered[k] {
			c.Extra[k] = v
		}
	}
	return nil
}

// audience handles the "aud" claim which can be a single string or array per RFC 7519.
type audience []string

func (a *audience) UnmarshalJSON(data []byte) error {
	// Null or absent
	if string(data) == "null" {
		*a = nil
		return nil
	}

	// Try string first
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*a = audience{s}
		return nil
	}

	// Try array of strings
	var arr []string
	if err := json.Unmarshal(data, &arr); err == nil {
		*a = audience(arr)
		return nil
	}

	return errors.New("aud must be a string or array of strings")
}

// --- helpers ---

func computeHS256(data, secret []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write(data)
	return mac.Sum(nil)
}

func base64URLDecode(s string) ([]byte, error) {
	// Add padding if needed
	switch len(s) % 4 {
	case 2:
		s += "=="
	case 3:
		s += "="
	}
	return base64.URLEncoding.DecodeString(s)
}

func base64URLEncode(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

func containsString(ss []string, target string) bool {
	for _, s := range ss {
		if s == target {
			return true
		}
	}
	return false
}
