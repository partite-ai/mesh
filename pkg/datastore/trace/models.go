package trace

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/modelg"
	"github.com/partite-ai/optional"
)

//go:generate go run github.com/partite-ai/modelg/cmd/modelg

type TraceID = common.EntityID[Trace]
type TraceSnapshotID = common.EntityID[TraceSnapshot]
type TraceRequestID = common.EntityID[TraceRequest]
type TraceHopID = common.EntityID[TraceHop]
type TraceMessageID = common.EntityID[TraceMessage]
type TraceModelID = common.EntityID[TraceModel]
type TraceHopCheckpointID = common.EntityID[TraceHopCheckpoint]

func init() {
	common.RegisterIDType[Trace]("ttrc")
	common.RegisterIDType[TraceSnapshot]("tsnp")
	common.RegisterIDType[TraceRequest]("treq")
	common.RegisterIDType[TraceHop]("thop")
	common.RegisterIDType[TraceMessage]("tmsg")
	common.RegisterIDType[TraceModel]("tmdl")

}

type Trace struct {
	ID             TraceID         `modelg:"pk,computed"`
	ConversationID string          `modelg:"immutable"`
	SnapshotID     TraceSnapshotID `modelg:"immutable"`
	CreatedAt      time.Time       `modelg:"computed"`

	// LastActivityAt is when the trace was started, or a request was last
	// added to it.
	LastActivityAt time.Time `modelg:"computed"`
}

// TraceCreateParams defines parameters for creating a new trace
type TraceCreateParams struct {
	ConversationID string
	SnapshotID     TraceSnapshotID
}

type traceQueries interface {
	CreateTrace(ctx context.Context, params *TraceCreateParams) (*Trace, error)
	// The request ID lists hold external conversation.RequestIDs. A list that is set must not be empty:
	// it would render as IN () or NOT IN ().
	FindAllTraces(ctx context.Context, page *common.OrderByPageSearchParameters[string, SortColumn], meshID optional.Optional[configuration.MeshID], meshVersionID optional.Optional[configuration.MeshVersionID], createdAfter optional.Optional[time.Time], createdBefore optional.Optional[time.Time], conversationRequestIDs optional.Optional[modelg.InValues], excludedConversationRequestIDs optional.Optional[modelg.InValues]) (common.PagedRowSet[Trace, string], error)
	FindAllTracesCount(ctx context.Context, query optional.Optional[string], meshID optional.Optional[configuration.MeshID], meshVersionID optional.Optional[configuration.MeshVersionID], createdAfter optional.Optional[time.Time], createdBefore optional.Optional[time.Time], conversationRequestIDs optional.Optional[modelg.InValues], excludedConversationRequestIDs optional.Optional[modelg.InValues]) (int, error)
	DeleteTrace(ctx context.Context, traceID TraceID) error
	FindTraceByConversationID(ctx context.Context, conversationID string) (*Trace, error)
	FindTraceByID(ctx context.Context, traceID TraceID) (*Trace, error)
	DeleteIdleTraces(ctx context.Context, idleSince time.Time, limit int) (sql.Result, error)
}

// TraceRequest represents a user request in a trace
type TraceRequest struct {
	ID                    TraceRequestID         `modelg:"pk,computed"`
	TraceID               TraceID                `modelg:"immutable"`
	Ordinal               int                    `modelg:"immutable"`
	ConversationRequestID conversation.RequestID `modelg:"immutable"`
	CreatedAt             time.Time              `modelg:"computed"`

	// Status is how the request ended, as the mesh reported it. It is active
	// until then, and unset for a trace recorded before status was kept.
	Status optional.Optional[TraceRequestStatus]

	// StatusData is the final output of a cancelled request.
	StatusData serializable.Value
}

// TraceRequestStatus is the state of the request a trace records.
type TraceRequestStatus string

const (
	TraceRequestStatusActive    TraceRequestStatus = "active"
	TraceRequestStatusComplete  TraceRequestStatus = "complete"
	TraceRequestStatusCancelled TraceRequestStatus = "cancelled"
)

// TraceRequestCreateParams defines parameters for creating a new trace request
type TraceRequestCreateParams struct {
	TraceID               TraceID
	ConversationRequestID conversation.RequestID
}

type TraceRequestLookupParams struct{ RequestIDs modelg.InValues }

// TraceRequestSnapshotRow contains request mappings and retained version metadata.
type TraceRequestSnapshotRow struct {
	ConversationRequestID string
	ConversationID        string
	TraceRequestID        TraceRequestID
	MeshID                configuration.MeshID
	MeshVersionID         configuration.MeshVersionID
	MeshVersionOrdinal    int
}

type traceRequestQueries interface {
	FindTraceRequestsByConversationRequestIDs(ctx context.Context, params *TraceRequestLookupParams) ([]TraceRequestSnapshotRow, error)
	CreateTraceRequest(ctx context.Context, params *TraceRequestCreateParams) (*TraceRequest, error)
	FindByConversationRequestID(ctx context.Context, conversationRequestID conversation.RequestID) (*TraceRequest, error)
	FindByID(ctx context.Context, id TraceRequestID) (*TraceRequest, error)
	FindByTraceID(ctx context.Context, traceID TraceID) ([]*TraceRequest, error)
	SetTraceRequestStatus(ctx context.Context, conversationRequestID conversation.RequestID, status optional.Optional[TraceRequestStatus], statusData serializable.Value) error
}

// TraceHop represents a step in the processing of a request
type TraceHop struct {
	ID             TraceHopID                    `modelg:"pk,computed"`
	ParentID       optional.Optional[TraceHopID] `modelg:"immutable"`
	Ordinal        int                           `modelg:"immutable"`
	TraceRequestID TraceRequestID                `modelg:"immutable"`
	LinkID         string                        `modelg:"immutable"`
	ActionID       string                        `modelg:"immutable"`
	CreatedAt      time.Time                     `modelg:"computed"`
}

// TraceHopCreateParams defines parameters for creating a new trace hop
type TraceHopCreateParams struct {
	ParentID       optional.Optional[TraceHopID]
	LinkID         string
	ActionID       string
	TraceRequestID TraceRequestID
}

type traceHopQueries interface {
	CreateTraceHop(ctx context.Context, params *TraceHopCreateParams) (*TraceHop, error)
	FindByTraceRequestID(ctx context.Context, traceRequestID TraceRequestID) ([]*TraceHop, error)
	FindByID(ctx context.Context, id TraceHopID) (*TraceHop, error)
	FindByParentID(ctx context.Context, parentID TraceHopID) ([]*TraceHop, error)
	FindRootHopByTraceRequestID(ctx context.Context, traceRequestID TraceRequestID) (*TraceHop, error)
	FindInputHopID(ctx context.Context, traceRequestID TraceRequestID) (*string, error)
	FetchRootHopsByTraceRequestIDs(ctx context.Context, traceRequestIDs modelg.InValues) ([]*TraceHop, error)
	FindByTraceID(ctx context.Context, traceID TraceID) ([]*TraceHop, error)
}

// TraceUser represents a "user" message in a trace hop
type TraceMessage struct {
	ID           TraceMessageID            `modelg:"pk,computed"`
	HopID        TraceHopID                `modelg:"immutable"`
	Ordinal      int                       `modelg:"immutable"`
	MessageRole  TraceRole                 `modelg:"immutable"`
	MessageParts serializable.Value        `modelg:"immutable"`
	IsError      bool                      `modelg:"immutable"`
	ErrorMessage optional.Optional[string] `modelg:"immutable"`
	CreatedAt    time.Time                 `modelg:"computed"`
}

// TraceUserCreateParams defines parameters for creating a new trace user input
type TraceMessageCreateParams struct {
	HopID        TraceHopID
	MessageParts serializable.Value
	MessageRole  TraceRole
	IsError      bool
	ErrorMessage optional.Optional[string]
}

type traceMessageQueries interface {
	CreateTraceMessage(ctx context.Context, params *TraceMessageCreateParams) (*TraceMessage, error)
	FindByHopID(ctx context.Context, hopID TraceHopID) ([]*TraceMessage, error)
	FindByTraceID(ctx context.Context, traceID TraceID) ([]*TraceMessage, error)
}

type TraceModel struct {
	ID               TraceModelID                       `modelg:"pk,computed"`
	TraceMessageID   TraceMessageID                     `modelg:"immutable"`
	TimeStart        time.Time                          `modelg:"immutable"`
	TimeEnd          time.Time                          `modelg:"immutable"`
	ProviderType     configuration.ModelProviderType    `modelg:"computed"`
	TokensIn         optional.Optional[int]             `modelg:"immutable"`
	TokensOut        optional.Optional[int]             `modelg:"immutable"`
	ModelName        optional.Optional[string]          `modelg:"immutable"`
	Config           optional.Optional[json.RawMessage] `modelg:"immutable,converter:json"`
	Usage            optional.Optional[json.RawMessage] `modelg:"immutable,converter:json"`
	TokensTotal      optional.Optional[int]             `modelg:"immutable"`
	TokensUncachedIn optional.Optional[int]             `modelg:"immutable"`
	TokensCacheRead  optional.Optional[int]             `modelg:"immutable"`
	TokensCacheWrite optional.Optional[int]             `modelg:"immutable"`
	TokensReasoning  optional.Optional[int]             `modelg:"immutable"`
	CostTotal        optional.Optional[float64]         `modelg:"immutable"`
	Metadata         optional.Optional[json.RawMessage] `modelg:"immutable,converter:json"`
	CostBreakdown    optional.Optional[json.RawMessage] `modelg:"immutable,converter:json"`
	CreatedAt        time.Time                          `modelg:"computed"`
}

type TraceModelCreateParams struct {
	TraceMessageID   TraceMessageID
	ProviderType     configuration.ModelProviderType
	TimeStart        time.Time
	TimeEnd          time.Time
	TokensIn         optional.Optional[int]
	TokensOut        optional.Optional[int]
	ModelName        optional.Optional[string]
	Config           optional.Optional[json.RawMessage] `modelg:"converter:json"`
	Usage            optional.Optional[json.RawMessage] `modelg:"converter:json"`
	TokensTotal      optional.Optional[int]
	TokensUncachedIn optional.Optional[int]
	TokensCacheRead  optional.Optional[int]
	TokensCacheWrite optional.Optional[int]
	TokensReasoning  optional.Optional[int]
	CostTotal        optional.Optional[float64]
	Metadata         optional.Optional[json.RawMessage] `modelg:"converter:json"`
	CostBreakdown    optional.Optional[json.RawMessage] `modelg:"converter:json"`
}

type traceModelQueries interface {
	CreateTraceModel(ctx context.Context, params *TraceModelCreateParams) (*TraceModel, error)
	FindByTraceMessageID(ctx context.Context, traceMessageID TraceMessageID) (*TraceModel, error)
	FindByTraceID(ctx context.Context, traceID TraceID) ([]*TraceModel, error)
}

type TraceHopCheckpoint struct {
	ID           TraceHopCheckpointID `modelg:"pk,computed"`
	HopID        TraceHopID           `modelg:"immutable"`
	CheckpointID checkpoint.ID        `modelg:"immutable"`
	CreatedAt    time.Time            `modelg:"computed"`
}

type TraceHopCheckpointCreateParams struct {
	HopID        TraceHopID
	CheckpointID checkpoint.ID
}

type traceHopCheckpointQueries interface {
	CreateTraceHopCheckpoint(ctx context.Context, hopID TraceHopID, checkpointID checkpoint.ID) (*TraceHopCheckpoint, error)
	FindHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (*TraceHopCheckpoint, error)
}

// TraceSnapshot represents a snapshot of a mesh configuration
type TraceSnapshot struct {
	ID                 TraceSnapshotID             `modelg:"pk,computed"`
	Name               string                      `modelg:"immutable"`
	Description        optional.Optional[string]   `modelg:"immutable"`
	MeshID             configuration.MeshID        `modelg:"immutable"`
	MeshVersionID      configuration.MeshVersionID `modelg:"immutable"`
	MeshVersionOrdinal int                         `modelg:"immutable"`
	MeshConfig         json.RawMessage             `modelg:"immutable,converter:json"`
	Hash               string                      `modelg:"immutable"`
	CreatedAt          time.Time                   `modelg:"computed"`
}

// TraceSnapshotCreateParams defines parameters for creating a new mesh snapshot
type TraceSnapshotCreateParams struct {
	Name               string
	Description        optional.Optional[string]
	MeshID             configuration.MeshID
	MeshVersionID      configuration.MeshVersionID
	MeshVersionOrdinal int
	MeshConfig         json.RawMessage `modelg:"converter:json"`
	Hash               string
}

type traceSnapshotQueries interface {
	CreateSnapshot(ctx context.Context, params *TraceSnapshotCreateParams) (*TraceSnapshot, error)
	getSnapshotIDByHash(ctx context.Context, hash string, lock LockMode) (*TraceSnapshotID, error)
	GetByID(ctx context.Context, id TraceSnapshotID) (*TraceSnapshot, error)
	deleteUnusedSnapshots(ctx context.Context, lock LockMode) error
}

// LockMode is the row lock a query takes on Postgres. SQLite has a single
// writer, and takes none.
type LockMode int

const (
	LockModeNone LockMode = iota
	LockModeForKeyShare
	LockModeForUpdateSkipLocked
)

func (m LockMode) SQLText(mode string) string {
	switch m {
	case LockModeNone:
		return ""
	case LockModeForKeyShare:
		return "FOR KEY SHARE"
	case LockModeForUpdateSkipLocked:
		return "FOR UPDATE SKIP LOCKED"
	}
	panic("invalid lock mode")
}

type SortColumn int

const (
	SortColumnCreatedAt SortColumn = iota + 1
)

func (o SortColumn) SQLText(mode string) string {
	switch o {
	case SortColumnCreatedAt:
		return "(CONCAT(created_at, ':', CAST(id AS varchar)))"
	default:
		return "id"
	}
}
