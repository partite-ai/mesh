package conversation

import (
	"context"
	"database/sql"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

//go:generate go run github.com/partite-ai/modelg/cmd/modelg

type ConversationID = common.EntityID[Conversation]
type ConversationRequestID = common.EntityID[ConversationRequest]
type ConversationRequestOutputID = common.EntityID[ConversationRequestOutput]
type ConversationAttachmentID = common.EntityID[ConversationAttachment]
type ConversationRequestAttachmentID = common.EntityID[ConversationRequestAttachment]
type ConversationResourceID = common.EntityID[ConversationResource]
type CheckpointID = common.EntityID[Checkpoint]
type CheckpointActionID = common.EntityID[CheckpointAction]
type ConversationTaskID = common.EntityID[ConversationTask]
type AssetID = common.EntityID[Asset]

// NotificationChannelID is internal only. The type is never registered with
// RegisterIDType, so ExternalRepresentation panics — a deliberate tripwire
// against serializing it.
type NotificationChannelID = common.EntityID[NotificationChannel]

// NotificationChannelOutputID is the external id of an output on a
// notification channel. The encoded value is the channel offset: ordered
// and unique per channel, not a row id.
type NotificationChannelOutputID = common.EntityID[NotificationChannelOutput]

func init() {
	common.RegisterIDType[Conversation]("rcnv")
	common.RegisterIDType[ConversationRequest]("rreq")
	common.RegisterIDType[ConversationRequestOutput]("rrqo")
	common.RegisterIDType[ConversationAttachment]("ratc")
	common.RegisterIDType[ConversationRequestAttachment]("rrat")
	common.RegisterIDType[ConversationResource]("rres")
	common.RegisterIDType[Checkpoint]("rchp")
	common.RegisterIDType[CheckpointAction]("rcpa")
	common.RegisterIDType[ConversationTask]("rtsk")
	common.RegisterIDType[Asset]("rast")
	common.RegisterIDType[NotificationChannelOutput]("rnco")
}

type Conversation struct {
	ID                    ConversationID                           `modelg:"pk,computed"`
	MeshID                string                                   `modelg:"immutable"`
	MeshVersionID         string                                   `modelg:"immutable"`
	ExternalID            optional.Optional[string]                `modelg:"immutable"`
	Tags                  []*common.Tag                            `modelg:"immutable,converter:json"`
	NotificationChannelID optional.Optional[NotificationChannelID] `modelg:"immutable"`

	// TracingEnabled is whether the runtime traces this conversation. The
	// client sets it when it starts the conversation.
	TracingEnabled bool `modelg:"immutable"`

	// LastTurnSequence is the sequence of the turn this conversation recorded
	// last. A recorder allocates the next one from it, so the turns of a
	// conversation are numbered from one with no gap between them.
	LastTurnSequence int64 `modelg:"computed"`

	// LastResourceNumber is the number of the resource this conversation
	// took in last. The next resource's handle is r followed by the next
	// number, so handles are r1, r2, and on, in the order resources entered.
	LastResourceNumber int64 `modelg:"computed"`

	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
}

type conversationQueries interface {
	GetConversation(ctx context.Context, id ConversationID) (*Conversation, error)
	IncrementConversationLastTurnSequence(ctx context.Context, id ConversationID) (int64, error)
	IncrementConversationLastResourceNumber(ctx context.Context, id ConversationID) (int64, error)
	GetConversationByExternalID(ctx context.Context, externalID string) (*Conversation, error)
}

type ConversationRequestStatus int

const (
	ConversationRequestStatusActive ConversationRequestStatus = iota + 1
	ConversationRequestStatusCancelled
	ConversationRequestComplete
)

type ConversationRequest struct {
	ID             ConversationRequestID `modelg:"pk,computed"`
	ConversationID ConversationID        `modelg:"immutable"`
	Request        serializable.Value
	Status         ConversationRequestStatus
	Tags           []*common.Tag `modelg:"immutable,converter:json"`
	CreatedAt      time.Time     `modelg:"computed"`
	UpdatedAt      time.Time     `modelg:"computed"`
}

type RequestWindowRow struct {
	RequestID      ConversationRequestID
	ConversationID ConversationID
	MeshVersionID  string
	CreatedAt      time.Time
}

type RequestWindowParams struct {
	MeshID       string
	StartTime    time.Time
	EndTime      time.Time
	Cursor       optional.Optional[int64]
	Limit        int
	ExcludedTags optional.Optional[[]*common.Tag] `modelg:"converter:json"`
}

// HasExcludedTags reports whether the caller supplied a non-empty tag filter.
func (p *RequestWindowParams) HasExcludedTags() bool {
	return p.ExcludedTags.HasValue() && len(p.ExcludedTags.Value()) > 0
}

type RequestIDRow struct {
	ID ConversationRequestID
}

type conversationRequestQueries interface {
	FindRequestIDsByStatus(ctx context.Context, status ConversationRequestStatus) ([]RequestIDRow, error)
	FindRequestsByWindow(ctx context.Context, params *RequestWindowParams) (common.PagedRowSet[RequestWindowRow, int64], error)
	FindConversationRequestsByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationRequest, error)
	getConversationRequest(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, forUpdate LockMode) (*ConversationRequest, error)
	SetRequestStatus(ctx context.Context, requestID ConversationRequestID, status ConversationRequestStatus) error
}

type ConversationRequestOutput struct {
	ID          ConversationRequestOutputID                    `modelg:"pk,computed"`
	RequestID   ConversationRequestID                          `modelg:"immutable"`
	ItemType    conversation.RequestOutputType                 `modelg:"immutable"`
	Data        serializable.Value                             `modelg:"immutable"`
	ResumeToken serializable.Value                             `modelg:"immutable"`
	InReplyTo   optional.Optional[ConversationRequestOutputID] `modelg:"immutable"`
	CreatedAt   time.Time                                      `modelg:"computed"`
}

type conversationRequestOutputQueries interface {
	CreateConversationRequestOutput(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, itemType conversation.RequestOutputType, data serializable.Value, resumeToken serializable.Value, inReplyTo optional.Optional[ConversationRequestOutputID]) (*ConversationRequestOutput, error)
	FindConversationRequestOutputsForRequestID(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, afterID ConversationRequestOutputID) ([]*ConversationRequestOutput, error)
	FindConversationRequestOutput(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, outputID ConversationRequestOutputID) (*ConversationRequestOutput, error)
	FindLatestConversationRequestOutput(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID) (*ConversationRequestOutput, error)
}

type ConversationAttachment struct {
	ID             ConversationAttachmentID `modelg:"pk,computed"`
	ConversationID ConversationID           `modelg:"immutable"`
	AttachmentID   string                   `modelg:"immutable"`
	Data           serializable.Value
	CreatedAt      time.Time `modelg:"computed"`
	UpdatedAt      time.Time `modelg:"computed"`
}

type conversationAttachmentQueries interface {
	CreateOrUpdateConversationAttachment(ctx context.Context, conversationID ConversationID, attachmentID string, data serializable.Value) error
	getConversationAttachmentForUpdate(ctx context.Context, conversationID ConversationID, attachmentID string, forUpdate LockMode) (*ConversationAttachment, error)
}

type ConversationRequestAttachment struct {
	ID           ConversationRequestAttachmentID `modelg:"pk,computed"`
	RequestID    ConversationRequestID           `modelg:"immutable"`
	AttachmentID string                          `modelg:"immutable"`
	Data         serializable.Value
	CreatedAt    time.Time `modelg:"computed"`
	UpdatedAt    time.Time `modelg:"computed"`
}

type conversationRequestAttachmentQueries interface {
	CreateOrUpdateConversationRequestAttachment(ctx context.Context, requestID ConversationRequestID, attachmentID string, data serializable.Value) error
	getConversationRequestAttachmentForUpdate(ctx context.Context, requestID ConversationRequestID, attachmentID string, forUpdate LockMode) (*ConversationRequestAttachment, error)
}

type LockMode int

const (
	LockModeNone LockMode = iota
	LockModeForShare
	LockModeForUpdate
)

func (m LockMode) SQLText(mode string) string {
	switch m {
	case LockModeNone:
		return ""
	case LockModeForShare:
		return "FOR SHARE"
	case LockModeForUpdate:
		return "FOR UPDATE"
	}
	panic("invalid lock mode")
}

// A ConversationResource is an MCP resource in a conversation, such as one a
// tool returned or a file attached to a request. It never changes once it is
// written: the agent's prompt shows it, and a resource that changed would
// change prompts already sent.
type ConversationResource struct {
	ID             ConversationResourceID `modelg:"pk,computed"`
	ConversationID ConversationID         `modelg:"immutable"`
	// Handle is how the agent refers to the resource, such as r1.
	Handle string `modelg:"immutable"`
	// Source is where the resource can be read from: an MCP connection, or
	// asset for a resource mesh made.
	Source      string            `modelg:"immutable"`
	URI         string            `modelg:"immutable"`
	Name        string            `modelg:"immutable"`
	Description string            `modelg:"immutable"`
	MimeType    string            `modelg:"immutable"`
	Meta        serializable.VMap `modelg:"immutable"`
	CreatedAt   time.Time         `modelg:"computed"`
}

type conversationResourceQueries interface {
	FindConversationResourcesByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationResource, error)
	FindConversationResourceBySourceAndURI(ctx context.Context, conversationID ConversationID, source string, uri string) ([]*ConversationResource, error)
}

type Checkpoint struct {
	ID             CheckpointID               `modelg:"pk,computed"`
	ConversationID ConversationID             `modelg:"immutable"`
	NodeID         string                     `modelg:"immutable"`
	NodeState      serializable.Value         `modelg:"immutable"`
	ResponseLinks  []*checkpoint.ResponseLink `modelg:"immutable,converter:json"`
	CreatedAt      time.Time                  `modelg:"computed"`
}

type checkpointQueries interface {
	FindCheckpoint(ctx context.Context, conversationID ConversationID, checkpointID CheckpointID) (*Checkpoint, error)
}

type CheckpointAction struct {
	ID           CheckpointActionID `modelg:"pk,computed"`
	CheckpointID CheckpointID       `modelg:"immutable"`
	ActionID     string             `modelg:"immutable"`
	Status       checkpoint.ActionStatus
	ActionType   checkpoint.ActionType `modelg:"immutable"`
	Target       serializable.Value    `modelg:"immutable"`
	Input        serializable.Value    `modelg:"immutable"`
	Results      serializable.VList
	IsError      bool
	CreatedAt    time.Time `modelg:"computed"`
	UpdatedAt    time.Time `modelg:"computed"`
}

type checkpointActionQueries interface {
	FindCheckpointActionsByCheckpoint(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointAction, error)
	completeCheckpointAction(ctx context.Context, checkpointID CheckpointID, actionID string, results serializable.VList, isError bool) error
	getPendingCount(ctx context.Context, checkpointID CheckpointID) (int, error)
}

type CompleteCheckpointActionResult struct {
	PendingCount int
}

type ConversationTask struct {
	ID             ConversationTaskID
	ConversationID ConversationID
	ToolID         string
	Input          serializable.VMap
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type conversationTaskQueries interface {
}

type Asset struct {
	ID            AssetID `modelg:"pk,computed"`
	ExposeToModel bool
	Size          int64
	Filename      string
	ContentType   string
	Data          []byte
	CreatedAt     time.Time `modelg:"computed"`
}

type AssetInfo struct {
	ID            AssetID
	ExposeToModel bool
	Size          int64
	Filename      string
	ContentType   string
}
type assetQueries interface {
	GetAssetInfo(ctx context.Context, id AssetID) (*AssetInfo, error)
	GetAssetData(ctx context.Context, id AssetID) ([]byte, error)
	DeleteAsset(ctx context.Context, id AssetID) error
}

// WorkspaceKV is one row in the per-workspaces KV table. Namespace encodes
// the owning workspaces and (for conversation-scoped workspaces) the
// conversation: "mb-g/{workspaces_id}" or "mb-c/{conv_id}/{workspace_id}".
// Built by the workspaces package; callers never construct it directly.
type WorkspaceKV struct {
	Namespace string `modelg:"immutable"`
	Key       string `modelg:"immutable"`
	Value     string
	UpdatedAt time.Time `modelg:"computed"`
}

type workspaceKvQueries interface {
	Upsert(ctx context.Context, namespace string, key string, value string) error
	Get(ctx context.Context, namespace string, key string) ([]byte, error)
	Delete(ctx context.Context, namespace string, key string) error
	ListWithPrefix(ctx context.Context, namespace string, prefix string) ([]string, error)
	DeleteByNamespacePrefix(ctx context.Context, namespacePrefix string) error
}

type NotificationChannel struct {
	ID         NotificationChannelID `modelg:"pk,computed"`
	ExternalID string                `modelg:"immutable"`
	LastOffset int64
}

type notificationChannelQueries interface {
	CreateNotificationChannelIfAbsent(ctx context.Context, externalID string) (sql.Result, error)
	GetNotificationChannelByExternalID(ctx context.Context, externalID string) (*NotificationChannel, error)
	IncrementNotificationChannelLastOffset(ctx context.Context, id NotificationChannelID) (int64, error)
}

type NotificationChannelQueue struct {
	NotificationChannelID     NotificationChannelID
	NotificationChannelOffset int64
	RequestOutputID           ConversationRequestOutputID
}

type NotificationChannelOutput struct {
	NotificationChannelOffset int64
	OutputID                  ConversationRequestOutputID
	ItemType                  conversation.RequestOutputType
	Data                      serializable.Value
	InReplyTo                 optional.Optional[ConversationRequestOutputID]
	ConversationID            ConversationID
	ConversationExternalID    optional.Optional[string]
	RequestID                 ConversationRequestID
}

type notificationChannelQueueQueries interface {
	CreateNotificationChannelQueueEntry(ctx context.Context, notificationChannelID NotificationChannelID, notificationChannelOffset int64, requestOutputID ConversationRequestOutputID) error
	FindNotificationChannelOutputs(ctx context.Context, notificationChannelID NotificationChannelID, afterOffset int64, limit int) ([]*NotificationChannelOutput, error)
}
