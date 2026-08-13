package messagetype

import "github.com/partite-ai/mesh/pkg/serializable"

// MessageType is an interface that defines the methods for validating and encoding a message type.
// Note that this is more general than the serializable.Type interface - serializable.Type
// describes the messages that Partite can understand deeply and adapt to the target LLM, while
// ToolMessageType is a more general interface that can be used to validate and encode messages
// for any tool, including those that are not directly supported by Partite.
type MessageType interface {
	Validate(args serializable.VMap) error
	EncodeJSONSchema() map[string]any
}

type InternalMessageType interface {
	MessageType
	ToSerializableType() serializable.Type
}
