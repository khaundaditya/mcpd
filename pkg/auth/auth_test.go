package auth

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Identity tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestIdentity_HasClaim(t *testing.T) {
	id := &Identity{Claims: map[string]any{"role": "admin"}}
	if !id.HasClaim("role") {
		t.Error("expected HasClaim('role') to be true")
	}
	if id.HasClaim("missing") {
		t.Error("expected HasClaim('missing') to be false")
	}
	// nil identity
	var nilID *Identity
	if nilID.HasClaim("anything") {
		t.Error("expected nil identity HasClaim to be false")
	}
}

func TestIdentity_ClaimString(t *testing.T) {
	id := &Identity{Claims: map[string]any{"role": "admin", "count": 42}}
	if got := id.ClaimString("role"); got != "admin" {
		t.Errorf("ClaimString('role') = %q, want 'admin'", got)
	}
	if got := id.ClaimString("count"); got != "" {
		t.Errorf("ClaimString('count') = %q, want '' (not a string)", got)
	}
	if got := id.ClaimString("missing"); got != "" {
		t.Errorf("ClaimString('missing') = %q, want ''", got)
	}
}

func TestIdentity_ClaimStrings(t *testing.T) {
	id := &Identity{Claims: map[string]any{
		"roles":  []string{"admin", "editor"},
		"tags":   []any{"a", "b"},
		"scalar": "single",
	}}
	roles := id.ClaimStrings("roles")
	if len(roles) != 2 || roles[0] != "admin" {
		t.Errorf("ClaimStrings('roles') = %v, want [admin editor]", roles)
	}
	tags := id.ClaimStrings("tags")
	if len(tags) != 2 || tags[0] != "a" {
		t.Errorf("ClaimStrings('tags') = %v, want [a b]", tags)
	}
	if got := id.ClaimStrings("scalar"); got != nil {
		t.Errorf("ClaimStrings('scalar') = %v, want nil", got)
	}
}

func TestIdentity_IsExpired(t *testing.T) {
	notExpired := &Identity{ExpiresAt: time.Now().Add(time.Hour)}
	if notExpired.IsExpired() {
		t.Error("expected future identity to not be expired")
	}

	expired := &Identity{ExpiresAt: time.Now().Add(-time.Hour)}
	if !expired.IsExpired() {
		t.Error("expected past identity to be expired")
	}

	noExpiry := &Identity{}
	if noExpiry.IsExpired() {
		t.Error("expected zero-time identity to not be expired")
	}
}

func TestIdentity_String(t *testing.T) {
	id := &Identity{Subject: "user1", Issuer: "test", AuthMethod: "jwt"}
	s := id.String()
	if !strings.Contains(s, "user1") || !strings.Contains(s, "jwt") {
		t.Errorf("String() = %q, expected to contain subject and method", s)
	}

	var nilID *Identity
	if nilID.String() != "<nil identity>" {
		t.Errorf("nil String() = %q", nilID.String())
	}
}

func TestIdentityContext(t *testing.T) {
	id := &Identity{Subject: "user1"}
	ctx := WithIdentity(context.Background(), id)

	got := IdentityFromContext(ctx)
	if got == nil || got.Subject != "user1" {
		t.Errorf("IdentityFromContext = %v, want user1", got)
	}

	// Empty context
	if IdentityFromContext(context.Background()) != nil {
		t.Error("expected nil from empty context")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// API Key provider tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestAPIKeyProvider_Authenticate(t *testing.T) {
	store := NewMemoryKeyStore()
	store.AddKey("test-key-123", "alice", map[string]any{"role": "admin"}, time.Time{})

	provider := NewAPIKeyProvider(store)

	// Happy path
	id, err := provider.Authenticate(context.Background(), Credentials{Token: "test-key-123"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id.Subject != "alice" {
		t.Errorf("subject = %q, want alice", id.Subject)
	}
	if id.AuthMethod != "apikey" {
		t.Errorf("auth_method = %q, want apikey", id.AuthMethod)
	}

	// Invalid key
	_, err = provider.Authenticate(context.Background(), Credentials{Token: "wrong-key"})
	if err == nil {
		t.Error("expected error for invalid key")
	}

	// Empty credentials
	_, err = provider.Authenticate(context.Background(), Credentials{})
	if err == nil {
		t.Error("expected error for empty credentials")
	}
}

func TestAPIKeyProvider_WithPrefix(t *testing.T) {
	store := NewMemoryKeyStore()
	store.AddKey("mcpd_key123", "bob", nil, time.Time{})

	provider := NewAPIKeyProvider(store, WithAPIKeyPrefix("mcpd_"))

	// Key with correct prefix
	id, err := provider.Authenticate(context.Background(), Credentials{Token: "mcpd_key123"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id.Subject != "bob" {
		t.Errorf("subject = %q, want bob", id.Subject)
	}

	// Key without prefix
	_, err = provider.Authenticate(context.Background(), Credentials{Token: "key123"})
	if err == nil {
		t.Error("expected error for missing prefix")
	}
}

func TestAPIKeyProvider_Expired(t *testing.T) {
	store := NewMemoryKeyStore()
	store.AddKey("expired-key", "charlie", nil, time.Now().Add(-time.Hour))

	provider := NewAPIKeyProvider(store)
	_, err := provider.Authenticate(context.Background(), Credentials{Token: "expired-key"})
	if err == nil {
		t.Error("expected error for expired key")
	}
	if !strings.Contains(err.Error(), "expired") {
		t.Errorf("error = %v, expected to mention 'expired'", err)
	}
}

func TestAPIKeyProvider_Revoked(t *testing.T) {
	store := NewMemoryKeyStore()
	store.AddKey("revoke-me", "dave", nil, time.Time{})

	// Revoke it
	store.Revoke(HashAPIKey("revoke-me"))

	provider := NewAPIKeyProvider(store)
	_, err := provider.Authenticate(context.Background(), Credentials{Token: "revoke-me"})
	if err == nil {
		t.Error("expected error for revoked key")
	}
	if !strings.Contains(err.Error(), "revoked") {
		t.Errorf("error = %v, expected to mention 'revoked'", err)
	}
}

func TestAPIKeyProvider_Name(t *testing.T) {
	provider := NewAPIKeyProvider(NewMemoryKeyStore())
	if provider.Name() != "apikey" {
		t.Errorf("Name() = %q, want apikey", provider.Name())
	}
}

func TestHashAPIKey(t *testing.T) {
	h1 := HashAPIKey("test")
	h2 := HashAPIKey("test")
	if h1 != h2 {
		t.Error("same key should produce same hash")
	}
	h3 := HashAPIKey("different")
	if h1 == h3 {
		t.Error("different keys should produce different hashes")
	}
	// SHA-256 produces a 64-char hex string
	if len(h1) != 64 {
		t.Errorf("hash length = %d, want 64", len(h1))
	}
}

func TestMemoryKeyStore_Lookup_Copy(t *testing.T) {
	store := NewMemoryKeyStore()
	store.AddKey("key1", "user1", map[string]any{"role": "admin"}, time.Time{})

	entry, _ := store.Lookup(context.Background(), HashAPIKey("key1"))
	entry.Claims["role"] = "modified"

	// Verify original is not modified
	entry2, _ := store.Lookup(context.Background(), HashAPIKey("key1"))
	if entry2.Claims["role"] != "admin" {
		t.Error("Lookup should return copies, not references")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// JWT provider tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestJWTProvider_Authenticate(t *testing.T) {
	secret := []byte("test-secret-key-for-hs256-signing")
	provider := NewJWTProvider(secret)

	// Create a valid token
	token, err := provider.SignToken(map[string]any{
		"sub": "user1",
		"iss": "test",
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Unix(),
	})
	if err != nil {
		t.Fatalf("SignToken: %v", err)
	}

	id, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if id.Subject != "user1" {
		t.Errorf("subject = %q, want user1", id.Subject)
	}
	if id.Issuer != "test" {
		t.Errorf("issuer = %q, want test", id.Issuer)
	}
	if id.AuthMethod != "jwt" {
		t.Errorf("auth_method = %q, want jwt", id.AuthMethod)
	}
}

func TestJWTProvider_ExpiredToken(t *testing.T) {
	secret := []byte("test-secret")
	provider := NewJWTProvider(secret, WithJWTClockSkew(0))

	token, _ := provider.SignToken(map[string]any{
		"sub": "user1",
		"exp": time.Now().Add(-time.Hour).Unix(),
	})

	_, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err == nil {
		t.Error("expected error for expired token")
	}
}

func TestJWTProvider_NotBefore(t *testing.T) {
	secret := []byte("test-secret")
	provider := NewJWTProvider(secret, WithJWTClockSkew(0))

	token, _ := provider.SignToken(map[string]any{
		"sub": "user1",
		"nbf": time.Now().Add(time.Hour).Unix(),
		"exp": time.Now().Add(2 * time.Hour).Unix(),
	})

	_, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err == nil {
		t.Error("expected error for not-yet-valid token")
	}
}

func TestJWTProvider_IssuerValidation(t *testing.T) {
	secret := []byte("test-secret")
	provider := NewJWTProvider(secret, WithJWTIssuer("expected-issuer"))

	// Wrong issuer
	token, _ := provider.SignToken(map[string]any{
		"sub": "user1",
		"iss": "wrong-issuer",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	_, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err == nil {
		t.Error("expected error for wrong issuer")
	}

	// Correct issuer
	token, _ = provider.SignToken(map[string]any{
		"sub": "user1",
		"iss": "expected-issuer",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	id, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id.Subject != "user1" {
		t.Errorf("subject = %q, want user1", id.Subject)
	}
}

func TestJWTProvider_AudienceValidation(t *testing.T) {
	secret := []byte("test-secret")
	provider := NewJWTProvider(secret, WithJWTAudience("my-service"))

	// Single string audience
	token, _ := provider.SignToken(map[string]any{
		"sub": "user1",
		"aud": "my-service",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	_, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err != nil {
		t.Fatalf("unexpected error for matching audience: %v", err)
	}

	// Array audience
	token, _ = provider.SignToken(map[string]any{
		"sub": "user1",
		"aud": []string{"other-service", "my-service"},
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	_, err = provider.Authenticate(context.Background(), Credentials{Token: token})
	if err != nil {
		t.Fatalf("unexpected error for array audience: %v", err)
	}

	// Wrong audience
	token, _ = provider.SignToken(map[string]any{
		"sub": "user1",
		"aud": "wrong-service",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	_, err = provider.Authenticate(context.Background(), Credentials{Token: token})
	if err == nil {
		t.Error("expected error for wrong audience")
	}
}

func TestJWTProvider_InvalidSignature(t *testing.T) {
	provider := NewJWTProvider([]byte("secret-1"))

	// Token signed with different secret
	other := NewJWTProvider([]byte("secret-2"))
	token, _ := other.SignToken(map[string]any{
		"sub": "user1",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	_, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err == nil {
		t.Error("expected error for invalid signature")
	}
}

func TestJWTProvider_MalformedToken(t *testing.T) {
	provider := NewJWTProvider([]byte("secret"))

	tests := []struct {
		name  string
		token string
	}{
		{"empty", ""},
		{"one_part", "abc"},
		{"two_parts", "abc.def"},
		{"four_parts", "a.b.c.d"},
		{"bad_base64", "!!!.!!!.!!!"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := provider.Authenticate(context.Background(), Credentials{Token: tt.token})
			if err == nil {
				t.Error("expected error for malformed token")
			}
		})
	}
}

func TestJWTProvider_ExtraClaims(t *testing.T) {
	secret := []byte("test-secret")
	provider := NewJWTProvider(secret)

	token, _ := provider.SignToken(map[string]any{
		"sub":    "user1",
		"exp":    time.Now().Add(time.Hour).Unix(),
		"role":   "admin",
		"tenant": "acme",
	})

	id, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if id.ClaimString("role") != "admin" {
		t.Errorf("role claim = %q, want admin", id.ClaimString("role"))
	}
	if id.ClaimString("tenant") != "acme" {
		t.Errorf("tenant claim = %q, want acme", id.ClaimString("tenant"))
	}
}

func TestJWTProvider_Revocation(t *testing.T) {
	revoker := NewMemoryRevoker()
	secret := []byte("test-secret")
	provider := NewJWTProvider(secret, WithJWTRevoker(revoker))

	token, _ := provider.SignToken(map[string]any{
		"sub": "user1",
		"jti": "token-123",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	// Not revoked — should succeed
	_, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Revoke it
	revoker.Revoke(context.Background(), "token-123")

	// Now should fail
	_, err = provider.Authenticate(context.Background(), Credentials{Token: token})
	if err == nil {
		t.Error("expected error for revoked token")
	}
}

func TestJWTProvider_Name(t *testing.T) {
	p := NewJWTProvider([]byte("s"))
	if p.Name() != "jwt" {
		t.Errorf("Name() = %q, want jwt", p.Name())
	}
}

func TestJWTProvider_ClockSkew(t *testing.T) {
	secret := []byte("test-secret")
	// Token expired 10 seconds ago, but with 60s skew
	provider := NewJWTProvider(secret, WithJWTClockSkew(60*time.Second))

	token, _ := provider.SignToken(map[string]any{
		"sub": "user1",
		"exp": time.Now().Add(-10 * time.Second).Unix(),
	})

	_, err := provider.Authenticate(context.Background(), Credentials{Token: token})
	if err != nil {
		t.Errorf("expected success with clock skew, got: %v", err)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// OAuth2 provider tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestOAuth2Provider_Authenticate(t *testing.T) {
	// Set up a mock introspection endpoint
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify it's a POST with form body
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		r.ParseForm()
		token := r.Form.Get("token")

		user, pass, _ := r.BasicAuth()
		if user != "client-id" || pass != "client-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		if token == "valid-token" {
			json.NewEncoder(w).Encode(map[string]any{
				"active":    true,
				"sub":       "user1",
				"iss":       "https://auth.example.com",
				"scope":     "read write",
				"client_id": "client-id",
				"exp":       time.Now().Add(time.Hour).Unix(),
			})
		} else {
			json.NewEncoder(w).Encode(map[string]any{"active": false})
		}
	}))
	defer srv.Close()

	provider := NewOAuth2Provider(srv.URL, "client-id", "client-secret")

	// Valid token
	id, err := provider.Authenticate(context.Background(), Credentials{Token: "valid-token"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id.Subject != "user1" {
		t.Errorf("subject = %q, want user1", id.Subject)
	}
	if id.AuthMethod != "oauth2" {
		t.Errorf("auth_method = %q, want oauth2", id.AuthMethod)
	}

	// Invalid token
	_, err = provider.Authenticate(context.Background(), Credentials{Token: "invalid-token"})
	if err == nil {
		t.Error("expected error for inactive token")
	}

	// Empty token
	_, err = provider.Authenticate(context.Background(), Credentials{})
	if err == nil {
		t.Error("expected error for empty token")
	}
}

func TestOAuth2Provider_RequiredScopes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"active": true,
			"sub":    "user1",
			"scope":  "read",
		})
	}))
	defer srv.Close()

	provider := NewOAuth2Provider(srv.URL, "", "",
		WithOAuth2RequiredScopes("read", "write"),
	)

	_, err := provider.Authenticate(context.Background(), Credentials{Token: "token"})
	if err == nil {
		t.Error("expected error for missing scope 'write'")
	}
	if !strings.Contains(err.Error(), "write") {
		t.Errorf("error = %v, expected to mention 'write'", err)
	}
}

func TestOAuth2Provider_Cache(t *testing.T) {
	callCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callCount++
		json.NewEncoder(w).Encode(map[string]any{
			"active": true,
			"sub":    "user1",
		})
	}))
	defer srv.Close()

	provider := NewOAuth2Provider(srv.URL, "", "",
		WithOAuth2CacheTTL(time.Minute),
	)

	// First call — cache miss
	_, err := provider.Authenticate(context.Background(), Credentials{Token: "token"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 1 {
		t.Errorf("callCount = %d, want 1", callCount)
	}

	// Second call — cache hit
	_, err = provider.Authenticate(context.Background(), Credentials{Token: "token"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 1 {
		t.Errorf("callCount = %d, want 1 (cached)", callCount)
	}
}

func TestOAuth2Provider_NoCacheWhenDisabled(t *testing.T) {
	callCount := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		callCount++
		json.NewEncoder(w).Encode(map[string]any{
			"active": true,
			"sub":    "user1",
		})
	}))
	defer srv.Close()

	provider := NewOAuth2Provider(srv.URL, "", "",
		WithOAuth2CacheTTL(0),
	)

	provider.Authenticate(context.Background(), Credentials{Token: "token"})
	provider.Authenticate(context.Background(), Credentials{Token: "token"})
	if callCount != 2 {
		t.Errorf("callCount = %d, want 2 (no cache)", callCount)
	}
}

func TestOAuth2Provider_Name(t *testing.T) {
	p := NewOAuth2Provider("http://example.com", "", "")
	if p.Name() != "oauth2" {
		t.Errorf("Name() = %q, want oauth2", p.Name())
	}
}

func TestOAuth2Provider_IssuerValidation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"active": true,
			"sub":    "user1",
			"iss":    "wrong-issuer",
		})
	}))
	defer srv.Close()

	provider := NewOAuth2Provider(srv.URL, "", "",
		WithOAuth2Issuer("expected-issuer"),
		WithOAuth2CacheTTL(0),
	)

	_, err := provider.Authenticate(context.Background(), Credentials{Token: "token"})
	if err == nil {
		t.Error("expected error for wrong issuer")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// mTLS provider tests
// ═══════════════════════════════════════════════════════════════════════════════

func newTestCert(cn string, ous []string, dns []string) *x509.Certificate {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			CommonName:         cn,
			Organization:       []string{"Test Org"},
			OrganizationalUnit: ous,
		},
		DNSNames:  dns,
		NotBefore: time.Now().Add(-time.Hour),
		NotAfter:  time.Now().Add(24 * time.Hour),
	}
	certDER, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	cert, _ := x509.ParseCertificate(certDER)
	return cert
}

func TestMTLSProvider_Authenticate(t *testing.T) {
	cert := newTestCert("client.example.com", nil, []string{"client.example.com"})
	provider := NewMTLSProvider()

	id, err := provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{cert}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id.Subject != "client.example.com" {
		t.Errorf("subject = %q, want client.example.com", id.Subject)
	}
	if id.AuthMethod != "mtls" {
		t.Errorf("auth_method = %q, want mtls", id.AuthMethod)
	}
}

func TestMTLSProvider_AllowedCNs(t *testing.T) {
	cert := newTestCert("allowed.example.com", nil, nil)
	provider := NewMTLSProvider(WithMTLSAllowedCNs("allowed.example.com"))

	_, err := provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{cert}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Not in allowed list
	cert2 := newTestCert("denied.example.com", nil, nil)
	_, err = provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{cert2}},
	})
	if err == nil {
		t.Error("expected error for disallowed CN")
	}
}

func TestMTLSProvider_AllowedOUs(t *testing.T) {
	cert := newTestCert("client", []string{"Engineering"}, nil)
	provider := NewMTLSProvider(WithMTLSAllowedOUs("Engineering"))

	_, err := provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{cert}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Wrong OU
	cert2 := newTestCert("client", []string{"Marketing"}, nil)
	_, err = provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{cert2}},
	})
	if err == nil {
		t.Error("expected error for disallowed OU")
	}
}

func TestMTLSProvider_NoCertificates(t *testing.T) {
	provider := NewMTLSProvider()

	// Wrong type
	_, err := provider.Authenticate(context.Background(), Credentials{Type: "bearer"})
	if err == nil {
		t.Error("expected error for wrong credential type")
	}

	// No certs
	_, err = provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{},
	})
	if err == nil {
		t.Error("expected error for no certificates")
	}

	// Empty cert list
	_, err = provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{}},
	})
	if err == nil {
		t.Error("expected error for empty certificate list")
	}
}

func TestMTLSProvider_CustomSubjectExtractor(t *testing.T) {
	cert := newTestCert("client.example.com", nil, []string{"custom.dns"})
	provider := NewMTLSProvider(WithMTLSSubjectExtractor(func(c *x509.Certificate) string {
		return "custom:" + c.Subject.CommonName
	}))

	id, err := provider.Authenticate(context.Background(), Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{cert}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id.Subject != "custom:client.example.com" {
		t.Errorf("subject = %q, want custom:client.example.com", id.Subject)
	}
}

func TestMTLSProvider_Name(t *testing.T) {
	p := NewMTLSProvider()
	if p.Name() != "mtls" {
		t.Errorf("Name() = %q, want mtls", p.Name())
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Token revocation tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestMemoryRevoker(t *testing.T) {
	r := NewMemoryRevoker()

	// Not revoked initially
	revoked, err := r.IsRevoked(context.Background(), "token1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if revoked {
		t.Error("expected not revoked")
	}

	// Revoke
	if err := r.Revoke(context.Background(), "token1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Now revoked
	revoked, err = r.IsRevoked(context.Background(), "token1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !revoked {
		t.Error("expected revoked")
	}

	if r.Count() != 1 {
		t.Errorf("Count() = %d, want 1", r.Count())
	}
}

func TestMemoryRevoker_Purge(t *testing.T) {
	r := NewMemoryRevoker()

	// Manually set an old revocation
	r.mu.Lock()
	r.revoked["old-token"] = time.Now().Add(-2 * time.Hour)
	r.revoked["new-token"] = time.Now()
	r.mu.Unlock()

	purged := r.Purge(time.Hour)
	if purged != 1 {
		t.Errorf("Purge returned %d, want 1", purged)
	}
	if r.Count() != 1 {
		t.Errorf("Count after purge = %d, want 1", r.Count())
	}

	// "new-token" should still be revoked
	revoked, _ := r.IsRevoked(context.Background(), "new-token")
	if !revoked {
		t.Error("expected new-token to still be revoked")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Auth middleware tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestMiddleware_AuthenticatedRequest(t *testing.T) {
	store := NewMemoryKeyStore()
	store.AddKey("valid-key", "alice", nil, time.Time{})

	providers := []AuthProvider{NewAPIKeyProvider(store)}
	mw := Middleware(providers)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := IdentityFromContext(r.Context())
		if id == nil {
			t.Error("expected identity in context")
			return
		}
		w.WriteHeader(http.StatusOK)
		fmt.Fprintf(w, "hello %s", id.Subject)
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("X-API-Key", "valid-key")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "alice") {
		t.Errorf("body = %q, want to contain 'alice'", rec.Body.String())
	}
}

func TestMiddleware_UnauthenticatedRequest(t *testing.T) {
	store := NewMemoryKeyStore()
	providers := []AuthProvider{NewAPIKeyProvider(store)}
	mw := Middleware(providers)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("handler should not be called for unauthenticated request")
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}

	// Should have WWW-Authenticate header
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Error("expected WWW-Authenticate header")
	}
}

func TestMiddleware_SkipPaths(t *testing.T) {
	providers := []AuthProvider{NewAPIKeyProvider(NewMemoryKeyStore())}
	mw := Middleware(providers, SkipPaths("/healthz", "/metrics"))

	called := false
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/healthz", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (skipped path)", rec.Code)
	}
	if !called {
		t.Error("handler should have been called for skipped path")
	}
}

func TestMiddleware_AllowAnonymous(t *testing.T) {
	providers := []AuthProvider{NewAPIKeyProvider(NewMemoryKeyStore())}
	mw := Middleware(providers, AllowAnonymous())

	called := false
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		id := IdentityFromContext(r.Context())
		if id != nil {
			t.Error("expected nil identity for anonymous request")
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (allow anonymous)", rec.Code)
	}
	if !called {
		t.Error("handler should have been called")
	}
}

func TestMiddleware_BearerToken(t *testing.T) {
	secret := []byte("test-secret")
	jwtProv := NewJWTProvider(secret)
	token, _ := jwtProv.SignToken(map[string]any{
		"sub": "jwt-user",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	providers := []AuthProvider{jwtProv}
	mw := Middleware(providers)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := IdentityFromContext(r.Context())
		if id == nil || id.Subject != "jwt-user" {
			t.Errorf("expected jwt-user identity, got %v", id)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", rec.Code)
	}
}

func TestMiddleware_MultipleProviders(t *testing.T) {
	// JWT provider
	secret := []byte("test-secret")
	jwtProv := NewJWTProvider(secret)

	// API key provider
	store := NewMemoryKeyStore()
	store.AddKey("my-api-key", "apikey-user", nil, time.Time{})
	apiProv := NewAPIKeyProvider(store)

	providers := []AuthProvider{jwtProv, apiProv}
	mw := Middleware(providers)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := IdentityFromContext(r.Context())
		fmt.Fprintf(w, "user=%s method=%s", id.Subject, id.AuthMethod)
	}))

	// Test with API key
	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("X-API-Key", "my-api-key")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("api key: status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "apikey-user") {
		t.Errorf("api key: body = %q", rec.Body.String())
	}
}

func TestMiddleware_InvalidCredentials(t *testing.T) {
	store := NewMemoryKeyStore()
	store.AddKey("valid-key", "alice", nil, time.Time{})

	providers := []AuthProvider{NewAPIKeyProvider(store)}
	mw := Middleware(providers)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("handler should not be called")
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	req.Header.Set("X-API-Key", "wrong-key")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", rec.Code)
	}
}

func TestMiddleware_CustomUnauthorizedHandler(t *testing.T) {
	providers := []AuthProvider{NewAPIKeyProvider(NewMemoryKeyStore())}
	customCalled := false
	mw := Middleware(providers, OnUnauthenticated(func(w http.ResponseWriter, _ *http.Request, _ error) {
		customCalled = true
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte("custom error"))
	}))

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("handler should not be called")
	}))

	req := httptest.NewRequest("POST", "/mcp", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !customCalled {
		t.Error("custom handler should have been called")
	}
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
}

func TestRequireAuth(t *testing.T) {
	// Set up a handler behind RequireAuth
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := RequireAuth("jwt")(inner)

	// No identity → 401
	req := httptest.NewRequest("POST", "/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("no identity: status = %d, want 401", rec.Code)
	}

	// Wrong method → 403
	req = httptest.NewRequest("POST", "/", nil)
	req = req.WithContext(WithIdentity(req.Context(), &Identity{Subject: "user1", AuthMethod: "apikey"}))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("wrong method: status = %d, want 403", rec.Code)
	}

	// Correct method → 200
	req = httptest.NewRequest("POST", "/", nil)
	req = req.WithContext(WithIdentity(req.Context(), &Identity{Subject: "user1", AuthMethod: "jwt"}))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("correct method: status = %d, want 200", rec.Code)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Credential extraction tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestExtractHTTPCredentials_Bearer(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("Authorization", "Bearer my-token")

	creds := extractHTTPCredentials(req)
	if creds == nil {
		t.Fatal("expected credentials")
	}
	if creds.Type != "bearer" {
		t.Errorf("type = %q, want bearer", creds.Type)
	}
	if creds.Token != "my-token" {
		t.Errorf("token = %q, want my-token", creds.Token)
	}
}

func TestExtractHTTPCredentials_APIKey(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("X-API-Key", "key-123")

	creds := extractHTTPCredentials(req)
	if creds == nil {
		t.Fatal("expected credentials")
	}
	if creds.Type != "apikey" {
		t.Errorf("type = %q, want apikey", creds.Type)
	}
	if creds.Token != "key-123" {
		t.Errorf("token = %q, want key-123", creds.Token)
	}
}

func TestExtractHTTPCredentials_None(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	creds := extractHTTPCredentials(req)
	if creds != nil {
		t.Errorf("expected nil credentials, got %+v", creds)
	}
}

func TestExtractHTTPCredentials_Priority(t *testing.T) {
	// Authorization header takes priority over X-API-Key
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("Authorization", "Bearer jwt-token")
	req.Header.Set("X-API-Key", "api-key")

	creds := extractHTTPCredentials(req)
	if creds.Type != "bearer" {
		t.Errorf("type = %q, want bearer (priority over apikey)", creds.Type)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Helper/edge case tests
// ═══════════════════════════════════════════════════════════════════════════════

func TestAudience_UnmarshalJSON(t *testing.T) {
	tests := []struct {
		name string
		json string
		want []string
	}{
		{"string", `"my-aud"`, []string{"my-aud"}},
		{"array", `["a","b"]`, []string{"a", "b"}},
		{"null", `null`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var a audience
			if err := a.UnmarshalJSON([]byte(tt.json)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(a) != len(tt.want) {
				t.Errorf("len = %d, want %d", len(a), len(tt.want))
			}
		})
	}
}

func TestBase64URLHelpers(t *testing.T) {
	data := []byte("hello world")
	encoded := base64URLEncode(data)
	decoded, err := base64URLDecode(encoded)
	if err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if !bytes.Equal(decoded, data) {
		t.Errorf("round-trip failed: got %q", decoded)
	}
}

func TestExtractPeerCertificates(t *testing.T) {
	cert := newTestCert("test", nil, nil)
	creds := Credentials{
		Type:  "mtls",
		Extra: map[string]any{"peer_certificates": []*x509.Certificate{cert}},
	}
	certs := ExtractPeerCertificates(creds)
	if len(certs) != 1 {
		t.Errorf("len = %d, want 1", len(certs))
	}

	// No extra
	certs = ExtractPeerCertificates(Credentials{})
	if certs != nil {
		t.Error("expected nil for no extra")
	}
}
