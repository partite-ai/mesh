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

type memorizeSlotHandler struct {
	slot *MemorySlot
}

func (h memorizeSlotHandler) handle(ctx context.Context, req *Request, callID string, args serializable.VMap) (any, error) {
	var value serializable.Value
	if _, ok := h.slot.Type.(*serializable.TMap); ok {
		converted, err := h.slot.Type.Validate(args)
		if err != nil {
			return nil, fmt.Errorf("invalid value for memory slot %s: %w", h.slot.Name, err)
		}
		value = converted.(serializable.VMap)
	} else {
		schema := &serializable.TMap{
			Properties: serializable.TProperties{
				{
					Name:        "value",
					Type:        h.slot.Type,
					Description: "The value to memorize",
					Required:    true,
				},
			},
		}
		converted, err := schema.Validate(args)
		if err != nil {
			return nil, fmt.Errorf("invalid value for memory slot %s: %w", h.slot.Name, err)
		}
		value, _ = converted.(serializable.VMap).Get("value")
	}

	if err := req.Memory.Set(ctx, h.slot.Scope, h.slot.Name, value); err != nil {
		return nil, fmt.Errorf("failed to memorize value in memory slot %s: %w", h.slot.Name, err)
	}

	return []serializable.Value{
		serializable.VString("successfully updated the memory slot"),
	}, nil
}

type forgetSlotHandler struct {
	slot *MemorySlot
}

func (h forgetSlotHandler) handle(ctx context.Context, req *Request, callID string, args serializable.VMap) (any, error) {
	if err := req.Memory.Clear(ctx, h.slot.Scope, h.slot.Name); err != nil {
		return nil, fmt.Errorf("failed to forget value in memory slot %s: %w", h.slot.Name, err)
	}
	return []serializable.Value{
		serializable.VString("successfully updated the memory slot"),
	}, nil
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
