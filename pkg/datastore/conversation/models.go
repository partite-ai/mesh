package conversation

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/partite-ai/modelg"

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
type ConversationResourceID = common.EntityID[ConversationResource]
type CheckpointID = common.EntityID[Checkpoint]
type CheckpointActionID = common.EntityID[CheckpointAction]
type WorkItemID = common.EntityID[WorkItem]
type ConversationTaskID = common.EntityID[ConversationTask]
type AssetID = common.EntityID[Asset]
type BlobID = common.EntityID[Blob]

type EncodedConversationID = common.EncodedID[Conversation]
type EncodedConversationRequestID = common.EncodedID[ConversationRequest]
type EncodedConversationRequestOutputID = common.EncodedID[ConversationRequestOutput]
type EncodedConversationAttachmentID = common.EncodedID[ConversationAttachment]
type EncodedConversationResourceID = common.EncodedID[ConversationResource]
type EncodedCheckpointID = common.EncodedID[Checkpoint]
type EncodedCheckpointActionID = common.EncodedID[CheckpointAction]
type EncodedWorkItemID = common.EncodedID[WorkItem]
type EncodedConversationTaskID = common.EncodedID[ConversationTask]
type EncodedAssetID = common.EncodedID[Asset]
type EncodedBlobID = common.EncodedID[Blob]

// ConversationPendingDeleteID is internal only.
type ConversationPendingDeleteID = common.EntityID[ConversationPendingDelete]

type EncodedConversationPendingDeleteID = common.EncodedID[ConversationPendingDelete]

// BoundaryDecisionID is internal only: a decision is looked up by its
// DecisionID.
type BoundaryDecisionID = common.EntityID[BoundaryDecision]

type EncodedBoundaryDecisionID = common.EncodedID[BoundaryDecision]

// NotificationChannelID is internal only. The type is never registered with
// RegisterIDType, so ExternalRepresentation panics — a deliberate tripwire
// against serializing it.
type NotificationChannelID = common.EntityID[NotificationChannel]

type EncodedNotificationChannelID = common.EncodedID[NotificationChannel]

// NotificationChannelOutputID is the external id of an output on a
// notification channel. The encoded value is the channel offset: ordered
// and unique per channel, not a row id.
type NotificationChannelOutputID = common.EntityID[NotificationChannelOutput]

type EncodedNotificationChannelOutputID = common.EncodedID[NotificationChannelOutput]

func init() {
	common.RegisterIDType[Conversation]("rcnv")
	common.RegisterIDType[ConversationRequest]("rreq")
	common.RegisterIDType[ConversationRequestOutput]("rrqo")
	common.RegisterIDType[ConversationAttachment]("ratc")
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

	// OwnerAccessPointID, OwnerIssuer and OwnerSubject name the caller that
	// created the conversation through an access point. They are unset for a
	// conversation created any other way.
	OwnerAccessPointID optional.Optional[string] `modelg:"immutable"`
	OwnerIssuer        optional.Optional[string] `modelg:"immutable"`
	OwnerSubject       optional.Optional[string] `modelg:"immutable"`

	// RouteID is the route the conversation was started through, if any.
	RouteID optional.Optional[string] `modelg:"immutable"`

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

	// LastActivityAt is when the conversation was started, or a request or an
	// output of a request was last added to it.
	LastActivityAt time.Time `modelg:"computed"`
}

type conversationQueries interface {
	GetConversation(ctx context.Context, id ConversationID) (*Conversation, error)
	IncrementConversationLastTurnSequence(ctx context.Context, id ConversationID) (int64, error)
	IncrementConversationLastResourceNumber(ctx context.Context, id ConversationID) (int64, error)
	GetConversationByExternalID(ctx context.Context, externalID string) (*Conversation, error)
	FindIdleConversationIDs(ctx context.Context, idleSince time.Time, limit int) ([]ConversationID, error)
	deleteConversations(ctx context.Context, ids modelg.InValues) ([]ConversationID, error)
}

// ConversationPendingDelete is a deleted conversation whose workspace data is
// still to be removed. A trigger queues each conversation deleted.
type ConversationPendingDelete struct {
	ID             ConversationPendingDeleteID `modelg:"pk,computed"`
	ConversationID ConversationID              `modelg:"immutable"`
	EnqueuedAt     time.Time                   `modelg:"computed"`
	LastAttemptAt  optional.Optional[time.Time]
	Attempts       int
	LastError      optional.Optional[string]
}

type conversationPendingDeleteQueries interface {
	ClaimConversationPendingDeletes(ctx context.Context, retryAfter time.Time, maxAttempts int, limit int) ([]*ConversationPendingDelete, error)
	MarkConversationPendingDeleteFailed(ctx context.Context, id ConversationPendingDeleteID, lastError string) error
}

type ConversationRequestStatus int

const (
	ConversationRequestStatusActive ConversationRequestStatus = iota + 1
	ConversationRequestStatusCancelled
	ConversationRequestComplete
	ConversationRequestStatusFailed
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

type conversationRequestQueries interface {
	findConversationRequestsByIDs(ctx context.Context, conversationID ConversationID, requestIDs modelg.InValues) ([]*ConversationRequest, error)
	FindRequestsByWindow(ctx context.Context, params *RequestWindowParams) (common.PagedRowSet[RequestWindowRow, int64], error)
	FindConversationRequestsByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationRequest, error)
	FindConversationRequestsAfter(ctx context.Context, conversationID ConversationID, afterID ConversationRequestID, limit int) ([]*ConversationRequest, error)
	findRequestsOfConversationsWithStatus(ctx context.Context, conversationIDs modelg.InValues, status ConversationRequestStatus, forUpdate LockMode) ([]*RequestOfConversation, error)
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
	findRequestStatusOutputs(ctx context.Context, requestIDs modelg.InValues, openTaskLimit int) ([]*ConversationRequestOutput, error)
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

// RequestOfConversation is a request and the conversation it was made in.
type RequestOfConversation struct {
	ID             ConversationRequestID
	ConversationID ConversationID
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

// A ConversationResource is a resource in a conversation: a file attached to a
// request, an image a tool returned, a server resource, or what a read
// returned. It never changes once it is written: the agent's prompt shows it,
// and a resource that changed would change prompts already sent.
type ConversationResource struct {
	ID             ConversationResourceID `modelg:"pk,computed"`
	ConversationID ConversationID         `modelg:"immutable"`
	// Handle is how the agent refers to the resource, such as r1.
	Handle string `modelg:"immutable"`
	// Kind is the kind of resource, as resource.Kind names it.
	Kind string `modelg:"immutable"`
	// Source is the MCP connection of a resource a server returned, as
	// mcp://<connection>. It is asset for a file stored before resources had
	// kinds, and empty otherwise.
	Source      string            `modelg:"immutable"`
	URI         string            `modelg:"immutable"`
	Name        string            `modelg:"immutable"`
	Description string            `modelg:"immutable"`
	MimeType    string            `modelg:"immutable"`
	Meta        serializable.VMap `modelg:"immutable"`
	// AssetID is the asset that holds the content, for a kind whose content
	// mesh has. It is what keeps the asset from being deleted.
	AssetID optional.Optional[AssetID] `modelg:"immutable"`
	// Size is the size a server gave for a link.
	Size optional.Optional[int64] `modelg:"immutable"`
	// LastModified is when the server last changed an embedded resource.
	LastModified optional.Optional[time.Time] `modelg:"immutable"`
	UserOnly     bool                         `modelg:"immutable"`
	// ReadOfHandle, ReadOffset and ReadLimit are, for a read result, the
	// handle that was read and which part.
	ReadOfHandle optional.Optional[string] `modelg:"immutable"`
	ReadOffset   optional.Optional[int]    `modelg:"immutable"`
	ReadLimit    optional.Optional[int]    `modelg:"immutable"`
	CreatedAt    time.Time                 `modelg:"computed"`
}

// A ConversationResourceWithAsset is a resource and the asset it is held in.
// The asset's fields are set when the resource names an asset that is still
// stored.
type ConversationResourceWithAsset struct {
	Resource           ConversationResource `modelg:"flatten"`
	AssetExposeToModel optional.Optional[bool]
	AssetSize          optional.Optional[int64]
	AssetFilename      optional.Optional[string]
	AssetContentType   optional.Optional[string]
	AssetBlobID        optional.Optional[BlobID]
}

type conversationResourceQueries interface {
	FindConversationResourcesByConversationID(ctx context.Context, conversationID ConversationID) ([]*ConversationResource, error)
	FindConversationResourcesWithAssets(ctx context.Context, conversationID ConversationID, handles modelg.InValues) ([]*ConversationResourceWithAsset, error)
	HasConversationResources(ctx context.Context, conversationID ConversationID) (bool, error)
	FindConversationResourceArgumentMediaTypes(ctx context.Context, conversationID ConversationID) ([]string, error)
	FindConversationLinkBySourceAndURI(ctx context.Context, conversationID ConversationID, source string, uri string) ([]*ConversationResource, error)
}

// A Checkpoint is one point in a node entry. It never changes once it is
// written: a step adds a child, and what happens to its actions is written
// beside it as results and suspensions.
type Checkpoint struct {
	ID             CheckpointID               `modelg:"pk,computed"`
	ConversationID ConversationID             `modelg:"immutable"`
	RequestID      ConversationRequestID      `modelg:"immutable"`
	NodeID         string                     `modelg:"immutable"`
	ResponseLinks  []*checkpoint.ResponseLink `modelg:"immutable,converter:json"`

	// ParentID is the checkpoint the step that wrote this one was taken from.
	// At most one checkpoint has a given parent. EntryID is the first
	// checkpoint of the node entry. Both are unset for an entry checkpoint.
	ParentID optional.Optional[common.EntityID[Checkpoint]] `modelg:"immutable"`
	EntryID  optional.Optional[common.EntityID[Checkpoint]] `modelg:"immutable"`
	Depth    int                                            `modelg:"immutable"`
	Final    bool                                           `modelg:"immutable"`

	// The failure fields are set on a checkpoint that records a failed step.
	FailureError   optional.Optional[string]    `modelg:"immutable"`
	FailureRetryAt optional.Optional[time.Time] `modelg:"immutable"`
	FailureAttempt optional.Optional[int]       `modelg:"immutable"`

	CreatedAt time.Time `modelg:"computed"`
}

type CheckpointStepCount struct {
	Steps int
}

type CheckpointHistoryPart struct {
	Part serializable.Value
}

type checkpointQueries interface {
	FindCheckpoint(ctx context.Context, conversationID ConversationID, checkpointID CheckpointID) (*Checkpoint, error)
	countChildren(ctx context.Context, checkpointID CheckpointID) (int, error)
	findHistory(ctx context.Context, entryID CheckpointID, depth int) ([]*CheckpointHistoryPart, error)
	countSteps(ctx context.Context, requestID ConversationRequestID) (int, error)
}

type CheckpointPart struct {
	CheckpointID CheckpointID       `modelg:"immutable"`
	Idx          int                `modelg:"immutable"`
	Part         serializable.Value `modelg:"immutable"`
}

type checkpointPartQueries interface {
	insertCheckpointPart(ctx context.Context, checkpointID CheckpointID, idx int, part serializable.Value) error
}

type CheckpointAction struct {
	ID           CheckpointActionID    `modelg:"pk,computed"`
	CheckpointID CheckpointID          `modelg:"immutable"`
	ActionID     string                `modelg:"immutable"`
	Idx          int                   `modelg:"immutable"`
	ActionType   checkpoint.ActionType `modelg:"immutable"`
	Target       serializable.Value    `modelg:"immutable"`
	Input        serializable.Value    `modelg:"immutable"`
	CreatedAt    time.Time             `modelg:"computed"`
}

type checkpointActionQueries interface {
	FindCheckpointActionsByCheckpoint(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointAction, error)
}

// A CheckpointActionResult is what an action produced. An action has at most
// one.
type CheckpointActionResult struct {
	CheckpointID CheckpointID       `modelg:"immutable"`
	ActionID     string             `modelg:"immutable"`
	Results      serializable.VList `modelg:"immutable"`
	IsError      bool               `modelg:"immutable"`
	CreatedAt    time.Time          `modelg:"computed"`
}

type checkpointActionResultQueries interface {
	// insertCheckpointActionResult returns sql.ErrNoRows when the action
	// already has a result.
	insertCheckpointActionResult(ctx context.Context, checkpointID CheckpointID, actionID string, results serializable.VList, isError bool) (*CheckpointActionResult, error)
	findCheckpointActionResults(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointActionResult, error)
}

// A CheckpointActionSuspension records that an action waits for a response
// that arrives later. A resumed action can suspend again, so Seq numbers its
// suspensions, and it resumes from the latest. WaitName says what it waits
// for, and State is what the tool that suspended needs to resume.
type CheckpointActionSuspension struct {
	CheckpointID CheckpointID       `modelg:"immutable"`
	ActionID     string             `modelg:"immutable"`
	Seq          int                `modelg:"immutable"`
	WaitName     string             `modelg:"immutable"`
	State        serializable.Value `modelg:"immutable"`
	CreatedAt    time.Time          `modelg:"computed"`
}

type checkpointActionSuspensionQueries interface {
	// insertCheckpointActionSuspension returns sql.ErrNoRows when the action
	// already has a suspension seq.
	insertCheckpointActionSuspension(ctx context.Context, checkpointID CheckpointID, actionID string, seq int, waitName string, state serializable.Value) (*CheckpointActionSuspension, error)
	findCheckpointActionSuspensions(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointActionSuspension, error)
}

// A CheckpointActionResumeResponse is the response a suspension of an action is
// resumed with, such as a user's reply to a task. An error response holds
// what the model is told. A suspension has at most one.
type CheckpointActionResumeResponse struct {
	CheckpointID CheckpointID       `modelg:"immutable"`
	ActionID     string             `modelg:"immutable"`
	Seq          int                `modelg:"immutable"`
	Response     serializable.Value `modelg:"immutable"`
	IsError      bool               `modelg:"immutable"`
	CreatedAt    time.Time          `modelg:"computed"`
}

type checkpointActionResumeResponseQueries interface {
	// insertCheckpointActionResumeResponse returns sql.ErrNoRows when the
	// suspension already has its response.
	insertCheckpointActionResumeResponse(ctx context.Context, checkpointID CheckpointID, actionID string, seq int, response serializable.Value, isError bool) (*CheckpointActionResumeResponse, error)
	findCheckpointActionResumeResponses(ctx context.Context, checkpointID CheckpointID) ([]*CheckpointActionResumeResponse, error)
}

// A WorkItem is work scheduled on this mesh, waiting for a worker to take it.
// It is deleted once the work is done. Attempts counts the times a worker took
// it, across restarts of the process.
type WorkItem struct {
	ID             WorkItemID            `modelg:"pk,computed"`
	ConversationID ConversationID        `modelg:"immutable"`
	RequestID      ConversationRequestID `modelg:"immutable"`
	Token          serializable.Value    `modelg:"immutable"`
	NotBefore      time.Time
	Attempts       int
	CreatedAt      time.Time `modelg:"computed"`
}

type workItemQueries interface {
	InsertWorkItem(ctx context.Context, conversationID ConversationID, requestID ConversationRequestID, token serializable.Value, notBefore time.Time) error
	// ListWorkItems returns the first items in the order they come due.
	ListWorkItems(ctx context.Context, limit int) ([]*WorkItem, error)
	// TakeWorkItem counts an attempt at an item and returns it. It returns
	// sql.ErrNoRows when the item was deleted.
	TakeWorkItem(ctx context.Context, id WorkItemID) (*WorkItem, error)
	DelayWorkItem(ctx context.Context, id WorkItemID, notBefore time.Time) error
	DeleteWorkItem(ctx context.Context, id WorkItemID) error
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

// An Asset's content is kept in the blob BlobID names, which belongs to it.
// An asset belongs to the one resource that names it, which is added in the
// transaction that stores the asset, and is deleted with that resource.
type Asset struct {
	ID            AssetID `modelg:"pk,computed"`
	ExposeToModel bool
	Filename      string
	ContentType   string
	BlobID        BlobID
	CreatedAt     time.Time `modelg:"computed"`
}

// AssetInfo is an asset with the size of its content.
type AssetInfo struct {
	ID            AssetID
	ExposeToModel bool
	Filename      string
	ContentType   string
	BlobID        BlobID
	Size          int64
}

type assetQueries interface {
	CreateAsset(ctx context.Context, params *AssetCreateParams) (*Asset, error)
	GetAssetInfo(ctx context.Context, id AssetID) (*AssetInfo, error)
	DeleteAsset(ctx context.Context, id AssetID) error
}

// A Blob is the record of content an asset owns: the content itself when it
// is small, else the key it is kept under in the blob store. Deleting a blob
// with a key queues the key, as a BlobPendingDelete, for the content to be
// deleted from the blob store.
type Blob struct {
	ID        BlobID `modelg:"pk,computed"`
	Size      int64
	Data      optional.Optional[[]byte]
	BlobKey   optional.Optional[string]
	CreatedAt time.Time `modelg:"computed"`
}

// A BlobPendingDelete is a key whose content is queued to be deleted from the
// blob store.
type BlobPendingDelete struct {
	ID       int64
	BlobKey  string
	Attempts int
}

type blobQueries interface {
	createBlob(ctx context.Context, size int64, data optional.Optional[[]byte], blobKey optional.Optional[string]) (BlobID, error)
	getBlob(ctx context.Context, id BlobID) (*Blob, error)
	findBlobsPendingDelete(ctx context.Context, retryAfter time.Time, limit int) ([]*BlobPendingDelete, error)
	deleteBlobPendingDeletes(ctx context.Context, ids modelg.InValues) error
	markBlobPendingDeletesFailed(ctx context.Context, ids modelg.InValues, lastError string) error
}

// WorkspaceKV is one row in the per-workspaces KV table. Namespace encodes
// the owning workspaces and (for conversation-scoped workspaces) the
// conversation: "ws-g/{workspace_id}" or "ws-c/{conv_id}/{workspace_id}".
// WorkspaceID and ConversationID repeat those parts, so the values of a
// workspace or of a conversation can be deleted through an index.
// Built by the workspaces package; callers never construct it directly.
type WorkspaceKV struct {
	Namespace      string `modelg:"immutable"`
	Key            string `modelg:"immutable"`
	Value          string
	WorkspaceID    string                    `modelg:"immutable"`
	ConversationID optional.Optional[string] `modelg:"immutable"`
	UpdatedAt      time.Time                 `modelg:"computed"`
}

type workspaceKvQueries interface {
	Upsert(ctx context.Context, namespace string, key string, value string, workspaceID string, conversationID optional.Optional[string]) error
	Get(ctx context.Context, namespace string, key string) ([]byte, error)
	Delete(ctx context.Context, namespace string, key string) error
	ListWithPrefix(ctx context.Context, namespace string, prefix string) ([]string, error)
	DeleteGlobalByWorkspaceID(ctx context.Context, workspaceID string) error
	DeleteByConversationID(ctx context.Context, conversationID string) error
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

// BoundaryDecision is the trace of a boundary decision an admin may need to
// look up by its ID: a refusal, or what report-only rules would have refused.
type BoundaryDecision struct {
	ID         BoundaryDecisionID `modelg:"pk,computed"`
	DecisionID string             `modelg:"immutable"`
	Action     string             `modelg:"immutable"`
	Outcome    string             `modelg:"immutable"`
	Trace      json.RawMessage    `modelg:"immutable,converter:json"`
	DecidedAt  time.Time          `modelg:"immutable"`
}

type boundaryDecisionQueries interface {
	CreateBoundaryDecision(ctx context.Context, decisionID string, action string, outcome string, trace json.RawMessage, decidedAt time.Time) error
	GetBoundaryDecision(ctx context.Context, decisionID string) (*BoundaryDecision, error)
}
