package auth

import (
	"context"
	"crypto/x509"
	"fmt"
	"strings"
)

// MTLSOption configures the mTLS provider.
type MTLSOption func(*MTLSProvider)

// WithMTLSSubjectExtractor sets a custom function to extract the subject from
// the peer certificate. Default extracts the Common Name (CN).
func WithMTLSSubjectExtractor(fn func(*x509.Certificate) string) MTLSOption {
	return func(p *MTLSProvider) { p.subjectExtractor = fn }
}

// WithMTLSAllowedCNs restricts authentication to certificates with specific
// Common Names. If empty, any valid certificate is accepted.
func WithMTLSAllowedCNs(cns ...string) MTLSOption {
	return func(p *MTLSProvider) { p.allowedCNs = cns }
}

// WithMTLSAllowedOUs restricts authentication to certificates with specific
// Organizational Units. If empty, OU is not checked.
func WithMTLSAllowedOUs(ous ...string) MTLSOption {
	return func(p *MTLSProvider) { p.allowedOUs = ous }
}

// MTLSProvider authenticates clients using mutual TLS (client certificates).
//
// The provider expects the TLS peer certificates to be available in the
// Credentials.Extra map under the key "peer_certificates". The HTTP transport
// layer should extract these from the TLS connection state.
type MTLSProvider struct {
	subjectExtractor func(*x509.Certificate) string
	allowedCNs       []string
	allowedOUs       []string
}

// NewMTLSProvider creates a new mTLS authentication provider.
func NewMTLSProvider(opts ...MTLSOption) *MTLSProvider {
	p := &MTLSProvider{
		subjectExtractor: defaultSubjectExtractor,
	}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Name returns "mtls".
func (p *MTLSProvider) Name() string { return "mtls" }

// Authenticate verifies the client's TLS certificate.
func (p *MTLSProvider) Authenticate(_ context.Context, creds Credentials) (*Identity, error) {
	if creds.Type != "mtls" {
		return nil, ErrUnauthenticated
	}

	// Extract peer certificates from the Extra map
	certsRaw, ok := creds.Extra["peer_certificates"]
	if !ok {
		return nil, ErrUnauthenticated
	}

	certs, ok := certsRaw.([]*x509.Certificate)
	if !ok || len(certs) == 0 {
		return nil, ErrUnauthenticated
	}

	// The first certificate is the leaf (client certificate)
	leaf := certs[0]

	// Validate CN if restrictions are configured
	if len(p.allowedCNs) > 0 {
		if !containsString(p.allowedCNs, leaf.Subject.CommonName) {
			return nil, fmt.Errorf("%w: CN %q not in allowed list", ErrInvalidCredentials, leaf.Subject.CommonName)
		}
	}

	// Validate OU if restrictions are configured
	if len(p.allowedOUs) > 0 {
		found := false
		for _, ou := range leaf.Subject.OrganizationalUnit {
			if containsString(p.allowedOUs, ou) {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("%w: no matching OU", ErrInvalidCredentials)
		}
	}

	subject := p.subjectExtractor(leaf)

	identity := &Identity{
		Subject:    subject,
		Issuer:     leaf.Issuer.CommonName,
		AuthMethod: "mtls",
		Claims: map[string]any{
			"cn":           leaf.Subject.CommonName,
			"serial":       leaf.SerialNumber.String(),
			"dns_names":    leaf.DNSNames,
			"organization": leaf.Subject.Organization,
			"ou":           leaf.Subject.OrganizationalUnit,
		},
	}

	if !leaf.NotAfter.IsZero() {
		identity.ExpiresAt = leaf.NotAfter
	}
	if !leaf.NotBefore.IsZero() {
		identity.IssuedAt = leaf.NotBefore
	}

	return identity, nil
}

func defaultSubjectExtractor(cert *x509.Certificate) string {
	// Use SAN DNS name if available, otherwise fall back to CN
	if len(cert.DNSNames) > 0 {
		return cert.DNSNames[0]
	}
	if cert.Subject.CommonName != "" {
		return cert.Subject.CommonName
	}
	// Last resort: use the full subject string
	return strings.ReplaceAll(cert.Subject.String(), " ", "")
}
