// Package connector provides interfaces and implementations for
// integrating with external systems (databases, APIs, file systems).
//
// Every connector implements the [Connector] interface and can optionally
// provide tools, resources, and health checks. Connectors are configured
// via YAML/JSON and benefit from the resilience patterns in the resilience
// package (circuit breaker, retry, bulkhead, fallback).
//
// Built-in connectors:
//
//   - [HTTPConnector]: Generic HTTP/REST API caller
//   - [FileSystemConnector]: Local file read/write/list
//
// # Example
//
//	httpConn := connector.NewHTTPConnector(connector.HTTPConnectorConfig{
//	    Name:    "weather-api",
//	    BaseURL: "https://api.weather.example.com",
//	    Timeout: 10 * time.Second,
//	})
//	if err := httpConn.Connect(ctx); err != nil {
//	    log.Fatal(err)
//	}
//	// Register connector-provided tools
//	for _, tool := range httpConn.Tools() {
//	    registry.MustRegister(tool)
//	}
package connector
