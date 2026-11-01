package mesh

import (
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// newToolDefinitions returns the definitions of the tools the agent wasn't
// offered before in this entry: neither in the first call's tool list,
// offered, nor defined in history.
func newToolDefinitions(history []model.MessagePart, offered []string, tools []*externaltool.Definition) []model.MessagePart {
	sent := make(map[string]bool, len(offered))
	for _, name := range offered {
		sent[name] = true
	}
	for _, part := range history {
		if def, ok := part.(model.ToolDefinitionPart); ok {
			sent[def.Name] = true
		}
	}
	var parts []model.MessagePart
	for _, def := range tools {
		if !sent[def.Name] {
			parts = append(parts, ToolDefinitionPart(def))
		}
	}
	return parts
}
