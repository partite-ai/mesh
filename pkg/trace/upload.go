package trace

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
)

// An Upload is rows of one trace that a mesh with cloud config sends to the
// cloud. Trace is set in the upload that starts the trace in the cloud.
// UploadKey identifies the upload, so the cloud can tell when it is sent
// again.
type Upload struct {
	UploadKey      string       `json:"upload_key"`
	ConversationID string       `json:"conversation_id"`
	Trace          *UploadTrace `json:"trace,omitempty"`
	Rows           []UploadRow  `json:"rows"`
}

// An UploadTrace starts a trace. It names its snapshot by hash, and has the
// snapshot only when the cloud doesn't.
type UploadTrace struct {
	CreatedAt    time.Time       `json:"created_at"`
	SnapshotHash string          `json:"snapshot_hash"`
	Snapshot     json.RawMessage `json:"snapshot,omitempty"`
}

// An UploadRow is one row of an Upload. One of its fields is set.
type UploadRow struct {
	Request       *UploadRequest       `json:"request,omitempty"`
	RequestStatus *UploadRequestStatus `json:"request_status,omitempty"`
	Hop           *UploadHop           `json:"hop,omitempty"`
	Message       *UploadMessage       `json:"message,omitempty"`
	Model         *UploadModel         `json:"model,omitempty"`
}

// An UploadRef refers to an uploaded row of a T: by its index, to a row
// earlier in the same upload, or by the ID the cloud gave it, to a row sent
// before.
type UploadRef[T any] struct {
	Row *int                `json:"row,omitempty"`
	ID  common.EncodedID[T] `json:"id,omitempty"`
}

type UploadRequest struct {
	CreatedAt             time.Time `json:"created_at"`
	ConversationRequestID string    `json:"conversation_request_id"`
}

type UploadRequestStatus struct {
	Request    UploadRef[trace.TraceRequest] `json:"request"`
	Status     string                        `json:"status"`
	StatusData json.RawMessage               `json:"status_data,omitempty"`
}

type UploadHop struct {
	CreatedAt time.Time                     `json:"created_at"`
	Request   UploadRef[trace.TraceRequest] `json:"request"`
	Parent    *UploadRef[trace.TraceHop]    `json:"parent,omitempty"`
	LinkID    string                        `json:"link_id"`
	ActionID  string                        `json:"action_id"`
}

type UploadMessage struct {
	CreatedAt    time.Time                 `json:"created_at"`
	Hop          UploadRef[trace.TraceHop] `json:"hop"`
	Role         string                    `json:"role"`
	Parts        json.RawMessage           `json:"parts"`
	IsError      bool                      `json:"is_error"`
	ErrorMessage optional.Optional[string] `json:"error_message"`
}

// UploadModel is a model trace. ProviderType is model.ProviderType.Key().
type UploadModel struct {
	CreatedAt        time.Time                          `json:"created_at"`
	Message          UploadRef[trace.TraceMessage]      `json:"message"`
	ProviderType     string                             `json:"provider_type"`
	TimeStart        time.Time                          `json:"time_start"`
	TimeEnd          time.Time                          `json:"time_end"`
	TokensIn         optional.Optional[int]             `json:"tokens_in"`
	TokensOut        optional.Optional[int]             `json:"tokens_out"`
	TokensTotal      optional.Optional[int]             `json:"tokens_total"`
	TokensUncachedIn optional.Optional[int]             `json:"tokens_uncached_in"`
	TokensCacheRead  optional.Optional[int]             `json:"tokens_cache_read"`
	TokensCacheWrite optional.Optional[int]             `json:"tokens_cache_write"`
	TokensReasoning  optional.Optional[int]             `json:"tokens_reasoning"`
	CostTotal        optional.Optional[float64]         `json:"cost_total"`
	ModelName        optional.Optional[string]          `json:"model_name"`
	Config           optional.Optional[json.RawMessage] `json:"config"`
	Usage            optional.Optional[json.RawMessage] `json:"usage"`
	Metadata         optional.Optional[json.RawMessage] `json:"metadata"`
	CostBreakdown    optional.Optional[json.RawMessage] `json:"cost_breakdown"`
}

// An UploadRefusal is the cloud's answer to an upload it can't apply. Row is
// the index of the row it refused, when one row is the reason.
type UploadRefusal struct {
	Message string `json:"message"`
	Row     *int   `json:"row,omitempty"`
}

// An UploadRowError is the error of an upload that fails on one of its rows.
// Err wraps ErrInvalidUpload when the cloud can't apply the row.
type UploadRowError struct {
	Row int
	Err error
}

func (e *UploadRowError) Error() string {
	return fmt.Sprintf("row %d: %v", e.Row, e.Err)
}

func (e *UploadRowError) Unwrap() error {
	return e.Err
}

// An UploadResult is the cloud's answer to an Upload. IDs has, for each row,
// the ID the cloud gave it if it is a request, hop or message, and is empty
// for other rows.
type UploadResult struct {
	IDs []string `json:"ids"`
}

var (
	// ErrTraceGone is the error of an upload when the cloud has no trace for
	// the conversation, and the upload doesn't start one.
	ErrTraceGone = errors.New("trace upload: the cloud has no trace for the conversation")

	// ErrSnapshotMissing is the error of an upload that starts a trace and
	// names a snapshot the cloud doesn't have, without sending the snapshot.
	ErrSnapshotMissing = errors.New("trace upload: the cloud doesn't have the trace's snapshot")

	// ErrInvalidUpload is the error of an upload the cloud can't apply, such
	// as one that refers to a row of another trace.
	ErrInvalidUpload = errors.New("trace upload: invalid upload")

	// ErrUploadTooLarge is the error of an upload larger than the cloud takes.
	ErrUploadTooLarge = errors.New("trace upload: too large for the cloud")
)
