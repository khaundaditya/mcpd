// Example: basic-server
//
// A minimal MCP server demonstrating tools, resources, and prompts.
// Run with: go run main.go
// Test:
//
//	# Initialize session
//	curl -X POST http://localhost:8080/mcp \
//	  -H "Content-Type: application/json" \
//	  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"example","version":"1.0"}}}'
//
//	# List tools
//	curl -X POST http://localhost:8080/mcp \
//	  -H "Content-Type: application/json" \
//	  -H "Mcp-Session-Id: <session-id-from-above>" \
//	  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list"}'
//
//	# Call the calculator tool
//	curl -X POST http://localhost:8080/mcp \
//	  -H "Content-Type: application/json" \
//	  -H "Mcp-Session-Id: <session-id-from-above>" \
//	  -d '{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"calculate","arguments":{"operation":"add","a":10,"b":32}}}'
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

func main() {
	// Set up human-readable logging for the example.
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	// ── 1. Load default config ──────────────────────────────────────────
	cfg := config.Default()
	cfg.Server.Name = "basic-example"
	cfg.Server.Address = ":8080"
	cfg.Logging.Format = "text"

	// ── 2. Build server ─────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools:     &protocol.ToolsCapability{ListChanged: true},
		Resources: &protocol.ResourcesCapability{ListChanged: true},
		Prompts:   &protocol.PromptsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("basic-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── 3. Register tools ───────────────────────────────────────────────
	registry := engine.NewRegistry()

	// Tool 1: Calculator — demonstrates typed input validation.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "calculate",
			Description: "Perform basic arithmetic (add, subtract, multiply, divide)",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"operation": {"type": "string", "description": "One of: add, subtract, multiply, divide"},
					"a":         {"type": "number", "description": "First operand"},
					"b":         {"type": "number", "description": "Second operand"},
				},
				Required: []string{"operation", "a", "b"},
			},
		},
		Handler: handleCalculate,
	})

	// Tool 2: Greeting — demonstrates simple string handling.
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
			return engine.TextResult(fmt.Sprintf("Hello, %s! Welcome to the MCP server.", name)), nil
		},
	})

	// Tool 3: Current time — demonstrates returning structured JSON.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "current_time",
			Description: "Returns the current server time in multiple formats",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			now := time.Now()
			info := map[string]string{
				"utc":   now.UTC().Format(time.RFC3339),
				"local": now.Format(time.RFC3339),
				"unix":  fmt.Sprintf("%d", now.Unix()),
				"human": now.Format("Monday, January 2, 2006 3:04 PM MST"),
			}
			data, _ := json.MarshalIndent(info, "", "  ")
			return engine.TextResult(string(data)), nil
		},
	})

	executor := engine.NewExecutor(registry, engine.WithDefaultTimeout(30*time.Second))

	// ── 4. Register resources ───────────────────────────────────────────
	resourceRegistry := engine.NewResourceRegistry()

	// Static resource: server info
	resourceRegistry.MustRegister(&engine.ResourceFunc{
		Def: protocol.Resource{
			URI:         "info://server",
			Name:        "Server Info",
			Description: "Returns basic server information",
			MIMEType:    "application/json",
		},
		Handler: func(_ context.Context) (*protocol.ReadResourceResult, error) {
			info, _ := json.MarshalIndent(map[string]string{
				"name":    "basic-example",
				"version": "1.0.0",
				"status":  "running",
			}, "", "  ")
			return engine.TextResource("info://server", "application/json", string(info)), nil
		},
	})

	// URI template resource: personalized greeting
	resourceRegistry.MustRegisterTemplate(&engine.ResourceTemplate{
		Template: protocol.ResourceTemplate{
			URITemplate: "greeting://{name}",
			Name:        "Greeting",
			Description: "Returns a personalized greeting",
			MIMEType:    "text/plain",
		},
		Handler: func(_ context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			name := vars["name"]
			if name == "" {
				name = "World"
			}
			return engine.TextResource(uri, "text/plain", fmt.Sprintf("Hello, %s!", name)), nil
		},
	})

	// ── 5. Register prompts ─────────────────────────────────────────────
	promptRegistry := engine.NewPromptRegistry()

	// Template prompt: simple substitution
	promptRegistry.MustRegister(engine.TemplatePrompt(
		protocol.Prompt{
			Name:        "summarize",
			Description: "Generate a summary prompt for the given topic",
			Arguments: []protocol.PromptArgument{
				{Name: "topic", Description: "The topic to summarize", Required: true},
				{Name: "style", Description: "Summary style: brief, detailed (default: brief)", Required: false},
			},
		},
		"Please provide a {{style}} summary of the following topic: {{topic}}",
	))

	// Function prompt: more complex logic
	promptRegistry.MustRegister(&engine.PromptFunc{
		Def: protocol.Prompt{
			Name:        "code-review",
			Description: "Generate a code review prompt",
			Arguments: []protocol.PromptArgument{
				{Name: "language", Description: "Programming language", Required: true},
				{Name: "code", Description: "The code to review", Required: true},
			},
		},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			lang := args["language"]
			code := args["code"]
			if lang == "" || code == "" {
				return nil, fmt.Errorf("language and code are required")
			}
			return engine.MultiMessagePromptResult(
				"Code review prompt",
				protocol.PromptMessage{
					Role: protocol.RoleUser,
					Content: protocol.Content{
						Type: "text",
						Text: fmt.Sprintf("Please review this %s code for bugs, security issues, and style:\n\n```%s\n%s\n```", lang, lang, code),
					},
				},
			), nil
		},
	})

	// ── 6. Wire handlers ────────────────────────────────────────────────
	handlers := engine.NewHandlers(executor,
		engine.WithResourceRegistry(resourceRegistry),
		engine.WithPromptRegistry(promptRegistry),
	)

	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)
	srv.Handle(protocol.MethodResourcesList, handlers.HandleResourcesList)
	srv.Handle(protocol.MethodResourcesRead, handlers.HandleResourcesRead)
	srv.Handle(protocol.MethodResourcesTemplatesList, handlers.HandleResourcesTemplatesList)
	srv.Handle(protocol.MethodPromptsList, handlers.HandlePromptsList)
	srv.Handle(protocol.MethodPromptsGet, handlers.HandlePromptsGet)

	// ── 7. Set up transport and start ───────────────────────────────────
	httpTransport := transport.NewHTTPTransport(srv.HandleSession,
		transport.WithAddress(cfg.Server.Address),
		transport.WithPath(cfg.Transport.Path),
		transport.WithShutdownTimeout(cfg.Server.ShutdownTimeout.Duration),
		transport.WithLivenessCheck(srv.IsLive),
		transport.WithReadinessCheck(srv.IsReady),
	)
	srv.SetTransport(httpTransport)

	slog.Info("starting basic-example MCP server",
		"address", cfg.Server.Address,
		"path", cfg.Transport.Path,
		"tools", registry.Count(),
		"resources", resourceRegistry.Count(),
		"prompts", promptRegistry.Count(),
	)

	return srv.Start(ctx)
}

// handleCalculate implements the "calculate" tool.
func handleCalculate(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	op, _ := args["operation"].(string)
	a, _ := args["a"].(float64)
	b, _ := args["b"].(float64)

	var result float64
	switch strings.ToLower(op) {
	case "add":
		result = a + b
	case "subtract":
		result = a - b
	case "multiply":
		result = a * b
	case "divide":
		if b == 0 {
			return engine.ErrorResult("division by zero"), nil
		}
		result = a / b
	default:
		return engine.ErrorResult(fmt.Sprintf("unknown operation %q (use add, subtract, multiply, divide)", op)), nil
	}

	return engine.TextResult(fmt.Sprintf("%g %s %g = %g", a, op, b, result)), nil
}
