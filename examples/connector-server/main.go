// Example: connector-server
//
// An MCP server that exposes external data sources as tools via connectors.
// Demonstrates:
//   - FileSystem connector (reading/listing local files as MCP tools)
//   - HTTP connector (making API requests as MCP tools)
//   - Connector registry for lifecycle management (init, health, close)
//   - ResilientConnector wrapping with circuit breaker
//   - Automatic tool registration from connectors
//
// Run with: go run main.go
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/connector"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/resilience"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"

	"os/signal"
	"syscall"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg := config.Default()
	cfg.Server.Name = "connector-example"
	cfg.Server.Address = ":8080"

	// ── Create sample data directory ────────────────────────────────────
	dataDir, err := createSampleData()
	if err != nil {
		return fmt.Errorf("create sample data: %w", err)
	}
	defer os.RemoveAll(dataDir)

	// ── Build server ────────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("connector-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── Connector registry ──────────────────────────────────────────────
	creg := connector.NewRegistry()

	// 1. FileSystem connector — exposes local files as tools.
	fsConn := connector.NewFileSystemConnector(connector.FileSystemConnectorConfig{
		Name:              "docs",
		RootDir:           dataDir,
		ReadOnly:          true,
		MaxFileSize:       1 << 20, // 1 MB
		AllowedExtensions: []string{".txt", ".json", ".md"},
	})
	if err := creg.Register(fsConn); err != nil {
		return fmt.Errorf("register filesystem connector: %w", err)
	}

	// 2. HTTP connector — makes outbound REST calls.
	// Wrapped with a resilient connector for circuit breaker protection.
	httpConn := connector.NewHTTPConnector(connector.HTTPConnectorConfig{
		Name:    "api",
		BaseURL: "https://httpbin.org",
		Timeout: 10 * time.Second,
		Headers: map[string]string{
			"Accept":     "application/json",
			"User-Agent": "mcpd-connector-example/1.0",
		},
		AllowedMethods: []string{"GET", "POST"},
	})

	// Wrap with a resilience policy (circuit breaker for external API).
	cb := resilience.NewCircuitBreaker(resilience.CircuitBreakerConfig{
		FailureThreshold: 5,
		SuccessThreshold: 2,
		OpenTimeout:      15 * time.Second,
		OnStateChange: func(from, to resilience.CircuitState) {
			slog.Warn("HTTP connector circuit state change",
				"from", from.String(), "to", to.String())
		},
	})
	resilientHTTP := connector.NewResilientConnector(httpConn, &resilience.Policy{
		CircuitBreaker: cb,
	})
	if err := creg.Register(resilientHTTP); err != nil {
		return fmt.Errorf("register HTTP connector: %w", err)
	}

	// Initialize all connectors.
	if err := creg.InitAll(ctx); err != nil {
		return fmt.Errorf("init connectors: %w", err)
	}
	defer creg.CloseAll()

	// ── Register connector tools into engine ────────────────────────────
	registry := engine.NewRegistry()

	for _, c := range creg.All() {
		if tp, ok := c.(connector.ToolProvider); ok {
			for _, tool := range tp.Tools() {
				registry.MustRegister(tool)
				slog.Info("registered connector tool",
					"connector", c.Name(),
					"tool", tool.Definition().Name)
			}
		}
	}

	// ── Wire handlers ───────────────────────────────────────────────────
	executor := engine.NewExecutor(registry)
	handlers := engine.NewHandlers(executor)

	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)

	// ── Transport and start ─────────────────────────────────────────────
	httpTransport := transport.NewHTTPTransport(srv.HandleSession,
		transport.WithAddress(cfg.Server.Address),
		transport.WithPath(cfg.Transport.Path),
		transport.WithShutdownTimeout(cfg.Server.ShutdownTimeout.Duration),
		transport.WithLivenessCheck(srv.IsLive),
		transport.WithReadinessCheck(srv.IsReady),
	)
	srv.SetTransport(httpTransport)

	slog.Info("starting connector MCP server",
		"address", cfg.Server.Address,
		"connectors", creg.Count(),
		"tools", registry.Count(),
	)
	fmt.Println("\n── Registered connector tools ───────────────────────────────")
	for _, name := range registry.Names() {
		fmt.Printf("  • %s\n", name)
	}
	fmt.Println("──────────────────────────────────────────────────────────────")

	return srv.Start(ctx)
}

// createSampleData creates a temporary directory with sample files.
func createSampleData() (string, error) {
	dir, err := os.MkdirTemp("", "mcpd-connector-example-*")
	if err != nil {
		return "", err
	}

	files := map[string]string{
		"readme.md":    "# Connector Example\n\nSample data for the filesystem connector.\n",
		"config.json":  `{"version": "1.0", "features": ["connectors", "resilience"]}`,
		"notes.txt":    "These files are served by the filesystem connector.\nEach file becomes readable via the docs_read tool.",
		"data/info.md": "## Nested File\n\nThe connector supports reading files from subdirectories.\n",
	}

	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return "", err
		}
	}

	return dir, nil
}
