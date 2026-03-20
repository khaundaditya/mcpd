# ============================================================================
# Build stage
# ============================================================================
FROM golang:1.24-alpine AS builder

RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /src

# Cache dependencies
COPY go.mod go.sum ./
RUN go mod download

# Copy source
COPY . .

# Build
ARG VERSION=dev
ARG COMMIT=none
ARG DATE=unknown

RUN CGO_ENABLED=0 go build \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.date=${DATE}" \
    -o /bin/mcpd \
    ./cmd/mcpd

# ============================================================================
# Runtime stage
# ============================================================================
FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.title="mcpd"
LABEL org.opencontainers.image.description="Production-grade MCP Server Framework"
LABEL org.opencontainers.image.source="https://github.com/mcp-framework/mcpd"
LABEL org.opencontainers.image.licenses="Apache-2.0"

COPY --from=builder /bin/mcpd /usr/local/bin/mcpd
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY configs/default.yaml /etc/mcpd/config.yaml

EXPOSE 8080

USER nonroot:nonroot

ENTRYPOINT ["mcpd"]
CMD ["--config", "/etc/mcpd/config.yaml"]
