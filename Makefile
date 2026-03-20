# Project variables
MODULE   := github.com/mcp-framework/mcpd
BINARY   := mcpd
CMD_DIR  := ./cmd/mcpd
BUILD_DIR := ./bin

# Version info (injected at build time)
VERSION  ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT   ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
DATE     ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS  := -s -w \
	-X main.version=$(VERSION) \
	-X main.commit=$(COMMIT) \
	-X main.date=$(DATE)

# Go toolchain
GO       := go
GOFLAGS  ?=
GOTEST   := $(GO) test
GOBUILD  := $(GO) build
GOVET    := $(GO) vet
GOFMT    := gofmt

# Tools (installed via `make tools`)
GOLANGCI_LINT := golangci-lint
GOVULNCHECK   := govulncheck

# Default target
.DEFAULT_GOAL := help

##@ Development

.PHONY: build
build: ## Build the mcpd binary
	@mkdir -p $(BUILD_DIR)
	$(GOBUILD) $(GOFLAGS) -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY) $(CMD_DIR)

.PHONY: run
run: build ## Build and run the server
	$(BUILD_DIR)/$(BINARY)

.PHONY: fmt
fmt: ## Format Go source files
	$(GOFMT) -s -w .

.PHONY: vet
vet: ## Run go vet
	$(GOVET) ./...

.PHONY: tidy
tidy: ## Run go mod tidy
	$(GO) mod tidy

##@ Testing

.PHONY: test
test: ## Run all tests
	$(GOTEST) -race -coverprofile=coverage.out -covermode=atomic ./...

.PHONY: test-short
test-short: ## Run tests (skip long-running)
	$(GOTEST) -short -race ./...

.PHONY: test-verbose
test-verbose: ## Run tests with verbose output
	$(GOTEST) -race -v ./...

.PHONY: coverage
coverage: test ## Generate and open coverage report
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "Coverage report: coverage.html"

.PHONY: bench
bench: ## Run benchmarks
	$(GOTEST) -bench=. -benchmem -run=^$$ ./...

.PHONY: bench-compare
bench-compare: ## Run benchmarks and save for comparison
	$(GOTEST) -bench=. -benchmem -count=6 -run=^$$ ./... | tee bench-new.txt
	@echo "Compare with: benchstat bench-old.txt bench-new.txt"

.PHONY: fuzz
fuzz: ## Run fuzz tests (30 seconds per target)
	@echo "Running fuzz tests..."
	@find . -name '*_test.go' -exec grep -l 'func Fuzz' {} \; | \
		xargs -I{} dirname {} | sort -u | \
		xargs -I{} $(GOTEST) -fuzz=. -fuzztime=30s {}

##@ Quality

.PHONY: lint
lint: ## Run golangci-lint
	$(GOLANGCI_LINT) run ./...

.PHONY: vulncheck
vulncheck: ## Run govulncheck for known vulnerabilities
	$(GOVULNCHECK) ./...

.PHONY: check
check: fmt vet lint test vulncheck ## Run all checks (format, vet, lint, test, vulncheck)

##@ Tools

.PHONY: tools
tools: ## Install development tools
	go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	go install golang.org/x/vuln/cmd/govulncheck@latest
	go install golang.org/x/perf/cmd/benchstat@latest
	go install golang.org/x/exp/cmd/apidiff@latest
	go install go.uber.org/goleak@latest

.PHONY: apidiff
apidiff: ## Check for breaking API changes against the main branch
	@echo "Exporting API from main branch..."
	@git stash -q 2>/dev/null || true
	@git checkout main -q 2>/dev/null && apidiff -w api-old.txt . && git checkout - -q 2>/dev/null
	@git stash pop -q 2>/dev/null || true
	@echo "Exporting API from current branch..."
	@apidiff -w api-new.txt .
	@echo "Comparing APIs..."
	@apidiff -incompatible api-old.txt api-new.txt || (echo "BREAKING CHANGES DETECTED" && exit 1)
	@echo "No breaking changes detected."
	@rm -f api-old.txt api-new.txt

##@ Docker

.PHONY: docker-build
docker-build: ## Build Docker image
	docker build -t $(BINARY):$(VERSION) -t $(BINARY):latest .

.PHONY: docker-run
docker-run: docker-build ## Run in Docker container
	docker run --rm -p 8080:8080 $(BINARY):latest

##@ Release

.PHONY: snapshot
snapshot: ## Build a snapshot release (no publish)
	goreleaser release --snapshot --clean

.PHONY: release
release: check ## Run all checks then print tagging instructions
	@echo ""
	@echo "All checks passed. To release:"
	@echo "  git add -A && git commit -m 'Release v$(RELEASE_VERSION)'"
	@echo "  git tag -a v$(RELEASE_VERSION) -m 'Release v$(RELEASE_VERSION)'"
	@echo "  git push origin main v$(RELEASE_VERSION)"
	@echo ""
	@echo "The release workflow will build, sign, and publish automatically."

RELEASE_VERSION ?= 0.1.0

.PHONY: tag
tag: ## Create and push a release tag (RELEASE_VERSION=x.y.z)
	git tag -a v$(RELEASE_VERSION) -m "Release v$(RELEASE_VERSION)"
	@echo "Tag v$(RELEASE_VERSION) created. Push with: git push origin v$(RELEASE_VERSION)"

##@ Clean

.PHONY: clean
clean: ## Remove build artifacts
	rm -rf $(BUILD_DIR) coverage.out coverage.html bench-*.txt api-old.txt api-new.txt
	$(GO) clean -cache -testcache

##@ Help

.PHONY: help
help: ## Show this help message
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make \033[36m<target>\033[0m\n"} /^[a-zA-Z_0-9-]+:.*?##/ { printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2 } /^##@/ { printf "\n\033[1m%s\033[0m\n", substr($$0, 5) }' $(MAKEFILE_LIST)
