package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ─── Duration marshaling ────────────────────────────────────────────────────

func TestDuration_YAML(t *testing.T) {
	tests := []struct {
		input string
		want  time.Duration
	}{
		{"30s", 30 * time.Second},
		{"5m", 5 * time.Minute},
		{"1h30m", 90 * time.Minute},
		{"0s", 0},
		{"100ms", 100 * time.Millisecond},
	}
	for _, tt := range tests {
		var d Duration
		err := d.UnmarshalYAML(func(v any) error {
			*(v.(*string)) = tt.input
			return nil
		})
		if err != nil {
			t.Errorf("UnmarshalYAML(%q) error: %v", tt.input, err)
			continue
		}
		if d.Duration != tt.want {
			t.Errorf("UnmarshalYAML(%q) = %v, want %v", tt.input, d.Duration, tt.want)
		}
	}
}

func TestDuration_JSON(t *testing.T) {
	d := Duration{30 * time.Second}
	b, err := d.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `"30s"` {
		t.Errorf("MarshalJSON() = %s, want %q", b, "30s")
	}

	var d2 Duration
	if err := d2.UnmarshalJSON(b); err != nil {
		t.Fatal(err)
	}
	if d2.Duration != 30*time.Second {
		t.Errorf("UnmarshalJSON roundtrip = %v, want 30s", d2.Duration)
	}
}

func TestDuration_YAML_Invalid(t *testing.T) {
	var d Duration
	err := d.UnmarshalYAML(func(v any) error {
		*(v.(*string)) = "not-a-duration"
		return nil
	})
	if err == nil {
		t.Error("expected error for invalid duration")
	}
}

// ─── Default config ─────────────────────────────────────────────────────────

func TestDefault(t *testing.T) {
	cfg := Default()

	if cfg.Server.Name != "mcpd" {
		t.Errorf("Default server.name = %q, want %q", cfg.Server.Name, "mcpd")
	}
	if cfg.Server.Address != ":8080" {
		t.Errorf("Default server.address = %q, want %q", cfg.Server.Address, ":8080")
	}
	if cfg.Transport.Type != "http" {
		t.Errorf("Default transport.type = %q, want %q", cfg.Transport.Type, "http")
	}
	if cfg.Transport.Path != "/mcp" {
		t.Errorf("Default transport.path = %q, want %q", cfg.Transport.Path, "/mcp")
	}
	if cfg.Logging.Level != "info" {
		t.Errorf("Default logging.level = %q, want %q", cfg.Logging.Level, "info")
	}
	if cfg.Server.ShutdownTimeout.Duration != 30*time.Second {
		t.Errorf("Default shutdown_timeout = %v, want 30s", cfg.Server.ShutdownTimeout.Duration)
	}
	if cfg.Server.MaxBodySize != 4<<20 {
		t.Errorf("Default max_body_size = %d, want %d", cfg.Server.MaxBodySize, 4<<20)
	}
}

func TestDefault_Validates(t *testing.T) {
	cfg := Default()
	if err := Validate(cfg); err != nil {
		t.Errorf("Default config should validate: %v", err)
	}
}

// ─── YAML loading ───────────────────────────────────────────────────────────

func TestLoad_YAML(t *testing.T) {
	yaml := `
server:
  name: test-server
  address: ":9090"
  shutdown_timeout: 10s
  read_timeout: 5s
  max_body_size: 1048576
transport:
  type: http
  path: /mcp
logging:
  level: debug
  format: text
`
	cfg, err := LoadBytes([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Name != "test-server" {
		t.Errorf("server.name = %q, want %q", cfg.Server.Name, "test-server")
	}
	if cfg.Server.Address != ":9090" {
		t.Errorf("server.address = %q, want %q", cfg.Server.Address, ":9090")
	}
	if cfg.Server.ShutdownTimeout.Duration != 10*time.Second {
		t.Errorf("shutdown_timeout = %v, want 10s", cfg.Server.ShutdownTimeout.Duration)
	}
	if cfg.Logging.Level != "debug" {
		t.Errorf("logging.level = %q, want %q", cfg.Logging.Level, "debug")
	}
	if cfg.Logging.Format != "text" {
		t.Errorf("logging.format = %q, want %q", cfg.Logging.Format, "text")
	}
}

func TestLoad_JSON(t *testing.T) {
	j := `{
	"server": {
		"name": "json-server",
		"address": ":7070",
		"shutdown_timeout": "5s",
		"read_timeout": "5s"
	},
	"transport": {
		"type": "http",
		"path": "/mcp"
	}
}`
	cfg, err := LoadBytes([]byte(j))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Name != "json-server" {
		t.Errorf("server.name = %q, want %q", cfg.Server.Name, "json-server")
	}
	if cfg.Server.Address != ":7070" {
		t.Errorf("server.address = %q, want %q", cfg.Server.Address, ":7070")
	}
}

func TestLoad_MergesWithDefaults(t *testing.T) {
	// Partial config — only override server.address
	yaml := `
server:
  address: ":3000"
`
	cfg, err := LoadBytes([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	// Overridden value
	if cfg.Server.Address != ":3000" {
		t.Errorf("server.address = %q, want %q", cfg.Server.Address, ":3000")
	}
	// Default value preserved
	if cfg.Server.Name != "mcpd" {
		t.Errorf("server.name = %q, want default %q", cfg.Server.Name, "mcpd")
	}
	if cfg.Transport.Type != "http" {
		t.Errorf("transport.type = %q, want default %q", cfg.Transport.Type, "http")
	}
}

func TestLoad_FromFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.yaml")
	content := `
server:
  name: file-test
  address: ":5050"
transport:
  type: http
  path: /mcp
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Name != "file-test" {
		t.Errorf("server.name = %q, want %q", cfg.Server.Name, "file-test")
	}
}

func TestLoad_FileNotFound(t *testing.T) {
	_, err := Load("/nonexistent/path.yaml")
	if err == nil {
		t.Error("expected error for nonexistent file")
	}
}

func TestLoad_InvalidYAML(t *testing.T) {
	_, err := LoadBytes([]byte("{{{{not yaml"))
	if err == nil {
		t.Error("expected error for invalid YAML")
	}
}

// ─── Environment variable substitution ──────────────────────────────────────

func TestExpandEnvVars(t *testing.T) {
	t.Setenv("TEST_PORT", "9999")
	t.Setenv("TEST_HOST", "0.0.0.0")

	tests := []struct {
		input string
		want  string
	}{
		{"${TEST_PORT}", "9999"},
		{"${TEST_HOST}:${TEST_PORT}", "0.0.0.0:9999"},
		{"${UNSET_VAR:-fallback}", "fallback"},
		{"${UNSET_VAR:-}", ""},
		{"${TEST_PORT:-8080}", "9999"}, // env set, ignore default
		{"no-vars-here", "no-vars-here"},
		{"${UNSET_VAR}", ""},
	}
	for _, tt := range tests {
		got := expandEnvVars(tt.input)
		if got != tt.want {
			t.Errorf("expandEnvVars(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestLoad_WithEnvVarSubstitution(t *testing.T) {
	t.Setenv("MCPD_TEST_ADDR", ":6060")
	yaml := `
server:
  address: "${MCPD_TEST_ADDR}"
transport:
  type: http
  path: /mcp
`
	cfg, err := LoadBytes([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Address != ":6060" {
		t.Errorf("server.address = %q, want %q", cfg.Server.Address, ":6060")
	}
}

func TestLoad_EnvVarWithDefault(t *testing.T) {
	// Make sure env var is NOT set
	os.Unsetenv("MCPD_UNSET_TEST")
	yaml := `
server:
  address: "${MCPD_UNSET_TEST:-:4040}"
transport:
  type: http
  path: /mcp
`
	cfg, err := LoadBytes([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Address != ":4040" {
		t.Errorf("server.address = %q, want fallback %q", cfg.Server.Address, ":4040")
	}
}

// ─── Validation ─────────────────────────────────────────────────────────────

func TestValidate_Valid(t *testing.T) {
	cfg := Default()
	if err := Validate(cfg); err != nil {
		t.Errorf("valid config should not error: %v", err)
	}
}

func TestValidate_EmptyServerName(t *testing.T) {
	cfg := Default()
	cfg.Server.Name = ""
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "server.name is required")
}

func TestValidate_InvalidAddress(t *testing.T) {
	cfg := Default()
	cfg.Server.Address = "not-an-address"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "server.address")
}

func TestValidate_NegativeTimeout(t *testing.T) {
	cfg := Default()
	cfg.Server.ShutdownTimeout = Duration{-1 * time.Second}
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "shutdown_timeout")
}

func TestValidate_ExcessiveBodySize(t *testing.T) {
	cfg := Default()
	cfg.Server.MaxBodySize = 200 << 20 // 200MB
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "max_body_size")
}

func TestValidate_InvalidTransportType(t *testing.T) {
	cfg := Default()
	cfg.Transport.Type = "grpc"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "not supported")
}

func TestValidate_InvalidTransportPath(t *testing.T) {
	cfg := Default()
	cfg.Transport.Path = "no-leading-slash"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "must start with /")
}

func TestValidate_TLSRequiresCert(t *testing.T) {
	cfg := Default()
	cfg.Transport.TLS.Enabled = true
	// Missing cert_file and key_file
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "cert_file")
	assertContains(t, err.Error(), "key_file")
}

func TestValidate_TLSInvalidMinVersion(t *testing.T) {
	cfg := Default()
	cfg.Transport.TLS.Enabled = true
	cfg.Transport.TLS.CertFile = "/cert.pem"
	cfg.Transport.TLS.KeyFile = "/key.pem"
	cfg.Transport.TLS.MinVersion = "1.0"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "min_version")
}

func TestValidate_InvalidLogLevel(t *testing.T) {
	cfg := Default()
	cfg.Logging.Level = "verbose"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "logging.level")
}

func TestValidate_InvalidLogFormat(t *testing.T) {
	cfg := Default()
	cfg.Logging.Format = "xml"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "logging.format")
}

func TestValidate_MetricsPathMissing(t *testing.T) {
	cfg := Default()
	cfg.Metrics.Enabled = true
	cfg.Metrics.Path = ""
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "metrics.path")
}

func TestValidate_NegativeToolTimeout(t *testing.T) {
	cfg := Default()
	cfg.Tools.DefaultTimeout = Duration{-1 * time.Second}
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "default_timeout")
}

func TestValidate_MultipleErrors(t *testing.T) {
	cfg := Default()
	cfg.Server.Name = ""
	cfg.Server.Address = ""
	cfg.Transport.Type = "invalid"
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	ve, ok := err.(*ValidationError)
	if !ok {
		t.Fatalf("expected *ValidationError, got %T", err)
	}
	if len(ve.Errors) < 3 {
		t.Errorf("expected at least 3 errors, got %d: %v", len(ve.Errors), ve.Errors)
	}
}

func TestValidate_ValidTLS(t *testing.T) {
	cfg := Default()
	cfg.Transport.TLS.Enabled = true
	cfg.Transport.TLS.CertFile = "/cert.pem"
	cfg.Transport.TLS.KeyFile = "/key.pem"
	cfg.Transport.TLS.MinVersion = "1.3"
	cfg.Transport.TLS.ClientAuth = "require"
	if err := Validate(cfg); err != nil {
		t.Errorf("valid TLS config should not error: %v", err)
	}
}

func TestValidate_CORSEmptyOrigins(t *testing.T) {
	cfg := Default()
	cfg.Transport.CORS.Enabled = true
	cfg.Transport.CORS.AllowedOrigins = nil
	err := Validate(cfg)
	if err == nil {
		t.Fatal("expected error")
	}
	assertContains(t, err.Error(), "allowed_origins")
}

// ─── LoadBytes with default.yaml ────────────────────────────────────────────

func TestLoad_DefaultYAMLFile(t *testing.T) {
	// Ensure the reference config file is valid
	cfg, err := Load("../../configs/default.yaml")
	if err != nil {
		t.Fatalf("reference default.yaml failed to load: %v", err)
	}
	if cfg.Server.Name != "mcpd" {
		t.Errorf("default.yaml server.name = %q, want %q", cfg.Server.Name, "mcpd")
	}
}

// ─── ValidationError formatting ─────────────────────────────────────────────

func TestValidationError_Format(t *testing.T) {
	ve := &ValidationError{Errors: []string{"error one", "error two"}}
	s := ve.Error()
	if !strings.Contains(s, "error one") || !strings.Contains(s, "error two") {
		t.Errorf("ValidationError.Error() = %q, should contain both errors", s)
	}
	if !strings.Contains(s, "config validation failed") {
		t.Errorf("ValidationError.Error() should contain preamble")
	}
}

// ─── Helpers ────────────────────────────────────────────────────────────────

func assertContains(t *testing.T, s, substr string) {
	t.Helper()
	if !strings.Contains(s, substr) {
		t.Errorf("expected %q to contain %q", s, substr)
	}
}
