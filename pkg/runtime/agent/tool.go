package agent

import (
	"context"
	"fmt"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type agentToolHandler interface {
	handle(ctx context.Context, req *Request, callID string, args serializable.VMap) (any, error)
}

type externalToolHandler struct {
	def *externaltool.Definition
}

func (h externalToolHandler) handle(ctx context.Context, req *Request, callID string, args serializable.VMap) (any, error) {
	var inputMessage serializable.VMap

	if h.def.MessageType == nil {
		if args != nil {
			nArgs := 0
			for range args.Items() {
				nArgs++
			}
			if nArgs > 0 {
				return nil, fmt.Errorf("invalid input message for link %s: expected empty arguments", h.def.Name)
			}
		}
	} else {
		err := h.def.MessageType.Validate(args)
		if err != nil {
			return nil, fmt.Errorf("invalid input message for link %s: %w", h.def.Name, err)
		}
		inputMessage = args
	}

	return &Action{
		ToolURL:     h.def.URL,
		Input:       inputMessage,
		CallID:      callID,
		MessageType: h.def.MessageType,
	}, nil
}

type externalToolDefinitionPart struct {
	*externaltool.Definition
}

func (l externalToolDefinitionPart) EncodeMessagePart(enc model.MessagePartEncoder) {
	enc.EncodeToolDefinition(l.Name, l.Description, l.MessageType)
}
