package task

import (
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// TaskDefinition is the runtime view of a configured task: the name and
// description the LLM sees, the message type it must satisfy when invoking
// the task as a tool, and the output type used to render the response form
// and validate the user's submitted body.
type TaskDefinition struct {
	Name             string
	Description      string
	InputMessageType messagetype.MessageType
	OutputType       serializable.Type

	// UIForms are the UIs a client can show to complete the task.
	UIForms []UIForm
}
