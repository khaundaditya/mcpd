package tenant

import (
	"context"
	"net/http"

	"github.com/mcp-framework/mcpd/pkg/auth"
)

// ──────────────────────────────────────────────────────────────────────────────
// Context propagation
// ──────────────────────────────────────────────────────────────────────────────

type tenantContextKey struct{}

// observabilityTenantKey is the context key used by the observability package
// to read tenant_id. We set this in addition to tenantContextKey so that the
// ContextHandler (slog) can inject tenant_id into every log line without an
// import dependency on this package.
type observabilityTenantKey string

const obsTenantKey observabilityTenantKey = "tenant_id"

// WithTenantID stores a tenant ID in the context.
// It sets both the tenant-package key and the observability key.
func WithTenantID(ctx context.Context, tenantID string) context.Context {
	ctx = context.WithValue(ctx, tenantContextKey{}, tenantID)
	ctx = context.WithValue(ctx, obsTenantKey, tenantID)
	return ctx
}

// TenantFromContext retrieves the tenant ID from the context.
// Returns the empty string if no tenant is set.
func TenantFromContext(ctx context.Context) string {
	if id, ok := ctx.Value(tenantContextKey{}).(string); ok {
		return id
	}
	return ""
}

// ──────────────────────────────────────────────────────────────────────────────
// Identification strategies
// ──────────────────────────────────────────────────────────────────────────────

// IdentMethod controls how the tenant ID is extracted.
type IdentMethod string

const (
	// IdentClaim extracts tenant from Identity.Claims.
	IdentClaim IdentMethod = "claim"

	// IdentHeader extracts tenant from an HTTP header.
	IdentHeader IdentMethod = "header"

	// IdentBoth tries claim first, then falls back to header.
	IdentBoth IdentMethod = "both"
)

const (
	// DefaultClaimKey is the default claims key for tenant identification.
	DefaultClaimKey = "tenant"

	// DefaultHeaderName is the default HTTP header for tenant identification.
	DefaultHeaderName = "X-Tenant-Id"

	// DefaultTenant is the fallback tenant when none is resolved.
	DefaultTenant = "default"
)

// Resolver identifies the tenant from request context.
type Resolver struct {
	method        IdentMethod
	claimKey      string
	headerName    string
	defaultTenant string
}

// ResolverOption configures a Resolver.
type ResolverOption func(*Resolver)

// WithMethod sets the identification method.
func WithMethod(m IdentMethod) ResolverOption {
	return func(r *Resolver) { r.method = m }
}

// WithClaimKey sets the claim key to read the tenant from.
func WithClaimKey(key string) ResolverOption {
	return func(r *Resolver) { r.claimKey = key }
}

// WithHeaderName sets the HTTP header to read the tenant from.
func WithHeaderName(name string) ResolverOption {
	return func(r *Resolver) { r.headerName = name }
}

// WithDefaultTenant sets the fallback tenant ID.
func WithDefaultTenant(id string) ResolverOption {
	return func(r *Resolver) { r.defaultTenant = id }
}

// NewResolver creates a Resolver.
func NewResolver(opts ...ResolverOption) *Resolver {
	r := &Resolver{
		method:        IdentClaim,
		claimKey:      DefaultClaimKey,
		headerName:    DefaultHeaderName,
		defaultTenant: DefaultTenant,
	}
	for _, opt := range opts {
		opt(r)
	}
	return r
}

// Resolve determines the tenant ID from context and optional HTTP request.
// It returns the tenant ID (never empty — falls back to defaultTenant).
func (r *Resolver) Resolve(ctx context.Context, req *http.Request) string {
	switch r.method {
	case IdentClaim:
		if t := r.fromClaim(ctx); t != "" {
			return t
		}
	case IdentHeader:
		if req != nil {
			if t := r.fromHeader(req); t != "" {
				return t
			}
		}
	case IdentBoth:
		if t := r.fromClaim(ctx); t != "" {
			return t
		}
		if req != nil {
			if t := r.fromHeader(req); t != "" {
				return t
			}
		}
	}
	return r.defaultTenant
}

func (r *Resolver) fromClaim(ctx context.Context) string {
	id := auth.IdentityFromContext(ctx)
	if id == nil {
		return ""
	}
	return id.ClaimString(r.claimKey)
}

func (r *Resolver) fromHeader(req *http.Request) string {
	return req.Header.Get(r.headerName)
}

// ──────────────────────────────────────────────────────────────────────────────
// HTTP Middleware
// ──────────────────────────────────────────────────────────────────────────────

// Middleware returns an HTTP middleware that extracts the tenant ID and
// stores it in the request context. Must be placed after auth middleware.
func Middleware(resolver *Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tenantID := resolver.Resolve(r.Context(), r)
			ctx := WithTenantID(r.Context(), tenantID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
