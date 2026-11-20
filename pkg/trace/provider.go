package trace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/conversation"
	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/checkpoint"
	convoruntime "github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// Provider is the trace-recording surface that the package's free
// functions (AddRequest, AddHop, AgentStart, …) call into. Its methods
// are unexported on purpose: it is the *internal* contract of pkg/trace,
// and only types defined here can satisfy it.
//
// dbTraceProvider writes to a trace database. MemoryProvider records in
// memory, for tests to read back.
type Provider interface {
	// startTrace ensures a trace row exists for the given conversation, on
	// the mesh version snapshot records. It is idempotent: a second call
	// against the same conversation leaves the existing trace in place rather
	// than creating a duplicate. Called from the trace.Start free function at
	// conversation-creation time so the rest of the codebase can assume the
	// trace is already there.
	startTrace(ctx context.Context, conversationID string, snapshot *MeshSnapshot) error
	createTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (EncodedTraceRequestID, error)

	// setRequestStatus records how the request ended on its trace request.
	// It does nothing if the request has no trace.
	setRequestStatus(ctx context.Context, conversationRequestID convoruntime.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) error
	createRootHop(ctx context.Context, requestID EncodedTraceRequestID, linkID string, actionID string) (EncodedTraceHopID, error)
	createTraceHop(ctx context.Context, parentHopID EncodedTraceHopID, conversationRequestID convoruntime.RequestID, linkID string, actionID string) (EncodedTraceHopID, error)
	createTraceHopCheckpoint(ctx context.Context, hopID EncodedTraceHopID, checkpointID checkpoint.ID) error

	// findHopByCheckpoint returns sql.ErrNoRows if no hop has the checkpoint.
	findHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (EncodedTraceHopID, error)
	createTraceMessage(ctx context.Context, hopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error)
	createModelTrace(ctx context.Context, record *ModelTraceRecord) error
}

// ModelTraceRecord is the completed request snapshot shared by local and remote
// trace stores. Unknown measurements remain SQL NULL.
type ModelTraceRecord struct {
	ProviderType     configuration.ModelProviderType
	TraceMessageID   EncodedTraceMessageID
	TimeStart        time.Time
	TimeEnd          time.Time
	TokensIn         optional.Optional[int]
	TokensOut        optional.Optional[int]
	TokensTotal      optional.Optional[int]
	TokensUncachedIn optional.Optional[int]
	TokensCacheRead  optional.Optional[int]
	TokensCacheWrite optional.Optional[int]
	TokensReasoning  optional.Optional[int]
	CostTotal        optional.Optional[float64]
	ModelName        optional.Optional[string]
	Config           optional.Optional[json.RawMessage]
	Usage            optional.Optional[json.RawMessage]
	Metadata         optional.Optional[json.RawMessage]
	CostBreakdown    optional.Optional[json.RawMessage]
}

// EncodedTraceRequestID, EncodedTraceHopID and EncodedTraceMessageID are the
// encoded forms of stored trace IDs. The runtime only passes them back to the
// provider that made them, and only the provider that owns the database
// decodes them.
type EncodedTraceRequestID = trace.EncodedTraceRequestID
type EncodedTraceHopID = trace.EncodedTraceHopID
type EncodedTraceMessageID = trace.EncodedTraceMessageID

// dbTraceProvider is the SQL-backed Provider implementation. It owns one
// query handle per relevant table and (re-)reads everything from the
// local databases. The constructor accepts a *tx.DB so call-time context
// transactions are picked up automatically by modelg.
type dbTraceProvider struct {
	db *tx.DB

	convoQueries conversation.ConversationQueries

	// queueUploads is whether each row written is also queued to be sent to
	// the cloud.
	queueUploads bool

	traceQueries         trace.TraceQueries
	requestQueries       trace.TraceRequestQueries
	messageQueries       trace.TraceMessageQueries
	modelTraceQueries    trace.TraceModelQueries
	hopQueries           trace.TraceHopQueries
	snapshotQueries      trace.TraceSnapshotQueries
	hopCheckpointQueries trace.TraceHopCheckpointQueries
	uploadQueries        trace.TraceUploadEntryQueries
}

// NewDBProvider returns the SQL-backed trace Provider. With queueUploads, it
// also queues each row it writes to be sent to the cloud, which only a mesh
// with cloud config that uploads automatically does.
func NewDBProvider(db *tx.DB, queueUploads bool) Provider {
	return newDBProvider(db, queueUploads)
}

// newDBProvider returns the concrete struct, used by tests and by
// ApplyUpload, which call internal helpers like storeSnapshot directly.
func newDBProvider(db *tx.DB, queueUploads bool) *dbTraceProvider {
	convoQueries := conversation.NewConversationQueries(db)

	snapshotQueries := trace.NewTraceSnapshotQueries(db)
	traceQueries := trace.NewTraceQueries(db)
	requestQueries := trace.NewTraceRequestQueries(db)
	messageQueries := trace.NewTraceMessageQueries(db)
	hopQueries := trace.NewTraceHopQueries(db)
	hopCheckpointQueries := trace.NewTraceHopCheckpointQueries(db)
	modelTraceQueries := trace.NewTraceModelQueries(db)
	uploadQueries := trace.NewTraceUploadEntryQueries(db)

	return &dbTraceProvider{
		db:                   db,
		queueUploads:         queueUploads,
		snapshotQueries:      snapshotQueries,
		convoQueries:         convoQueries,
		traceQueries:         traceQueries,
		requestQueries:       requestQueries,
		messageQueries:       messageQueries,
		hopCheckpointQueries: hopCheckpointQueries,
		hopQueries:           hopQueries,
		modelTraceQueries:    modelTraceQueries,
		uploadQueries:        uploadQueries,
	}
}

var _ Provider = (*dbTraceProvider)(nil)

func (p *dbTraceProvider) createTraceHopCheckpoint(ctx context.Context, encodedHopID EncodedTraceHopID, checkpointID checkpoint.ID) error {
	hopID, err := encodedHopID.Decode()
	if err != nil {
		return err
	}
	_, err = p.hopCheckpointQueries.CreateTraceHopCheckpoint(ctx, hopID, checkpointID)
	return err
}

func (p *dbTraceProvider) findHopByCheckpoint(ctx context.Context, checkpoint checkpoint.ID) (EncodedTraceHopID, error) {
	hopCheckpoint, err := p.hopCheckpointQueries.FindHopByCheckpoint(ctx, checkpoint)
	if err != nil {
		return "", err
	}
	return hopCheckpoint.HopID.Encode(), nil
}

func (p *dbTraceProvider) createModelTrace(ctx context.Context, record *ModelTraceRecord) error {
	traceMessageID, err := record.TraceMessageID.Decode()
	if err != nil {
		return err
	}
	model, err := p.modelTraceQueries.CreateTraceModel(ctx, modelTraceParams(traceMessageID, record, time.Now()))
	if err != nil {
		return err
	}
	if p.queueUploads {
		return p.uploadQueries.QueueModel(ctx, model.ID)
	}
	return nil
}

func modelTraceParams(traceMessageID trace.TraceMessageID, record *ModelTraceRecord, createdAt time.Time) *trace.TraceModelCreateParams {
	return &trace.TraceModelCreateParams{
		ProviderType: record.ProviderType, TraceMessageID: traceMessageID,
		TimeStart: record.TimeStart, TimeEnd: record.TimeEnd,
		TokensIn: record.TokensIn, TokensOut: record.TokensOut, ModelName: record.ModelName,
		Config: record.Config, Usage: record.Usage,
		TokensTotal: record.TokensTotal, TokensUncachedIn: record.TokensUncachedIn,
		TokensCacheRead: record.TokensCacheRead, TokensCacheWrite: record.TokensCacheWrite,
		TokensReasoning: record.TokensReasoning, CostTotal: record.CostTotal,
		Metadata: record.Metadata, CostBreakdown: record.CostBreakdown,
		CreatedAt: createdAt,
	}
}

func (p *dbTraceProvider) createRootHop(ctx context.Context, encodedRequestID EncodedTraceRequestID, linkID string, actionID string) (EncodedTraceHopID, error) {
	requestID, err := encodedRequestID.Decode()
	if err != nil {
		return "", err
	}
	return p.saveTraceHop(ctx, optional.Nil[trace.TraceHopID](), requestID, linkID, actionID)
}

func (p *dbTraceProvider) createTraceHop(ctx context.Context, encodedParentHopID EncodedTraceHopID, conversationRequestID convoruntime.RequestID, linkID string, actionID string) (EncodedTraceHopID, error) {
	parentHopID, err := encodedParentHopID.Decode()
	if err != nil {
		return "", err
	}
	request, err := p.requestQueries.FindByConversationRequestID(ctx, conversationRequestID)
	if err != nil {
		return "", err
	}

	return p.saveTraceHop(ctx, optional.Of(parentHopID), request.ID, linkID, actionID)
}

func (p *dbTraceProvider) saveTraceHop(ctx context.Context, parentHopID optional.Optional[trace.TraceHopID], requestID trace.TraceRequestID, linkID string, actionID string) (EncodedTraceHopID, error) {
	hop, err := p.hopQueries.CreateTraceHop(ctx, &trace.TraceHopCreateParams{
		LinkID:         linkID,
		TraceRequestID: requestID,
		ParentID:       parentHopID,
		ActionID:       actionID,
		CreatedAt:      time.Now(),
	})
	if err != nil {
		return "", err
	}
	if p.queueUploads {
		if err := p.uploadQueries.QueueHop(ctx, hop.ID); err != nil {
			return "", err
		}
	}
	return hop.ID.Encode(), nil
}

func (p *dbTraceProvider) createTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (EncodedTraceRequestID, error) {
	trce, err := p.getTrace(ctx, conversationID)
	if err != nil {
		return "", err
	}

	if trce == nil {
		return "", fmt.Errorf("no trace found for conversation %s", conversationID)
	}

	request, err := p.requestQueries.CreateTraceRequest(ctx, &trace.TraceRequestCreateParams{
		TraceID:               trce.ID,
		ConversationRequestID: conversationRequestID,
		CreatedAt:             time.Now(),
	})
	if err != nil {
		return "", err
	}
	if p.queueUploads {
		if err := p.uploadQueries.QueueRequest(ctx, request.ID); err != nil {
			return "", err
		}
	}
	return request.ID.Encode(), nil
}

func (p *dbTraceProvider) setRequestStatus(ctx context.Context, conversationRequestID convoruntime.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) error {
	if err := p.requestQueries.SetTraceRequestStatus(ctx, conversationRequestID, optional.Of(status), statusData); err != nil {
		return err
	}
	if p.queueUploads {
		return p.uploadQueries.QueueRequestStatus(ctx, conversationRequestID)
	}
	return nil
}

func (p *dbTraceProvider) getTrace(ctx context.Context, conversationID string) (*trace.Trace, error) {
	return p.traceQueries.FindTraceByConversationID(ctx, conversationID)
}

// startTrace is idempotent: it does nothing if the conversation already
// has a trace, otherwise it stores the snapshot and creates the trace row.
// trace.Start (the package-level free function) calls this once at
// conversation-creation time, so getTrace can later assume a row exists.
func (p *dbTraceProvider) startTrace(ctx context.Context, conversationID string, snapshot *MeshSnapshot) error {
	if _, err := p.traceQueries.FindTraceByConversationID(ctx, conversationID); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	config, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	snapshotID, err := p.storeSnapshot(ctx, snapshot, config)
	if err != nil {
		return err
	}

	created, err := p.traceQueries.CreateTrace(ctx, &trace.TraceCreateParams{
		ConversationID: conversationID,
		SnapshotID:     snapshotID,
		CreatedAt:      time.Now(),
	})
	if err != nil {
		return err
	}
	if p.queueUploads {
		return p.uploadQueries.QueueTrace(ctx, created.ID)
	}
	return nil
}

func (p *dbTraceProvider) createTraceMessage(ctx context.Context, encodedHopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error) {
	log.Debug(ctx, "Creating trace message", "hopID", encodedHopID, "role", role)

	hopID, err := encodedHopID.Decode()
	if err != nil {
		return "", err
	}

	message, err := p.messageQueries.CreateTraceMessage(ctx, &trace.TraceMessageCreateParams{
		HopID:        hopID,
		MessageRole:  role,
		MessageParts: parts,
		IsError:      isError,
		ErrorMessage: errorMessage,
		CreatedAt:    time.Now(),
	})
	if err != nil {
		return "", err
	}
	if p.queueUploads {
		if err := p.uploadQueries.QueueMessage(ctx, message.ID); err != nil {
			return "", err
		}
	}
	return message.ID.Encode(), nil
}

// storeSnapshot stores snapshot, whose JSON is config, or returns the ID of
// the stored snapshot with the same JSON.
func (p *dbTraceProvider) storeSnapshot(ctx context.Context, snapshot *MeshSnapshot, config json.RawMessage) (trace.TraceSnapshotID, error) {
	hash := fmt.Sprintf("%x", sha256.Sum256(config))

	snapshotID, err := p.snapshotQueries.GetSnapshotIDByHash(ctx, hash)
	if err == nil {
		return *snapshotID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	created, err := p.snapshotQueries.CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
		Hash:               hash,
		MeshID:             snapshot.ID,
		MeshVersionID:      snapshot.VersionID,
		MeshVersionOrdinal: snapshot.VersionOrdinal,
		MeshConfig:         config,
		Name:               snapshot.Name,
		Description:        snapshot.Description,
	})
	if err == nil {
		return created.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	// Another conversation on the same mesh version wrote the snapshot first.
	snapshotID, err = p.snapshotQueries.GetSnapshotIDByHash(ctx, hash)
	if err != nil {
		return 0, err
	}
	return *snapshotID, nil
}
