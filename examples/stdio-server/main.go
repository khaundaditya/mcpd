// Example: stdio-server
//
// A minimal MCP server using stdio transport for local/embedded use.
// The server communicates via newline-delimited JSON on stdin/stdout.
//
// Run with:
//
//	go run main.go
//
// Then paste JSON-RPC messages on stdin:
//
//	{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"manual","version":"1.0"}}}
//	{"jsonrpc":"2.0","method":"notifications/initialized"}
//	{"jsonrpc":"2.0","id":2,"method":"tools/list"}
//	{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"greet","arguments":{"name":"World"}}}
//
// This transport is ideal for:
//   - CLI tools that communicate with an MCP server via pipes
//   - Editor/IDE integrations (e.g. VS Code extensions)
//   - Subprocess-based server embedding
//   - Testing and debugging with manual JSON input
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
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

func main() {
	// Log to stderr so stdout stays clean for JSON-RPC messages.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	// ── 1. Config ───────────────────────────────────────────────────────
	cfg := config.Default()
	cfg.Server.Name = "stdio-example"
	cfg.Transport.Type = "stdio"

	// ── 2. Build server ─────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools:   &protocol.ToolsCapability{ListChanged: true},
		Prompts: &protocol.PromptsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("stdio-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── 3. Register tools ───────────────────────────────────────────────
	registry := engine.NewRegistry()

	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "greet",
			Description: "Returns a personalized greeting",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"name": {"type": "string", "description": "Name to greet"},
				},
				Required: []string{"name"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			name, _ := args["name"].(string)
			return engine.TextResult(fmt.Sprintf("Hello, %s!", name)), nil
		},
	})

	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "uppercase",
			Description: "Converts text to uppercase",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"text": {"type": "string", "description": "Text to convert"},
				},
				Required: []string{"text"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			text, _ := args["text"].(string)
			return engine.TextResult(fmt.Sprintf("%s", toUpper(text))), nil
		},
	})

	executor := engine.NewExecutor(registry)

	// ── 4. Register prompts ─────────────────────────────────────────────
	promptRegistry := engine.NewPromptRegistry()
	promptRegistry.MustRegister(engine.TemplatePrompt(
		protocol.Prompt{
			Name:        "explain",
			Description: "Generate an explanation prompt",
			Arguments: []protocol.PromptArgument{
				{Name: "topic", Description: "Topic to explain", Required: true},
			},
		},
		"Please explain the following topic in simple terms: {{topic}}",
	))

	// ── 5. Wire handlers ────────────────────────────────────────────────
	handlers := engine.NewHandlers(executor,
		engine.WithPromptRegistry(promptRegistry),
	)
	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)
	srv.Handle(protocol.MethodPromptsList, handlers.HandlePromptsList)
	srv.Handle(protocol.MethodPromptsGet, handlers.HandlePromptsGet)

	// ── 6. Set up stdio transport and start ─────────────────────────────
	stdioTransport := transport.NewStdioTransport(srv.HandleSession)
	srv.SetTransport(stdioTransport)

	slog.Info("starting stdio MCP server",
		"tools", registry.Count(),
		"prompts", promptRegistry.Count(),
	)

	return srv.Start(ctx)
}

func toUpper(s string) string {
	b := make([]byte, len(s))
	for i := range s {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		} else {
			b[i] = c
		}
	}
	return string(b)
}
