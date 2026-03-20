// Example: websocket-server
//
// An MCP server using the WebSocket transport for persistent bidirectional
// communication. Each WebSocket connection becomes an independent MCP session.
//
// Run with:
//
//	go run main.go
//
// Connect with any WebSocket client (e.g. websocat, wscat, browser):
//
//	websocat ws://localhost:8081/ws
//
// Then send JSON-RPC messages:
//
//	{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"wscat","version":"1.0"}}}
//	{"jsonrpc":"2.0","method":"notifications/initialized"}
//	{"jsonrpc":"2.0","id":2,"method":"tools/list"}
//	{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"echo","arguments":{"text":"hello from websocket"}}}
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	// ── Config ──────────────────────────────────────────────────────────
	cfg := config.Default()
	cfg.Server.Name = "websocket-example"

	// ── Build server ────────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("websocket-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── Register tools ──────────────────────────────────────────────────
	registry := engine.NewRegistry()

	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echoes back the input text",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"text": {"type": "string", "description": "Text to echo"},
				},
				Required: []string{"text"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			text, _ := args["text"].(string)
			return engine.TextResult(text), nil
		},
	})

	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "time",
			Description: "Returns the current server time",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			return engine.TextResult(time.Now().UTC().Format(time.RFC3339)), nil
		},
	})

	executor := engine.NewExecutor(registry)
	handlers := engine.NewHandlers(executor)

	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)

	// ── WebSocket transport ─────────────────────────────────────────────
	wsTransport := transport.NewWSTransport(srv.HandleSession,
		transport.WithWSAddress(":8081"),
		transport.WithWSPath("/ws"),
		transport.WithWSLivenessCheck(srv.IsLive),
		transport.WithWSReadinessCheck(srv.IsReady),
	)
	srv.SetTransport(wsTransport)

	slog.Info("starting WebSocket MCP server",
		"address", ":8081",
		"path", "/ws",
		"tools", registry.Count(),
	)

	return srv.Start(ctx)
}
