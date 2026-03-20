package engine_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// --- Helper: make a simple echo tool ---

func echoTool() *engine.ToolFunc {
	return &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "echo",
			Description: "Echoes back the message",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"message": {"type": "string", "description": "Message to echo"},
				},
				Required: []string{"message"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			msg, _ := args["message"].(string)
			return engine.TextResult(fmt.Sprintf("echo: %s", msg)), nil
		},
	}
}

func calculatorTool() *engine.ToolFunc {
	return &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "calculator",
			Description: "Performs basic arithmetic",
			InputSchema: protocol.ToolInputSchema{
				Type: "object",
				Properties: map[string]map[string]any{
					"a":  {"type": "number", "description": "First operand"},
					"b":  {"type": "number", "description": "Second operand"},
					"op": {"type": "string", "description": "Operator", "enum": []any{"+", "-", "*", "/"}},
				},
				Required: []string{"a", "b", "op"},
			},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			a, _ := args["a"].(float64)
			b, _ := args["b"].(float64)
			op, _ := args["op"].(string)
			var result float64
			switch op {
			case "+":
				result = a + b
			case "-":
				result = a - b
			case "*":
				result = a * b
			case "/":
				if b == 0 {
					return engine.ErrorResult("division by zero"), nil
				}
				result = a / b
			default:
				return engine.ErrorResult(fmt.Sprintf("unknown operator: %s", op)), nil
			}
			return engine.TextResult(fmt.Sprintf("%g", result)), nil
		},
	}
}

// --- Registry Tests ---

func TestRegistry_Register(t *testing.T) {
	r := engine.NewRegistry()
	if err := r.Register(echoTool()); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if r.Count() != 1 {
		t.Errorf("Count = %d, want 1", r.Count())
	}
}

func TestRegistry_Register_Duplicate(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	err := r.Register(echoTool())
	if err == nil {
		t.Fatal("expected error for duplicate registration")
	}
}

func TestRegistry_Register_EmptyName(t *testing.T) {
	r := engine.NewRegistry()
	err := r.Register(&engine.ToolFunc{
		Def:     protocol.Tool{Name: ""},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) { return nil, nil },
	})
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestRegistry_Get(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())

	tool := r.Get("echo")
	if tool == nil {
		t.Fatal("expected to find echo tool")
	}
	if tool.Definition().Name != "echo" {
		t.Errorf("Name = %q", tool.Definition().Name)
	}

	if r.Get("nonexistent") != nil {
		t.Error("expected nil for nonexistent tool")
	}
}

func TestRegistry_Unregister(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	if !r.Unregister("echo") {
		t.Error("expected true for existing tool")
	}
	if r.Count() != 0 {
		t.Errorf("Count = %d after unregister", r.Count())
	}
	if r.Unregister("echo") {
		t.Error("expected false for already-unregistered tool")
	}
}

func TestRegistry_List(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	r.MustRegister(calculatorTool())

	tools, cursor := r.List("", 0)
	if len(tools) != 2 {
		t.Fatalf("len = %d, want 2", len(tools))
	}
	// Should be sorted: calculator before echo
	if tools[0].Name != "calculator" {
		t.Errorf("first tool = %q, want calculator", tools[0].Name)
	}
	if tools[1].Name != "echo" {
		t.Errorf("second tool = %q, want echo", tools[1].Name)
	}
	if cursor != "" {
		t.Errorf("cursor = %q, want empty", cursor)
	}
}

func TestRegistry_List_Pagination(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	r.MustRegister(calculatorTool())

	// Page 1: size 1
	tools, cursor := r.List("", 1)
	if len(tools) != 1 {
		t.Fatalf("page1 len = %d, want 1", len(tools))
	}
	if tools[0].Name != "calculator" {
		t.Errorf("page1 tool = %q", tools[0].Name)
	}
	if cursor == "" {
		t.Fatal("expected cursor for next page")
	}

	// Page 2: use cursor
	tools2, cursor2 := r.List(cursor, 1)
	if len(tools2) != 1 {
		t.Fatalf("page2 len = %d, want 1", len(tools2))
	}
	if tools2[0].Name != "echo" {
		t.Errorf("page2 tool = %q", tools2[0].Name)
	}
	if cursor2 != "" {
		t.Errorf("page2 cursor = %q, want empty (last page)", cursor2)
	}
}

func TestRegistry_Names(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	r.MustRegister(calculatorTool())

	names := r.Names()
	if len(names) != 2 || names[0] != "calculator" || names[1] != "echo" {
		t.Errorf("Names = %v", names)
	}
}

func TestRegistry_MustRegister_Panics(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	defer func() {
		if rec := recover(); rec == nil {
			t.Fatal("expected panic for duplicate MustRegister")
		}
	}()
	r.MustRegister(echoTool()) // should panic
}

// --- Validator Tests ---

func TestValidator_Valid(t *testing.T) {
	v := engine.NewValidator()
	tool := echoTool().Definition()
	err := v.Validate(tool, map[string]any{"message": "hello"})
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidator_MissingRequired(t *testing.T) {
	v := engine.NewValidator()
	tool := echoTool().Definition()
	err := v.Validate(tool, map[string]any{})
	if err == nil {
		t.Fatal("expected error for missing required field")
	}
}

func TestValidator_WrongType(t *testing.T) {
	v := engine.NewValidator()
	tool := echoTool().Definition()
	err := v.Validate(tool, map[string]any{"message": 42})
	if err == nil {
		t.Fatal("expected error for wrong type")
	}
}

func TestValidator_NumberType(t *testing.T) {
	v := engine.NewValidator()
	tool := calculatorTool().Definition()

	// Valid
	err := v.Validate(tool, map[string]any{"a": 1.0, "b": 2.0, "op": "+"})
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}

	// Wrong type for 'a'
	err = v.Validate(tool, map[string]any{"a": "one", "b": 2.0, "op": "+"})
	if err == nil {
		t.Fatal("expected error for string instead of number")
	}
}

func TestValidator_Enum(t *testing.T) {
	v := engine.NewValidator()
	tool := calculatorTool().Definition()

	// Valid enum value
	err := v.Validate(tool, map[string]any{"a": 1.0, "b": 2.0, "op": "+"})
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}

	// Invalid enum value
	err = v.Validate(tool, map[string]any{"a": 1.0, "b": 2.0, "op": "%"})
	if err == nil {
		t.Fatal("expected error for invalid enum value")
	}
}

func TestValidator_ExtraFields(t *testing.T) {
	v := engine.NewValidator()
	tool := echoTool().Definition()

	// Extra fields are allowed by default (additionalProperties=true in JSON Schema)
	err := v.Validate(tool, map[string]any{"message": "hi", "extra": "ignored"})
	if err != nil {
		t.Fatalf("Validate: %v (extra fields should be allowed)", err)
	}
}

func TestValidator_ValidateRaw(t *testing.T) {
	v := engine.NewValidator()
	tool := echoTool().Definition()

	raw, _ := json.Marshal(protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hello"},
	})

	args, err := v.ValidateRaw(tool, raw)
	if err != nil {
		t.Fatalf("ValidateRaw: %v", err)
	}
	if args["message"] != "hello" {
		t.Errorf("args[message] = %v", args["message"])
	}
}

func TestValidator_ValidateRaw_NameMismatch(t *testing.T) {
	v := engine.NewValidator()
	tool := echoTool().Definition()

	raw, _ := json.Marshal(protocol.CallToolParams{
		Name:      "wrong-tool",
		Arguments: map[string]any{"message": "hello"},
	})

	_, err := v.ValidateRaw(tool, raw)
	if err == nil {
		t.Fatal("expected error for name mismatch")
	}
}

// --- Executor Tests ---

func TestExecutor_Execute_Success(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	exec := engine.NewExecutor(r)

	result, err := exec.Execute(context.Background(), "echo", map[string]any{"message": "hello"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(result.Content) != 1 || result.Content[0].Text != "echo: hello" {
		t.Errorf("result = %+v", result)
	}
}

func TestExecutor_Execute_ToolNotFound(t *testing.T) {
	r := engine.NewRegistry()
	exec := engine.NewExecutor(r)

	_, err := exec.Execute(context.Background(), "nonexistent", nil)
	if err == nil {
		t.Fatal("expected error for nonexistent tool")
	}
	te := engine.AsToolError(err)
	if te == nil || te.Code != engine.ErrToolNotFound {
		t.Errorf("error = %v, want ToolError with code %q", err, engine.ErrToolNotFound)
	}
}

func TestExecutor_Execute_ValidationFailure(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	exec := engine.NewExecutor(r)

	_, err := exec.Execute(context.Background(), "echo", map[string]any{})
	if err == nil {
		t.Fatal("expected error for missing required param")
	}
	te := engine.AsToolError(err)
	if te == nil || te.Code != engine.ErrInvalidParams {
		t.Errorf("error = %v, want ToolError with code %q", err, engine.ErrInvalidParams)
	}
}

func TestExecutor_Execute_Timeout(t *testing.T) {
	slowTool := &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "slow",
			InputSchema: protocol.ToolInputSchema{Type: "object"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(5 * time.Second):
				return engine.TextResult("done"), nil
			}
		},
	}

	r := engine.NewRegistry()
	r.MustRegister(slowTool)
	exec := engine.NewExecutor(r, engine.WithToolTimeout("slow", 50*time.Millisecond))

	_, err := exec.Execute(context.Background(), "slow", map[string]any{})
	if err == nil {
		t.Fatal("expected timeout error")
	}
	te := engine.AsToolError(err)
	if te == nil || te.Code != engine.ErrTimeout {
		t.Errorf("error = %v, want ToolError with code %q", err, engine.ErrTimeout)
	}
}

func TestExecutor_Execute_Cancellation(t *testing.T) {
	blockingTool := &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "blocking",
			InputSchema: protocol.ToolInputSchema{Type: "object"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}

	r := engine.NewRegistry()
	r.MustRegister(blockingTool)
	exec := engine.NewExecutor(r, engine.WithDefaultTimeout(5*time.Second))

	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() {
		_, err := exec.Execute(ctx, "blocking", map[string]any{})
		done <- err
	}()

	// Cancel after a short delay
	time.Sleep(50 * time.Millisecond)
	cancel()

	err := <-done
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	te := engine.AsToolError(err)
	if te == nil || te.Code != engine.ErrCancelled {
		t.Errorf("error = %v, want ToolError with code %q", err, engine.ErrCancelled)
	}
}

func TestExecutor_Execute_PanicRecovery(t *testing.T) {
	panicTool := &engine.ToolFunc{
		Def: protocol.Tool{
			Name:        "panicker",
			InputSchema: protocol.ToolInputSchema{Type: "object"},
		},
		Handler: func(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
			panic("oops")
		},
	}

	r := engine.NewRegistry()
	r.MustRegister(panicTool)
	exec := engine.NewExecutor(r)

	_, err := exec.Execute(context.Background(), "panicker", map[string]any{})
	if err == nil {
		t.Fatal("expected error from panic")
	}
	te := engine.AsToolError(err)
	if te == nil || te.Code != engine.ErrExecutionFailed {
		t.Errorf("error = %v, want ToolError with code %q", err, engine.ErrExecutionFailed)
	}
}

func TestExecutor_Execute_Calculator(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(calculatorTool())
	exec := engine.NewExecutor(r)

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"add", map[string]any{"a": 3.0, "b": 2.0, "op": "+"}, "5"},
		{"sub", map[string]any{"a": 10.0, "b": 4.0, "op": "-"}, "6"},
		{"mul", map[string]any{"a": 3.0, "b": 7.0, "op": "*"}, "21"},
		{"div", map[string]any{"a": 15.0, "b": 3.0, "op": "/"}, "5"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := exec.Execute(context.Background(), "calculator", tt.args)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if len(result.Content) != 1 || result.Content[0].Text != tt.want {
				t.Errorf("result = %q, want %q", result.Content[0].Text, tt.want)
			}
		})
	}
}

func TestExecutor_Execute_DivByZero(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(calculatorTool())
	exec := engine.NewExecutor(r)

	result, err := exec.Execute(context.Background(), "calculator",
		map[string]any{"a": 1.0, "b": 0.0, "op": "/"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !result.IsError {
		t.Error("expected IsError=true for division by zero")
	}
	if result.Content[0].Text != "division by zero" {
		t.Errorf("text = %q", result.Content[0].Text)
	}
}

// --- Error Tests ---

func TestToolError_ToProtocolError(t *testing.T) {
	te := &engine.ToolError{Code: engine.ErrToolNotFound, Message: "tool not found"}
	pe := te.ToProtocolError()
	if pe.Code != protocol.CodeMethodNotFound {
		t.Errorf("Code = %d, want %d", pe.Code, protocol.CodeMethodNotFound)
	}
}

func TestToolError_String(t *testing.T) {
	te := &engine.ToolError{Code: engine.ErrTimeout, Message: "timed out"}
	want := "timeout: timed out"
	if te.Error() != want {
		t.Errorf("Error() = %q, want %q", te.Error(), want)
	}
}

func TestIsToolError(t *testing.T) {
	if !engine.IsToolError(&engine.ToolError{Code: "x", Message: "y"}) {
		t.Error("expected true")
	}
	if engine.IsToolError(fmt.Errorf("not a tool error")) {
		t.Error("expected false")
	}
}

// --- Result Helpers ---

func TestTextResult(t *testing.T) {
	r := engine.TextResult("hello")
	if len(r.Content) != 1 || r.Content[0].Type != "text" || r.Content[0].Text != "hello" {
		t.Errorf("TextResult = %+v", r)
	}
	if r.IsError {
		t.Error("TextResult should not be error")
	}
}

func TestErrorResult(t *testing.T) {
	r := engine.ErrorResult("bad stuff")
	if !r.IsError {
		t.Error("ErrorResult should have IsError=true")
	}
	if r.Content[0].Text != "bad stuff" {
		t.Errorf("text = %q", r.Content[0].Text)
	}
}

func TestImageResult(t *testing.T) {
	r := engine.ImageResult("base64data", "image/png")
	if len(r.Content) != 1 || r.Content[0].Type != "image" {
		t.Errorf("ImageResult = %+v", r)
	}
	if r.Content[0].Data != "base64data" || r.Content[0].MIMEType != "image/png" {
		t.Errorf("ImageResult data/mime mismatch")
	}
}

func TestMultiContentResult(t *testing.T) {
	r := engine.MultiContentResult(
		protocol.Content{Type: "text", Text: "line 1"},
		protocol.Content{Type: "text", Text: "line 2"},
	)
	if len(r.Content) != 2 {
		t.Errorf("len = %d, want 2", len(r.Content))
	}
}

// --- Handlers Tests ---

func TestHandlers_ToolsList(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	r.MustRegister(calculatorTool())
	exec := engine.NewExecutor(r)
	h := engine.NewHandlers(exec)

	result, err := h.HandleToolsList(context.Background(), nil)
	if err != nil {
		t.Fatalf("HandleToolsList: %v", err)
	}
	listResult, ok := result.(protocol.ListToolsResult)
	if !ok {
		t.Fatalf("result type = %T, want ListToolsResult", result)
	}
	if len(listResult.Tools) != 2 {
		t.Errorf("tools count = %d, want 2", len(listResult.Tools))
	}
}

func TestHandlers_ToolsCall_Success(t *testing.T) {
	r := engine.NewRegistry()
	r.MustRegister(echoTool())
	exec := engine.NewExecutor(r)
	h := engine.NewHandlers(exec)

	raw, _ := json.Marshal(protocol.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hello"},
	})

	result, err := h.HandleToolsCall(context.Background(), raw)
	if err != nil {
		t.Fatalf("HandleToolsCall: %v", err)
	}
	callResult, ok := result.(*protocol.CallToolResult)
	if !ok {
		t.Fatalf("result type = %T, want *CallToolResult", result)
	}
	if callResult.Content[0].Text != "echo: hello" {
		t.Errorf("text = %q", callResult.Content[0].Text)
	}
}

func TestHandlers_ToolsCall_NotFound(t *testing.T) {
	r := engine.NewRegistry()
	exec := engine.NewExecutor(r)
	h := engine.NewHandlers(exec)

	raw, _ := json.Marshal(protocol.CallToolParams{Name: "missing"})
	result, err := h.HandleToolsCall(context.Background(), raw)
	if err != nil {
		t.Fatalf("expected tool error result, not protocol error: %v", err)
	}
	callResult, ok := result.(*protocol.CallToolResult)
	if !ok {
		t.Fatalf("result type = %T, want *CallToolResult", result)
	}
	if !callResult.IsError {
		t.Error("expected IsError=true for not-found tool")
	}
}

func TestHandlers_ToolsCall_EmptyName(t *testing.T) {
	r := engine.NewRegistry()
	exec := engine.NewExecutor(r)
	h := engine.NewHandlers(exec)

	raw, _ := json.Marshal(protocol.CallToolParams{Name: ""})
	_, err := h.HandleToolsCall(context.Background(), raw)
	if err == nil {
		t.Fatal("expected error for empty tool name")
	}
}

func TestHandlers_ToolsCall_InvalidJSON(t *testing.T) {
	r := engine.NewRegistry()
	exec := engine.NewExecutor(r)
	h := engine.NewHandlers(exec)

	_, err := h.HandleToolsCall(context.Background(), json.RawMessage(`{invalid}`))
	if err == nil {
		t.Fatal("expected error for invalid JSON")
	}
}
