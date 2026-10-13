// Generated source. DO NOT EDIT
package conversation

import (
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/optional"
	"time"
)

type CheckpointCreateParams struct {
	ConversationID ConversationID                                 `modelg:"immutable"`
	RequestID      ConversationRequestID                          `modelg:"immutable"`
	NodeID         string                                         `modelg:"immutable"`
	ResponseLinks  []*checkpoint.ResponseLink                     `modelg:"immutable,converter:json"`
	ParentID       optional.Optional[common.EntityID[Checkpoint]] `modelg:"immutable"`
	EntryID        optional.Optional[common.EntityID[Checkpoint]] `modelg:"immutable"`
	Depth          int                                            `modelg:"immutable"`
	Final          bool                                           `modelg:"immutable"`
	FailureError   optional.Optional[string]                      `modelg:"immutable"`
	FailureRetryAt optional.Optional[time.Time]                   `modelg:"immutable"`
	FailureAttempt optional.Optional[int]                         `modelg:"immutable"`
}

func init() {
	registerModelTableInfo(
		"checkpoint",
		"Checkpoint",
		"",

		"conversation_id", "Conversation Id",

		"created_at", "Created At",

		"depth", "Depth",

		"entry_id", "Entry Id",

		"failure_attempt", "Failure Attempt",

		"failure_error", "Failure Error",

		"failure_retry_at", "Failure Retry At",

		"final", "Final",

		"id", "Id",

		"node_id", "Node Id",

		"parent_id", "Parent Id",

		"request_id", "Request Id",

		"response_links", "Response Links",
	)
}
