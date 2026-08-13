// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type CheckpointActionCreateParams struct {
	CheckpointID CheckpointID `modelg:"immutable"`
	ActionID     string       `modelg:"immutable"`
	Status       checkpoint.ActionStatus
	ActionType   checkpoint.ActionType `modelg:"immutable"`
	Target       serializable.Value    `modelg:"immutable"`
	Input        serializable.Value    `modelg:"immutable"`
	Results      serializable.VList
	IsError      bool
}

type CheckpointActionUpdateParams struct {
	Status  optional.Optional[checkpoint.ActionStatus]
	Results optional.Optional[serializable.VList]
	IsError optional.Optional[bool]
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

		"input", "Input",

		"is_error", "Is Error",

		"results", "Results",

		"status", "Status",

		"target", "Target",

		"updated_at", "Updated At",
	)
}
