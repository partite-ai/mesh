package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	lru "github.com/hashicorp/golang-lru/v2"
)

const (
	toolHashCacheSize     = 4096
	maxCachedToolSchemaSz = 256 << 10
)

type toolHashKey struct {
	name   string
	schema string
}

var toolHashCache, _ = lru.New[toolHashKey, string](toolHashCacheSize)

type ToolDefinition struct {
	Name string
	// Title is an optional human-readable display name.
	Title       string
	Description string
	// InputSchema is the JSON schema of the tool's arguments, as the server
	// wrote it. The order of its properties is part of what a model reads, so
	// it is kept as bytes rather than read into a map.
	InputSchema json.RawMessage
	// OutputSchema describes the shape of structuredContent when the tool
	// returns any, as the server wrote it.
	OutputSchema json.RawMessage
	Annotations  ToolAnnotation
	// ResourceParameters names the parameters that take a resource, each with
	// the media types it takes, from the tool's com.partite/resources
	// annotation. A tool without the annotation has none. Routing does not
	// depend on it, so Hash leaves it out.
	ResourceParameters map[string][]string
}

// size is how many bytes the definition's text and schemas are, as the tool
// list limits count them.
func (t *ToolDefinition) size() int {
	return len(t.Name) + len(t.Title) + len(t.Description) + len(t.InputSchema) + len(t.OutputSchema) + len(t.Annotations.Title)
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

// Hash identifies a tool definition for routing.
//
// It covers the name and the input schema, and nothing else. Those are what
// decide whether a set of arguments is valid for this tool, so two relays running
// the same version hash the same and stay interchangeable. Description, title and
// annotations are deliberately left out: prose changes often, cannot make
// arguments invalid, and every spurious change would strand calls already queued
// against the old hash.
//
// The schema is read into Go values before it is hashed. encoding/json sorts
// the keys of a map, so the same schema hashes the same whatever order its keys
// arrive in: from a relay that sends them as the server wrote them, and from an
// older one that sent them sorted.
func (t *ToolDefinition) Hash() string {
	cacheable := len(t.InputSchema) <= maxCachedToolSchemaSz
	var key toolHashKey
	if cacheable {
		key = toolHashKey{name: t.Name, schema: string(t.InputSchema)}
		if h, ok := toolHashCache.Get(key); ok {
			return h
		}
	}

	var schema any
	if len(t.InputSchema) > 0 {
		if err := json.Unmarshal(t.InputSchema, &schema); err != nil {
			return ""
		}
	}
	payload := struct {
		Name        string `json:"name"`
		InputSchema any    `json:"inputSchema"`
	}{Name: t.Name, InputSchema: schema}

	raw, err := json.Marshal(payload)
	if err != nil {
		// A definition that will not marshal cannot be routed to, and a hash
		// nothing can match is the safe answer: the call fails rather than
		// reaching a relay that may not serve it.
		return ""
	}
	sum := sha256.Sum256(raw)
	h := hex.EncodeToString(sum[:16])
	if cacheable {
		toolHashCache.Add(key, h)
	}
	return h
}

// ToolHashes is the set of hashes a declaration offers, for matching a queued
// call against what a relay can serve.
func ToolHashes(tools []*ToolDefinition) []string {
	if len(tools) == 0 {
		return nil
	}
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		if h := tool.Hash(); h != "" {
			out = append(out, h)
		}
	}
	return out
}

// ErrToolDefinitionChanged reports a call built from a definition the provider no
// longer offers.
//
// It is a message for the model rather than a fault: the tool list it is shown
// next carries the current definition, and the call can be made again in that
// shape.
type ErrToolDefinitionChanged struct {
	Tool string
}

func (e *ErrToolDefinitionChanged) Error() string {
	return fmt.Sprintf("the definition of tool %s has changed since it was offered; call it again with the current one", e.Tool)
}
