package connector

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mcp-framework/mcpd/pkg/engine"
	"github.com/mcp-framework/mcpd/pkg/protocol"
	"github.com/mcp-framework/mcpd/pkg/resilience"
)

// FileSystemConnectorConfig configures a filesystem connector.
type FileSystemConnectorConfig struct {
	// Name is the unique connector identifier. Default: "filesystem".
	Name string

	// RootDir is the base directory. All paths are resolved relative to it.
	// The connector refuses to escape this directory.
	RootDir string

	// ReadOnly prevents write operations. Default: false.
	ReadOnly bool

	// MaxFileSize is the maximum file size that can be read (bytes). Default: 10MB.
	MaxFileSize int64

	// AllowedExtensions limits which file extensions can be accessed.
	// Empty means all extensions are allowed. Example: [".txt", ".json", ".md"]
	AllowedExtensions []string

	// Resilience policy for operations. Optional (filesystem is local, usually not needed).
	Resilience *resilience.Policy
}

// FileSystemConnector exposes local file system operations as MCP tools.
type FileSystemConnector struct {
	cfg         FileSystemConnectorConfig
	allowedExts map[string]bool
	absRoot     string
}

// NewFileSystemConnector creates a new filesystem connector.
func NewFileSystemConnector(cfg FileSystemConnectorConfig) *FileSystemConnector {
	if cfg.Name == "" {
		cfg.Name = "filesystem"
	}
	if cfg.MaxFileSize <= 0 {
		cfg.MaxFileSize = 10 << 20 // 10MB
	}

	exts := make(map[string]bool, len(cfg.AllowedExtensions))
	for _, ext := range cfg.AllowedExtensions {
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		exts[strings.ToLower(ext)] = true
	}

	return &FileSystemConnector{
		cfg:         cfg,
		allowedExts: exts,
	}
}

func (c *FileSystemConnector) Name() string { return c.cfg.Name }

func (c *FileSystemConnector) Init(_ context.Context) error {
	if c.cfg.RootDir == "" {
		return fmt.Errorf("filesystem connector %q: root_dir is required", c.cfg.Name)
	}

	abs, err := filepath.Abs(c.cfg.RootDir)
	if err != nil {
		return fmt.Errorf("filesystem connector %q: resolve root: %w", c.cfg.Name, err)
	}
	c.absRoot = abs

	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("filesystem connector %q: stat root: %w", c.cfg.Name, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("filesystem connector %q: root is not a directory: %s", c.cfg.Name, abs)
	}

	slog.Info("filesystem connector initialized",
		"name", c.cfg.Name,
		"root", abs,
		"read_only", c.cfg.ReadOnly,
	)
	return nil
}

func (c *FileSystemConnector) Health(_ context.Context) error {
	_, err := os.Stat(c.absRoot)
	return err
}

func (c *FileSystemConnector) Close() error { return nil }

// Tools returns the tools exposed by this connector.
func (c *FileSystemConnector) Tools() []engine.Tool {
	prefix := c.cfg.Name + "_"
	tools := []engine.Tool{
		&fsReadTool{connector: c, name: prefix + "read"},
		&fsListTool{connector: c, name: prefix + "list"},
	}
	if !c.cfg.ReadOnly {
		tools = append(tools, &fsWriteTool{connector: c, name: prefix + "write"})
	}
	return tools
}

// resolvePath resolves a relative path within the root and validates it.
func (c *FileSystemConnector) resolvePath(path string) (string, error) {
	// Clean and join
	cleaned := filepath.Clean(path)
	full := filepath.Join(c.absRoot, cleaned)
	abs, err := filepath.Abs(full)
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}

	// Ensure we haven't escaped the root.
	if !strings.HasPrefix(abs, c.absRoot) {
		return "", fmt.Errorf("path escapes root directory: %s", path)
	}

	// Check extension restriction.
	if len(c.allowedExts) > 0 {
		ext := strings.ToLower(filepath.Ext(abs))
		if ext != "" && !c.allowedExts[ext] {
			return "", fmt.Errorf("extension %q not allowed", ext)
		}
	}

	return abs, nil
}

// ──────────────────────────────────────────
// Tool: <name>_read
// ──────────────────────────────────────────

type fsReadTool struct {
	connector *FileSystemConnector
	name      string
}

func (t *fsReadTool) Definition() protocol.Tool {
	return protocol.Tool{
		Name:        t.name,
		Description: fmt.Sprintf("Read a file from the %s connector's root directory", t.connector.cfg.Name),
		InputSchema: protocol.ToolInputSchema{
			Type: "object",
			Properties: map[string]map[string]any{
				"path": {
					"type":        "string",
					"description": "Relative path to the file within the root directory",
				},
			},
			Required: []string{"path"},
		},
	}
}

func (t *fsReadTool) Execute(ctx context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	path, _ := args["path"].(string)
	if path == "" {
		return engine.ErrorResult("path is required"), nil
	}

	abs, err := t.connector.resolvePath(path)
	if err != nil {
		return engine.ErrorResult(err.Error()), nil
	}

	doRead := func(_ context.Context) error {
		info, statErr := os.Stat(abs)
		if statErr != nil {
			return statErr
		}
		if info.IsDir() {
			return fmt.Errorf("path is a directory, not a file: %s", path)
		}
		if info.Size() > t.connector.cfg.MaxFileSize {
			return fmt.Errorf("file size %d exceeds limit %d", info.Size(), t.connector.cfg.MaxFileSize)
		}
		return nil
	}

	if t.connector.cfg.Resilience != nil {
		if resErr := t.connector.cfg.Resilience.Execute(ctx, doRead); resErr != nil {
			return engine.ErrorResult(resErr.Error()), nil
		}
	} else {
		if readErr := doRead(ctx); readErr != nil {
			return engine.ErrorResult(readErr.Error()), nil
		}
	}

	f, err := os.Open(abs)
	if err != nil {
		return engine.ErrorResult(err.Error()), nil
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, t.connector.cfg.MaxFileSize))
	if err != nil {
		return engine.ErrorResult(err.Error()), nil
	}

	return engine.TextResult(string(data)), nil
}

// ──────────────────────────────────────────
// Tool: <name>_list
// ──────────────────────────────────────────

type fsListTool struct {
	connector *FileSystemConnector
	name      string
}

func (t *fsListTool) Definition() protocol.Tool {
	return protocol.Tool{
		Name:        t.name,
		Description: fmt.Sprintf("List files and directories in the %s connector's root directory", t.connector.cfg.Name),
		InputSchema: protocol.ToolInputSchema{
			Type: "object",
			Properties: map[string]map[string]any{
				"path": {
					"type":        "string",
					"description": "Relative directory path (default: root)",
				},
			},
		},
	}
}

func (t *fsListTool) Execute(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	path, _ := args["path"].(string)
	if path == "" {
		path = "."
	}

	abs, err := t.connector.resolvePath(path)
	if err != nil {
		return engine.ErrorResult(err.Error()), nil
	}

	entries, err := os.ReadDir(abs)
	if err != nil {
		return engine.ErrorResult(err.Error()), nil
	}

	type entry struct {
		Name string `json:"name"`
		Type string `json:"type"`
		Size int64  `json:"size,omitempty"`
	}

	result := make([]entry, 0, len(entries))
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		typ := "file"
		if e.IsDir() {
			typ = "directory"
		}
		result = append(result, entry{
			Name: e.Name(),
			Type: typ,
			Size: info.Size(),
		})
	}

	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })

	data, _ := json.MarshalIndent(result, "", "  ")
	return engine.TextResult(string(data)), nil
}

// ──────────────────────────────────────────
// Tool: <name>_write
// ──────────────────────────────────────────

type fsWriteTool struct {
	connector *FileSystemConnector
	name      string
}

func (t *fsWriteTool) Definition() protocol.Tool {
	return protocol.Tool{
		Name:        t.name,
		Description: fmt.Sprintf("Write content to a file in the %s connector's root directory", t.connector.cfg.Name),
		InputSchema: protocol.ToolInputSchema{
			Type: "object",
			Properties: map[string]map[string]any{
				"path": {
					"type":        "string",
					"description": "Relative path to the file within the root directory",
				},
				"content": {
					"type":        "string",
					"description": "File content to write",
				},
			},
			Required: []string{"path", "content"},
		},
	}
}

func (t *fsWriteTool) Execute(_ context.Context, args map[string]any) (*protocol.CallToolResult, error) {
	path, _ := args["path"].(string)
	content, _ := args["content"].(string)

	if path == "" {
		return engine.ErrorResult("path is required"), nil
	}

	abs, err := t.connector.resolvePath(path)
	if err != nil {
		return engine.ErrorResult(err.Error()), nil
	}

	// Ensure parent directory exists.
	dir := filepath.Dir(abs)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return engine.ErrorResult(fmt.Sprintf("create directory: %s", err)), nil
	}

	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil { //nolint:gosec // G306: 0644 is intentional for shared files
		return engine.ErrorResult(err.Error()), nil
	}

	return engine.TextResult(fmt.Sprintf("wrote %d bytes to %s", len(content), path)), nil
}
