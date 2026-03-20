package protocol_test

import (
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

func TestLatestVersion(t *testing.T) {
	if protocol.LatestVersion == "" {
		t.Fatal("LatestVersion should not be empty")
	}
}

func TestSupportedVersions(t *testing.T) {
	if len(protocol.SupportedVersions) == 0 {
		t.Fatal("SupportedVersions should not be empty")
	}
	found := false
	for _, v := range protocol.SupportedVersions {
		if v == protocol.LatestVersion {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("LatestVersion %q not in SupportedVersions", protocol.LatestVersion)
	}
}

func TestIsVersionSupported(t *testing.T) {
	if !protocol.IsVersionSupported(protocol.LatestVersion) {
		t.Errorf("%q should be supported", protocol.LatestVersion)
	}
	if protocol.IsVersionSupported("1999-01-01") {
		t.Error("ancient version should not be supported")
	}
	if protocol.IsVersionSupported("") {
		t.Error("empty version should not be supported")
	}
}

func TestNegotiateVersion(t *testing.T) {
	tests := []struct {
		name      string
		requested string
		want      string
	}{
		{"exact match", protocol.LatestVersion, protocol.LatestVersion},
		{"unsupported falls back to latest", "1999-01-01", protocol.LatestVersion},
		{"empty falls back to latest", "", protocol.LatestVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := protocol.NegotiateVersion(tt.requested)
			if got != tt.want {
				t.Errorf("NegotiateVersion(%q) = %q, want %q", tt.requested, got, tt.want)
			}
		})
	}
}
