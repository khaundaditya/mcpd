// Package engine provides the MCP tool/resource/prompt execution engine.
//
// # Tools
//
// The [Tool] interface defines any MCP tool. Use [ToolFunc] for quick
// function-based tools:
//
//	registry.MustRegister(&engine.ToolFunc{
//	    Def: protocol.Tool{
//	        Name:        "echo",
//	        Description: "Echoes input",
//	        InputSchema: protocol.ToolInputSchema{Type: "object", ...},
//	    },
//	    Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
//	        return engine.TextResult(args["message"].(string)), nil
//	    },
//	})
//
// # Registry
//
// [Registry] stores tools with thread-safe access:
//   - Register / MustRegister / Unregister
//   - Get (lookup by name)
//   - List (paginated, sorted)
//   - Count / Names
//
// # Executor
//
// [Executor] dispatches tool calls with:
//   - Input validation via JSON Schema ([Validator])
//   - Configurable per-tool timeouts ([WithDefaultTimeout], [WithToolTimeout])
//   - Panic recovery in goroutines
//   - Optional sandbox enforcement ([WithSandbox])
//
// # Resources
//
// [Resource] and [ResourceFunc] provide static and template-based resources.
// [ResourceRegistry] manages both static resources and URI templates.
// Helpers: [TextResource], [BlobResource].
//
// # Prompts
//
// [Prompt] and [PromptFunc] provide prompt templates.
// [TemplatePrompt] supports {{arg}} substitution.
// [PromptRegistry] manages registered prompts.
// Helpers: [PromptResult], [AssistantPromptResult], [MultiMessagePromptResult].
//
// # Result Helpers
//
// Convenience functions for building [protocol.CallToolResult]:
//   - [TextResult] — single text content
//   - [ErrorResult] — error with IsError=true
//   - [ImageResult] — base64 image content
//   - [MultiContentResult] — multiple content items
//
// # Handlers
//
// [Handlers] (via [NewHandlers]) maps MCP protocol methods to the engine:
//   - tools/list, tools/call
//   - resources/list, resources/read, resources/templates/list
//   - prompts/list, prompts/get
package engine
