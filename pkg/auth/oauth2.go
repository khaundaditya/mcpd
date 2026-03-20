package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// OAuth2Option configures the OAuth2 provider.
type OAuth2Option func(*OAuth2Provider)

// WithOAuth2Issuer sets the expected issuer claim.
func WithOAuth2Issuer(iss string) OAuth2Option {
	return func(p *OAuth2Provider) { p.requiredIssuer = iss }
}

// WithOAuth2Audience sets the expected audience claim.
func WithOAuth2Audience(aud string) OAuth2Option {
	return func(p *OAuth2Provider) { p.requiredAudience = aud }
}

// WithOAuth2HTTPClient sets a custom HTTP client for introspection requests.
// Useful for testing or custom TLS configurations.
func WithOAuth2HTTPClient(c *http.Client) OAuth2Option {
	return func(p *OAuth2Provider) { p.httpClient = c }
}

// WithOAuth2RequiredScopes sets scopes that must be present in the token.
func WithOAuth2RequiredScopes(scopes ...string) OAuth2Option {
	return func(p *OAuth2Provider) { p.requiredScopes = scopes }
}

// WithOAuth2CacheTTL sets the duration to cache introspection results.
// Default is 60 seconds. Set to 0 to disable caching.
func WithOAuth2CacheTTL(d time.Duration) OAuth2Option {
	return func(p *OAuth2Provider) { p.cacheTTL = d }
}

// OAuth2Provider authenticates requests using OAuth2 token introspection
// (RFC 7662) or OpenID Connect UserInfo endpoint.
//
// This provider sends the client's access token to a configured introspection
// endpoint and validates the response. This is the standard pattern for
// resource servers that don't have the signing keys.
type OAuth2Provider struct {
	introspectionURL string
	clientID         string
	clientSecret     string
	requiredIssuer   string
	requiredAudience string
	requiredScopes   []string
	httpClient       *http.Client
	cacheTTL         time.Duration

	// Simple in-memory cache for introspection results
	cache   map[string]*cacheEntry
	cacheMu sync.RWMutex
}

type cacheEntry struct {
	identity  *Identity
	err       error
	expiresAt time.Time
}

// NewOAuth2Provider creates an OAuth2 token introspection provider.
//
// Parameters:
//   - introspectionURL: The token introspection endpoint (RFC 7662).
//   - clientID: The client ID for authenticating to the introspection endpoint.
//   - clientSecret: The client secret for authenticating to the introspection endpoint.
func NewOAuth2Provider(introspectionURL, clientID, clientSecret string, opts ...OAuth2Option) *OAuth2Provider {
	p := &OAuth2Provider{
		introspectionURL: introspectionURL,
		clientID:         clientID,
		clientSecret:     clientSecret,
		httpClient:       &http.Client{Timeout: 10 * time.Second},
		cacheTTL:         60 * time.Second,
		cache:            make(map[string]*cacheEntry),
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Name returns "oauth2".
func (p *OAuth2Provider) Name() string { return "oauth2" }

// Authenticate verifies an OAuth2 access token via introspection.
func (p *OAuth2Provider) Authenticate(ctx context.Context, creds Credentials) (*Identity, error) {
	token := creds.Token
	if token == "" {
		return nil, ErrUnauthenticated
	}

	// Check cache first
	if p.cacheTTL > 0 {
		if id, err, ok := p.lookupCache(token); ok {
			return id, err
		}
	}

	// Perform introspection
	id, err := p.introspect(ctx, token)

	// Cache the result
	if p.cacheTTL > 0 {
		p.storeCache(token, id, err)
	}

	return id, err
}

func (p *OAuth2Provider) introspect(ctx context.Context, token string) (*Identity, error) {
	// Build introspection request (RFC 7662)
	body := "token=" + token + "&token_type_hint=access_token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.introspectionURL, strings.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("oauth2 introspection request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	// Authenticate to introspection endpoint
	if p.clientID != "" {
		req.SetBasicAuth(p.clientID, p.clientSecret)
	}

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oauth2 introspection: %w", err)
	}
	defer resp.Body.Close()

	// Read response with limit
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // 1MB limit
	if err != nil {
		return nil, fmt.Errorf("oauth2 introspection read: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: introspection returned %d", ErrInvalidCredentials, resp.StatusCode)
	}

	var introspResp introspectionResponse
	if err := json.Unmarshal(respBody, &introspResp); err != nil {
		return nil, fmt.Errorf("oauth2 introspection parse: %w", err)
	}

	// RFC 7662: active must be true
	if !introspResp.Active {
		return nil, ErrInvalidCredentials
	}

	// Validate issuer
	if p.requiredIssuer != "" && introspResp.Iss != p.requiredIssuer {
		return nil, fmt.Errorf("%w: issuer mismatch", ErrInvalidCredentials)
	}

	// Validate audience
	if p.requiredAudience != "" && introspResp.Aud != p.requiredAudience {
		return nil, fmt.Errorf("%w: audience mismatch", ErrInvalidCredentials)
	}

	// Validate required scopes
	if len(p.requiredScopes) > 0 {
		tokenScopes := strings.Fields(introspResp.Scope)
		for _, required := range p.requiredScopes {
			if !containsString(tokenScopes, required) {
				return nil, fmt.Errorf("%w: missing scope %q", ErrInsufficientScope, required)
			}
		}
	}

	identity := &Identity{
		Subject:    introspResp.Sub,
		Issuer:     introspResp.Iss,
		AuthMethod: "oauth2",
		Claims: map[string]any{
			"scope":     introspResp.Scope,
			"client_id": introspResp.ClientID,
		},
	}

	if introspResp.Exp != 0 {
		identity.ExpiresAt = time.Unix(introspResp.Exp, 0)
	}

	if introspResp.Aud != "" {
		identity.Audiences = []string{introspResp.Aud}
	}

	// Include username if present
	if introspResp.Username != "" {
		identity.Claims["username"] = introspResp.Username
	}

	return identity, nil
}

func (p *OAuth2Provider) lookupCache(token string) (*Identity, error, bool) {
	key := HashAPIKey(token) // Reuse SHA-256 hash — never store token as cache key
	p.cacheMu.RLock()
	entry, ok := p.cache[key]
	p.cacheMu.RUnlock()

	if !ok || time.Now().After(entry.expiresAt) {
		return nil, nil, false
	}
	return entry.identity, entry.err, true
}

func (p *OAuth2Provider) storeCache(token string, id *Identity, err error) {
	key := HashAPIKey(token)
	p.cacheMu.Lock()
	defer p.cacheMu.Unlock()

	// Evict expired entries periodically (simple approach: on every write if cache grows)
	if len(p.cache) > 1000 {
		now := time.Now()
		for k, e := range p.cache {
			if now.After(e.expiresAt) {
				delete(p.cache, k)
			}
		}
	}

	p.cache[key] = &cacheEntry{
		identity:  id,
		err:       err,
		expiresAt: time.Now().Add(p.cacheTTL),
	}
}

// introspectionResponse models the RFC 7662 token introspection response.
type introspectionResponse struct {
	Active   bool   `json:"active"`
	Sub      string `json:"sub"`
	Iss      string `json:"iss"`
	Aud      string `json:"aud"`
	Scope    string `json:"scope"`
	ClientID string `json:"client_id"`
	Username string `json:"username"`
	Exp      int64  `json:"exp"`
	Iat      int64  `json:"iat"`
}
