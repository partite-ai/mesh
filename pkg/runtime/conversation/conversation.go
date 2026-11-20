package conversation

import (
	"context"
	"errors"
	"iter"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type RequestID string

// ErrRequestNotActive is returned when a request is changed after it has
// ended: it completed, failed, or was cancelled.
var ErrRequestNotActive = errors.New("request not active")

// A Tag is a name and a value on a conversation or a request. It is what the
// application records about a turn beyond its content: who it came from, what
// it is about, which channel it arrived on.
//
// Tags are a list of pairs, not a map, so one name can have several values.
type Tag struct {
	Name  string
	Value string
}

type Conversation interface {
	ID() string
	AddRequest(ctx context.Context, inputName string, input serializable.Value, opts ...RequestOption) (RequestID, error)
	// UpdateRequest runs updater in the caller's transaction, with the request
	// locked until that transaction ends, so updates to one request run one at
	// a time. It returns ErrRequestNotActive once the request has ended.
	UpdateRequest(ctx context.Context, requestID RequestID, updater RequestUpdater) error

	// RequestActive reports whether a request is still running: it has not
	// completed, failed, or been cancelled. It only reads.
	RequestActive(ctx context.Context, requestID RequestID) (bool, error)

	// CancelRequest cancels an active request. The request gets a cancelled
	// output, which ends its output stream.
	CancelRequest(ctx context.Context, requestID RequestID) error
	// FailRequest ends an active request with cause as its error, for work that
	// cannot continue. The error is cause's message for the user, when it has
	// one.
	FailRequest(ctx context.Context, requestID RequestID, cause error) error
	GetRequestOutputs(ctx context.Context, requestID RequestID, opts ...GetRequestOutputsOption) iter.Seq2[RequestOutput, error]
	GetRequestOutput(ctx context.Context, requestID RequestID, outputID RequestOutputID) (RequestOutput, error)

	// Tags are the tags of this conversation. Every request gets them alongside
	// its own; use [MergeTags] to combine the two.
	Tags() []*Tag

	// RequestTags are the tags of one request of this conversation. They are
	// looked up rather than stored, because a tool call carries the ID of the
	// request it came from rather than the request itself: a call put on a
	// queue runs later, in another process.
	RequestTags(ctx context.Context, requestID RequestID) ([]*Tag, error)

	// TracingEnabled is whether the runtime traces this conversation. The
	// client chooses when it starts the conversation.
	TracingEnabled() bool

	// AddResource takes a resource into the conversation and gives it the next
	// handle. A link already in the conversation, from the same connection and
	// with the same URI, keeps the handle it entered with. Every other kind
	// gets a new handle each time.
	AddResource(ctx context.Context, r resource.Resource) (resource.Handle, error)

	// Resources returns the conversation's resources, in the order they
	// entered it.
	Resources(ctx context.Context) ([]resource.Handle, error)

	// ResourcesByHandle returns the conversation's resources with the
	// handles, in the order they entered it. A handle no resource has is
	// left out.
	ResourcesByHandle(ctx context.Context, handles ...string) ([]resource.Handle, error)

	// HasResources reports whether the conversation holds any resource.
	HasResources(ctx context.Context) (bool, error)

	// ResourceArgumentMediaTypes returns the media types of the resources a
	// tool can be handed by URI: those with a URI a server resolves, not only
	// for the user.
	ResourceArgumentMediaTypes(ctx context.Context) ([]string, error)

	GetAttachment(ctx context.Context, attachmentID string) (serializable.Value, error)
	UpdateAttachment(ctx context.Context, attachmentID string, updater AttachmentUpdater) error
}

// RequestOptions holds the optional attributes of a new request.
type RequestOptions struct {
	Tags []*Tag
}

// RequestOption sets an optional attribute of a new request.
type RequestOption func(*RequestOptions)

// WithRequestTags sets the tags of a new request.
func WithRequestTags(tags []*Tag) RequestOption {
	return func(o *RequestOptions) {
		o.Tags = tags
	}
}

// ApplyRequestOptions returns the attributes set by opts.
func ApplyRequestOptions(opts ...RequestOption) *RequestOptions {
	o := &RequestOptions{}
	for _, opt := range opts {
		opt(o)
	}
	return o
}

type Request interface {
	ID() RequestID

	// Tags are the tags this request was posted with. They do not include the
	// tags of its conversation.
	Tags() []*Tag
	AddTask(ctx context.Context, data serializable.Value, resumeToken serializable.Value) error
	AddTaskResponse(ctx context.Context, data serializable.Value, inReplyTo RequestOutputID) error
	AddMessage(ctx context.Context, data serializable.Value) error
	AddThinking(ctx context.Context, data serializable.Value) error
	AddResponse(ctx context.Context, data serializable.Value) error
	AddError(ctx context.Context, data serializable.Value) error
}

type RequestUpdater func(ctx context.Context, req Request) error

type AttachmentUpdater func(ctx context.Context, data serializable.Value) (serializable.Value, error)

type RequestOutputID = common.EntityID[RequestOutput]

type EncodedRequestOutputID = common.EncodedID[RequestOutput]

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

// GetRequestOutputsOptionWrapLoad wraps each load the stream performs. The
// blocking stream requires it: each load must see commits that happen after
// the stream starts, so the wrapper must run fn in a new transaction.
type GetRequestOutputsOptionWrapLoad func(ctx context.Context, fn func(context.Context) error) error

func (o GetRequestOutputsOptionWrapLoad) isGetRequestOutputsOption() {}

// MergeTags returns the tags of a conversation and of a request together, in
// that order, with any exact duplicate returned once.
//
// A name can have several values, so a pair is a duplicate only when both name
// and value match: a conversation tagged team:engineering and a request tagged
// team:ui give both.
func MergeTags(conversationTags, requestTags []*Tag) []*Tag {
	out := make([]*Tag, 0, len(conversationTags)+len(requestTags))
	seen := make(map[Tag]bool, len(conversationTags)+len(requestTags))
	for _, tag := range conversationTags {
		if tag != nil && !seen[*tag] {
			seen[*tag] = true
			out = append(out, tag)
		}
	}
	for _, tag := range requestTags {
		if tag != nil && !seen[*tag] {
			seen[*tag] = true
			out = append(out, tag)
		}
	}
	return out
}
