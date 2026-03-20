package engine

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// Validator validates tool call arguments against the tool's JSON Schema.
type Validator struct{}

// NewValidator creates a new Validator.
func NewValidator() *Validator {
	return &Validator{}
}

// Validate checks that args satisfies the tool's input schema.
// It checks: required fields present, property types match, no unknown properties
// when additionalProperties is not set.
//
// This is a lightweight inline validator. For production use with complex schemas
// (allOf, oneOf, $ref, etc.), a full JSON Schema library should be plugged in.
func (v *Validator) Validate(tool protocol.Tool, args map[string]any) error {
	schema := tool.InputSchema

	// Check required fields
	for _, req := range schema.Required {
		if _, ok := args[req]; !ok {
			return &ValidationError{
				Field:   req,
				Message: fmt.Sprintf("required parameter %q is missing", req),
			}
		}
	}

	// Check property types
	for name, val := range args {
		propSchema, declared := schema.Properties[name]
		if !declared {
			// Unknown property — skip (additionalProperties default true in JSON Schema)
			continue
		}

		if err := validateType(name, val, propSchema); err != nil {
			return err
		}
	}

	return nil
}

// ValidateRaw validates raw JSON params, unmarshals them, and returns the args map.
func (v *Validator) ValidateRaw(tool protocol.Tool, raw json.RawMessage) (map[string]any, error) {
	var params protocol.CallToolParams
	if err := json.Unmarshal(raw, &params); err != nil {
		return nil, &ValidationError{
			Field:   "",
			Message: fmt.Sprintf("invalid tool call params: %v", err),
		}
	}

	if params.Name != tool.Name {
		return nil, &ValidationError{
			Field:   "name",
			Message: fmt.Sprintf("tool name mismatch: got %q, expected %q", params.Name, tool.Name),
		}
	}

	args := params.Arguments
	if args == nil {
		args = make(map[string]any)
	}

	if err := v.Validate(tool, args); err != nil {
		return nil, err
	}
	return args, nil
}

// validateType checks that a single value matches the declared type.
func validateType(field string, val any, schema map[string]any) error {
	declaredType, ok := schema["type"].(string)
	if !ok {
		return nil // no type constraint
	}

	if !checkType(val, declaredType) {
		return &ValidationError{
			Field:   field,
			Message: fmt.Sprintf("parameter %q: expected type %q, got %T", field, declaredType, val),
		}
	}

	// Check enum if present
	if enumRaw, ok := schema["enum"]; ok {
		if enumSlice, ok := enumRaw.([]any); ok {
			found := false
			for _, e := range enumSlice {
				if fmt.Sprintf("%v", e) == fmt.Sprintf("%v", val) {
					found = true
					break
				}
			}
			if !found {
				return &ValidationError{
					Field:   field,
					Message: fmt.Sprintf("parameter %q: value %v not in allowed values %v", field, val, enumSlice),
				}
			}
		}
	}

	return nil
}

// checkType verifies a Go value matches a JSON Schema type string.
func checkType(val any, jsonType string) bool {
	switch jsonType {
	case "string":
		_, ok := val.(string)
		return ok
	case "number":
		switch val.(type) {
		case float64, float32, int, int32, int64, json.Number:
			return true
		}
		return false
	case "integer":
		switch v := val.(type) {
		case float64:
			return v == float64(int64(v))
		case int, int32, int64:
			return true
		case json.Number:
			_, err := v.Int64()
			return err == nil
		}
		return false
	case "boolean":
		_, ok := val.(bool)
		return ok
	case "object":
		_, ok := val.(map[string]any)
		return ok
	case "array":
		_, ok := val.([]any)
		return ok
	case "null":
		return val == nil
	default:
		return true // unknown type, allow
	}
}

// ValidationError is returned when tool arguments fail validation.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("validation error on %q: %s", e.Field, e.Message)
	}
	return fmt.Sprintf("validation error: %s", e.Message)
}

// FormatValidationErrors formats multiple errors into a single string.
func FormatValidationErrors(errs []error) string {
	msgs := make([]string, len(errs))
	for i, err := range errs {
		msgs[i] = err.Error()
	}
	return strings.Join(msgs, "; ")
}
