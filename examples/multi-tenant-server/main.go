// Example: multi-tenant-server
//
// An MCP server with per-tenant tool isolation and quota enforcement.
// Demonstrates:
//   - Tenant resolution from the X-Tenant-Id HTTP header
//   - Tool isolation via TenantRegistry (overlay mode)
//   - Per-tenant quotas with tenant-specific overrides
//   - Global vs tenant-scoped tool registration
//   - Quota usage reporting
//
// Run with: go run main.go
package main

import (
	"context"
	"encoding/json"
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
	"github.com/mcp-framework/mcpd/pkg/tenant"
	"github.com/mcp-framework/mcpd/pkg/transport"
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
	cfg.Server.Name = "multi-tenant-example"
	cfg.Server.Address = ":8080"

	// ── Build server ────────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("multi-tenant-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── Tenant resolver ─────────────────────────────────────────────────
	// Resolves tenant from X-Tenant-Id header. Falls back to "default".
	resolver := tenant.NewResolver(
		tenant.WithMethod(tenant.IdentHeader),
		tenant.WithHeaderName("X-Tenant-Id"),
		tenant.WithDefaultTenant("default"),
	)

	// ── Tenant registry (overlay mode) ──────────────────────────────────
	// Overlay: all tenants see global tools, plus their own tenant-specific tools.
	treg := tenant.NewTenantRegistry(tenant.IsolationOverlay)

	// Register shared tools available to every tenant.
	echoTool := &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echoes back the input (available to all tenants)",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"message": {"type": "string", "description": "Message to echo"},
				},
				Required: []string{"message"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			msg, _ := args["message"].(string)
			tid := tenant.TenantFromContext(ctx)
			return engine.TextResult(fmt.Sprintf("[tenant=%s] echo: %s", tid, msg)), nil
		},
	}
	treg.RegisterGlobal("echo", echoTool)

	statusTool := &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "status",
			Description: "Returns the server status (available to all tenants)",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			data, _ := json.MarshalIndent(map[string]any{
				"status":    "healthy",
				"timestamp": time.Now().Format(time.RFC3339),
			}, "", "  ")
			return engine.TextResult(string(data)), nil
		},
	}
	treg.RegisterGlobal("status", statusTool)

	// Register a tool only visible to the "acme" tenant.
	acmeReportTool := &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "acme_report",
			Description: "Generates an Acme Corp usage report (acme tenant only)",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"period": {"type": "string", "description": "Report period (daily, weekly, monthly)"},
				},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			period, _ := args["period"].(string)
			if period == "" {
				period = "daily"
			}
			data, _ := json.MarshalIndent(map[string]any{
				"tenant":  tenant.TenantFromContext(ctx),
				"period":  period,
				"calls":   142,
				"errors":  3,
				"latency": "45ms",
			}, "", "  ")
			return engine.TextResult(string(data)), nil
		},
	}
	treg.RegisterForTenant("acme_report", acmeReportTool, "acme")

	// Deny the "status" tool for the "restricted" tenant.
	treg.DenyTool("restricted", "status")

	// ── Per-tenant quotas ───────────────────────────────────────────────
	quota := tenant.NewQuota(tenant.QuotaConfig{
		MaxCallsPerWindow: 100,      // default: 100 calls per window
		Window:            time.Hour, // per hour
		TenantOverrides: map[string]tenant.TenantQuotaOverride{
			"acme": {
				MaxCallsPerWindow:   500,  // premium tenant gets 500/hr
				RateLimitMultiplier: 2.0,  // 2x rate limit budget
			},
			"restricted": {
				MaxCallsPerWindow:   10, // restricted tenant: 10/hr
				RateLimitMultiplier: 0.5,
			},
		},
	})

	// ── Wire tool registry and engine ───────────────────────────────────
	// The engine registry holds all global tools for standard handler wiring.
	// Tenant-scoped filtering is done in the custom handlers below.
	registry := engine.NewRegistry()
	registry.MustRegister(echoTool)
	registry.MustRegister(statusTool)
	registry.MustRegister(acmeReportTool)
	executor := engine.NewExecutor(registry)

	// Custom tools/list handler that filters by tenant.
	srv.Handle(protocol.MethodToolsList, func(ctx context.Context, raw json.RawMessage) (any, error) {
		tid := tenant.TenantFromContext(ctx)
		tools := treg.List(tid)
		return protocol.ListToolsResult{Tools: tools}, nil
	})

	// Custom tools/call handler with tenant isolation + quota enforcement.
	srv.Handle(protocol.MethodToolsCall, func(ctx context.Context, raw json.RawMessage) (any, error) {
		var params protocol.CallToolParams
		if err := json.Unmarshal(raw, &params); err != nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeInvalidParams,
				Message: "invalid tools/call params",
			}
		}
		tid := tenant.TenantFromContext(ctx)

		// Check tenant has access to this tool.
		if treg.Get(tid, params.Name) == nil {
			return nil, &protocol.Error{
				Code:    protocol.CodeMethodNotFound,
				Message: fmt.Sprintf("tool %q not found for tenant %q", params.Name, tid),
			}
		}

		// Enforce quota.
		if err := quota.Allow(ctx, tid); err != nil {
			if tenant.IsQuotaExceeded(err) {
				calls, limit, resetIn := quota.Usage(tid)
				return nil, &protocol.Error{
					Code: protocol.CodeInternalError,
					Message: fmt.Sprintf("quota exceeded for tenant %q: %d/%d calls, resets in %s",
						tid, calls, limit, resetIn.Round(time.Second)),
				}
			}
			return nil, &protocol.Error{Code: protocol.CodeInternalError, Message: err.Error()}
		}

		// Execute through the standard executor.
		return executor.Execute(ctx, params.Name, params.Arguments)
	})

	// ── Middleware: inject tenant context ────────────────────────────────
	mw := []transport.Middleware{
		tenant.Middleware(resolver),
	}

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

	slog.Info("starting multi-tenant MCP server",
		"address", cfg.Server.Address,
		"isolation_mode", treg.Mode(),
		"default_quota", "100 calls/hr",
	)
	fmt.Println("\n── Tenant configuration ─────────────────────────────────────")
	fmt.Println("  default    → echo, status          (100 calls/hr)")
	fmt.Println("  acme       → echo, status, report  (500 calls/hr)")
	fmt.Println("  restricted → echo only             ( 10 calls/hr)")
	fmt.Println("──────────────────────────────────────────────────────────────")
	fmt.Println("\nUse X-Tenant-Id header to select tenant:")
	fmt.Println("  curl -H 'X-Tenant-Id: acme' ...")

	return srv.Start(ctx)
}
