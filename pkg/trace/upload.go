package trace

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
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

	// ErrSnapshotMissing is the error of an upload that starts a trace when
	// the cloud doesn't have the snapshot it names and it doesn't have the
	// snapshot either.
	ErrSnapshotMissing = errors.New("trace upload: the cloud doesn't have the trace's snapshot")

	// ErrInvalidUpload is the error of an upload the cloud can't apply, such
	// as one that refers to a row of another trace.
	ErrInvalidUpload = errors.New("trace upload: invalid upload")
)

// ApplyUpload writes upload to the trace database db, in the transaction of
// ctx: it starts the trace, when the upload starts it, and writes the rows
// with the times they were recorded. It returns the trace, and the IDs it
// gave the rows.
func ApplyUpload(ctx context.Context, db *tx.DB, upload *Upload) (trace.TraceID, *UploadResult, error) {
	p := newDBProvider(db, false)
	traceRow, err := p.traceQueries.FindTraceByConversationID(ctx, upload.ConversationID)
	if errors.Is(err, sql.ErrNoRows) {
		if upload.Trace == nil {
			return 0, nil, ErrTraceGone
		}
		traceRow, err = p.startUploadedTrace(ctx, upload.ConversationID, upload.Trace)
	}
	if err != nil {
		return 0, nil, err
	}

	result := &UploadResult{IDs: make([]string, len(upload.Rows))}
	applied := uploadedRows{
		kinds:   make([]trace.TraceUploadKind, len(upload.Rows)),
		ids:     make([]int64, len(upload.Rows)),
		inTrace: map[string]bool{},
	}
	for i, row := range upload.Rows {
		kind, id, err := p.applyUploadRow(ctx, traceRow.ID, row, &applied, i)
		if err != nil {
			return 0, nil, fmt.Errorf("row %d: %w", i, err)
		}
		applied.kinds[i], applied.ids[i] = kind, id
		switch kind {
		case trace.TraceUploadKindRequest:
			result.IDs[i] = trace.TraceRequestID(id).ExternalRepresentation()
		case trace.TraceUploadKindHop:
			result.IDs[i] = trace.TraceHopID(id).ExternalRepresentation()
		case trace.TraceUploadKindMessage:
			result.IDs[i] = trace.TraceMessageID(id).ExternalRepresentation()
		}
	}
	return traceRow.ID, result, nil
}

// uploadedRows are the kinds of the rows of an upload written so far, and the
// IDs they were given. inTrace has the kinds and IDs of rows sent before
// that the upload refers to and that are in its trace.
type uploadedRows struct {
	kinds   []trace.TraceUploadKind
	ids     []int64
	inTrace map[string]bool
}

// resolveRef returns the ID of the row ref refers to, which must be of kind:
// if it is in the upload, a row before row, and if it was sent before, a row
// of the trace traceID.
func resolveRef[T any](ctx context.Context, p *dbTraceProvider, traceID trace.TraceID, ref UploadRef[T], kind trace.TraceUploadKind, applied *uploadedRows, row int) (common.EntityID[T], error) {
	if ref.Row == nil {
		id, err := ref.ID.Decode()
		if err != nil {
			return 0, fmt.Errorf("%w: %s %q: %v", ErrInvalidUpload, kind, ref.ID, err)
		}
		checked := string(kind) + " " + string(ref.ID)
		if applied.inTrace[checked] {
			return id, nil
		}
		refTraceID, err := p.findTraceOfRow(ctx, kind, int64(id))
		if errors.Is(err, sql.ErrNoRows) || (err == nil && refTraceID != traceID) {
			return 0, fmt.Errorf("%w: %s %q isn't in the trace", ErrInvalidUpload, kind, ref.ID)
		}
		if err != nil {
			return 0, err
		}
		applied.inTrace[checked] = true
		return id, nil
	}
	n := *ref.Row
	if n < 0 || n >= row || applied.kinds[n] != kind {
		return 0, fmt.Errorf("%w: row %d isn't an earlier %s", ErrInvalidUpload, n, kind)
	}
	return common.EntityID[T](applied.ids[n]), nil
}

// findTraceOfRow returns the trace of the request, hop or message id, or
// sql.ErrNoRows if there is no such row.
func (p *dbTraceProvider) findTraceOfRow(ctx context.Context, kind trace.TraceUploadKind, id int64) (trace.TraceID, error) {
	switch kind {
	case trace.TraceUploadKindMessage:
		message, err := p.messageQueries.FindByID(ctx, trace.TraceMessageID(id))
		if err != nil {
			return 0, err
		}
		id = int64(message.HopID)
		fallthrough
	case trace.TraceUploadKindHop:
		hop, err := p.hopQueries.FindByID(ctx, trace.TraceHopID(id))
		if err != nil {
			return 0, err
		}
		id = int64(hop.TraceRequestID)
		fallthrough
	case trace.TraceUploadKindRequest:
		request, err := p.requestQueries.FindByID(ctx, trace.TraceRequestID(id))
		if err != nil {
			return 0, err
		}
		return request.TraceID, nil
	}
	return 0, fmt.Errorf("%w: a reference to a %s", ErrInvalidUpload, kind)
}

func (p *dbTraceProvider) startUploadedTrace(ctx context.Context, conversationID string, uploaded *UploadTrace) (*trace.Trace, error) {
	snapshotID, err := p.snapshotQueries.GetSnapshotIDByHash(ctx, uploaded.SnapshotHash)
	if errors.Is(err, sql.ErrNoRows) {
		var id trace.TraceSnapshotID
		id, err = p.storeUploadedSnapshot(ctx, uploaded)
		snapshotID = &id
	}
	if err != nil {
		return nil, err
	}
	return p.traceQueries.CreateTrace(ctx, &trace.TraceCreateParams{
		ConversationID: conversationID,
		SnapshotID:     *snapshotID,
		CreatedAt:      uploaded.CreatedAt,
	})
}

// storeUploadedSnapshot stores the snapshot of an upload. Its IDs must be
// this database's, since the snapshot's mesh and version are looked up by
// them.
func (p *dbTraceProvider) storeUploadedSnapshot(ctx context.Context, uploaded *UploadTrace) (trace.TraceSnapshotID, error) {
	if len(uploaded.Snapshot) == 0 {
		return 0, ErrSnapshotMissing
	}
	if hash := fmt.Sprintf("%x", sha256.Sum256(uploaded.Snapshot)); hash != uploaded.SnapshotHash {
		return 0, fmt.Errorf("%w: the snapshot's hash is %s, not %s", ErrInvalidUpload, hash, uploaded.SnapshotHash)
	}
	var snapshot MeshSnapshot
	if err := json.Unmarshal(uploaded.Snapshot, &snapshot); err != nil {
		return 0, fmt.Errorf("%w: snapshot: %v", ErrInvalidUpload, err)
	}
	if _, err := snapshot.ID.Decode(); err != nil {
		return 0, fmt.Errorf("%w: snapshot mesh %q: %v", ErrInvalidUpload, snapshot.ID, err)
	}
	if _, err := snapshot.VersionID.Decode(); err != nil {
		return 0, fmt.Errorf("%w: snapshot mesh version %q: %v", ErrInvalidUpload, snapshot.VersionID, err)
	}
	return p.storeSnapshot(ctx, &snapshot, uploaded.Snapshot)
}

func (p *dbTraceProvider) applyUploadRow(ctx context.Context, traceID trace.TraceID, row UploadRow, applied *uploadedRows, index int) (trace.TraceUploadKind, int64, error) {
	switch {
	case row.Request != nil:
		request, err := p.requestQueries.CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{
			TraceID:               traceID,
			ConversationRequestID: convoruntime.RequestID(row.Request.ConversationRequestID),
			CreatedAt:             row.Request.CreatedAt,
		})
		if err != nil {
			return "", 0, err
		}
		return trace.TraceUploadKindRequest, int64(request.ID), nil

	case row.Hop != nil:
		requestID, err := resolveRef[trace.TraceRequest](ctx, p, traceID, row.Hop.Request, trace.TraceUploadKindRequest, applied, index)
		if err != nil {
			return "", 0, err
		}
		var parentID optional.Optional[trace.TraceHopID]
		if row.Hop.Parent != nil {
			id, err := resolveRef[trace.TraceHop](ctx, p, traceID, *row.Hop.Parent, trace.TraceUploadKindHop, applied, index)
			if err != nil {
				return "", 0, err
			}
			parentID = optional.Of(id)
		}
		hop, err := p.hopQueries.CreateTraceHop(ctx, &trace.TraceHopCreateParams{
			ParentID:       parentID,
			LinkID:         row.Hop.LinkID,
			ActionID:       row.Hop.ActionID,
			TraceRequestID: requestID,
			CreatedAt:      row.Hop.CreatedAt,
		})
		if err != nil {
			return "", 0, err
		}
		return trace.TraceUploadKindHop, int64(hop.ID), nil

	case row.Message != nil:
		hopID, err := resolveRef[trace.TraceHop](ctx, p, traceID, row.Message.Hop, trace.TraceUploadKindHop, applied, index)
		if err != nil {
			return "", 0, err
		}
		role := trace.TraceRole(row.Message.Role)
		if role != trace.UserRole && role != trace.AgentRole {
			return "", 0, fmt.Errorf("%w: message role %q", ErrInvalidUpload, row.Message.Role)
		}
		parts, err := serializable.ReadValueJSON(bytes.NewReader(row.Message.Parts))
		if err != nil {
			return "", 0, fmt.Errorf("%w: message parts: %v", ErrInvalidUpload, err)
		}
		message, err := p.messageQueries.CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{
			HopID:        hopID,
			MessageRole:  role,
			MessageParts: parts,
			IsError:      row.Message.IsError,
			ErrorMessage: row.Message.ErrorMessage,
			CreatedAt:    row.Message.CreatedAt,
		})
		if err != nil {
			return "", 0, err
		}
		return trace.TraceUploadKindMessage, int64(message.ID), nil

	case row.Model != nil:
		messageID, err := resolveRef[trace.TraceMessage](ctx, p, traceID, row.Model.Message, trace.TraceUploadKindMessage, applied, index)
		if err != nil {
			return "", 0, err
		}
		// A model call that fails before it reaches a provider has no
		// provider type, which is stored as the zero value.
		providerType, _ := model.ParseProviderType(row.Model.ProviderType)
		record := &ModelTraceRecord{
			ProviderType: providerType, TraceMessageID: messageID.Encode(),
			TimeStart: row.Model.TimeStart, TimeEnd: row.Model.TimeEnd,
			TokensIn: row.Model.TokensIn, TokensOut: row.Model.TokensOut, TokensTotal: row.Model.TokensTotal,
			TokensUncachedIn: row.Model.TokensUncachedIn, TokensCacheRead: row.Model.TokensCacheRead,
			TokensCacheWrite: row.Model.TokensCacheWrite, TokensReasoning: row.Model.TokensReasoning,
			CostTotal: row.Model.CostTotal, ModelName: row.Model.ModelName,
			Config: row.Model.Config, Usage: row.Model.Usage, Metadata: row.Model.Metadata, CostBreakdown: row.Model.CostBreakdown,
		}
		if err := ValidateModelTraceRecord(record); err != nil {
			return "", 0, fmt.Errorf("%w: model trace: %v", ErrInvalidUpload, err)
		}
		created, err := p.modelTraceQueries.CreateTraceModel(ctx, modelTraceParams(messageID, record, row.Model.CreatedAt))
		if err != nil {
			return "", 0, err
		}
		return trace.TraceUploadKindModel, int64(created.ID), nil

	case row.RequestStatus != nil:
		requestID, err := resolveRef[trace.TraceRequest](ctx, p, traceID, row.RequestStatus.Request, trace.TraceUploadKindRequest, applied, index)
		if err != nil {
			return "", 0, err
		}
		status := trace.TraceRequestStatus(row.RequestStatus.Status)
		switch status {
		case trace.TraceRequestStatusActive, trace.TraceRequestStatusComplete, trace.TraceRequestStatusCancelled, trace.TraceRequestStatusFailed:
		default:
			return "", 0, fmt.Errorf("%w: request status %q", ErrInvalidUpload, row.RequestStatus.Status)
		}
		var statusData serializable.Value
		if len(row.RequestStatus.StatusData) > 0 {
			statusData, err = serializable.ReadValueJSON(bytes.NewReader(row.RequestStatus.StatusData))
			if err != nil {
				return "", 0, fmt.Errorf("%w: request status data: %v", ErrInvalidUpload, err)
			}
		}
		request, err := p.requestQueries.FindByID(ctx, requestID)
		if err != nil {
			return "", 0, err
		}
		if err := p.requestQueries.SetTraceRequestStatus(ctx, request.ConversationRequestID, optional.Of(status), statusData); err != nil {
			return "", 0, err
		}
		return trace.TraceUploadKindRequestStatus, int64(request.ID), nil
	}
	return "", 0, fmt.Errorf("%w: a row with nothing in it", ErrInvalidUpload)
}
