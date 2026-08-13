package agent

import (
	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type MemorySlot struct {
	Name          string
	Description   string
	Scope         memory.Scope
	Type          serializable.Type
	AgentCanRead  binding.Binding[bool]
	AgentCanWrite binding.Binding[bool]
}

type slotPart struct {
	slot     *MemorySlot
	canRead  bool
	canWrite bool
	value    serializable.Value
}

func (s *slotPart) EncodeMessagePart(enc model.MessagePartEncoder) {
	if s.canRead {
		if s.value != nil {
			enc.EncodeMemorySlotPart(s.slot.Name, s.value)
		}
	}
	if s.canWrite {
		var slotType serializable.Type
		if _, ok := s.slot.Type.(*serializable.TMap); ok {
			slotType = s.slot.Type
		} else {
			slotType = &serializable.TMap{
				Properties: serializable.TProperties{
					{
						Name:        "value",
						Type:        s.slot.Type,
						Description: "The value to memorize",
						Required:    true,
					},
				},
			}
		}
		enc.EncodeToolDefinition("Memorize_"+s.slot.Name, "Memorize "+s.slot.Description, model.ToolSchemaFromSerializableType(slotType))
		enc.EncodeToolDefinition("Forget_"+s.slot.Name, "Forget "+s.slot.Description, nil)
	}
}
