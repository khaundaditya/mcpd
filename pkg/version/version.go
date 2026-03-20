// Package version exposes the framework version as an importable constant.
//
// The framework version follows [Semantic Versioning](https://semver.org/).
// This is the version of the mcpd framework itself, not the MCP protocol
// version (which lives in [protocol.LatestVersion]).
//
// For the mcpd binary, version information is injected at build time via
// -ldflags (see Makefile). This constant provides the canonical version
// for library consumers using mcpd as a Go module.
package version

// Version is the current release version of the mcpd framework.
const Version = "0.1.0"
