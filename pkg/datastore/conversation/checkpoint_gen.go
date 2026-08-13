// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type CheckpointCreateParams struct {
	ConversationID ConversationID             `modelg:"immutable"`
	NodeID         string                     `modelg:"immutable"`
	NodeState      serializable.Value         `modelg:"immutable"`
	ResponseLinks  []*checkpoint.ResponseLink `modelg:"immutable,converter:json"`
}

func init() {
	registerModelTableInfo(
		"checkpoint",
		"Checkpoint",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"id", "Id",

		"node_id", "Node Id",

		"node_state", "Node State",

		"response_links", "Response Links",
	)
}
