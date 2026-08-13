// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type MemoryValueCreateParams struct {
	ConversationID ConversationID `modelg:"immutable"`
	Scope          memory.Scope   `modelg:"immutable"`
	Key            string         `modelg:"immutable"`
	Value          serializable.Value
}

type MemoryValueUpdateParams struct {
	Value optional.Optional[serializable.Value]
}

func init() {
	registerModelTableInfo(
		"memory_value",
		"Memory Value",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"id", "Id",

		"key", "Key",

		"scope", "Scope",

		"updated_at", "Updated At",

		"value", "Value",
	)
}
