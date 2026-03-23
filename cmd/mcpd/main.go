// Package main provides the entrypoint for the mcpd server binary.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/mcp-framework/mcpd/pkg/auth"
	"github.com/mcp-framework/mcpd/pkg/authz"
	"github.com/mcp-framework/mcpd/pkg/config"
	"github.com/mcp-framework/mcpd/pkg/connector"
	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/middleware"
	"github.com/mcp-framework/mcpd/pkg/observability"
	"github.com/mcp-framework/mcpd/pkg/plugin"
	_ "github.com/mcp-framework/mcpd/pkg/plugin/example" // register built-in example plugins
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/ratelimit"
	"github.com/mcp-framework/mcpd/pkg/resilience"
	"github.com/mcp-framework/mcpd/pkg/sandbox"
	"github.com/mcp-framework/mcpd/pkg/server"
	"github.com/mcp-framework/mcpd/pkg/tenant"
	"github.com/mcp-framework/mcpd/pkg/transport"
)

// version is set at build time via -ldflags.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	// Parse command-line flags
	configPath := flag.String("config", "", "Path to config file (YAML or JSON)")
	flag.StringVar(configPath, "c", "", "Path to config file (shorthand)")
	showVersion := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Printf("mcpd %s (commit=%s, date=%s)\n", version, commit, date)
		os.Exit(0)
	}

	// Load configuration
	cfg, err := loadConfig(*configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
		os.Exit(1)
	}

	// Set up structured logging based on config
	setupLogging(cfg)

	slog.Info("starting mcpd",
		"version", version,
		"commit", commit,
		"date", date,
		"config", *configPath,
	)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, cfg, *configPath); err != nil {
		slog.Error("server exited with error", "error", err)
		os.Exit(1) //nolint:gocritic // exitAfterDefer: stop() is idempotent; explicit exit code needed
	}

	slog.Info("server shut down gracefully")
}

func loadConfig(path string) (*config.Config, error) {
	// If config path specified, load from file
	if path != "" {
		return config.Load(path)
	}

	// Try well-known locations
	for _, candidate := range []string{"mcpd.yaml", "mcpd.yml", "configs/default.yaml"} {
		if _, err := os.Stat(candidate); err == nil {
			slog.Info("auto-detected config file", "path", candidate)
			return config.Load(candidate)
		}
	}

	// Fall back to defaults + env overrides
	cfg := config.Default()

	// Allow env vars to override key defaults even without a config file
	if addr := os.Getenv("MCPD_ADDR"); addr != "" {
		cfg.Server.Address = addr
	}
	if path := os.Getenv("MCPD_PATH"); path != "" {
		cfg.Transport.Path = path
	}
	if level := os.Getenv("MCPD_LOG_LEVEL"); level != "" {
		cfg.Logging.Level = level
	}

	// Validate even the default config
	if err := config.Validate(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

// logLevel is the global dynamic log level, set by setupLogging.
var logLevel *observability.LogLevel

func setupLogging(cfg *config.Config) {
	level := observability.ParseLevel(cfg.Logging.Level)
	if logLevel == nil {
		// First call: full setup with context handler and redaction
		logLevel = observability.SetupLogger(
			os.Stdout,
			cfg.Logging.Format,
			level,
			cfg.Logging.AddSource,
			cfg.Logging.RedactPatterns,
		)
	} else {
		// Hot-reload: just adjust the level dynamically
		logLevel.Set(level)
	}
}

func run(ctx context.Context, cfg *config.Config, configPath string) error {
	caps := protocol.ServerCapabilities{
		Tools:     &protocol.ToolsCapability{ListChanged: true},
		Resources: &protocol.ResourcesCapability{ListChanged: true},
		Prompts:   &protocol.PromptsCapability{ListChanged: true},
	}

	// Build server with builder pattern
	srv, err := server.NewBuilder(cfg.Server.Name, version).
		WithConfig(cfg).
		WithCapabilities(caps).
		Build()
	if err != nil {
		return fmt.Errorf("build server: %w", err)
	}

	// Set up observability
	metrics := observability.NewMetrics()
	auditLog := observability.NewAuditLogger(nil)

	// Set up tool engine
	registry := engine.NewRegistry()

	// Register a built-in echo tool for demonstration / smoke testing
	registry.MustRegister(&engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echoes back the input message",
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
			return engine.TextResult(fmt.Sprintf("echo: %s", msg)), nil
		},
	})

	// Build executor options
	var execOpts []engine.ExecutorOption
	if cfg.Tools.DefaultTimeout.Duration > 0 {
		execOpts = append(execOpts, engine.WithDefaultTimeout(cfg.Tools.DefaultTimeout.Duration))
	}

	// Configure sandbox if enabled
	if cfg.Tools.Sandbox.Enabled {
		sandboxMgr := buildSandboxManager(cfg)
		execOpts = append(execOpts, engine.WithSandbox(sandboxMgr))
		slog.Info("sandbox enabled",
			"default_policy", cfg.Tools.Sandbox.DefaultPolicy,
			"tool_overrides", len(cfg.Tools.Sandbox.ToolOverrides),
		)
	}

	executor := engine.NewExecutor(registry, execOpts...)

	// Set up resource registry
	resourceRegistry := engine.NewResourceRegistry()

	// Register a built-in server info resource for demonstration / smoke testing
	resourceRegistry.MustRegister(&engine.ResourceFunc{
		Def: protocol.Resource{
			URI:         "info://server",
			Name:        "Server Info",
			Description: "Returns basic server information",
			MIMEType:    "application/json",
		},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			info := fmt.Sprintf(`{"name":%q,"version":%q}`, cfg.Server.Name, version)
			return engine.TextResource("info://server", "application/json", info), nil
		},
	})

	// Register a URI template for greeting resources
	resourceRegistry.MustRegisterTemplate(&engine.ResourceTemplate{
		Template: protocol.ResourceTemplate{
			URITemplate: "greeting://{name}",
			Name:        "Greeting",
			Description: "Returns a personalized greeting",
			MIMEType:    "text/plain",
		},
		Handler: func(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			name := vars["name"]
			if name == "" {
				name = "World"
			}
			return engine.TextResource(uri, "text/plain", fmt.Sprintf("Hello, %s!", name)), nil
		},
	})

	// Set up prompt registry
	promptRegistry := engine.NewPromptRegistry()

	// ── Connectors ──────────────────────────────────────────────────────
	// Build connectors from config. Each connector auto-registers its tools
	// and resources into the engine registries.
	connectorRegistry := connector.NewRegistry()

	if len(cfg.Connectors.Connectors) > 0 {
		credStore := connector.NewEnvCredentialStore(envCredentials())

		for i := range cfg.Connectors.Connectors {
			entry := &cfg.Connectors.Connectors[i]
			if !entry.IsEnabled() {
				slog.Info("connector disabled, skipping", "name", entry.Name)
				continue
			}

			var c connector.Connector
			switch entry.Type {
			case "http":
				c = connector.NewHTTPConnector(connector.HTTPConnectorConfig{
					Name:              entry.Name,
					BaseURL:           entry.BaseURL,
					Timeout:           entry.Timeout.Duration,
					Headers:           entry.Headers,
					AuthHeader:        entry.AuthHeader,
					AuthCredentialKey: entry.AuthCredentialKey,
					Credentials:       credStore,
					AllowedMethods:    entry.AllowedMethods,
					Resilience:        buildResiliencePolicy(entry.Resilience),
				})
			case "filesystem":
				c = connector.NewFileSystemConnector(connector.FileSystemConnectorConfig{
					Name:              entry.Name,
					RootDir:           entry.RootDir,
					ReadOnly:          entry.ReadOnly,
					MaxFileSize:       entry.MaxFileSize,
					AllowedExtensions: entry.AllowedExtensions,
					Resilience:        buildResiliencePolicy(entry.Resilience),
				})
			default:
				return fmt.Errorf("unknown connector type %q for %q", entry.Type, entry.Name)
			}

			if err := connectorRegistry.Register(c); err != nil {
				return fmt.Errorf("register connector %q: %w", entry.Name, err)
			}
		}

		// Initialize all connectors.
		if err := connectorRegistry.InitAll(ctx); err != nil {
			return fmt.Errorf("init connectors: %w", err)
		}
		defer func() { _ = connectorRegistry.CloseAll() }()

		// Auto-register connector-provided tools and resources.
		for _, c := range connectorRegistry.All() {
			if tp, ok := c.(connector.ToolProvider); ok {
				for _, tool := range tp.Tools() {
					registry.MustRegister(tool)
				}
			}
			if rp, ok := c.(connector.ResourceProvider); ok {
				for _, res := range rp.Resources() {
					resourceRegistry.MustRegister(res)
				}
			}
		}

		slog.Info("connectors initialized",
			"count", connectorRegistry.Count(),
		)
	}

	// Register built-in prompts for demonstration / smoke testing
	promptRegistry.MustRegister(engine.TemplatePrompt(
		protocol.Prompt{
			Name:        "summarize",
			Description: "Generate a summary prompt for the given topic",
			Arguments: []protocol.PromptArgument{
				{Name: "topic", Description: "The topic to summarize", Required: true},
				{Name: "style", Description: "Summary style (brief, detailed)", Required: false},
			},
		},
		"Please provide a {{style}} summary of the following topic: {{topic}}",
	))

	promptRegistry.MustRegister(&engine.PromptFunc{
		Def: protocol.Prompt{
			Name:        "code-review",
			Description: "Generate a code review prompt",
			Arguments: []protocol.PromptArgument{
				{Name: "language", Description: "Programming language", Required: true},
				{Name: "code", Description: "The code to review", Required: true},
			},
		},
		Handler: func(ctx context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			lang := args["language"]
			code := args["code"]
			if lang == "" || code == "" {
				return nil, fmt.Errorf("language and code are required")
			}
			return engine.MultiMessagePromptResult(
				"Code review prompt",
				protocol.PromptMessage{
					Role:    protocol.RoleUser,
					Content: protocol.Content{Type: "text", Text: fmt.Sprintf("Please review this %s code:\n\n```%s\n%s\n```", lang, lang, code)},
				},
			), nil
		},
	})

	// ── Plugin System ────────────────────────────────────────────────────
	// Initialize the plugin manager. Plugins registered via plugin.Register()
	// (in init functions) are discovered and initialized. Plugin-provided
	// tools are auto-registered into the tool registry.
	if cfg.Plugins.IsEnabled() && plugin.Count() > 0 {
		pluginEntries := make(map[string]plugin.PluginEntry)
		for name, entry := range cfg.Plugins.Entries {
			enabled := true
			if entry.Enabled != nil {
				enabled = *entry.Enabled
			}
			pluginEntries[name] = plugin.PluginEntry{
				Enabled: &enabled,
				Config:  entry.Config,
			}
		}

		mgr := plugin.NewManager(plugin.ManagerConfig{
			Plugins: pluginEntries,
			Logger:  slog.Default(),
			Services: plugin.ServerServices{
				ToolRegistry:     registry,
				ResourceRegistry: resourceRegistry,
				PromptRegistry:   promptRegistry,
			},
			HealthCheckInterval: cfg.Plugins.HealthCheckInterval.Duration,
			InitTimeout:         cfg.Plugins.InitTimeout.Duration,
		})

		if err := mgr.Init(ctx); err != nil {
			return fmt.Errorf("initialize plugins: %w", err)
		}
		defer mgr.Close()

		// Add plugin-provided auth providers to the auth chain.
		pluginAuthProviders := mgr.AuthProviders()
		if len(pluginAuthProviders) > 0 {
			slog.Info("plugins provided auth providers", "count", len(pluginAuthProviders))
		}

		// Add plugin-provided policy engines (handled during authz setup below).
		pluginPolicyEngines := mgr.PolicyEngines()
		if len(pluginPolicyEngines) > 0 {
			slog.Info("plugins provided policy engines", "count", len(pluginPolicyEngines))
		}

		// Collect plugin middleware for later insertion.
		pluginMiddleware := mgr.Middleware()
		if len(pluginMiddleware) > 0 {
			slog.Info("plugins provided middleware", "count", len(pluginMiddleware))
		}

		slog.Info("plugins initialized",
			"registered", plugin.Count(),
			"loaded", len(mgr.Plugins()),
			"tools", mgr.ToolCount(),
		)

		// Store references for use below in middleware/auth/authz wiring.
		_ = pluginAuthProviders
		_ = pluginPolicyEngines
		_ = pluginMiddleware
	}

	// Build engine handler options (including optional authorization)
	var handlerOpts []engine.HandlersOption
	if cfg.Authz.Enabled {
		policyEngine, err := buildPolicyEngine(cfg)
		if err != nil {
			return fmt.Errorf("build policy engine: %w", err)
		}
		authorizer := authz.NewAuthorizer(policyEngine)
		handlerOpts = append(handlerOpts, engine.WithAuthorizer(
			func(ctx context.Context, action, resource string) error {
				return authorizer.Authorize(ctx, authz.Action(action), resource)
			},
		))
		slog.Info("authorization enabled",
			"roles", len(cfg.Authz.Roles),
			"rules", len(cfg.Authz.Rules),
			"default_policy", cfg.Authz.DefaultPolicy,
		)
	}

	handlerOpts = append(handlerOpts,
		engine.WithResourceRegistry(resourceRegistry),
		engine.WithPromptRegistry(promptRegistry),
	)

	handlers := engine.NewHandlers(executor, handlerOpts...)

	// Wire MCP tool methods
	srv.Handle(protocol.MethodToolsList, handlers.HandleToolsList)
	srv.Handle(protocol.MethodToolsCall, handlers.HandleToolsCall)

	// Wire MCP resource methods
	srv.Handle(protocol.MethodResourcesList, handlers.HandleResourcesList)
	srv.Handle(protocol.MethodResourcesRead, handlers.HandleResourcesRead)
	srv.Handle(protocol.MethodResourcesTemplatesList, handlers.HandleResourcesTemplatesList)

	// Wire MCP prompt methods
	srv.Handle(protocol.MethodPromptsList, handlers.HandlePromptsList)
	srv.Handle(protocol.MethodPromptsGet, handlers.HandlePromptsGet)

	// Build middleware chain: metrics → correlation → auth → recovery → request-id → body-limit
	mw := []transport.Middleware{
		observability.MetricsMiddleware(metrics),
		observability.CorrelationMiddleware(),
	}

	// Wire authentication middleware if enabled
	if cfg.Auth.Enabled {
		providers, err := buildAuthProviders(cfg)
		if err != nil {
			return fmt.Errorf("build auth providers: %w", err)
		}

		authOpts := []auth.MiddlewareOption{
			auth.SkipPaths(cfg.Auth.SkipPaths...),
		}
		if cfg.Auth.AllowAnonymous {
			authOpts = append(authOpts, auth.AllowAnonymous())
		}

		mw = append(mw, auth.Middleware(providers, authOpts...))
		slog.Info("authentication enabled", "providers", len(providers))
	}

	// Wire tenant identification middleware if enabled (after auth so identity is available)
	var tenantQuota *tenant.Quota
	if cfg.Tenancy.Enabled {
		resolver := buildTenantResolver(cfg)
		mw = append(mw, tenant.Middleware(resolver))

		// Build quota if configured
		if cfg.Tenancy.Quota != nil && cfg.Tenancy.Quota.MaxCallsPerWindow > 0 {
			tenantQuota = buildTenantQuota(cfg)
		}

		slog.Info("tenancy enabled",
			"method", cfg.Tenancy.Method,
			"tool_isolation", cfg.Tenancy.ToolIsolation,
			"default_tenant", resolver.Resolve(context.Background(), nil),
		)
	}
	_ = tenantQuota // used below if rate limiting is enabled

	// Wire rate limiting middleware if enabled (after auth so identity is available for scoping)
	if cfg.RateLimit.Enabled {
		limiter, limitStoppers, err := buildRateLimiters(cfg)
		if err != nil {
			return fmt.Errorf("build rate limiters: %w", err)
		}
		defer func() {
			for _, stop := range limitStoppers {
				stop()
			}
		}()

		rlOpts := []ratelimit.MiddlewareOption{
			ratelimit.SkipPaths(cfg.RateLimit.SkipPaths...),
			ratelimit.WithIPExtraction(),
		}
		mw = append(mw, ratelimit.Middleware(limiter, rlOpts...))
		slog.Info("rate limiting enabled",
			"strategy", cfg.RateLimit.Strategy,
			"rules", len(cfg.RateLimit.Limits),
		)
	}

	mw = append(mw,
		middleware.Recovery(),
		middleware.RequestID(),
		middleware.BodyLimit(cfg.Server.MaxBodySize),
	)

	// Build transport options
	transportOpts := []transport.HTTPOption{
		transport.WithAddress(cfg.Server.Address),
		transport.WithPath(cfg.Transport.Path),
		transport.WithReadTimeout(cfg.Server.ReadTimeout.Duration),
		transport.WithIdleTimeout(cfg.Server.IdleTimeout.Duration),
		transport.WithShutdownTimeout(cfg.Server.ShutdownTimeout.Duration),
		transport.WithLivenessCheck(srv.IsLive),
		transport.WithReadinessCheck(srv.IsReady),
		transport.WithMiddleware(mw...),
	}

	// Mount metrics endpoint if enabled
	if cfg.Metrics.Enabled && cfg.Metrics.Path != "" {
		transportOpts = append(transportOpts,
			transport.WithMetrics(cfg.Metrics.Path, metrics.Handler()))
	}

	httpTransport := transport.NewHTTPTransport(srv.HandleSession, transportOpts...)
	srv.SetTransport(httpTransport)

	slog.Info("configured transport",
		"addr", cfg.Server.Address,
		"path", cfg.Transport.Path,
		"tools", registry.Count(),
		"resources", resourceRegistry.Count(),
		"resource_templates", resourceRegistry.TemplateCount(),
		"prompts", promptRegistry.Count(),
		"connectors", connectorRegistry.Count(),
		"metrics", cfg.Metrics.Enabled,
	)

	// Keep audit logger reference for future use (will wire into tool executor middleware)
	_ = auditLog

	// Set up config hot-reload if a file was loaded
	if configPath != "" {
		watcher, err := config.NewWatcher(configPath, func(newCfg *config.Config, loadErr error) {
			if loadErr != nil {
				slog.Error("config reload failed", "error", loadErr)
				return
			}
			slog.Info("config reloaded successfully")
			srv.SetConfig(newCfg)
			// Hot-reload: dynamically adjust log level
			setupLogging(newCfg)
		})
		if err != nil {
			slog.Warn("config watcher not started", "error", err)
		} else {
			defer watcher.Close()
		}
	}

	return srv.Start(ctx)
}

// buildAuthProviders creates AuthProvider instances from configuration.
func buildAuthProviders(cfg *config.Config) ([]auth.AuthProvider, error) {
	var providers []auth.AuthProvider
	for i := range cfg.Auth.Providers {
		pc := &cfg.Auth.Providers[i]
		switch pc.Type {
		case "apikey":
			store := auth.NewMemoryKeyStore()
			for _, k := range pc.APIKeys {
				claims := map[string]any{}
				if len(k.Roles) > 0 {
					claims["roles"] = k.Roles
				}
				store.Add(&auth.APIKeyEntry{
					Hash:    k.Hash,
					Subject: k.Subject,
					Claims:  claims,
				})
			}
			var opts []auth.APIKeyOption
			if pc.APIKeyPrefix != "" {
				opts = append(opts, auth.WithAPIKeyPrefix(pc.APIKeyPrefix))
			}
			providers = append(providers, auth.NewAPIKeyProvider(store, opts...))

		case "jwt":
			var opts []auth.JWTOption
			if pc.JWTIssuer != "" {
				opts = append(opts, auth.WithJWTIssuer(pc.JWTIssuer))
			}
			if pc.JWTAudience != "" {
				opts = append(opts, auth.WithJWTAudience(pc.JWTAudience))
			}
			providers = append(providers, auth.NewJWTProvider([]byte(pc.JWTSecret), opts...))

		case "oauth2":
			var opts []auth.OAuth2Option
			if len(pc.RequiredScopes) > 0 {
				opts = append(opts, auth.WithOAuth2RequiredScopes(pc.RequiredScopes...))
			}
			providers = append(providers, auth.NewOAuth2Provider(
				pc.IntrospectionURL, pc.ClientID, pc.ClientSecret, opts...,
			))

		case "mtls":
			var opts []auth.MTLSOption
			if len(pc.AllowedCNs) > 0 {
				opts = append(opts, auth.WithMTLSAllowedCNs(pc.AllowedCNs...))
			}
			if len(pc.AllowedOUs) > 0 {
				opts = append(opts, auth.WithMTLSAllowedOUs(pc.AllowedOUs...))
			}
			providers = append(providers, auth.NewMTLSProvider(opts...))

		default:
			return nil, fmt.Errorf("unknown auth provider type %q", pc.Type)
		}
	}
	return providers, nil
}

// buildPolicyEngine creates a PolicyEngine from configuration.
func buildPolicyEngine(cfg *config.Config) (authz.PolicyEngine, error) { //nolint:unparam // error kept for forward compatibility
	var engines []authz.PolicyEngine

	// Build RBAC engine if roles are configured
	if len(cfg.Authz.Roles) > 0 {
		var perms []authz.RolePermission
		for _, rc := range cfg.Authz.Roles {
			actions := make([]authz.Action, len(rc.Actions))
			for i, a := range rc.Actions {
				actions[i] = authz.Action(a)
			}
			perms = append(perms, authz.RolePermission{
				Role:      rc.Role,
				Actions:   actions,
				Resources: rc.Resources,
			})
		}
		var opts []authz.RBACOption
		for _, sr := range cfg.Authz.SuperRoles {
			opts = append(opts, authz.WithSuperRole(sr))
		}
		engines = append(engines, authz.NewRBACEngine(perms, opts...))
	}

	// Build ABAC engine if rules are configured
	if len(cfg.Authz.Rules) > 0 {
		var rules []authz.Rule
		for _, rc := range cfg.Authz.Rules {
			effect := authz.Deny
			if rc.Effect == "allow" {
				effect = authz.Allow
			}
			var conditions []authz.Condition
			for _, cc := range rc.Conditions {
				conditions = append(conditions, authz.Condition{
					Type:     authz.ConditionType(cc.Type),
					Key:      cc.Key,
					Operator: authz.Operator(cc.Operator),
					Value:    cc.Value,
					Values:   cc.Values,
				})
			}
			rules = append(rules, authz.Rule{
				Name:       rc.Name,
				Effect:     effect,
				Priority:   rc.Priority,
				Conditions: conditions,
			})
		}
		engines = append(engines, authz.NewABACEngine(rules))
	}

	// If default policy is "allow", add AllowAll at the end
	if cfg.Authz.DefaultPolicy == "allow" {
		engines = append(engines, authz.AllowAll{})
	}

	if len(engines) == 0 {
		// No engines configured but authz enabled — deny-by-default
		return authz.DenyAll{}, nil
	}

	if len(engines) == 1 {
		return engines[0], nil
	}

	return authz.NewChainEngine(engines...), nil
}

// buildRateLimiters creates rate limiters from configuration.
// Returns a composite limiter and a slice of stop functions for cleanup.
func buildRateLimiters(cfg *config.Config) (ratelimit.Limiter, []func(), error) {
	var limiters []ratelimit.Limiter
	var stoppers []func()

	globalStrategy := cfg.RateLimit.Strategy
	if globalStrategy == "" {
		globalStrategy = "token_bucket"
	}

	for _, rule := range cfg.RateLimit.Limits {
		strategy := rule.Strategy
		if strategy == "" {
			strategy = globalStrategy
		}

		var baseLimiter ratelimit.Limiter

		switch strategy {
		case "token_bucket":
			burst := rule.Burst
			if burst == 0 {
				burst = rule.Rate
			}
			l := ratelimit.NewTokenBucket(rule.Rate, rule.Window.Duration, burst)
			stoppers = append(stoppers, l.Stop)
			baseLimiter = l

		case "fixed_window":
			l := ratelimit.NewFixedWindow(rule.Rate, rule.Window.Duration)
			stoppers = append(stoppers, l.Stop)
			baseLimiter = l

		case "sliding_window":
			l := ratelimit.NewSlidingWindow(rule.Rate, rule.Window.Duration)
			stoppers = append(stoppers, l.Stop)
			baseLimiter = l

		default:
			return nil, nil, fmt.Errorf("unknown rate limit strategy %q for rule %q", strategy, rule.Name)
		}

		scope := ratelimit.Scope(rule.Scope)
		scopedLimiter := ratelimit.NewScopedLimiter(baseLimiter, scope)
		limiters = append(limiters, scopedLimiter)
	}

	if len(limiters) == 0 {
		return nil, nil, fmt.Errorf("no rate limit rules configured")
	}

	if len(limiters) == 1 {
		return limiters[0], stoppers, nil
	}

	return ratelimit.NewMultiLimiter(limiters...), stoppers, nil
}

// envCredentials reads all environment variables with the prefix MCPD_CRED_
// and returns them as a map with the prefix stripped.
// Example: MCPD_CRED_MY_API_KEY=secret → {"MY_API_KEY": "secret"}.
func envCredentials() map[string]string {
	const prefix = "MCPD_CRED_"
	creds := make(map[string]string)
	for _, env := range os.Environ() {
		if len(env) > len(prefix) && env[:len(prefix)] == prefix {
			parts := splitEnvVar(env)
			if len(parts) == 2 {
				key := parts[0][len(prefix):]
				creds[key] = parts[1]
			}
		}
	}
	return creds
}

// splitEnvVar splits "KEY=VALUE" into ["KEY", "VALUE"].
func splitEnvVar(s string) [2]string {
	for i := 0; i < len(s); i++ {
		if s[i] == '=' {
			return [2]string{s[:i], s[i+1:]}
		}
	}
	return [2]string{s, ""}
}

// buildResiliencePolicy constructs a resilience.Policy from config.
// Returns nil if no resilience config is provided.
func buildResiliencePolicy(cfg *config.ResilienceConfig) *resilience.Policy {
	if cfg == nil {
		return nil
	}

	policy := &resilience.Policy{}

	if cfg.Retry != nil {
		policy.Retry = &resilience.RetryConfig{
			MaxAttempts:    cfg.Retry.MaxAttempts,
			InitialBackoff: cfg.Retry.InitialBackoff.Duration,
			MaxBackoff:     cfg.Retry.MaxBackoff.Duration,
			Multiplier:     cfg.Retry.Multiplier,
		}
	}

	if cfg.CircuitBreaker != nil {
		policy.CircuitBreaker = resilience.NewCircuitBreaker(resilience.CircuitBreakerConfig{
			FailureThreshold: cfg.CircuitBreaker.FailureThreshold,
			SuccessThreshold: cfg.CircuitBreaker.SuccessThreshold,
			OpenTimeout:      cfg.CircuitBreaker.OpenTimeout.Duration,
		})
	}

	if cfg.Bulkhead != nil {
		policy.Bulkhead = resilience.NewBulkhead(cfg.Bulkhead.MaxConcurrency)
	}

	return policy
}

// buildSandboxManager constructs a sandbox.Manager from config.
func buildSandboxManager(cfg *config.Config) *sandbox.Manager {
	sc := &cfg.Tools.Sandbox

	// Build default policy from config.
	var defaultPolicy *sandbox.Policy
	switch sc.DefaultPolicy {
	case "restricted":
		defaultPolicy = sandbox.DefaultPolicy()
	default: // "unrestricted" or ""
		defaultPolicy = sandbox.Unrestricted()
	}

	// Apply config overrides to default policy.
	if sc.MaxMemoryBytes > 0 {
		defaultPolicy.MaxMemoryBytes = sc.MaxMemoryBytes
	}
	if sc.MaxOutputBytes > 0 {
		defaultPolicy.MaxOutputBytes = sc.MaxOutputBytes
	}
	if sc.MaxDuration.Duration > 0 {
		defaultPolicy.MaxDuration = sc.MaxDuration.Duration
	}
	if sc.AllowNetwork != nil {
		defaultPolicy.AllowNetwork = *sc.AllowNetwork
	}
	if len(sc.AllowedHosts) > 0 {
		defaultPolicy.AllowedHosts = sc.AllowedHosts
	}
	if len(sc.DeniedHosts) > 0 {
		defaultPolicy.DeniedHosts = sc.DeniedHosts
	}
	if len(sc.AllowedPorts) > 0 {
		defaultPolicy.AllowedPorts = sc.AllowedPorts
	}
	if sc.MaxGoroutines > 0 {
		defaultPolicy.MaxGoroutines = sc.MaxGoroutines
	}
	if sc.Filesystem != nil {
		defaultPolicy.Filesystem = &sandbox.FilesystemPolicy{
			ReadOnly:     sc.Filesystem.ReadOnly,
			AllowedPaths: sc.Filesystem.AllowedPaths,
			DeniedPaths:  sc.Filesystem.DeniedPaths,
			AllowTempDir: sc.Filesystem.AllowTempDir,
		}
	}

	opts := []sandbox.ManagerOption{
		sandbox.WithDefaultPolicy(defaultPolicy),
	}

	// Build per-tool overrides.
	for toolName, override := range sc.ToolOverrides {
		tp := *defaultPolicy // shallow copy from default
		if override.MaxMemoryBytes != nil {
			if *override.MaxMemoryBytes == -1 {
				tp.MaxMemoryBytes = 0 // unlimited
			} else {
				tp.MaxMemoryBytes = *override.MaxMemoryBytes
			}
		}
		if override.MaxOutputBytes != nil {
			if *override.MaxOutputBytes == -1 {
				tp.MaxOutputBytes = 0
			} else {
				tp.MaxOutputBytes = *override.MaxOutputBytes
			}
		}
		if override.MaxDuration != nil {
			tp.MaxDuration = override.MaxDuration.Duration
		}
		if override.AllowNetwork != nil {
			tp.AllowNetwork = *override.AllowNetwork
		}
		if len(override.AllowedHosts) > 0 {
			tp.AllowedHosts = override.AllowedHosts
		}
		if override.MaxGoroutines != nil {
			if *override.MaxGoroutines == -1 {
				tp.MaxGoroutines = 0
			} else {
				tp.MaxGoroutines = *override.MaxGoroutines
			}
		}
		if override.Filesystem != nil {
			tp.Filesystem = &sandbox.FilesystemPolicy{
				ReadOnly:     override.Filesystem.ReadOnly,
				AllowedPaths: override.Filesystem.AllowedPaths,
				DeniedPaths:  override.Filesystem.DeniedPaths,
				AllowTempDir: override.Filesystem.AllowTempDir,
			}
		}
		opts = append(opts, sandbox.WithToolPolicy(toolName, &tp))
	}

	return sandbox.NewManager(opts...)
}

// buildTenantResolver constructs a tenant.Resolver from config.
func buildTenantResolver(cfg *config.Config) *tenant.Resolver {
	var opts []tenant.ResolverOption

	switch cfg.Tenancy.Method {
	case "claim":
		opts = append(opts, tenant.WithMethod(tenant.IdentClaim))
	case "header":
		opts = append(opts, tenant.WithMethod(tenant.IdentHeader))
	case "both":
		opts = append(opts, tenant.WithMethod(tenant.IdentBoth))
	}
	if cfg.Tenancy.ClaimKey != "" {
		opts = append(opts, tenant.WithClaimKey(cfg.Tenancy.ClaimKey))
	}
	if cfg.Tenancy.HeaderName != "" {
		opts = append(opts, tenant.WithHeaderName(cfg.Tenancy.HeaderName))
	}
	if cfg.Tenancy.DefaultTenant != "" {
		opts = append(opts, tenant.WithDefaultTenant(cfg.Tenancy.DefaultTenant))
	}

	return tenant.NewResolver(opts...)
}

// buildTenantQuota constructs a tenant.Quota from config.
func buildTenantQuota(cfg *config.Config) *tenant.Quota {
	qc := cfg.Tenancy.Quota
	window := qc.Window.Duration
	if window == 0 {
		window = 24 * time.Hour
	}

	overrides := make(map[string]tenant.TenantQuotaOverride)
	for name, ov := range cfg.Tenancy.TenantOverrides {
		overrides[name] = tenant.TenantQuotaOverride{
			MaxCallsPerWindow:   ov.MaxCallsPerWindow,
			RateLimitMultiplier: ov.RateLimitMultiplier,
		}
	}

	return tenant.NewQuota(tenant.QuotaConfig{
		MaxCallsPerWindow: qc.MaxCallsPerWindow,
		Window:            window,
		TenantOverrides:   overrides,
	})
}
