package protocol

// LatestVersion is the latest supported MCP protocol version.
const LatestVersion = "2025-03-26"

// PreviousVersion is the previous protocol version supported for backwards compatibility.
const PreviousVersion = "2024-11-05"

// SupportedVersions lists all protocol versions this server can handle,
// ordered newest first. Used during version negotiation.
//
// The server always supports the current (N) and previous (N-1) protocol versions.
// When a new spec is adopted, the oldest version is dropped.
var SupportedVersions = []string{
	"2025-03-26", // N   — current
	"2024-11-05", // N-1 — previous
}

// Features describes which MCP capabilities are available in a protocol version.
type Features struct {
	Tools       bool // tools/list, tools/call
	Resources   bool // resources/list, resources/read
	Prompts     bool // prompts/list, prompts/get
	Logging     bool // logging/setLevel
	Completions bool // completion/complete
}

// VersionFeatures maps each supported protocol version to its feature set.
// This allows the server to adapt capability advertisement based on the
// negotiated version.
var VersionFeatures = map[string]Features{
	"2025-03-26": {Tools: true, Resources: true, Prompts: true, Logging: true, Completions: true},
	"2024-11-05": {Tools: true, Resources: true, Prompts: true, Logging: true, Completions: false},
}

// FeaturesForVersion returns the feature set for the given protocol version.
// Returns the latest version's features if the version is unknown.
func FeaturesForVersion(version string) Features {
	if f, ok := VersionFeatures[version]; ok {
		return f
	}
	return VersionFeatures[LatestVersion]
}

// IsVersionSupported checks if a given protocol version is supported.
func IsVersionSupported(version string) bool {
	for _, v := range SupportedVersions {
		if v == version {
			return true
		}
	}
	return false
}

// NegotiateVersion finds the best protocol version both client and server support.
// It returns the newest mutually supported version, or the server's latest if
// the client's version is not supported.
//
// Per the MCP spec: if the server supports the client's requested version, use it.
// Otherwise, the server responds with its latest version and the client must
// disconnect if it cannot support it.
func NegotiateVersion(clientVersion string) string {
	if IsVersionSupported(clientVersion) {
		return clientVersion
	}
	if len(SupportedVersions) > 0 {
		return SupportedVersions[0]
	}
	return ""
}
