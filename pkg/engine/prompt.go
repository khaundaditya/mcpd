package engine

import (
	"context"
	"fmt"
	"strings"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// Prompt is the interface that all MCP prompts must implement.
// Prompts are registered with the PromptRegistry and invoked via prompts/get.
type Prompt interface {
	// Definition returns the MCP prompt definition (name, description, arguments).
	Definition() protocol.Prompt

	// Get renders the prompt with the given arguments, returning messages.
	// The context carries deadlines, cancellation, and request-scoped values.
	Get(ctx context.Context, args map[string]string) (*protocol.GetPromptResult, error)
}

// PromptFunc adapts a plain function into a Prompt.
// This is the simplest way to register a prompt.
type PromptFunc struct {
	Def     protocol.Prompt
	Handler func(ctx context.Context, args map[string]string) (*protocol.GetPromptResult, error)
}

// Definition returns the prompt definition.
func (f *PromptFunc) Definition() protocol.Prompt { return f.Def }

// Get renders the prompt.
func (f *PromptFunc) Get(ctx context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
	return f.Handler(ctx, args)
}

// PromptResult creates a GetPromptResult with a single user text message.
func PromptResult(description, text string) *protocol.GetPromptResult {
	return &protocol.GetPromptResult{
		Description: description,
		Messages: []protocol.PromptMessage{
			{
				Role:    protocol.RoleUser,
				Content: protocol.Content{Type: "text", Text: text},
			},
		},
	}
}

// AssistantPromptResult creates a GetPromptResult with a single assistant text message.
func AssistantPromptResult(description, text string) *protocol.GetPromptResult {
	return &protocol.GetPromptResult{
		Description: description,
		Messages: []protocol.PromptMessage{
			{
				Role:    protocol.RoleAssistant,
				Content: protocol.Content{Type: "text", Text: text},
			},
		},
	}
}

// MultiMessagePromptResult creates a GetPromptResult with multiple messages.
func MultiMessagePromptResult(description string, messages ...protocol.PromptMessage) *protocol.GetPromptResult {
	return &protocol.GetPromptResult{
		Description: description,
		Messages:    messages,
	}
}

// TemplatePrompt creates a prompt that renders a text template with argument substitution.
// Template uses {{arg_name}} placeholders that are replaced with argument values.
//
// Example:
//
//	TemplatePrompt(protocol.Prompt{
//	    Name: "greet",
//	    Arguments: []protocol.PromptArgument{{Name: "name", Required: true}},
//	}, "Hello, {{name}}! How can I help you?")
func TemplatePrompt(def protocol.Prompt, template string) Prompt {
	return &PromptFunc{
		Def: def,
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			// Validate required arguments.
			for _, arg := range def.Arguments {
				if arg.Required {
					if v, ok := args[arg.Name]; !ok || v == "" {
						return nil, fmt.Errorf("missing required argument %q", arg.Name)
					}
				}
			}

			// Substitute {{arg}} placeholders.
			text := template
			for key, value := range args {
				text = strings.ReplaceAll(text, "{{"+key+"}}", value)
			}
			return PromptResult(def.Description, text), nil
		},
	}
}
