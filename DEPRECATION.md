# Deprecation Policy

This document describes the deprecation policy for the mcpd project.

---

## Pre-1.0 (Current)

During pre-1.0 development:

- Breaking changes are allowed in minor releases (0.x → 0.y)
- Deprecations will be announced in release notes
- Best-effort migration guidance will be provided
- At least 1 minor release of deprecation notice before removal

---

## Post-1.0

After v1.0, we follow strict semantic versioning:

### Deprecation Process

1. **Announce** — Mark the API as deprecated with `// Deprecated:` doc comment
2. **Warn** — Log a warning at runtime when deprecated API is used
3. **Maintain** — Keep deprecated API working for at least 2 minor releases
4. **Remove** — Remove in the next major version only

### Timeline

| Action | When |
|--------|------|
| Deprecation announced | Version N |
| Deprecated but functional | Version N through N+2 (minimum) |
| Removed | Version N+1.0 (next major) |

### Migration Guides

Every deprecation must include:

- Clear explanation of what is deprecated and why
- What to use instead
- Code examples showing before/after
- A migration guide linked in the release notes

Migration guides are stored in `docs/migrations/` with the format `vX.Y-to-vX.Z.md`.

---

## Configuration Changes

- Deprecated config keys will be accepted with a warning for at least 2 minor releases
- New config keys will have sensible defaults so existing configs continue to work

---

## Protocol Changes

- MCP protocol version negotiation ensures backwards compatibility
- Server will support the current and previous protocol version (N, N-1)
- Protocol deprecations follow the same timeline as API deprecations

---

## Notification Channels

Deprecations are communicated via:

1. `// Deprecated:` comments in source code
2. Runtime warning logs
3. Release notes in [CHANGELOG.md](CHANGELOG.md)
4. GitHub Discussions announcement (for significant deprecations)
