package mcp

type ToolDefinition struct {
	Name string
	// Title is an optional human-readable display name.
	Title       string
	Description string
	InputSchema map[string]any
	// OutputSchema describes the shape of structuredContent when the tool
	// returns any.
	OutputSchema map[string]any
	Annotations  ToolAnnotation
}

type ToolAnnotation struct {
	// Human-readable title for the tool
	Title string `json:"title,omitempty"`
	// If true, the tool does not modify its environment
	ReadOnlyHint bool `json:"readOnlyHint,omitempty"`
	// If true, the tool may perform destructive updates
	DestructiveHint bool `json:"destructiveHint,omitempty"`
	// If true, repeated calls with same args have no additional effect
	IdempotentHint bool `json:"idempotentHint,omitempty"`
	// If true, tool interacts with external entities
	OpenWorldHint bool `json:"openWorldHint,omitempty"`
}
