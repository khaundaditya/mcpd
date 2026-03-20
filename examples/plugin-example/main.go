// Example: plugin-example
//
// Demonstrates building a custom plugin that provides MCP tools.
// The plugin is registered via init() and automatically discovered
// by the plugin manager.
//
// This example shows:
//   - Implementing the Plugin + ToolProvider interfaces
//   - Reading per-plugin configuration from YAML
//   - Plugin lifecycle (Init, Health, Close)
//   - Registering the plugin via init()
//   - Wiring the plugin manager into the server
//
// Run with: go run main.go
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/plugin"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"

	// Import the weather plugin — its init() calls plugin.Register().
	_ "github.com/mcp-framework/mcpd/examples/plugin-example/weather"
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
	cfg.Server.Name = "plugin-example"
	cfg.Server.Address = ":8080"

	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("plugin-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── Engine setup ────────────────────────────────────────────────────
	registry := engine.NewRegistry()
	executor := engine.NewExecutor(registry)

	// ── Plugin Manager ──────────────────────────────────────────────────
	// The WeatherPlugin was registered via init() above.
	// Configure it with custom settings.
	pluginEntries := map[string]plugin.PluginEntry{
		"weather": {
			Config: map[string]any{
				"default_unit": "celsius",
				"api_timeout":  "5s",
			},
		},
	}

	mgr := plugin.NewManager(plugin.ManagerConfig{
		Plugins: pluginEntries,
		Logger:  slog.Default(),
		Services: plugin.ServerServices{
			ToolRegistry: registry,
		},
	})

	if err := mgr.Init(ctx); err != nil {
		return fmt.Errorf("init plugins: %w", err)
	}
	defer mgr.Close()

	slog.Info("plugins loaded",
		"count", len(mgr.Plugins()),
		"tools", mgr.ToolCount(),
	)

	// ── Wire handlers ───────────────────────────────────────────────────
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

	slog.Info("starting plugin-example MCP server",
		"address", cfg.Server.Address,
		"tools", registry.Count(),
	)

	return srv.Start(ctx)
}
