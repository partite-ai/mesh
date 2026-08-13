package artifact

import (
	"context"
	"net/url"

	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

type Artifact interface {
	URL() *url.URL
	MimeType() string
	PromptInstructions() string
	Metadata() serializable.VMap
	Operations() []*Operation
	HasContent() bool
	ReadContent(ctx context.Context) ([]byte, error)
}

// Operation represents an operation that can be performed on an artifact.
type Operation struct {
	// URL uniquely identifies the operation.
	URL *url.URL

	// Name is the name of the operation as it will be presented to the LLM.
	Name string

	// Description is a human-readable description of the operation.
	// This should be concise and provide enough information for the LLM to understand what the
	// operation does and how to use it.
	Description string

	// InputSchema returns the schema of the input to the operation.
	// This is used to validate the input and to encode the messages in a format that the operation
	// can understand.
	InputSchema messagetype.MessageType
}

// A Handle represents a pointer to an artifact that can be used retrieve it. Each context in which a
// artifact is used should have a unique handle, which can be used to retrieve the artifact when needed.
// This approach allows for handles to be used as an access control mechanism, ensuring that only the
// intended context can access the artifact.
type Handle interface {
	HandleID() string
	GetArtifact() Artifact
}

type simpleArtifactHandle struct {
	id string
	r  Artifact
}

func NewArtifactHandle(id string, r Artifact) Handle {
	return &simpleArtifactHandle{id: id, r: r}
}

func (h *simpleArtifactHandle) HandleID() string {
	return h.id
}

func (h *simpleArtifactHandle) GetArtifact() Artifact {
	return h.r
}
