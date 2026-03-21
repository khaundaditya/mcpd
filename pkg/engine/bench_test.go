package engine_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ─── Tool Registration Benchmarks ───────────────────────────────────────────

func benchTool(name string) *engine.ToolFunc {
	return &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        name,
			Description: "Benchmark tool " + name,
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"message": {"type": "string"},
				},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			return engine.TextResult("ok"), nil
		},
	}
}

func BenchmarkRegistry_Get(b *testing.B) {
	reg := engine.NewRegistry()
	for i := range 100 {
		reg.MustRegister(benchTool(fmt.Sprintf("tool-%03d", i)))
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		t := reg.Get("tool-050")
		if t == nil {
			b.Fatal("tool not found")
		}
	}
}

func BenchmarkRegistry_List(b *testing.B) {
	reg := engine.NewRegistry()
	for i := range 100 {
		reg.MustRegister(benchTool(fmt.Sprintf("tool-%03d", i)))
	}
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tools, _ := reg.List("", 0)
		if len(tools) != 100 {
			b.Fatalf("got %d tools, want 100", len(tools))
		}
	}
}

func BenchmarkRegistry_Get_Parallel(b *testing.B) {
	reg := engine.NewRegistry()
	for i := range 100 {
		reg.MustRegister(benchTool(fmt.Sprintf("tool-%03d", i)))
	}
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = reg.Get("tool-050")
		}
	})
}

// ─── Tool Execution Benchmarks ──────────────────────────────────────────────

func BenchmarkExecutor_Execute(b *testing.B) {
	reg := engine.NewRegistry()
	reg.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echo tool",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"message": {"type": "string", "description": "msg"},
				},
				Required: []string{"message"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			msg, _ := args["message"].(string)
			return engine.TextResult("echo: " + msg), nil
		},
	})
	exec := engine.NewExecutor(reg)
	ctx := context.Background()
	args := map[string]any{"message": "hello"}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		result, err := exec.Execute(ctx, "echo", args)
		if err != nil {
			b.Fatal(err)
		}
		if result.IsError {
			b.Fatal("unexpected error result")
		}
	}
}

func BenchmarkExecutor_Execute_Validation(b *testing.B) {
	reg := engine.NewRegistry()
	reg.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "calc",
			Description: "Calculator",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"a":  {"type": "number"},
					"b":  {"type": "number"},
					"op": {"type": "string"},
				},
				Required: []string{"a", "b", "op"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			return engine.TextResult("42"), nil
		},
	})
	exec := engine.NewExecutor(reg)
	ctx := context.Background()
	args := map[string]any{"a": 1.0, "b": 2.0, "op": "+"}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, err := exec.Execute(ctx, "calc", args)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExecutor_Execute_Parallel(b *testing.B) {
	reg := engine.NewRegistry()
	reg.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echo tool",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"message": {"type": "string"},
				},
				Required: []string{"message"},
			},
		},
		Handler: func(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			msg, _ := args["message"].(string)
			return engine.TextResult("echo: " + msg), nil
		},
	})
	exec := engine.NewExecutor(reg)
	ctx := context.Background()
	args := map[string]any{"message": "hello"}

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, err := exec.Execute(ctx, "echo", args)
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}

// ─── TextResult / ErrorResult helpers ───────────────────────────────────────

func BenchmarkTextResult(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r := engine.TextResult("hello world benchmark result text")
		if len(r.Content) != 1 {
			b.Fatal("expected 1 content")
		}
	}
}
