// Example: authenticated-server
//
// An MCP server with JWT authentication and RBAC authorization.
// Demonstrates:
//   - JWT auth provider configuration
//   - RBAC role-to-permission mappings
//   - API key auth with hashed keys
//   - Per-role tool access control
//   - Rate limiting per user
//
// Run with: go run main.go
package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
	"github.com/mcp-framework/mcpd/pkg/authz"
	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/middleware"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/ratelimit"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

// jwtSecret is the HS256 signing key for this example.
// In production, use a strong random secret stored securely.
const jwtSecret = "super-secret-key-change-in-production"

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
	cfg.Server.Name = "auth-example"
	cfg.Server.Address = ":8080"

	// ── Build server ────────────────────────────────────────────────────
	caps := protocol.ServerCapabilities{
		Tools: &protocol.ToolsCapability{ListChanged: true},
	}

	srv, err := server.NewBuilder("auth-example", "1.0.0").
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// ── Register tools ──────────────────────────────────────────────────
	registry := engine.NewRegistry()

	// Public tool — accessible by any authenticated user.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echoes back the input (any authenticated user)",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"message": {"type": "string", "description": "The message to echo"},
				},
				Required: []string{"message"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			msg, _ := args["message"].(string)
			// Demonstrate reading the authenticated identity from context.
			identity := auth.IdentityFromContext(ctx)
			subject := "anonymous"
			if identity != nil {
				subject = identity.Subject
			}
			return engine.TextResult(fmt.Sprintf("[%s] echo: %s", subject, msg)), nil
		},
	})

	// Admin tool — only accessible by the "admin" role.
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "admin_status",
			Description: "Returns server admin status (admin only)",
			InputSchema: protocol.ToolInputSchema{
				Type:       "object",
				Properties: map[string]map[string]any{},
			},
		},
		Handler: func(_ context.Context, _ map[string]any) (*protocol.CallToolResult, error) {
			info := map[string]any{
				"status":    "healthy",
				"uptime":    "running",
				"tools":     registry.Count(),
				"timestamp": time.Now().Format(time.RFC3339),
			}
			data, _ := json.MarshalIndent(info, "", "  ")
			return engine.TextResult(string(data)), nil
		},
	})

	executor := engine.NewExecutor(registry)

	// ── Auth providers ──────────────────────────────────────────────────

	// 1. JWT provider — validates Bearer tokens signed with HS256.
	jwtProvider := auth.NewJWTProvider(
		[]byte(jwtSecret),
		auth.WithJWTIssuer("auth-example"),
		auth.WithJWTAudience("mcp-client"),
	)

	// 2. API key provider — validates X-API-Key header with SHA-256 hashed keys.
	keyStore := auth.NewMemoryKeyStore()
	// Pre-register a demo API key: "mcpd_demo_reader_key_12345"
	keyStore.Add(&auth.APIKeyEntry{
		Hash:    hashAPIKey("mcpd_demo_reader_key_12345"),
		Subject: "demo-reader",
		Claims:  map[string]any{"roles": []string{"reader"}},
	})
	// Pre-register an admin API key: "mcpd_demo_admin_key_99999"
	keyStore.Add(&auth.APIKeyEntry{
		Hash:    hashAPIKey("mcpd_demo_admin_key_99999"),
		Subject: "demo-admin",
		Claims:  map[string]any{"roles": []string{"admin"}},
	})
	apikeyProvider := auth.NewAPIKeyProvider(keyStore, auth.WithAPIKeyPrefix("mcpd_"))

	providers := []auth.AuthProvider{jwtProvider, apikeyProvider}

	// ── Authorization (RBAC) ────────────────────────────────────────────

	// Define role permissions.
	perms := []authz.RolePermission{
		{
			Role:      "reader",
			Actions:   []authz.Action{"tools/list", "tools/call"},
			Resources: []string{"echo"}, // can only call "echo"
		},
		{
			Role:      "admin",
			Actions:   []authz.Action{"*"}, // all actions
			Resources: []string{"*"},       // all tools
		},
	}
	rbacEngine := authz.NewRBACEngine(perms, authz.WithSuperRole("admin"))
	authorizer := authz.NewAuthorizer(rbacEngine)

	// ── Wire handlers with authorization ────────────────────────────────
	handlers := engine.NewHandlers(executor,
		engine.WithAuthorizer(func(ctx context.Context, action, resource string) error {
			return authorizer.Authorize(ctx, authz.Action(action), resource)
		}),
	)

	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)

	// ── Build middleware chain ───────────────────────────────────────────
	// Order: auth → rate limit → recovery → request ID → body limit
	mw := []transport.Middleware{
		auth.Middleware(providers,
			auth.SkipPaths("/healthz", "/readyz"),
		),
	}

	// Simple per-user rate limiting: 60 requests per minute.
	limiter := ratelimit.NewTokenBucket(60, time.Minute, 60)
	defer limiter.Stop()
	scopedLimiter := ratelimit.NewScopedLimiter(limiter, ratelimit.ScopeUser)
	mw = append(mw,
		ratelimit.Middleware(scopedLimiter, ratelimit.WithIPExtraction()),
		middleware.Recovery(),
		middleware.RequestID(),
		middleware.BodyLimit(cfg.Server.MaxBodySize),
	)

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

	slog.Info("starting auth-example MCP server",
		"address", cfg.Server.Address,
		"auth_providers", len(providers),
		"rbac_roles", len(perms),
	)
	fmt.Println("\n── Test tokens ──────────────────────────────────────────────")
	fmt.Println("Reader JWT:  ", generateDemoJWT("reader-user", []string{"reader"}))
	fmt.Println("Admin JWT:   ", generateDemoJWT("admin-user", []string{"admin"}))
	fmt.Println("Reader API Key: mcpd_demo_reader_key_12345")
	fmt.Println("Admin API Key:  mcpd_demo_admin_key_99999")
	fmt.Println("─────────────────────────────────────────────────────────────")

	return srv.Start(ctx)
}

// hashAPIKey returns the SHA-256 hex hash of an API key.
func hashAPIKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// generateDemoJWT creates a minimal HS256 JWT for demo/testing purposes.
// In production, tokens are issued by an identity provider.
func generateDemoJWT(subject string, roles []string) string {
	header := base64url([]byte(`{"alg":"HS256","typ":"JWT"}`))

	rolesJSON, _ := json.Marshal(roles)
	payload := fmt.Sprintf(`{"sub":%q,"iss":"auth-example","aud":"mcp-client","roles":%s,"exp":%d}`,
		subject, rolesJSON, time.Now().Add(24*time.Hour).Unix())
	payloadEnc := base64url([]byte(payload))

	sigInput := header + "." + payloadEnc
	mac := hmac.New(sha256.New, []byte(jwtSecret))
	mac.Write([]byte(sigInput))
	sig := base64url(mac.Sum(nil))

	return sigInput + "." + sig
}

// base64url encodes bytes to base64url without padding.
func base64url(b []byte) string {
	return strings.TrimRight(base64.URLEncoding.EncodeToString(b), "=")
}
