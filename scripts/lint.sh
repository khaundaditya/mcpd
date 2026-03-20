#!/usr/bin/env bash
# Run linting checks
set -euo pipefail

echo "==> Running gofmt..."
UNFORMATTED=$(gofmt -l . 2>&1 || true)
if [ -n "$UNFORMATTED" ]; then
  echo "ERROR: The following files are not formatted:"
  echo "$UNFORMATTED"
  echo "Run 'make fmt' to fix."
  exit 1
fi

echo "==> Running go vet..."
go vet ./...

echo "==> Running golangci-lint..."
golangci-lint run ./...

echo "==> All lint checks passed!"
