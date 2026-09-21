package memory

import (
	"fmt"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// textParameter is what a write tool puts in memory.
const textParameter = "text"

// A writeToolType is the input of a write tool: the claim to remember, written
// so it makes sense on its own.
//
// The tags are not part of it. They come from the tool's configured mappings,
// so the configuration decides where a memory is filed, not the agent.
type writeToolType struct{}

var _ messagetype.MessageType = writeToolType{}

func (writeToolType) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			textParameter: map[string]any{
				"type": "string",
				"description": "One thing to remember, written so that it stands on its own. " +
					"It is read later with none of this conversation beside it, " +
					"so ensure it is contextually complete.",
			},
		},
		"required":             []any{textParameter},
		"additionalProperties": false,
	}
}

func (writeToolType) Validate(args serializable.VMap) error {
	text, err := readStringArgument(args, textParameter)
	if err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%s is empty", textParameter)
	}
	return nil
}
