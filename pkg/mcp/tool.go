package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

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

// Hash identifies a tool definition for routing.
//
// It covers the name and the input schema, and nothing else. Those are what
// decide whether a set of arguments is valid for this tool, so two relays running
// the same version hash the same and stay interchangeable. Description, title and
// annotations are deliberately left out: prose changes often, cannot make
// arguments invalid, and every spurious change would strand calls already queued
// against the old hash.
//
// The schema is always a map decoded from JSON, so marshalling is canonical —
// encoding/json sorts map keys.
func (t *ToolDefinition) Hash() string {
	payload := struct {
		Name        string         `json:"name"`
		InputSchema map[string]any `json:"inputSchema"`
	}{Name: t.Name, InputSchema: t.InputSchema}

	raw, err := json.Marshal(payload)
	if err != nil {
		// A definition that will not marshal cannot be routed to, and a hash
		// nothing can match is the safe answer: the call fails rather than
		// reaching a relay that may not serve it.
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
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
