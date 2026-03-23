package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mcp-framework/mcpd/pkg/protocol"
)

// ═══════════════════════════════════════════════════════════════════════════════
// Resource interface & helpers
// ═══════════════════════════════════════════════════════════════════════════════

func TestResourceFunc(t *testing.T) {
	r := &ResourceFunc{
		Def: protocol.Resource{
			URI:         "file:///test.txt",
			Name:        "Test File",
			Description: "A test file",
			MIMEType:    "text/plain",
		},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			return TextResource("file:///test.txt", "text/plain", "hello world"), nil
		},
	}

	def := r.Definition()
	if def.URI != "file:///test.txt" {
		t.Errorf("URI = %q, want file:///test.txt", def.URI)
	}

	result, err := r.Read(context.Background())
	if err != nil {
		t.Fatalf("Read error: %v", err)
	}
	if len(result.Contents) != 1 || result.Contents[0].Text != "hello world" {
		t.Errorf("unexpected content: %+v", result.Contents)
	}
}

func TestTextResource(t *testing.T) {
	r := TextResource("file:///test.txt", "text/plain", "content")
	if len(r.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(r.Contents))
	}
	c := r.Contents[0]
	if c.URI != "file:///test.txt" || c.MIMEType != "text/plain" || c.Text != "content" {
		t.Errorf("unexpected content: %+v", c)
	}
}

func TestBlobResource(t *testing.T) {
	r := BlobResource("file:///img.png", "image/png", "aGVsbG8=")
	if len(r.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(r.Contents))
	}
	c := r.Contents[0]
	if c.URI != "file:///img.png" || c.Blob != "aGVsbG8=" {
		t.Errorf("unexpected content: %+v", c)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// ResourceRegistry
// ═══════════════════════════════════════════════════════════════════════════════

func TestResourceRegistry_Register(t *testing.T) {
	reg := NewResourceRegistry()
	r := &ResourceFunc{
		Def: protocol.Resource{URI: "file:///a.txt", Name: "A"},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			return TextResource("file:///a.txt", "text/plain", "a"), nil
		},
	}

	if err := reg.Register(r); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if reg.Count() != 1 {
		t.Errorf("Count = %d, want 1", reg.Count())
	}

	// Duplicate
	err := reg.Register(r)
	if err == nil {
		t.Errorf("expected error on duplicate register")
	}

	// Empty URI
	err = reg.Register(&ResourceFunc{Def: protocol.Resource{}, Handler: nil})
	if err == nil {
		t.Errorf("expected error on empty URI")
	}
}

func TestResourceRegistry_Get(t *testing.T) {
	reg := NewResourceRegistry()
	r := &ResourceFunc{
		Def: protocol.Resource{URI: "file:///a.txt", Name: "A"},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			return TextResource("file:///a.txt", "text/plain", "a"), nil
		},
	}
	reg.MustRegister(r)

	got := reg.Get("file:///a.txt")
	if got == nil {
		t.Fatal("Get returned nil")
	}
	if got.Definition().URI != "file:///a.txt" {
		t.Errorf("URI = %q", got.Definition().URI)
	}

	if reg.Get("nonexistent") != nil {
		t.Errorf("expected nil for nonexistent resource")
	}
}

func TestResourceRegistry_Unregister(t *testing.T) {
	reg := NewResourceRegistry()
	reg.MustRegister(&ResourceFunc{
		Def: protocol.Resource{URI: "file:///a.txt", Name: "A"},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			return nil, nil
		},
	})

	if !reg.Unregister("file:///a.txt") {
		t.Errorf("Unregister should return true")
	}
	if reg.Unregister("file:///a.txt") {
		t.Errorf("second Unregister should return false")
	}
	if reg.Count() != 0 {
		t.Errorf("Count = %d, want 0", reg.Count())
	}
}

func TestResourceRegistry_List(t *testing.T) {
	reg := NewResourceRegistry()
	for _, uri := range []string{"file:///c.txt", "file:///a.txt", "file:///b.txt"} {
		u := uri
		reg.MustRegister(&ResourceFunc{
			Def: protocol.Resource{URI: u, Name: u},
			Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
				return nil, nil
			},
		})
	}

	resources, nextCursor := reg.List("", 0)
	if len(resources) != 3 {
		t.Fatalf("List returned %d, want 3", len(resources))
	}
	// Should be sorted by URI
	if resources[0].URI != "file:///a.txt" || resources[1].URI != "file:///b.txt" || resources[2].URI != "file:///c.txt" {
		t.Errorf("not sorted: %v", resources)
	}
	if nextCursor != "" {
		t.Errorf("nextCursor should be empty for all-at-once, got %q", nextCursor)
	}
}

func TestResourceRegistry_List_Pagination(t *testing.T) {
	reg := NewResourceRegistry()
	for i := 0; i < 5; i++ {
		uri := fmt.Sprintf("file:///%d.txt", i)
		reg.MustRegister(&ResourceFunc{
			Def: protocol.Resource{URI: uri, Name: uri},
			Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
				return nil, nil
			},
		})
	}

	// Page 1
	page1, cursor1 := reg.List("", 2)
	if len(page1) != 2 {
		t.Fatalf("page1 len = %d, want 2", len(page1))
	}
	if cursor1 == "" {
		t.Fatal("expected non-empty cursor")
	}

	// Page 2
	page2, cursor2 := reg.List(cursor1, 2)
	if len(page2) != 2 {
		t.Fatalf("page2 len = %d, want 2", len(page2))
	}

	// Page 3
	page3, cursor3 := reg.List(cursor2, 2)
	if len(page3) != 1 {
		t.Fatalf("page3 len = %d, want 1", len(page3))
	}
	if cursor3 != "" {
		t.Errorf("expected empty cursor on last page, got %q", cursor3)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Resource Template matching
// ═══════════════════════════════════════════════════════════════════════════════

func TestResourceTemplate_Match(t *testing.T) {
	tests := []struct {
		name     string
		template string
		uri      string
		wantOk   bool
		wantVars map[string]string
	}{
		{"simple variable", "file:///{path}", "file:///README.md", true, map[string]string{"path": "README.md"}},
		{"two variables", "db://users/{id}/posts/{postId}", "db://users/42/posts/100", true, map[string]string{"id": "42", "postId": "100"}},
		{"no match prefix", "file:///{path}", "http:///README.md", false, nil},
		{"no match extra", "file:///{path}/end", "file:///foo", false, nil},
		{"empty variable", "file:///{path}", "file:///", true, map[string]string{"path": ""}},
		{"literal only", "file:///README.md", "file:///README.md", true, map[string]string{}},
		{"literal mismatch", "file:///README.md", "file:///other.md", false, nil},
		{"scheme variable", "greeting://{name}", "greeting://Alice", true, map[string]string{"name": "Alice"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpl := &ResourceTemplate{
				Template: protocol.ResourceTemplate{URITemplate: tt.template},
			}
			vars, ok := tmpl.Match(tt.uri)
			if ok != tt.wantOk {
				t.Errorf("Match() ok = %v, want %v", ok, tt.wantOk)
				return
			}
			if !tt.wantOk {
				return
			}
			for k, v := range tt.wantVars {
				if vars[k] != v {
					t.Errorf("vars[%q] = %q, want %q", k, vars[k], v)
				}
			}
		})
	}
}

func TestResourceTemplate_Variables(t *testing.T) {
	tmpl := &ResourceTemplate{
		Template: protocol.ResourceTemplate{URITemplate: "db://users/{id}/posts/{postId}"},
	}
	vars := tmpl.Variables()
	if len(vars) != 2 {
		t.Fatalf("Variables() len = %d, want 2", len(vars))
	}
	if vars[0] != "id" || vars[1] != "postId" {
		t.Errorf("Variables() = %v", vars)
	}
}

func TestResourceRegistry_Templates(t *testing.T) {
	reg := NewResourceRegistry()
	tmpl := &ResourceTemplate{
		Template: protocol.ResourceTemplate{
			URITemplate: "file:///{path}",
			Name:        "Files",
			Description: "Read files by path",
			MIMEType:    "text/plain",
		},
		Handler: func(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			return TextResource(uri, "text/plain", "content of "+vars["path"]), nil
		},
	}

	if err := reg.RegisterTemplate(tmpl); err != nil {
		t.Fatalf("RegisterTemplate failed: %v", err)
	}
	if reg.TemplateCount() != 1 {
		t.Errorf("TemplateCount = %d, want 1", reg.TemplateCount())
	}

	// List templates
	templates, _ := reg.ListTemplates("", 0)
	if len(templates) != 1 || templates[0].URITemplate != "file:///{path}" {
		t.Errorf("ListTemplates = %v", templates)
	}

	// Resolve
	matched, vars := reg.Resolve("file:///README.md")
	if matched == nil {
		t.Fatal("Resolve returned nil")
	}
	if vars["path"] != "README.md" {
		t.Errorf("vars[path] = %q", vars["path"])
	}

	// Read through template
	result, err := matched.Read(context.Background(), "file:///README.md", vars)
	if err != nil {
		t.Fatalf("Read error: %v", err)
	}
	if result.Contents[0].Text != "content of README.md" {
		t.Errorf("unexpected text: %q", result.Contents[0].Text)
	}

	// No match
	m, _ := reg.Resolve("http:///other")
	if m != nil {
		t.Errorf("expected no match for unrelated URI")
	}
}

func TestResourceRegistry_Template_Duplicate(t *testing.T) {
	reg := NewResourceRegistry()
	tmpl := &ResourceTemplate{
		Template: protocol.ResourceTemplate{URITemplate: "file:///{path}"},
		Handler: func(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			return nil, nil
		},
	}
	reg.MustRegisterTemplate(tmpl)

	err := reg.RegisterTemplate(tmpl)
	if err == nil {
		t.Errorf("expected error on duplicate template")
	}
}

func TestResourceRegistry_Template_Unregister(t *testing.T) {
	reg := NewResourceRegistry()
	tmpl := &ResourceTemplate{
		Template: protocol.ResourceTemplate{URITemplate: "file:///{path}"},
		Handler: func(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			return nil, nil
		},
	}
	reg.MustRegisterTemplate(tmpl)

	if !reg.UnregisterTemplate("file:///{path}") {
		t.Errorf("UnregisterTemplate should return true")
	}
	if reg.UnregisterTemplate("file:///{path}") {
		t.Errorf("second UnregisterTemplate should return false")
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Prompt interface & helpers
// ═══════════════════════════════════════════════════════════════════════════════

func TestPromptFunc(t *testing.T) {
	p := &PromptFunc{
		Def: protocol.Prompt{
			Name:        "test",
			Description: "Test prompt",
			Arguments: []protocol.PromptArgument{
				{Name: "name", Required: true},
			},
		},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			return PromptResult("greeting", "Hello, "+args["name"]+"!"), nil
		},
	}

	def := p.Definition()
	if def.Name != "test" {
		t.Errorf("Name = %q", def.Name)
	}

	result, err := p.Get(context.Background(), map[string]string{"name": "Alice"})
	if err != nil {
		t.Fatalf("Get error: %v", err)
	}
	if len(result.Messages) != 1 || result.Messages[0].Content.Text != "Hello, Alice!" {
		t.Errorf("unexpected messages: %+v", result.Messages)
	}
}

func TestPromptResult(t *testing.T) {
	r := PromptResult("desc", "hello")
	if r.Description != "desc" {
		t.Errorf("Description = %q", r.Description)
	}
	if len(r.Messages) != 1 || r.Messages[0].Role != protocol.RoleUser {
		t.Errorf("unexpected: %+v", r.Messages)
	}
}

func TestAssistantPromptResult(t *testing.T) {
	r := AssistantPromptResult("desc", "response")
	if len(r.Messages) != 1 || r.Messages[0].Role != protocol.RoleAssistant {
		t.Errorf("unexpected: %+v", r.Messages)
	}
}

func TestMultiMessagePromptResult(t *testing.T) {
	r := MultiMessagePromptResult("desc",
		protocol.PromptMessage{Role: protocol.RoleUser, Content: protocol.Content{Type: "text", Text: "q"}},
		protocol.PromptMessage{Role: protocol.RoleAssistant, Content: protocol.Content{Type: "text", Text: "a"}},
	)
	if len(r.Messages) != 2 {
		t.Errorf("Messages len = %d, want 2", len(r.Messages))
	}
}

func TestTemplatePrompt(t *testing.T) {
	p := TemplatePrompt(protocol.Prompt{
		Name:        "greet",
		Description: "Greet someone",
		Arguments: []protocol.PromptArgument{
			{Name: "name", Required: true},
			{Name: "style", Required: false},
		},
	}, "Hello, {{name}}! Style: {{style}}")

	// With all args
	result, err := p.Get(context.Background(), map[string]string{"name": "Bob", "style": "formal"})
	if err != nil {
		t.Fatalf("Get error: %v", err)
	}
	if result.Messages[0].Content.Text != "Hello, Bob! Style: formal" {
		t.Errorf("text = %q", result.Messages[0].Content.Text)
	}

	// Missing required arg
	_, err = p.Get(context.Background(), map[string]string{})
	if err == nil {
		t.Errorf("expected error for missing required arg")
	}

	// Optional arg missing — placeholder stays
	result, err = p.Get(context.Background(), map[string]string{"name": "Bob"})
	if err != nil {
		t.Fatalf("Get error: %v", err)
	}
	if result.Messages[0].Content.Text != "Hello, Bob! Style: {{style}}" {
		t.Errorf("text = %q", result.Messages[0].Content.Text)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// PromptRegistry
// ═══════════════════════════════════════════════════════════════════════════════

func TestPromptRegistry_Register(t *testing.T) {
	reg := NewPromptRegistry()
	p := &PromptFunc{
		Def: protocol.Prompt{Name: "test"},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			return PromptResult("", "ok"), nil
		},
	}

	if err := reg.Register(p); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if reg.Count() != 1 {
		t.Errorf("Count = %d, want 1", reg.Count())
	}

	// Duplicate
	if err := reg.Register(p); err == nil {
		t.Errorf("expected error on duplicate")
	}

	// Empty name
	if err := reg.Register(&PromptFunc{Def: protocol.Prompt{}}); err == nil {
		t.Errorf("expected error on empty name")
	}
}

func TestPromptRegistry_Get(t *testing.T) {
	reg := NewPromptRegistry()
	p := &PromptFunc{
		Def: protocol.Prompt{Name: "test"},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			return PromptResult("", "ok"), nil
		},
	}
	reg.MustRegister(p)

	got := reg.Get("test")
	if got == nil || got.Definition().Name != "test" {
		t.Errorf("Get returned wrong prompt")
	}

	if reg.Get("nonexistent") != nil {
		t.Errorf("expected nil for nonexistent")
	}
}

func TestPromptRegistry_Unregister(t *testing.T) {
	reg := NewPromptRegistry()
	reg.MustRegister(&PromptFunc{
		Def: protocol.Prompt{Name: "test"},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			return nil, nil
		},
	})

	if !reg.Unregister("test") {
		t.Errorf("Unregister should return true")
	}
	if reg.Unregister("test") {
		t.Errorf("second Unregister should return false")
	}
}

func TestPromptRegistry_List(t *testing.T) {
	reg := NewPromptRegistry()
	for _, name := range []string{"gamma", "alpha", "beta"} {
		n := name
		reg.MustRegister(&PromptFunc{
			Def: protocol.Prompt{Name: n},
			Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
				return nil, nil
			},
		})
	}

	prompts, cursor := reg.List("", 0)
	if len(prompts) != 3 {
		t.Fatalf("List len = %d, want 3", len(prompts))
	}
	if prompts[0].Name != "alpha" || prompts[1].Name != "beta" || prompts[2].Name != "gamma" {
		t.Errorf("not sorted: %v", prompts)
	}
	if cursor != "" {
		t.Errorf("expected empty cursor")
	}
}

func TestPromptRegistry_Names(t *testing.T) {
	reg := NewPromptRegistry()
	reg.MustRegister(&PromptFunc{
		Def: protocol.Prompt{Name: "beta"},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			return nil, nil
		},
	})
	reg.MustRegister(&PromptFunc{
		Def: protocol.Prompt{Name: "alpha"},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			return nil, nil
		},
	})

	names := reg.Names()
	if len(names) != 2 || names[0] != "alpha" || names[1] != "beta" {
		t.Errorf("Names = %v", names)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// Handlers: resources/list, resources/read, prompts/list, prompts/get
// ═══════════════════════════════════════════════════════════════════════════════

func TestHandleResourcesList(t *testing.T) {
	reg := NewResourceRegistry()
	reg.MustRegister(&ResourceFunc{
		Def: protocol.Resource{URI: "file:///a.txt", Name: "A"},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			return TextResource("file:///a.txt", "text/plain", "a"), nil
		},
	})

	h := NewHandlers(NewExecutor(NewRegistry()), WithResourceRegistry(reg))

	result, err := h.HandleResourcesList(context.Background(), nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	lr := result.(protocol.ListResourcesResult)
	if len(lr.Resources) != 1 || lr.Resources[0].URI != "file:///a.txt" {
		t.Errorf("unexpected: %+v", lr)
	}
}

func TestHandleResourcesList_Empty(t *testing.T) {
	h := NewHandlers(NewExecutor(NewRegistry()), WithResourceRegistry(NewResourceRegistry()))

	result, err := h.HandleResourcesList(context.Background(), nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	lr := result.(protocol.ListResourcesResult)
	if len(lr.Resources) != 0 {
		t.Errorf("expected empty list, got %d", len(lr.Resources))
	}
}

func TestHandleResourcesRead(t *testing.T) {
	reg := NewResourceRegistry()
	reg.MustRegister(&ResourceFunc{
		Def: protocol.Resource{URI: "file:///test.txt", Name: "Test"},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			return TextResource("file:///test.txt", "text/plain", "content"), nil
		},
	})

	h := NewHandlers(NewExecutor(NewRegistry()), WithResourceRegistry(reg))

	params, _ := json.Marshal(protocol.ReadResourceParams{URI: "file:///test.txt"})
	result, err := h.HandleResourcesRead(context.Background(), params)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	rr := result.(*protocol.ReadResourceResult)
	if rr.Contents[0].Text != "content" {
		t.Errorf("text = %q", rr.Contents[0].Text)
	}
}

func TestHandleResourcesRead_NotFound(t *testing.T) {
	h := NewHandlers(NewExecutor(NewRegistry()), WithResourceRegistry(NewResourceRegistry()))

	params, _ := json.Marshal(protocol.ReadResourceParams{URI: "file:///nonexistent"})
	_, err := h.HandleResourcesRead(context.Background(), params)
	if err == nil {
		t.Fatal("expected error for nonexistent resource")
	}
	pe, ok := err.(*protocol.Error)
	if !ok || pe.Code != protocol.CodeInvalidParams {
		t.Errorf("expected CodeInvalidParams, got %+v", err)
	}
}

func TestHandleResourcesRead_Template(t *testing.T) {
	reg := NewResourceRegistry()
	reg.MustRegisterTemplate(&ResourceTemplate{
		Template: protocol.ResourceTemplate{URITemplate: "greeting://{name}"},
		Handler: func(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			return TextResource(uri, "text/plain", "Hello, "+vars["name"]+"!"), nil
		},
	})

	h := NewHandlers(NewExecutor(NewRegistry()), WithResourceRegistry(reg))

	params, _ := json.Marshal(protocol.ReadResourceParams{URI: "greeting://Alice"})
	result, err := h.HandleResourcesRead(context.Background(), params)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	rr := result.(*protocol.ReadResourceResult)
	if rr.Contents[0].Text != "Hello, Alice!" {
		t.Errorf("text = %q", rr.Contents[0].Text)
	}
}

func TestHandleResourcesRead_EmptyURI(t *testing.T) {
	h := NewHandlers(NewExecutor(NewRegistry()), WithResourceRegistry(NewResourceRegistry()))

	params, _ := json.Marshal(protocol.ReadResourceParams{URI: ""})
	_, err := h.HandleResourcesRead(context.Background(), params)
	if err == nil {
		t.Fatal("expected error for empty URI")
	}
}

func TestHandleResourcesTemplatesList(t *testing.T) {
	reg := NewResourceRegistry()
	reg.MustRegisterTemplate(&ResourceTemplate{
		Template: protocol.ResourceTemplate{URITemplate: "file:///{path}", Name: "Files"},
		Handler: func(ctx context.Context, uri string, vars map[string]string) (*protocol.ReadResourceResult, error) {
			return nil, nil
		},
	})

	h := NewHandlers(NewExecutor(NewRegistry()), WithResourceRegistry(reg))

	result, err := h.HandleResourcesTemplatesList(context.Background(), nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	lr := result.(protocol.ListResourceTemplatesResult)
	if len(lr.ResourceTemplates) != 1 || lr.ResourceTemplates[0].URITemplate != "file:///{path}" {
		t.Errorf("unexpected: %+v", lr)
	}
}

func TestHandlePromptsList(t *testing.T) {
	reg := NewPromptRegistry()
	reg.MustRegister(&PromptFunc{
		Def: protocol.Prompt{Name: "test", Description: "Test prompt"},
		Handler: func(_ context.Context, args map[string]string) (*protocol.GetPromptResult, error) {
			return PromptResult("", "ok"), nil
		},
	})

	h := NewHandlers(NewExecutor(NewRegistry()), WithPromptRegistry(reg))

	result, err := h.HandlePromptsList(context.Background(), nil)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	lr := result.(protocol.ListPromptsResult)
	if len(lr.Prompts) != 1 || lr.Prompts[0].Name != "test" {
		t.Errorf("unexpected: %+v", lr)
	}
}

func TestHandlePromptsGet(t *testing.T) {
	reg := NewPromptRegistry()
	reg.MustRegister(TemplatePrompt(
		protocol.Prompt{
			Name: "greet",
			Arguments: []protocol.PromptArgument{
				{Name: "name", Required: true},
			},
		},
		"Hello, {{name}}!",
	))

	h := NewHandlers(NewExecutor(NewRegistry()), WithPromptRegistry(reg))

	params, _ := json.Marshal(protocol.GetPromptParams{Name: "greet", Arguments: map[string]string{"name": "Bob"}})
	result, err := h.HandlePromptsGet(context.Background(), params)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	gr := result.(*protocol.GetPromptResult)
	if gr.Messages[0].Content.Text != "Hello, Bob!" {
		t.Errorf("text = %q", gr.Messages[0].Content.Text)
	}
}

func TestHandlePromptsGet_NotFound(t *testing.T) {
	h := NewHandlers(NewExecutor(NewRegistry()), WithPromptRegistry(NewPromptRegistry()))

	params, _ := json.Marshal(protocol.GetPromptParams{Name: "nonexistent"})
	_, err := h.HandlePromptsGet(context.Background(), params)
	if err == nil {
		t.Fatal("expected error for nonexistent prompt")
	}
}

func TestHandlePromptsGet_EmptyName(t *testing.T) {
	h := NewHandlers(NewExecutor(NewRegistry()), WithPromptRegistry(NewPromptRegistry()))

	params, _ := json.Marshal(protocol.GetPromptParams{Name: ""})
	_, err := h.HandlePromptsGet(context.Background(), params)
	if err == nil {
		t.Fatal("expected error for empty name")
	}
}

func TestHandlePromptsGet_MissingRequiredArg(t *testing.T) {
	reg := NewPromptRegistry()
	reg.MustRegister(TemplatePrompt(
		protocol.Prompt{
			Name: "greet",
			Arguments: []protocol.PromptArgument{
				{Name: "name", Required: true},
			},
		},
		"Hello, {{name}}!",
	))

	h := NewHandlers(NewExecutor(NewRegistry()), WithPromptRegistry(reg))

	params, _ := json.Marshal(protocol.GetPromptParams{Name: "greet", Arguments: map[string]string{}})
	_, err := h.HandlePromptsGet(context.Background(), params)
	if err == nil {
		t.Fatal("expected error for missing required arg")
	}
}

func TestHandleResourcesRead_WithAuthorizer(t *testing.T) {
	reg := NewResourceRegistry()
	reg.MustRegister(&ResourceFunc{
		Def: protocol.Resource{URI: "file:///secret.txt", Name: "Secret"},
		Handler: func(ctx context.Context) (*protocol.ReadResourceResult, error) {
			return TextResource("file:///secret.txt", "text/plain", "secret"), nil
		},
	})

	h := NewHandlers(NewExecutor(NewRegistry()),
		WithResourceRegistry(reg),
		WithAuthorizer(func(ctx context.Context, action, resource string) error {
			return fmt.Errorf("access denied")
		}),
	)

	params, _ := json.Marshal(protocol.ReadResourceParams{URI: "file:///secret.txt"})
	_, err := h.HandleResourcesRead(context.Background(), params)
	if err == nil {
		t.Fatal("expected authorization error")
	}
}
