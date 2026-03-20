// Example: config-file-server
//
// An MCP server that loads all configuration from a YAML file instead of
// hardcoding values. Demonstrates:
//   - Loading config with config.Load()
//   - Environment variable substitution (${VAR:-default})
//   - Using loaded config for server, transport, logging, and rate-limit wiring
//   - Config validation
//
// Run with: go run main.go
// Override address: MCPD_ADDR=:9090 go run main.go
// Override log level: MCPD_LOG_LEVEL=warn go run main.go
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/middleware"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/ratelimit"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	// ── Load configuration from YAML ────────────────────────────────────
	// Environment variables are expanded automatically: ${MCPD_ADDR:-:8080}
	cfg, err := config.Load("mcpd.yaml")
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Set up structured logging from config values.
	handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level:     parseLevel(cfg.Logging.Level),
		AddSource: cfg.Logging.AddSource,
	})
	slog.SetDefault(slog.New(handler))

	slog.Info("configuration loaded",
		"server_name", cfg.Server.Name,
		"address", cfg.Server.Address,
		"log_level", cfg.Logging.Level,
		"log_format", cfg.Logging.Format,
		"max_body_size", cfg.Server.MaxBodySize,
		"rate_limit_enabled", cfg.RateLimit.Enabled,
		"metrics_enabled", cfg.Metrics.Enabled,
	)

	// ── Build server ────────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder(cfg.Server.Name, "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── Register tools ──────────────────────────────────────────────────
	registry := engine.NewRegistry()

	// 1. echo — simple echo tool.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echoes back the input message",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"message": {"type": "string", "description": "Message to echo"},
				},
				Required: []string{"message"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			msg, _ := args["message"].(string)
			return engine.TextResult(fmt.Sprintf("echo: %s", msg)), nil
		},
	})

	// 2. config_info — returns current config (excluding secrets).
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "config_info",
			Description: "Returns the current server configuration (safe fields only)",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			info := map[string]any{
				"server": map[string]any{
					"name":             cfg.Server.Name,
					"address":          cfg.Server.Address,
					"shutdown_timeout": cfg.Server.ShutdownTimeout.Duration.String(),
					"max_body_size":    cfg.Server.MaxBodySize,
				},
				"transport": map[string]any{
					"type":         cfg.Transport.Type,
					"path":         cfg.Transport.Path,
					"cors_enabled": cfg.Transport.CORS.Enabled,
				},
				"logging": map[string]any{
					"level":  cfg.Logging.Level,
					"format": cfg.Logging.Format,
				},
				"rate_limit": map[string]any{
					"enabled":  cfg.RateLimit.Enabled,
					"strategy": cfg.RateLimit.Strategy,
				},
				"metrics": map[string]any{
					"enabled": cfg.Metrics.Enabled,
					"path":    cfg.Metrics.Path,
				},
			}
			data, _ := json.MarshalIndent(info, "", "  ")
			return engine.TextResult(string(data)), nil
		},
	})

	// ── Wire handlers ───────────────────────────────────────────────────
	executor := engine.NewExecutor(registry)
	handlers := engine.NewHandlers(executor)
	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)

	// ── Middleware from config ───────────────────────────────────────────
	var mw []transport.Middleware

	// Rate limiting (driven by config).
	if cfg.RateLimit.Enabled && len(cfg.RateLimit.Limits) > 0 {
		rl := cfg.RateLimit.Limits[0]
		limiter := ratelimit.NewTokenBucket(int(rl.Rate), rl.Window.Duration, int(rl.Burst))
		defer limiter.Stop()
		scopedLimiter := ratelimit.NewScopedLimiter(limiter, ratelimit.ScopeGlobal)
		mw = append(mw, ratelimit.Middleware(scopedLimiter))
		slog.Info("rate limiting enabled",
			"strategy", cfg.RateLimit.Strategy,
			"rate", rl.Rate, "window", rl.Window.Duration, "burst", rl.Burst)
	}

	// CORS middleware (driven by config).
	if cfg.Transport.CORS.Enabled {
		mw = append(mw, middleware.CORS(middleware.CORSConfig{
			AllowedOrigins: cfg.Transport.CORS.AllowedOrigins,
			AllowedMethods: cfg.Transport.CORS.AllowedMethods,
			AllowedHeaders: cfg.Transport.CORS.AllowedHeaders,
			MaxAge:         cfg.Transport.CORS.MaxAge,
		}))
	}

	mw = append(mw,
		middleware.Recovery(),
		middleware.RequestID(),
		middleware.BodyLimit(cfg.Server.MaxBodySize),
	)

	// ── Transport and start ─────────────────────────────────────────────
	httpTransport := transport.NewHTTPTransport(srv.HandleSession,
		transport.WithAddress(cfg.Server.Address),
		transport.WithPath(cfg.Transport.Path),
		transport.WithShutdownTimeout(cfg.Server.ShutdownTimeout.Duration),
		transport.WithMiddleware(mw...),
		transport.WithLivenessCheck(srv.IsLive),
		transport.WithReadinessCheck(srv.IsReady),
	)
	srv.SetTransport(httpTransport)

	slog.Info("starting config-file MCP server",
		"address", cfg.Server.Address,
		"config_file", "mcpd.yaml",
	)
	fmt.Println("\n── Config-file example ──────────────────────────────────────")
	fmt.Println("  Config loaded from: mcpd.yaml")
	fmt.Printf("  Server:    %s on %s\n", cfg.Server.Name, cfg.Server.Address)
	fmt.Printf("  Logging:   level=%s format=%s\n", cfg.Logging.Level, cfg.Logging.Format)
	fmt.Printf("  RateLimit: %v\n", cfg.RateLimit.Enabled)
	fmt.Println("──────────────────────────────────────────────────────────────")
	fmt.Println("\nOverride with env vars:")
	fmt.Println("  MCPD_ADDR=:9090 go run main.go")
	fmt.Println("  MCPD_LOG_LEVEL=warn go run main.go")

	return srv.Start(ctx)
}

func parseLevel(s string) slog.Level {
	switch s {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
