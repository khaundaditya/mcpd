// Package example provides example plugins demonstrating the plugin system.
//
// Import this package anonymously to register the built-in example plugins:
//
//	import _ "github.com/mcp-framework/mcpd/pkg/plugin/example"
package example

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/plugin"
	"github.com/mcp-framework/mcpd/pkg/protocol"
)

func init() {
	plugin.Register(&SystemInfoPlugin{})
}

// SystemInfoPlugin is an example plugin that provides system information tools.
// It demonstrates:
//   - Implementing the Plugin + ToolProvider interfaces
//   - Reading per-plugin configuration
//   - Plugin lifecycle (init, health, close)
//   - Providing multiple tools from a single plugin
type SystemInfoPlugin struct {
	logger        *slog.Logger
	startTime     time.Time
	requestCount  atomic.Int64
	enableUptime  bool
	enableRuntime bool
	greeting      string
}

func (p *SystemInfoPlugin) Name() string    { return "system-info" }
func (p *SystemInfoPlugin) Version() string { return "1.0.0" }

func (p *SystemInfoPlugin) Init(_ context.Context, pctx plugin.PluginContext) error {
	p.logger = pctx.Logger
	p.startTime = time.Now()

	// Read per-plugin configuration.
	p.enableUptime = configBool(pctx.Config, "enable_uptime", true)
	p.enableRuntime = configBool(pctx.Config, "enable_runtime", true)
	p.greeting = configString(pctx.Config, "greeting", "Hello from system-info plugin!")

	p.logger.Info("system-info plugin initialized",
		"enable_uptime", p.enableUptime,
		"enable_runtime", p.enableRuntime,
	)
	return nil
}

func (p *SystemInfoPlugin) Health(_ context.Context) error {
	// This plugin is always healthy — no external dependencies.
	return nil
}

func (p *SystemInfoPlugin) Close() error {
	p.logger.Info("system-info plugin closing",
		"total_requests", p.requestCount.Load(),
	)
	return nil
}

// Tools returns the MCP tools provided by this plugin.
func (p *SystemInfoPlugin) Tools() []engine.Tool {
	var tools []engine.Tool

	if p.enableUptime {
		tools = append(tools, &engine.ToolFunc{
			Def: protocol.Tool{
				Name:        "system_uptime",
				Description: "Returns server uptime and request statistics",
				InputSchema: protocol.ToolInputSchema{
					Type:       "object",
					Properties: map[string]map[string]any{},
				},
			},
			Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
				p.requestCount.Add(1)
				uptime := time.Since(p.startTime)
				info := map[string]any{
					"uptime":        uptime.String(),
					"uptime_sec":    int(uptime.Seconds()),
					"start_time":    p.startTime.Format(time.RFC3339),
					"request_count": p.requestCount.Load(),
					"greeting":      p.greeting,
				}
				data, _ := json.MarshalIndent(info, "", "  ")
				return engine.TextResult(string(data)), nil
			},
		})
	}

	if p.enableRuntime {
		tools = append(tools, &engine.ToolFunc{
			Def: protocol.Tool{
				Name:        "system_runtime",
				Description: "Returns Go runtime statistics (goroutines, memory, GC)",
				InputSchema: protocol.ToolInputSchema{
					Type:       "object",
					Properties: map[string]map[string]any{},
				},
			},
			Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
				p.requestCount.Add(1)
				var mem runtime.MemStats
				runtime.ReadMemStats(&mem)
				info := map[string]any{
					"go_version":  runtime.Version(),
					"os":          runtime.GOOS,
					"arch":        runtime.GOARCH,
					"num_cpu":     runtime.NumCPU(),
					"goroutines":  runtime.NumGoroutine(),
					"alloc_mb":    fmt.Sprintf("%.2f", float64(mem.Alloc)/1024/1024),
					"sys_mb":      fmt.Sprintf("%.2f", float64(mem.Sys)/1024/1024),
					"gc_cycles":   mem.NumGC,
					"gc_pause_ms": fmt.Sprintf("%.2f", float64(mem.PauseTotalNs)/1e6),
				}
				data, _ := json.MarshalIndent(info, "", "  ")
				return engine.TextResult(string(data)), nil
			},
		})
	}

	return tools
}

// ─── config helpers ─────────────────────────────────────────────────────────

func configBool(cfg map[string]any, key string, def bool) bool {
	v, ok := cfg[key]
	if !ok {
		return def
	}
	b, ok := v.(bool)
	if !ok {
		return def
	}
	return b
}

func configString(cfg map[string]any, key string, def string) string {
	v, ok := cfg[key]
	if !ok {
		return def
	}
	s, ok := v.(string)
	if !ok {
		return def
	}
	return s
}
