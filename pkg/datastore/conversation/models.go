package conversation

import (
	"context"
	"database/sql"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

//go:generate go run github.com/partite-ai/modelg/cmd/modelg

type ConversationID = common.EntityID[Conversation]
type ConversationRequestID = common.EntityID[ConversationRequest]
type ConversationRequestOutputID = common.EntityID[ConversationRequestOutput]
type ConversationAttachmentID = common.EntityID[ConversationAttachment]
type ConversationRequestAttachmentID = common.EntityID[ConversationRequestAttachment]
type ConversationArtifactID = common.EntityID[ConversationArtifact]
type MemoryValueID = common.EntityID[MemoryValue]
type MemorySnapshotID = common.EntityID[MemorySnapshot]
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
	common.RegisterIDType[ConversationArtifact]("rart")
	common.RegisterIDType[MemoryValue]("rmem")
	common.RegisterIDType[MemorySnapshot]("rmsn")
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
	CreatedAt             time.Time                                `modelg:"computed"`
	UpdatedAt             time.Time                                `modelg:"computed"`
}

type conversationQueries interface {
	GetConversation(ctx context.Context, id ConversationID) (*Conversation, error)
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

type DailyMeshVersionRequestCount struct {
	MeshVersionID string
	Day           time.Time
	RequestCount  int
}

type conversationRequestQueries interface {
	FindConversationRequestsByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationRequest, error)
	getConversationRequest(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, forUpdate LockMode) (*ConversationRequest, error)
	ListDailyMeshVersionRequestCounts(ctx context.Context, meshID string, start time.Time, end time.Time) ([]*DailyMeshVersionRequestCount, error)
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

type ConversationArtifact struct {
	ID                 ConversationArtifactID           `modelg:"pk,computed"`
	HandleID           string                           `modelg:"computed"`
	ConversationID     ConversationID                   `modelg:"immutable"`
	URL                string                           `modelg:"immutable"`
	MimeType           string                           `modelg:"immutable"`
	PromptInstructions string                           `modelg:"immutable"`
	Metadata           serializable.VMap                `modelg:"immutable"`
	Operations         []*ConversationArtifactOperation `modelg:"immutable,converter:json"`
	CreatedAt          time.Time                        `modelg:"computed"`
	UpdatedAt          time.Time                        `modelg:"computed"`
}

type conversationArtifactQueries interface {
	FindConversationArtifactsByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationArtifact, error)
	DeleteConversationArtifactByHandleID(ctx context.Context, conversationID ConversationID, handleID string) error
}

type ConversationArtifactOperation struct {
	URL         string
	Name        string
	Description string
	InputSchema map[string]any
}

type MemoryValue struct {
	ID             MemoryValueID  `modelg:"pk,computed"`
	ConversationID ConversationID `modelg:"immutable"`
	Scope          memory.Scope   `modelg:"immutable"`
	Key            string         `modelg:"immutable"`
	Value          serializable.Value
	CreatedAt      time.Time `modelg:"computed"`
	UpdatedAt      time.Time `modelg:"computed"`
}

type memoryValueQueries interface {
	FindMemoryValueInConversation(ctx context.Context, conversationID ConversationID, scope memory.Scope, key string) (serializable.Value, error)
	UpsertMemoryValue(ctx context.Context, memoryValue *MemoryValueCreateParams) error
	ClearMemoryValueInConversation(ctx context.Context, conversationID ConversationID, scope memory.Scope, key string) error
}

type MemorySnapshot struct {
	ID        MemorySnapshotID `modelg:"pk,computed"`
	Data      optional.Optional[string]
	CreatedAt time.Time `modelg:"computed"`
	UpdatedAt time.Time `modelg:"computed"`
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
