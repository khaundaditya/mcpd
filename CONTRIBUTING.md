# Contributing to mcpd

Thank you for your interest in contributing to mcpd! This document provides guidelines and instructions for contributing.

---

## Developer Certificate of Origin (DCO)

All contributions must be signed off under the [Developer Certificate of Origin (DCO)](https://developercertificate.org/).

By signing off, you certify that you wrote or have the right to submit the code. Add a `Signed-off-by` line to every commit:

```
Signed-off-by: Your Name <your.email@example.com>
```

Use `git commit -s` to add this automatically. The [DCO bot](https://github.com/apps/dco) enforces this on all PRs.

---

## Getting Started

### Prerequisites

- Go 1.22 or later
- Make
- Docker (optional, for container testing)

### Setup

```bash
# Clone your fork
git clone https://github.com/<your-user>/mcpd.git
cd mcpd

# Install development tools
make tools

# Verify everything works
make check
```

### Dev Container

A pre-configured development container is available. Open the repo in VS Code and select **"Reopen in Container"** when prompted, or use GitHub Codespaces. It includes Go, linters, and all required tools.

---

## Development Workflow

### 1. Create a branch

```bash
git checkout -b feat/my-feature
```

### 2. Make changes

- Write code
- Add/update tests
- Run checks locally:

```bash
make fmt       # Format code
make vet       # Static analysis
make lint      # Linter
make test      # All tests with race detector
make vulncheck # Vulnerability check
```

Or run everything at once:

```bash
make check
```

### 3. Commit with sign-off

```bash
git commit -s -m "feat: add amazing feature"
```

### 4. Push and open a PR

```bash
git push origin feat/my-feature
```

Open a PR against the `main` branch.

---

## Commit Messages

We use [Conventional Commits](https://www.conventionalcommits.org/):

| Prefix | Description |
|--------|-------------|
| `feat:` | New feature |
| `fix:` | Bug fix |
| `docs:` | Documentation only |
| `chore:` | Build, CI, tooling |
| `perf:` | Performance improvement |
| `security:` | Security fix |
| `refactor:` | Code refactoring (no behavior change) |
| `test:` | Adding or updating tests |

**Breaking changes** must include `BREAKING CHANGE:` in the commit footer and a migration guide in the PR description.

---

## Code Style

- Follow standard Go conventions (`gofmt`, `go vet`)
- Use `golangci-lint` (config in `.golangci.yml`)
- All exported types, functions, and methods must have doc comments
- Error messages are lowercase, no trailing punctuation
- Use `context.Context` as the first parameter where applicable
- Prefer returning errors over panicking

---

## Testing

- All new code must include tests
- Target 80%+ coverage on core packages
- Use `testify` sparingly — prefer stdlib `testing`
- Use table-driven tests where appropriate
- Include benchmarks for performance-critical code
- Use `go.uber.org/goleak` for goroutine leak detection in test suites

```bash
make test          # Run all tests
make bench         # Run benchmarks
make coverage      # Generate coverage report
```

---

## Pull Request Process

1. Ensure CI is green (lint, test, build, vuln check)
2. DCO check must pass (all commits signed off)
3. At least 1 maintainer approval required
4. PRs are squash-merged to maintain linear history
5. PR title should follow Conventional Commits format

---

## Reporting Bugs

Use the [Bug Report](https://github.com/mcp-framework/mcpd/issues/new?template=bug_report.md) template.

## Requesting Features

Use the [Feature Request](https://github.com/mcp-framework/mcpd/issues/new?template=feature_request.md) template.

## Security Vulnerabilities

**Do NOT open a public issue.** See [SECURITY.md](SECURITY.md).

---

## Questions?

Open a [Discussion](https://github.com/mcp-framework/mcpd/discussions) for questions, ideas, or general feedback.

Thank you for contributing!
