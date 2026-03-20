package protocol

// MCP method constants.
const (
	// Lifecycle
	MethodInitialize  = "initialize"
	MethodPing        = "ping"
	MethodCancelled   = "notifications/cancelled"
	MethodInitialized = "notifications/initialized"
	MethodProgress    = "notifications/progress"

	// Tools
	MethodToolsList        = "tools/list"
	MethodToolsCall        = "tools/call"
	MethodToolsListChanged = "notifications/tools/list_changed"

	// Resources
	MethodResourcesList          = "resources/list"
	MethodResourcesRead          = "resources/read"
	MethodResourcesTemplatesList = "resources/templates/list"
	MethodResourcesSubscribe     = "resources/subscribe"
	MethodResourcesUnsubscribe   = "resources/unsubscribe"
	MethodResourcesListChanged   = "notifications/resources/list_changed"
	MethodResourcesUpdated       = "notifications/resources/updated"

	// Prompts
	MethodPromptsList        = "prompts/list"
	MethodPromptsGet         = "prompts/get"
	MethodPromptsListChanged = "notifications/prompts/list_changed"

	// Logging
	MethodLoggingSetLevel = "logging/setLevel"
	MethodLoggingMessage  = "notifications/message"

	// Completion
	MethodCompletionComplete = "completion/complete"

	// Sampling (server → client)
	MethodSamplingCreateMessage = "sampling/createMessage"

	// Roots (server → client)
	MethodRootsList        = "roots/list"
	MethodRootsListChanged = "notifications/roots/list_changed"
)

// --- Implementation Info ---

// Implementation describes the name and version of an MCP implementation.
type Implementation struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// --- Capabilities ---

// ClientCapabilities describes capabilities a client may support.
type ClientCapabilities struct {
	Experimental map[string]map[string]any `json:"experimental,omitempty"`
	Roots        *RootsCapability          `json:"roots,omitempty"`
	Sampling     map[string]any            `json:"sampling,omitempty"`
}

// RootsCapability describes client support for roots.
type RootsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

// ServerCapabilities describes capabilities a server may support.
type ServerCapabilities struct {
	Completions  map[string]any       `json:"completions,omitempty"`
	Experimental map[string]any       `json:"experimental,omitempty"`
	Logging      map[string]any       `json:"logging,omitempty"`
	Prompts      *PromptsCapability   `json:"prompts,omitempty"`
	Resources    *ResourcesCapability `json:"resources,omitempty"`
	Tools        *ToolsCapability     `json:"tools,omitempty"`
}

// PromptsCapability indicates the server offers prompt templates.
type PromptsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

// ResourcesCapability indicates the server offers resources.
type ResourcesCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
	Subscribe   bool `json:"subscribe,omitempty"`
}

// ToolsCapability indicates the server offers tools.
type ToolsCapability struct {
	ListChanged bool `json:"listChanged,omitempty"`
}

// --- Initialize ---

// InitializeParams is the params for an initialize request from the client.
type InitializeParams struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ClientCapabilities `json:"capabilities"`
	ClientInfo      Implementation     `json:"clientInfo"`
}

// InitializeResult is the server's response to an initialize request.
type InitializeResult struct {
	Meta            map[string]any     `json:"_meta,omitempty"`
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      Implementation     `json:"serverInfo"`
	Instructions    string             `json:"instructions,omitempty"`
}

// --- Ping ---

// PingParams is the (optional) params for a ping request.
type PingParams struct {
	Meta *RequestMeta `json:"_meta,omitempty"`
}

// --- Progress ---

// RequestMeta holds metadata for requests (e.g. progress tokens).
type RequestMeta struct {
	ProgressToken *ProgressToken `json:"progressToken,omitempty"`
}

// ProgressParams is the params for a progress notification.
type ProgressParams struct {
	ProgressToken ProgressToken `json:"progressToken"`
	Progress      float64       `json:"progress"`
	Total         *float64      `json:"total,omitempty"`
	Message       string        `json:"message,omitempty"`
}

// --- Cancellation ---

// CancelledParams is the params for a cancellation notification.
type CancelledParams struct {
	RequestID RequestID `json:"requestId"`
	Reason    string    `json:"reason,omitempty"`
}

// --- Annotations ---

// Annotations provides optional metadata for content objects.
type Annotations struct {
	Audience []Role   `json:"audience,omitempty"`
	Priority *float64 `json:"priority,omitempty"`
}

// Role is the sender/recipient role in a conversation.
type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

// --- Content Types ---

// TextContent is text provided to or from an LLM.
type TextContent struct {
	Type        string       `json:"type"` // always "text"
	Text        string       `json:"text"`
	Annotations *Annotations `json:"annotations,omitempty"`
}

// ImageContent is an image provided to or from an LLM.
type ImageContent struct {
	Type        string       `json:"type"` // always "image"
	Data        string       `json:"data"` // base64
	MIMEType    string       `json:"mimeType"`
	Annotations *Annotations `json:"annotations,omitempty"`
}

// AudioContent is audio provided to or from an LLM.
type AudioContent struct {
	Type        string       `json:"type"` // always "audio"
	Data        string       `json:"data"` // base64
	MIMEType    string       `json:"mimeType"`
	Annotations *Annotations `json:"annotations,omitempty"`
}

// EmbeddedResource is the contents of a resource embedded in a response.
type EmbeddedResource struct {
	Type        string           `json:"type"` // always "resource"
	Resource    ResourceContents `json:"resource"`
	Annotations *Annotations     `json:"annotations,omitempty"`
}

// ResourceContents holds the contents of a resource (text or blob).
type ResourceContents struct {
	URI      string `json:"uri"`
	MIMEType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"` // base64 for binary
}

// Content is a union of possible content types in tool results.
// Use the Type field to discriminate.
type Content struct {
	Type        string       `json:"type"`
	Text        string       `json:"text,omitempty"`
	Data        string       `json:"data,omitempty"`
	MIMEType    string       `json:"mimeType,omitempty"`
	Annotations *Annotations `json:"annotations,omitempty"`
	// For type="resource"
	Resource *ResourceContents `json:"resource,omitempty"`
}

// --- Tools ---

// Tool is the definition for a tool the client can call.
type Tool struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	InputSchema ToolInputSchema  `json:"inputSchema"`
	Annotations *ToolAnnotations `json:"annotations,omitempty"`
}

// ToolInputSchema is a JSON Schema object defining expected tool parameters.
type ToolInputSchema struct {
	Type       string                    `json:"type"` // always "object"
	Properties map[string]map[string]any `json:"properties,omitempty"`
	Required   []string                  `json:"required,omitempty"`
}

// ToolAnnotations provides additional hints about a tool.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// ListToolsParams is the params for a tools/list request.
type ListToolsParams struct {
	Cursor string `json:"cursor,omitempty"`
}

// ListToolsResult is the response to a tools/list request.
type ListToolsResult struct {
	Meta       map[string]any `json:"_meta,omitempty"`
	Tools      []Tool         `json:"tools"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

// CallToolParams is the params for a tools/call request.
type CallToolParams struct {
	Name      string         `json:"name"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// CallToolResult is the response to a tools/call request.
type CallToolResult struct {
	Meta    map[string]any `json:"_meta,omitempty"`
	Content []Content      `json:"content"`
	IsError bool           `json:"isError,omitempty"`
}

// --- Resources ---

// Resource describes a known resource the server can read.
type Resource struct {
	URI         string       `json:"uri"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	MIMEType    string       `json:"mimeType,omitempty"`
	Size        *int64       `json:"size,omitempty"`
	Annotations *Annotations `json:"annotations,omitempty"`
}

// ResourceTemplate describes a URI template for resources.
type ResourceTemplate struct {
	URITemplate string       `json:"uriTemplate"`
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	MIMEType    string       `json:"mimeType,omitempty"`
	Annotations *Annotations `json:"annotations,omitempty"`
}

// ListResourcesParams is the params for a resources/list request.
type ListResourcesParams struct {
	Cursor string `json:"cursor,omitempty"`
}

// ListResourcesResult is the response to a resources/list request.
type ListResourcesResult struct {
	Meta       map[string]any `json:"_meta,omitempty"`
	Resources  []Resource     `json:"resources"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

// ReadResourceParams is the params for a resources/read request.
type ReadResourceParams struct {
	URI string `json:"uri"`
}

// ReadResourceResult is the response to a resources/read request.
type ReadResourceResult struct {
	Meta     map[string]any     `json:"_meta,omitempty"`
	Contents []ResourceContents `json:"contents"`
}

// ListResourceTemplatesParams is the params for a resources/templates/list request.
type ListResourceTemplatesParams struct {
	Cursor string `json:"cursor,omitempty"`
}

// ListResourceTemplatesResult is the response to a resources/templates/list request.
type ListResourceTemplatesResult struct {
	Meta              map[string]any     `json:"_meta,omitempty"`
	ResourceTemplates []ResourceTemplate `json:"resourceTemplates"`
	NextCursor        string             `json:"nextCursor,omitempty"`
}

// --- Prompts ---

// Prompt describes a prompt or prompt template the server offers.
type Prompt struct {
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Arguments   []PromptArgument `json:"arguments,omitempty"`
}

// PromptArgument describes an argument a prompt accepts.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PromptMessage is a message in a prompt response.
type PromptMessage struct {
	Role    Role    `json:"role"`
	Content Content `json:"content"`
}

// ListPromptsParams is the params for a prompts/list request.
type ListPromptsParams struct {
	Cursor string `json:"cursor,omitempty"`
}

// ListPromptsResult is the response to a prompts/list request.
type ListPromptsResult struct {
	Meta       map[string]any `json:"_meta,omitempty"`
	Prompts    []Prompt       `json:"prompts"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

// GetPromptParams is the params for a prompts/get request.
type GetPromptParams struct {
	Name      string            `json:"name"`
	Arguments map[string]string `json:"arguments,omitempty"`
}

// GetPromptResult is the response to a prompts/get request.
type GetPromptResult struct {
	Meta        map[string]any  `json:"_meta,omitempty"`
	Description string          `json:"description,omitempty"`
	Messages    []PromptMessage `json:"messages"`
}

// --- Logging ---

// LoggingLevel represents the severity of a log message (RFC 5424 levels).
type LoggingLevel string

const (
	LogLevelDebug     LoggingLevel = "debug"
	LogLevelInfo      LoggingLevel = "info"
	LogLevelNotice    LoggingLevel = "notice"
	LogLevelWarning   LoggingLevel = "warning"
	LogLevelError     LoggingLevel = "error"
	LogLevelCritical  LoggingLevel = "critical"
	LogLevelAlert     LoggingLevel = "alert"
	LogLevelEmergency LoggingLevel = "emergency"
)

// SetLevelParams is the params for a logging/setLevel request.
type SetLevelParams struct {
	Level LoggingLevel `json:"level"`
}

// LoggingMessageParams is the params for a notifications/message notification.
type LoggingMessageParams struct {
	Level  LoggingLevel `json:"level"`
	Logger string       `json:"logger,omitempty"`
	Data   any          `json:"data"`
}

// --- Completion ---

// CompleteParams is the params for a completion/complete request.
type CompleteParams struct {
	Ref      CompletionRef      `json:"ref"`
	Argument CompletionArgument `json:"argument"`
}

// CompletionRef identifies what to complete against.
type CompletionRef struct {
	Type string `json:"type"` // "ref/prompt" or "ref/resource"
	Name string `json:"name,omitempty"`
	URI  string `json:"uri,omitempty"`
}

// CompletionArgument is the argument to complete.
type CompletionArgument struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// CompleteResult is the response to a completion/complete request.
type CompleteResult struct {
	Meta       map[string]any `json:"_meta,omitempty"`
	Completion CompletionData `json:"completion"`
}

// CompletionData holds the completion values.
type CompletionData struct {
	Values  []string `json:"values"`
	Total   *int     `json:"total,omitempty"`
	HasMore bool     `json:"hasMore,omitempty"`
}

// --- Subscribe ---

// SubscribeParams is the params for a resources/subscribe request.
type SubscribeParams struct {
	URI string `json:"uri"`
}

// UnsubscribeParams is the params for a resources/unsubscribe request.
type UnsubscribeParams struct {
	URI string `json:"uri"`
}

// ResourceUpdatedParams is the params for a resources/updated notification.
type ResourceUpdatedParams struct {
	URI string `json:"uri"`
}
