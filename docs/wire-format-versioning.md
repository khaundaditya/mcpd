# Wire-Format Versioning Strategy

This document describes how mcpd handles MCP protocol version evolution,
ensuring backwards compatibility with older clients.

## MCP Protocol Versions

mcpd tracks the MCP specification date-based versions (e.g. `2025-03-26`).
The version string is exchanged during the `initialize` handshake.

### Supported Versions

| Version | Status | Notes |
|---------|--------|-------|
| `2025-03-26` | Current (N) | Latest MCP specification |
| `2024-11-05` | Previous (N-1) | Supported for backwards compatibility |

The server always supports the current version (N) and the previous version (N-1).
When a new spec is adopted, the oldest supported version is dropped.

## Version Negotiation

The `initialize` handshake follows this flow:

```
Client                                          Server
  │                                               │
  │  initialize(protocolVersion: "2025-03-26")    │
  │──────────────────────────────────────────────▶│
  │                                               │ NegotiateVersion()
  │  result(protocolVersion: "2025-03-26")        │
  │◀──────────────────────────────────────────────│
  │                                               │
  │  notifications/initialized                    │
  │──────────────────────────────────────────────▶│
```

### Negotiation Rules

1. If the client requests a version the server supports → use it
2. If the client requests an unknown version → server responds with its latest
3. The client MUST disconnect if the server's version is unsupported on the client side
4. The negotiated version governs the session's wire format for its lifetime

### Version-Specific Behavior

When the server negotiates an older protocol version, it adapts its behavior:

```go
// Example: version-aware capability reporting
if negotiatedVersion == "2024-11-05" {
    // Omit capabilities not present in the older spec
}
```

The `protocol.VersionFeatures` map documents which features are available in each version.

## Wire Format Evolution Rules

### Additive Changes (allowed in any release)

- Adding new optional fields to existing messages
- Adding new methods (older clients will not call them)
- Adding new error codes
- Adding new capability flags

### Breaking Changes (major version only)

- Removing or renaming existing fields
- Changing field types
- Removing methods
- Changing the semantics of existing fields
- Changing the meaning of error codes

### Unknown Fields

Per JSON-RPC convention, unknown fields in messages MUST be silently ignored.
This enables forward compatibility — a server implementing a newer spec version
can send responses with new fields; older clients simply ignore them.

## Implementation

### Version Constants (`pkg/protocol/version.go`)

```go
const LatestVersion = "2025-03-26"

var SupportedVersions = []string{
    "2025-03-26", // Current (N)
    "2024-11-05", // Previous (N-1)
}
```

### Feature Flags by Version

The `VersionFeatures` map documents which features are available per version:

```go
var VersionFeatures = map[string]Features{
    "2025-03-26": {Tools: true, Resources: true, Prompts: true, Logging: true, Completions: true},
    "2024-11-05": {Tools: true, Resources: true, Prompts: true, Logging: true, Completions: false},
}
```

This allows the server to adapt its capability advertisement and message handling
based on the negotiated version.

### Backwards Compatibility Tests

The test suite includes tests that verify:

1. A client using version N can initialize and use all features
2. A client using version N-1 can initialize and use features available in that version
3. A client using an unknown version receives the server's latest version
4. Version-specific features are correctly gated
5. Unknown fields in messages are silently ignored

See `pkg/protocol/compat_test.go` for the full compatibility test suite.

## Adding a New Protocol Version

When adopting a new MCP spec version:

1. Add the new version to `SupportedVersions` (position 0 — newest first)
2. Update `LatestVersion` to the new version string
3. Add a `VersionFeatures` entry documenting new capabilities
4. Remove the oldest N-2 version from `SupportedVersions`
5. Update backwards compatibility tests
6. Document changes in CHANGELOG.md
