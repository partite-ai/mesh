package conversation

import (
	"context"
	"iter"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/runtime/artifact"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type RequestID string

type Conversation interface {
	ID() string
	Memory(requestID RequestID, nodeID string) memory.Store
	AddRequest(ctx context.Context, inputName string, input serializable.Value) (RequestID, error)
	UpdateRequest(ctx context.Context, requestID RequestID, updater RequestUpdater) error
	GetRequestOutputs(ctx context.Context, requestID RequestID, opts ...GetRequestOutputsOption) iter.Seq2[RequestOutput, error]
	GetRequestOutput(ctx context.Context, requestID RequestID, outputID RequestOutputID) (RequestOutput, error)

	AddArtifact(ctx context.Context, artifact artifact.Artifact) (artifact.Handle, error)
	RemoveArtifact(ctx context.Context, artifact artifact.Handle) error
	GetArtifacts(ctx context.Context) ([]artifact.Handle, error)

	CreateCheckpoint(ctx context.Context, nodeID string, nodeState serializable.Value, responseLinks []*checkpoint.ResponseLink, actions []*checkpoint.Action) (checkpoint.Checkpoint, error)
	GetCheckpoint(ctx context.Context, id checkpoint.ID) (checkpoint.Checkpoint, error)

	GetAttachment(ctx context.Context, attachmentID string) (serializable.Value, error)
	UpdateAttachment(ctx context.Context, attachmentID string, updater AttachmentUpdater) error

	GetRequestAttachment(ctx context.Context, requestID RequestID, attachmentID string) (serializable.Value, error)
	UpdateRequestAttachment(ctx context.Context, requestID RequestID, attachmentID string, updater AttachmentUpdater) error
}
type Request interface {
	ID() RequestID
	AddTask(ctx context.Context, data serializable.Value, resumeToken serializable.Value) error
	AddTaskResponse(ctx context.Context, data serializable.Value, inReplyTo RequestOutputID) error
	AddMessage(ctx context.Context, data serializable.Value) error
	AddThinking(ctx context.Context, data serializable.Value) error
	AddResponse(ctx context.Context, data serializable.Value) error
	AddError(ctx context.Context, data serializable.Value) error
	Cancel(ctx context.Context) error
}

type RequestUpdater func(ctx context.Context, req Request) error

type AttachmentUpdater func(ctx context.Context, data serializable.Value) (serializable.Value, error)

type RequestOutputID = common.EntityID[RequestOutput]

func init() {
	common.RegisterIDType[RequestOutput]("rout")
}

type RequestOutput struct {
	ID          RequestOutputID
	OutputType  RequestOutputType
	Data        serializable.Value
	ResumeToken serializable.Value // only set if OutputType is RequestOutputTypeTask
	InReplyTo   optional.Optional[common.EntityID[RequestOutput]]
}

type RequestOutputType string

const (
	RequestOutputTypeTask         RequestOutputType = "task"
	RequestOutputTypeTaskResponse RequestOutputType = "task_response"
	RequestOutputTypeMessage      RequestOutputType = "message"
	RequestOutputTypeThinking     RequestOutputType = "thinking"
	RequestOutputTypeResponse     RequestOutputType = "response"
	RequestOutputTypeError        RequestOutputType = "error"
	RequestOutputTypeCancelled    RequestOutputType = "cancelled"
)

type GetRequestOutputsOption interface {
	isGetRequestOutputsOption()
}

type GetRequestOutputsOptionAfter struct {
	After RequestOutputID
}

func (o GetRequestOutputsOptionAfter) isGetRequestOutputsOption() {}

type GetRequestOutputsOptionNonBlocking struct{}

func (o GetRequestOutputsOptionNonBlocking) isGetRequestOutputsOption() {}
