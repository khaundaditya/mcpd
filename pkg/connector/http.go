package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/resilience"
)

// HTTPConnectorConfig configures an HTTP/REST connector.
type HTTPConnectorConfig struct {
	// Name is the unique connector identifier.
	Name string

	// BaseURL is the API base URL (e.g., "https://api.example.com/v1").
	BaseURL string

	// Timeout is the per-request timeout. Default: 30s.
	Timeout time.Duration

	// Headers are added to every request (e.g., Accept, X-Api-Version).
	Headers map[string]string

	// AuthHeader is the header name for bearer token auth (e.g., "Authorization").
	// If set, the connector will look up the credential key from the credential store.
	AuthHeader string

	// AuthCredentialKey is the credential store key for the auth value.
	AuthCredentialKey string

	// Credentials provides secrets to the connector. Optional.
	Credentials CredentialStore

	// Resilience configures retry, circuit breaker, and bulkhead. Optional.
	Resilience *resilience.Policy

	// AllowedMethods restricts which HTTP methods are allowed.
	// Empty means all standard methods are allowed.
	AllowedMethods []string
}

// HTTPConnector is a generic HTTP/REST API connector that exposes an
// "http_request" tool for making outbound HTTP calls.
type HTTPConnector struct {
	cfg    HTTPConnectorConfig
	client *http.Client

	allowedMethods map[string]bool
}

// NewHTTPConnector creates a new HTTP connector with the given config.
func NewHTTPConnector(cfg HTTPConnectorConfig) *HTTPConnector {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.Name == "" {
		cfg.Name = "http"
	}

	allowed := make(map[string]bool)
	if len(cfg.AllowedMethods) > 0 {
		for _, m := range cfg.AllowedMethods {
			allowed[strings.ToUpper(m)] = true
		}
	} else {
		for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
			allowed[m] = true
		}
	}

	return &HTTPConnector{
		cfg: cfg,
		client: &http.Client{
			Timeout: cfg.Timeout,
		},
		allowedMethods: allowed,
	}
}

func (c *HTTPConnector) Name() string { return c.cfg.Name }

func (c *HTTPConnector) Init(_ context.Context) error {
	if c.cfg.BaseURL == "" {
		return fmt.Errorf("http connector %q: base_url is required", c.cfg.Name)
	}
	slog.Info("http connector initialized", "name", c.cfg.Name, "base_url", c.cfg.BaseURL)
	return nil
}

func (c *HTTPConnector) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "HEAD", c.cfg.BaseURL, nil)
	if err != nil {
		return fmt.Errorf("http connector %q health: %w", c.cfg.Name, err)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("http connector %q: backend returned %d", c.cfg.Name, resp.StatusCode)
	}
	return nil
}

func (c *HTTPConnector) Close() error {
	c.client.CloseIdleConnections()
	return nil
}

// Tools returns the tools exposed by this connector.
func (c *HTTPConnector) Tools() []engine.Tool {
	toolName := c.cfg.Name + "_request"
	return []engine.Tool{
		&httpRequestTool{
			connector: c,
			name:      toolName,
		},
	}
}

// ──────────────────────────────────────────
// Tool: <name>_request
// ──────────────────────────────────────────

type httpRequestTool struct {
	connector *HTTPConnector
	name      string
}

func (t *httpRequestTool) Definition() protocol.Tool {
	return protocol.Tool{
		Name:        t.name,
		Description: fmt.Sprintf("Make an HTTP request via the %s connector", t.connector.cfg.Name),
		InputSchema: protocol.ToolInputSchema{
			Type: "object",
			Properties: map[string]map[string]any{
				"method": {
					"type":        "string",
					"description": "HTTP method",
				},
				"path": {
					"type":        "string",
					"description": "Request path (appended to the connector's base URL)",
				},
				"headers": {
					"type":        "object",
					"description": "Additional HTTP headers",
				},
				"body": {
					"type":        "string",
					"description": "Request body (for POST/PUT/PATCH)",
				},
				"query": {
					"type":        "object",
					"description": "Query parameters",
				},
			},
			Required: []string{"method", "path"},
		},
	}
}

func (t *httpRequestTool) Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	method, _ := args["method"].(string)
	path, _ := args["path"].(string)
	bodyStr, _ := args["body"].(string)

	method = strings.ToUpper(method)
	if !t.connector.allowedMethods[method] {
		return engine.ErrorResult(fmt.Sprintf("method %q not allowed", method)), nil
	}

	url := strings.TrimRight(t.connector.cfg.BaseURL, "/") + "/" + strings.TrimLeft(path, "/")

	// Append query parameters.
	if q, ok := args["query"].(map[string]any); ok && len(q) > 0 {
		parts := make([]string, 0, len(q))
		for k, v := range q {
			parts = append(parts, fmt.Sprintf("%s=%v", k, v))
		}
		url += "?" + strings.Join(parts, "&")
	}

	var body io.Reader
	if bodyStr != "" {
		body = bytes.NewBufferString(bodyStr)
	}

	doRequest := func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, method, url, body)
		if err != nil {
			return err
		}

		// Default headers.
		for k, v := range t.connector.cfg.Headers {
			req.Header.Set(k, v)
		}

		// Additional headers from args.
		if h, ok := args["headers"].(map[string]any); ok {
			for k, v := range h {
				req.Header.Set(k, fmt.Sprintf("%v", v))
			}
		}

		// Auth header from credential store.
		if t.connector.cfg.AuthHeader != "" && t.connector.cfg.Credentials != nil {
			cred, credErr := t.connector.cfg.Credentials.Get(t.connector.cfg.AuthCredentialKey)
			if credErr == nil {
				req.Header.Set(t.connector.cfg.AuthHeader, cred)
			}
		}

		resp, doErr := t.connector.client.Do(req)
		if doErr != nil {
			return doErr
		}
		defer resp.Body.Close()

		respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20)) // 1MB limit
		if err != nil {
			return err
		}

		// Store the result in context for the outer wrapper to retrieve.
		resultJSON, _ := json.Marshal(map[string]any{
			"status":      resp.StatusCode,
			"status_text": resp.Status,
			"headers":     flattenHeaders(resp.Header),
			"body":        string(respBody),
		})

		// We abuse context value to pass the result back. The actual return
		// is from the tool Execute method, so we need a different approach.
		// Instead, we use the responseHolder pattern.
		if rh, ok := ctx.Value(responseHolderKey{}).(*responseHolder); ok {
			rh.result = engine.TextResult(string(resultJSON))
		}

		// Return error for 5xx to trigger circuit breaker / retry.
		if resp.StatusCode >= 500 {
			return fmt.Errorf("http %d: %s", resp.StatusCode, string(respBody))
		}

		return nil
	}

	// Create a response holder to capture the result through resilience layers.
	holder := &responseHolder{}
	ctx = context.WithValue(ctx, responseHolderKey{}, holder)

	var execErr error
	if t.connector.cfg.Resilience != nil {
		execErr = t.connector.cfg.Resilience.Execute(ctx, doRequest)
	} else {
		execErr = doRequest(ctx)
	}

	if execErr != nil {
		// If we at least got a response, return that with the error noted.
		if holder.result != nil {
			return holder.result, nil
		}
		return engine.ErrorResult(execErr.Error()), nil
	}

	if holder.result != nil {
		return holder.result, nil
	}
	return engine.TextResult("request completed"), nil
}

type responseHolderKey struct{}

type responseHolder struct {
	result *protocol.CallToolResult
}

// flattenHeaders converts multi-value headers to single strings.
func flattenHeaders(h http.Header) map[string]string {
	result := make(map[string]string, len(h))
	for k, v := range h {
		result[k] = strings.Join(v, ", ")
	}
	return result
}
