package auth

import (
	"context"
	"testing"
	"time"
)

// ─── JWT Benchmarks ─────────────────────────────────────────────────────────

func BenchmarkJWTProvider_Authenticate(b *testing.B) {
	secret := []byte("bench-secret-key-for-hs256-testing")
	provider := NewJWTProvider(secret, WithJWTIssuer("bench"), WithJWTAudience("mcpd"))

	token, err := provider.SignToken(map[string]any{
		"sub":   "bench-user",
		"iss":   "bench",
		"aud":   "mcpd",
		"roles": []any{"admin"},
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		b.Fatal(err)
	}

	creds := Credentials{Token: token}
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		identity, err := provider.Authenticate(ctx, creds)
		if err != nil {
			b.Fatal(err)
		}
		if identity.Subject == "" {
			b.Fatal("expected subject")
		}
	}
}

func BenchmarkJWTProvider_Authenticate_Parallel(b *testing.B) {
	secret := []byte("bench-secret-key-for-hs256-testing")
	provider := NewJWTProvider(secret, WithJWTIssuer("bench"), WithJWTAudience("mcpd"))

	token, err := provider.SignToken(map[string]any{
		"sub":   "bench-user",
		"iss":   "bench",
		"aud":   "mcpd",
		"roles": []any{"admin"},
		"iat":   time.Now().Unix(),
		"exp":   time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		b.Fatal(err)
	}

	creds := Credentials{Token: token}
	ctx := context.Background()

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, err := provider.Authenticate(ctx, creds)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}

// ─── API Key Benchmarks ────────────────────────────────────────────────────

func BenchmarkAPIKeyProvider_Authenticate(b *testing.B) {
	store := &benchKeyStore{
		keys: map[string]*APIKeyEntry{},
	}
	key := "mcpd_bench_api_key_12345"
	hash := HashAPIKey(key)
	store.keys[hash] = &APIKeyEntry{
		Hash:    hash,
		Subject: "bench-user",
		Claims:  map[string]any{"roles": []any{"viewer"}},
	}

	provider := NewAPIKeyProvider(store, WithAPIKeyPrefix("mcpd_"))
	creds := Credentials{Token: key}
	ctx := context.Background()

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		identity, err := provider.Authenticate(ctx, creds)
		if err != nil {
			b.Fatal(err)
		}
		if identity.Subject == "" {
			b.Fatal("expected subject")
		}
	}
}

// ─── Helpers ────────────────────────────────────────────────────────────────

// benchKeyStore is a trivial in-memory API key store for benchmarks.
type benchKeyStore struct {
	keys map[string]*APIKeyEntry
}

func (s *benchKeyStore) Lookup(_ context.Context, hash string) (*APIKeyEntry, error) {
	return s.keys[hash], nil
}
