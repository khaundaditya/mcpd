# Releasing mcpd

This document describes the release process for mcpd.

## Versioning

mcpd follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html):

- **MAJOR** (1.0.0) — breaking API changes
- **MINOR** (0.2.0) — new features, backwards-compatible
- **PATCH** (0.1.1) — bug fixes, backwards-compatible

Pre-1.0, minor versions may contain breaking changes.

## Release Process

### 1. Update CHANGELOG

Edit `CHANGELOG.md`:

```markdown
## [0.1.0] - 2026-03-20

### Added
- Feature description

### Fixed
- Bug fix description
```

Move items from `[Unreleased]` to the new version section.

### 2. Create and Push a Tag

```bash
# Ensure you're on main with a clean working tree
git checkout main
git pull origin main

# Tag the release
git tag -a v0.1.0 -m "Release v0.1.0"
git push origin v0.1.0
```

### 3. Automated Release Pipeline

Pushing a `v*` tag triggers the [release workflow](.github/workflows/release.yml):

1. **GoReleaser** builds cross-platform binaries (linux/darwin/windows × amd64/arm64)
2. **Docker images** are built and pushed to `ghcr.io/mcp-framework/mcpd`
3. **Cosign** signs checksums and container image manifests
4. **Syft** generates SPDX SBOMs for each archive
5. **SLSA** provenance attestation is generated (Level 3)
6. **GitHub Release** is created with binaries, checksums, SBOMs, and signatures

### 4. Verify the Release

```bash
# Verify checksums signature
cosign verify-blob \
  --certificate checksums.txt.pem \
  --signature checksums.txt.sig \
  checksums.txt

# Verify container image
cosign verify ghcr.io/mcp-framework/mcpd:0.1.0

# Verify SLSA provenance
slsa-verifier verify-artifact mcpd_0.1.0_linux_amd64.tar.gz \
  --provenance-path multiple.intoto.jsonl \
  --source-uri github.com/mcp-framework/mcpd \
  --source-tag v0.1.0
```

## Go Module Proxy

After tagging, the module becomes available on the Go module proxy:

```bash
go get github.com/mcp-framework/mcpd@v0.1.0
```

The module is indexed by [pkg.go.dev](https://pkg.go.dev/github.com/mcp-framework/mcpd) automatically. To request immediate indexation:

```bash
GOPROXY=https://proxy.golang.org GO111MODULE=on \
  go get github.com/mcp-framework/mcpd@v0.1.0
```

## Docker Images

Multi-arch images are published to GitHub Container Registry:

```bash
# Specific version
docker pull ghcr.io/mcp-framework/mcpd:0.1.0

# Latest
docker pull ghcr.io/mcp-framework/mcpd:latest

# Run
docker run -p 8080:8080 ghcr.io/mcp-framework/mcpd:0.1.0
```

Supported architectures: `linux/amd64`, `linux/arm64`.

## Helm Chart

```bash
helm install mcpd deploy/helm/mcpd --set image.tag=0.1.0
```

## Snapshot Builds

For testing without publishing:

```bash
make snapshot
```

This runs GoReleaser in snapshot mode, producing local artifacts in `dist/`.

## Rollback

If a release has issues:

1. Delete the GitHub release (preserves the tag for audit)
2. Fix the issue on `main`
3. Tag a new patch release (e.g., `v0.1.1`)

## Security Releases

For security fixes:

1. Follow the process in [SECURITY.md](SECURITY.md)
2. Prepare the fix on a private branch
3. Release with a descriptive changelog entry under `### Security`
4. Notify via GitHub Security Advisory
