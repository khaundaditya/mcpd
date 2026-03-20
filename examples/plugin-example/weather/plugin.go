// Package weather implements an example MCP plugin that provides weather tools.
//
// This demonstrates how to build a custom plugin:
//
//  1. Define a struct implementing plugin.Plugin + plugin.ToolProvider
//  2. Register it via plugin.Register() in init()
//  3. Read configuration from PluginContext.Config
//  4. Return tools from the Tools() method
//
// The plugin provides two tools:
//   - weather_current: Returns simulated current weather for a city
//   - weather_forecast: Returns a simulated multi-day forecast
package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/plugin"
	"github.com/mcp-framework/mcpd/pkg/protocol"
)

func init() {
	plugin.Register(&WeatherPlugin{})
}

// WeatherPlugin provides simulated weather data as MCP tools.
type WeatherPlugin struct {
	logger       *slog.Logger
	defaultUnit  string
	apiTimeout   time.Duration
	requestCount atomic.Int64
}

// Name returns the plugin's unique identifier.
func (p *WeatherPlugin) Name() string { return "weather" }

// Version returns the plugin's version.
func (p *WeatherPlugin) Version() string { return "1.0.0" }

// Init initializes the plugin with configuration.
func (p *WeatherPlugin) Init(_ context.Context, pctx plugin.PluginContext) error {
	p.logger = pctx.Logger

	// Read configuration with defaults.
	p.defaultUnit = "celsius"
	if unit, ok := pctx.Config["default_unit"].(string); ok {
		p.defaultUnit = unit
	}

	p.apiTimeout = 5 * time.Second
	if timeout, ok := pctx.Config["api_timeout"].(string); ok {
		if d, err := time.ParseDuration(timeout); err == nil {
			p.apiTimeout = d
		}
	}

	p.logger.Info("weather plugin initialized",
		"default_unit", p.defaultUnit,
		"api_timeout", p.apiTimeout,
	)
	return nil
}

// Health reports plugin health. This plugin has no external dependencies,
// so it's always healthy.
func (p *WeatherPlugin) Health(_ context.Context) error {
	return nil
}

// Close performs cleanup on shutdown.
func (p *WeatherPlugin) Close() error {
	p.logger.Info("weather plugin closing",
		"total_requests", p.requestCount.Load(),
	)
	return nil
}

// Tools returns the MCP tools provided by this plugin.
// The plugin manager calls this after Init and registers the tools automatically.
func (p *WeatherPlugin) Tools() []engine.Tool {
	return []engine.Tool{
		&engine.ToolFunc{
			Def: protocol.Tool{
				Name:        "weather_current",
				Description: "Get current weather for a city (simulated data)",
				InputSchema: protocol.ToolInputSchema{
					Type: "object",
					Properties: map[string]map[string]any{
						"city": {"type": "string", "description": "City name"},
						"unit": {"type": "string", "description": "Temperature unit: celsius, fahrenheit (default: from config)"},
					},
					Required: []string{"city"},
				},
			},
			Handler: p.handleCurrent,
		},
		&engine.ToolFunc{
			Def: protocol.Tool{
				Name:        "weather_forecast",
				Description: "Get a multi-day weather forecast (simulated data)",
				InputSchema: protocol.ToolInputSchema{
					Type: "object",
					Properties: map[string]map[string]any{
						"city": {"type": "string", "description": "City name"},
						"days": {"type": "number", "description": "Number of days (1-7, default: 3)"},
					},
					Required: []string{"city"},
				},
			},
			Handler: p.handleForecast,
		},
	}
}

func (p *WeatherPlugin) handleCurrent(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	p.requestCount.Add(1)

	city, _ := args["city"].(string)
	unit := p.defaultUnit
	if u, ok := args["unit"].(string); ok && u != "" {
		unit = strings.ToLower(u)
	}

	temp := 22.0 // simulated
	if unit == "fahrenheit" {
		temp = temp*9/5 + 32
	}

	weather := map[string]any{
		"city":        city,
		"temperature": fmt.Sprintf("%.1f", temp),
		"unit":        unit,
		"condition":   "partly cloudy",
		"humidity":    "65%",
		"wind":        "12 km/h NW",
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
	}
	data, _ := json.MarshalIndent(weather, "", "  ")
	return engine.TextResult(string(data)), nil
}

func (p *WeatherPlugin) handleForecast(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	p.requestCount.Add(1)

	city, _ := args["city"].(string)
	days := 3
	if d, ok := args["days"].(float64); ok && d >= 1 && d <= 7 {
		days = int(d)
	}

	conditions := []string{"sunny", "partly cloudy", "cloudy", "rainy", "thunderstorm", "clear", "foggy"}
	var forecast []map[string]any
	for i := 0; i < days; i++ {
		date := time.Now().AddDate(0, 0, i)
		forecast = append(forecast, map[string]any{
			"date":      date.Format("2006-01-02"),
			"high":      fmt.Sprintf("%.0f°C", 20+float64(i%5)),
			"low":       fmt.Sprintf("%.0f°C", 10+float64(i%3)),
			"condition": conditions[i%len(conditions)],
		})
	}

	result := map[string]any{
		"city":     city,
		"days":     days,
		"forecast": forecast,
	}
	data, _ := json.MarshalIndent(result, "", "  ")
	return engine.TextResult(string(data)), nil
}
