package transport

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"os"
)

// TLSConfig holds TLS configuration options.
type TLSConfig struct {
	// CertFile is the path to the TLS certificate file.
	CertFile string
	// KeyFile is the path to the TLS private key file.
	KeyFile string
	// MinVersion is the minimum TLS version. Default is TLS 1.2.
	MinVersion uint16
	// ClientAuth specifies the TLS client authentication policy.
	ClientAuth tls.ClientAuthType
	// ClientCAs is the path to the CA certificate file for client verification (mTLS).
	ClientCAs string
}

// DefaultTLSConfig returns a secure TLS configuration with sensible defaults.
//
// The defaults enforce:
//   - TLS 1.2 minimum (TLS 1.3 preferred)
//   - Secure cipher suites only (no CBC, no RC4)
//   - Curve preferences: X25519, P-256, P-384
func DefaultTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		CurvePreferences: []tls.CurveID{
			tls.X25519,
			tls.CurveP256,
			tls.CurveP384,
		},
		CipherSuites: []uint16{
			// TLS 1.3 cipher suites are automatically included and not configurable.
			// These are for TLS 1.2:
			tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
			tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,
			tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256,
			tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305_SHA256,
		},
	}
}

// NewTLSConfig creates a *tls.Config from the given TLSConfig.
// It loads the certificate and key from disk and applies secure defaults.
func NewTLSConfig(cfg TLSConfig) (*tls.Config, error) {
	tlsConfig := DefaultTLSConfig()

	if cfg.MinVersion != 0 {
		if cfg.MinVersion < tls.VersionTLS12 {
			return nil, fmt.Errorf("minimum TLS version must be >= 1.2")
		}
		tlsConfig.MinVersion = cfg.MinVersion
	}

	cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load TLS certificate: %w", err)
	}
	tlsConfig.Certificates = []tls.Certificate{cert}

	if cfg.ClientAuth != 0 {
		tlsConfig.ClientAuth = cfg.ClientAuth
	}

	if cfg.ClientCAs != "" {
		caCert, err := os.ReadFile(cfg.ClientCAs)
		if err != nil {
			return nil, fmt.Errorf("read client CA cert: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(caCert) {
			return nil, fmt.Errorf("failed to parse client CA certificate")
		}
		tlsConfig.ClientCAs = pool
	}

	return tlsConfig, nil
}
