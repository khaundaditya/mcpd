// Example: resilient-server
//
// An MCP server demonstrating resilience patterns: circuit breaker,
// retry with exponential backoff, and bulkhead concurrency control.
//
// Demonstrates:
//   - Circuit breaker protecting a flaky external service
//   - Retry with jitter for transient failures
//   - Bulkhead limiting concurrent tool executions
//   - Combined resilience.Policy wrapping tool calls
//   - State introspection (circuit state, bulkhead slots)
//
// Run with: go run main.go
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/resilience"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

// errTransient simulates a transient external service error.
var errTransient = errors.New("external service temporarily unavailable")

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
	cfg.Server.Name = "resilient-example"
	cfg.Server.Address = ":8080"

	// ── Build server ────────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("resilient-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── Circuit breaker ─────────────────────────────────────────────────
	// Opens after 3 consecutive failures, half-opens after 5 s, resets
	// after 2 successes in half-open state.
	cb := resilience.NewCircuitBreaker(resilience.CircuitBreakerConfig{
		FailureThreshold: 3,
		SuccessThreshold: 2,
		OpenTimeout:      5 * time.Second,
		OnStateChange: func(from, to resilience.CircuitState) {
			slog.Warn("circuit breaker state change",
				"from", from.String(), "to", to.String())
		},
	})

	// ── Retry configuration ─────────────────────────────────────────────
	retryConfig := resilience.RetryConfig{
		MaxAttempts:    3,
		InitialBackoff: 100 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		Multiplier:     2.0,
		JitterFraction: 0.3,
		IsRetryable: func(err error) bool {
			return errors.Is(err, errTransient)
		},
		OnRetry: func(attempt int, err error, delay time.Duration) {
			slog.Info("retrying", "attempt", attempt, "error", err, "delay", delay)
		},
	}

	// ── Bulkhead ────────────────────────────────────────────────────────
	// Limit concurrent tool executions to 5.
	bh := resilience.NewBulkhead(5)

	// ── Combined policy ─────────────────────────────────────────────────
	policy := &resilience.Policy{
		CircuitBreaker: cb,
		Retry:          &retryConfig,
		Bulkhead:       bh,
	}

	// ── Simulated flaky service ─────────────────────────────────────────
	var callCount atomic.Int64

	// flakyLookup simulates an external service that fails ~40% of the time.
	flakyLookup := func(query string) (string, error) {
		n := callCount.Add(1)
		// Fail roughly 40% of calls.
		if rand.IntN(10) < 4 {
			slog.Debug("simulated failure", "call", n, "query", query)
			return "", errTransient
		}
		slog.Debug("simulated success", "call", n, "query", query)
		return fmt.Sprintf("Result for %q (call #%d)", query, n), nil
	}

	// ── Register tools ──────────────────────────────────────────────────
	registry := engine.NewRegistry()

	// 1. lookup — Protected by the full resilience policy.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "lookup",
			Description: "Queries a flaky external service (protected by circuit breaker + retry + bulkhead)",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"query": {"type": "string", "description": "Search query"},
				},
				Required: []string{"query"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			query, _ := args["query"].(string)

			var result string
			err := policy.Execute(ctx, func(ctx context.Context) error {
				var e error
				result, e = flakyLookup(query)
				return e
			})
			if err != nil {
				if errors.Is(err, resilience.ErrCircuitOpen) {
					return engine.ErrorResult("circuit breaker is open — service temporarily unavailable"), nil
				}
				if errors.Is(err, resilience.ErrBulkheadFull) {
					return engine.ErrorResult("too many concurrent requests — try again later"), nil
				}
				return engine.ErrorResult(fmt.Sprintf("lookup failed after retries: %v", err)), nil
			}
			return engine.TextResult(result), nil
		},
	})

	// 2. resilience_status — Returns current state of all resilience primitives.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "resilience_status",
			Description: "Returns the current state of circuit breaker, bulkhead, and call counters",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			failures, successes, trips := cb.Counts()
			info := map[string]any{
				"circuit_breaker": map[string]any{
					"state":     cb.State().String(),
					"failures":  failures,
					"successes": successes,
					"trips":     trips,
				},
				"bulkhead": map[string]any{
					"available":       bh.Available(),
					"max_concurrency": bh.MaxConcurrency(),
				},
				"total_calls": callCount.Load(),
			}
			data, _ := json.MarshalIndent(info, "", "  ")
			return engine.TextResult(string(data)), nil
		},
	})

	// 3. reset_circuit — Manually resets the circuit breaker.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "reset_circuit",
			Description: "Manually resets the circuit breaker to closed state",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			cb.Reset()
			return engine.TextResult("circuit breaker reset to closed state"), nil
		},
	})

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

	slog.Info("starting resilient MCP server",
		"address", cfg.Server.Address,
		"circuit_threshold", 3,
		"retry_attempts", 3,
		"bulkhead_slots", 5,
	)
	fmt.Println("\n── Resilience patterns ──────────────────────────────────────")
	fmt.Println("  Circuit Breaker: opens after 3 failures, recovers in 5 s")
	fmt.Println("  Retry:           up to 3 attempts with exponential backoff")
	fmt.Println("  Bulkhead:        max 5 concurrent tool executions")
	fmt.Println("──────────────────────────────────────────────────────────────")

	return srv.Start(ctx)
}
