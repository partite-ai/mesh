// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type CheckpointActionCreateParams struct {
	CheckpointID CheckpointID          `modelg:"immutable"`
	ActionID     string                `modelg:"immutable"`
	Idx          int                   `modelg:"immutable"`
	ActionType   checkpoint.ActionType `modelg:"immutable"`
	Target       serializable.Value    `modelg:"immutable"`
	Input        serializable.Value    `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"checkpoint_action",
		"Checkpoint Action",
		"",

		"action_id", "Action Id",

		"action_type", "Action Type",

		"checkpoint_id", "Checkpoint Id",

		"created_at", "Created At",

		"id", "Id",

		"idx", "Idx",

		"input", "Input",

		"target", "Target",
	)
}
