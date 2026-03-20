package engine

import (
	"context"
	"strings"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ResourceTemplate wraps a protocol.ResourceTemplate with a handler function
// that can read dynamic resources based on URI template variables.
//
// URI templates follow RFC 6570 Level 1: simple string substitution with
// {variable} placeholders. For example:
//
//	"file:///{path}" matches "file:///README.md" → {"path": "README.md"}
//	"db://users/{id}" matches "db://users/42"   → {"id": "42"}
type ResourceTemplate struct {
	// Template is the MCP resource template definition.
	Template protocol.ResourceTemplate

	// Handler reads the resource given the matched URI and extracted variables.
	Handler func(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error)

	// compiled pattern segments, computed lazily
	compiled     bool
	segments     []templateSegment
	variableKeys []string
}

// templateSegment is either a literal string or a variable placeholder.
type templateSegment struct {
	literal  string // non-empty for literal segments
	variable string // non-empty for {variable} segments
}

// compile parses the URI template into segments for matching.
func (t *ResourceTemplate) compile() {
	if t.compiled {
		return
	}
	t.compiled = true

	tmpl := t.Template.URITemplate
	var segments []templateSegment

	for len(tmpl) > 0 {
		// Find next variable start
		openIdx := strings.Index(tmpl, "{")
		if openIdx < 0 {
			// Rest is literal
			segments = append(segments, templateSegment{literal: tmpl})
			break
		}

		// Add literal prefix if any
		if openIdx > 0 {
			segments = append(segments, templateSegment{literal: tmpl[:openIdx]})
		}

		// Find variable end
		closeIdx := strings.Index(tmpl[openIdx:], "}")
		if closeIdx < 0 {
			// Malformed — treat rest as literal
			segments = append(segments, templateSegment{literal: tmpl[openIdx:]})
			break
		}

		varName := tmpl[openIdx+1 : openIdx+closeIdx]
		segments = append(segments, templateSegment{variable: varName})
		t.variableKeys = append(t.variableKeys, varName)
		tmpl = tmpl[openIdx+closeIdx+1:]
	}

	t.segments = segments
}

// Match tests whether a URI matches this template and extracts variables.
// Returns the variable map and true if matched, or nil and false otherwise.
func (t *ResourceTemplate) Match(uri string) (map[string]string, bool) {
	t.compile()

	if len(t.segments) == 0 {
		return nil, uri == ""
	}

	vars := make(map[string]string)
	remaining := uri

	for i, seg := range t.segments {
		if seg.literal != "" {
			// Must match literal prefix
			if !strings.HasPrefix(remaining, seg.literal) {
				return nil, false
			}
			remaining = remaining[len(seg.literal):]
		} else {
			// Variable: consume until next literal or end
			if i+1 < len(t.segments) {
				next := t.segments[i+1]
				if next.literal != "" {
					// Find where the next literal starts
					idx := strings.Index(remaining, next.literal)
					if idx < 0 {
						return nil, false
					}
					vars[seg.variable] = remaining[:idx]
					remaining = remaining[idx:]
				} else {
					// Two variables in a row without a separator — take one char
					// This is an edge case; RFC 6570 L1 doesn't define this well.
					if len(remaining) == 0 {
						return nil, false
					}
					vars[seg.variable] = remaining[:1]
					remaining = remaining[1:]
				}
			} else {
				// Last segment — consume everything
				vars[seg.variable] = remaining
				remaining = ""
			}
		}
	}

	if remaining != "" {
		return nil, false
	}

	return vars, true
}

// Variables returns the variable names in the URI template.
func (t *ResourceTemplate) Variables() []string {
	t.compile()
	result := make([]string, len(t.variableKeys))
	copy(result, t.variableKeys)
	return result
}

// Read invokes the handler with the given URI and variables.
func (t *ResourceTemplate) Read(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
	return t.Handler(ctx, uri, vars)
}
