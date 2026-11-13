package mesh

import (
	"fmt"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A selectedAction is a tool call the model made that is valid: its input fits
// the tool.
type selectedAction struct {
	callID      string
	toolURL     *url.URL
	input       serializable.VMap
	messageType messagetype.MessageType
}

// selectTool checks a call the model made to a tool and turns it into the
// action to take.
func selectTool(def *externaltool.Definition, callID string, args serializable.VMap) (*selectedAction, error) {
	var inputMessage serializable.VMap

	if def.MessageType == nil {
		if args != nil {
			nArgs := 0
			for range args.Items() {
				nArgs++
			}
			if nArgs > 0 {
				return nil, fmt.Errorf("invalid input message for link %s: expected empty arguments", def.Name)
			}
		}
	} else if internal, ok := def.MessageType.(messagetype.InternalMessageType); ok {
		// Only a serializable type can say where a reference can be, and
		// the value it checked holds them.
		checked, err := internal.ToSerializableType().Validate(args)
		if err != nil {
			return nil, fmt.Errorf("invalid input message for link %s: %w", def.Name, err)
		}
		if inputMessage, ok = checked.(serializable.VMap); !ok {
			return nil, fmt.Errorf("invalid input message for link %s: it is not an object", def.Name)
		}
	} else {
		err := def.MessageType.Validate(args)
		if err != nil {
			return nil, fmt.Errorf("invalid input message for link %s: %w", def.Name, err)
		}
		inputMessage = args
	}

	return &selectedAction{
		callID:      callID,
		toolURL:     def.URL,
		input:       inputMessage,
		messageType: def.MessageType,
	}, nil
}

// ToolDefinitionPart is a tool as the model is offered it.
func ToolDefinitionPart(def *externaltool.Definition) model.ToolDefinitionPart {
	return model.NewToolDefinitionPart(def.Name, def.Description, def.MessageType)
}
