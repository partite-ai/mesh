package trace

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/common"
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
// Two implementations live here. dbTraceProvider writes directly to a
// local trace database. remoteTraceProvider forwards each call to a
// TraceRemote — an exported transport-shaped interface (see remote.go) —
// keeping pkg/trace ignorant of HTTP or any other wire protocol.
type Provider interface {
	// startTrace ensures a trace row exists for the given conversation. It
	// is idempotent: a second call against the same conversation leaves the
	// existing trace in place rather than creating a duplicate. Called from
	// the trace.Start free function at conversation-creation time so the
	// rest of the codebase can assume the trace is already there.
	startTrace(ctx context.Context, conversationID string, meshVersionID string) error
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
// decodes them. A remote trace store encrypts its IDs with its own key, so the
// mesh cannot decode them.
type EncodedTraceRequestID string
type EncodedTraceHopID string
type EncodedTraceMessageID string

// dbTraceProvider is the SQL-backed Provider implementation. It owns one
// query handle per relevant table and (re-)reads everything from the
// local databases. The constructor accepts a *tx.DB so call-time context
// transactions are picked up automatically by modelg.
type dbTraceProvider struct {
	db *tx.DB

	convoQueries         conversation.ConversationQueries
	inputQueries         configuration.InputQueries
	inputResponseQueries configuration.InputResponseQueries
	linkQueries          configuration.LinkQueries
	linkResponseQueries  configuration.LinkResponseQueries
	agentVersionQueries  configuration.AgentVersionQueries
	agentQueries         configuration.AgentQueries
	meshQueries          configuration.MeshQueries
	meshVersionQueries   configuration.MeshVersionQueries

	traceQueries         trace.TraceQueries
	requestQueries       trace.TraceRequestQueries
	messageQueries       trace.TraceMessageQueries
	modelTraceQueries    trace.TraceModelQueries
	hopQueries           trace.TraceHopQueries
	snapshotQueries      trace.TraceSnapshotQueries
	hopCheckpointQueries trace.TraceHopCheckpointQueries
}

// NewDBProvider returns the SQL-backed trace Provider. Local mode uses
// this directly; cloud mode constructs one inside the cloud server to
// service incoming remote-trace HTTP requests.
func NewDBProvider(db *tx.DB) Provider {
	return newDBProvider(db)
}

// newDBProvider returns the concrete struct, used by tests and by the
// cloud-side HTTP handlers that want to call internal helpers like
// startTrace directly.
func newDBProvider(db *tx.DB) *dbTraceProvider {
	convoQueries := conversation.NewConversationQueries(db)
	inputQueries := configuration.NewInputQueries(db)
	agentQueries := configuration.NewAgentQueries(db)
	agentVersionQueries := configuration.NewAgentVersionQueries(db)
	inputResponseQueries := configuration.NewInputResponseQueries(db)
	linkResponseQueries := configuration.NewLinkResponseQueries(db)
	linkQueries := configuration.NewLinkQueries(db)
	meshQueries := configuration.NewMeshQueries(db)
	meshVersionQueries := configuration.NewMeshVersionQueries(db)

	snapshotQueries := trace.NewTraceSnapshotQueries(db)
	traceQueries := trace.NewTraceQueries(db)
	requestQueries := trace.NewTraceRequestQueries(db)
	messageQueries := trace.NewTraceMessageQueries(db)
	hopQueries := trace.NewTraceHopQueries(db)
	hopCheckpointQueries := trace.NewTraceHopCheckpointQueries(db)
	modelTraceQueries := trace.NewTraceModelQueries(db)

	return &dbTraceProvider{
		db:                   db,
		inputQueries:         inputQueries,
		inputResponseQueries: inputResponseQueries,
		linkQueries:          linkQueries,
		linkResponseQueries:  linkResponseQueries,
		agentVersionQueries:  agentVersionQueries,
		agentQueries:         agentQueries,
		meshQueries:          meshQueries,
		meshVersionQueries:   meshVersionQueries,
		snapshotQueries:      snapshotQueries,
		convoQueries:         convoQueries,
		traceQueries:         traceQueries,
		requestQueries:       requestQueries,
		messageQueries:       messageQueries,
		hopCheckpointQueries: hopCheckpointQueries,
		hopQueries:           hopQueries,
		modelTraceQueries:    modelTraceQueries,
	}
}

var _ Provider = (*dbTraceProvider)(nil)

func (p *dbTraceProvider) createTraceHopCheckpoint(ctx context.Context, encodedHopID EncodedTraceHopID, checkpointID checkpoint.ID) error {
	hopID, err := common.ParseID[trace.TraceHop](string(encodedHopID))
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
	return EncodedTraceHopID(hopCheckpoint.HopID.ExternalRepresentation()), nil
}

func (p *dbTraceProvider) createModelTrace(ctx context.Context, record *ModelTraceRecord) error {
	traceMessageID, err := common.ParseID[trace.TraceMessage](string(record.TraceMessageID))
	if err != nil {
		return err
	}
	params := &trace.TraceModelCreateParams{
		ProviderType: record.ProviderType, TraceMessageID: traceMessageID,
		TimeStart: record.TimeStart, TimeEnd: record.TimeEnd,
		TokensIn: record.TokensIn, TokensOut: record.TokensOut, ModelName: record.ModelName,
		Config: record.Config, Usage: record.Usage,
		TokensTotal: record.TokensTotal, TokensUncachedIn: record.TokensUncachedIn,
		TokensCacheRead: record.TokensCacheRead, TokensCacheWrite: record.TokensCacheWrite,
		TokensReasoning: record.TokensReasoning, CostTotal: record.CostTotal,
		Metadata: record.Metadata, CostBreakdown: record.CostBreakdown,
	}
	_, err = p.modelTraceQueries.CreateTraceModel(ctx, params)
	return err
}

func (p *dbTraceProvider) createRootHop(ctx context.Context, encodedRequestID EncodedTraceRequestID, linkID string, actionID string) (EncodedTraceHopID, error) {
	requestID, err := common.ParseID[trace.TraceRequest](string(encodedRequestID))
	if err != nil {
		return "", err
	}
	return p.saveTraceHop(ctx, optional.Nil[trace.TraceHopID](), requestID, linkID, actionID)
}

func (p *dbTraceProvider) createTraceHop(ctx context.Context, encodedParentHopID EncodedTraceHopID, conversationRequestID convoruntime.RequestID, linkID string, actionID string) (EncodedTraceHopID, error) {
	parentHopID, err := common.ParseID[trace.TraceHop](string(encodedParentHopID))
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

	params := &trace.TraceHopCreateParams{
		LinkID:         linkID,
		TraceRequestID: requestID,
		ParentID:       parentHopID,
		ActionID:       actionID,
	}

	hop, err := p.hopQueries.CreateTraceHop(ctx, params)
	if err != nil {
		return "", err
	}
	return EncodedTraceHopID(hop.ID.ExternalRepresentation()), nil
}

func (p *dbTraceProvider) createTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (EncodedTraceRequestID, error) {
	trce, err := p.getTrace(ctx, conversationID)
	if err != nil {
		return "", err
	}

	if trce == nil {
		return "", fmt.Errorf("no trace found for conversation %s", conversationID)
	}

	params := &trace.TraceRequestCreateParams{
		TraceID:               trce.ID,
		ConversationRequestID: conversationRequestID,
	}

	request, err := p.requestQueries.CreateTraceRequest(ctx, params)
	if err != nil {
		return "", err
	}
	return EncodedTraceRequestID(request.ID.ExternalRepresentation()), nil
}

func (p *dbTraceProvider) setRequestStatus(ctx context.Context, conversationRequestID convoruntime.RequestID, status trace.TraceRequestStatus, statusData serializable.Value) error {
	return p.requestQueries.SetTraceRequestStatus(ctx, conversationRequestID, optional.Of(status), statusData)
}

func (p *dbTraceProvider) getTrace(ctx context.Context, conversationID string) (*trace.Trace, error) {
	return p.traceQueries.FindTraceByConversationID(ctx, conversationID)
}

// startTrace is idempotent: it does nothing if the conversation already
// has a trace, otherwise it snapshots the mesh version and creates the
// trace row. trace.Start (the package-level free
// function) calls this once at conversation-creation time, so getTrace
// can later assume a row exists.
//
// meshVersionID rides as a plain string rather than runtime/mesh.VersionID
// because pkg/runtime/mesh imports pkg/runtime/agent which imports
// pkg/trace; the import cycle prevents trace from referencing the typed
// alias. The caller (trace.Start) converts at the boundary.
func (p *dbTraceProvider) startTrace(ctx context.Context, conversationID string, meshVersionID string) error {
	if _, err := p.traceQueries.FindTraceByConversationID(ctx, conversationID); err == nil {
		return nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}

	snap, err := p.takeMeshSnapshot(ctx, meshVersionID)
	if err != nil {
		return err
	}

	params := &trace.TraceCreateParams{
		ConversationID: conversationID,
		SnapshotID:     *snap,
	}

	_, err = p.traceQueries.CreateTrace(ctx, params)
	return err
}

func (p *dbTraceProvider) createTraceMessage(ctx context.Context, encodedHopID EncodedTraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (EncodedTraceMessageID, error) {
	log.Debug(ctx, "Creating trace message", "hopID", encodedHopID, "role", role)

	hopID, err := common.ParseID[trace.TraceHop](string(encodedHopID))
	if err != nil {
		return "", err
	}

	params := &trace.TraceMessageCreateParams{
		HopID:        hopID,
		MessageRole:  role,
		MessageParts: parts,
		IsError:      isError,
		ErrorMessage: errorMessage,
	}

	message, err := p.messageQueries.CreateTraceMessage(ctx, params)
	if err != nil {
		return "", err
	}
	return EncodedTraceMessageID(message.ID.ExternalRepresentation()), nil
}

// TakeSnapshot creates a snapshot of the mesh configuration for the given mesh version ID or returns the ID if a snapshot already exists.
func (p *dbTraceProvider) takeMeshSnapshot(ctx context.Context, meshVersionIDStr string) (*trace.TraceSnapshotID, error) {
	meshVersionID, err := common.ParseID[configuration.MeshVersion](meshVersionIDStr)
	if err != nil {
		return nil, err
	}
	meshVersion, err := p.meshVersionQueries.GetMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}

	meshRow, err := p.meshQueries.GetMesh(ctx, meshVersion.MeshID)
	if err != nil {
		return nil, err
	}

	inputs, err := p.inputQueries.FindInputsForMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}

	agentVersions := map[configuration.AgentVersionID]*configuration.AgentVersion{}
	inputSnapshots := []InputSnapshot{}

	for _, input := range inputs {
		responses, err := p.inputResponseQueries.FindResponsesForInput(ctx, input.ID)
		if err != nil {
			return nil, err
		}

		inputResponses := make([]InputResponseSnapshot, 0, len(responses))
		for _, response := range responses {
			responseSnap := InputResponseSnapshot{
				ID:          response.ID,
				Name:        response.Name,
				Description: optional.Of(response.Description),
				MessageType: MessageType{response.MessageType},
			}

			inputResponses = append(inputResponses, responseSnap)
		}

		slices.SortFunc(inputResponses, func(a, b InputResponseSnapshot) int {
			if a.ID < b.ID {
				return -1
			}

			return 1
		})

		var agentID configuration.AgentID
		if _, ok := agentVersions[input.AgentVersionID]; !ok {
			agentVersion, err := p.agentVersionQueries.GetAgentVersion(ctx, input.AgentVersionID)
			if err != nil {
				return nil, err
			}
			agentVersions[input.AgentVersionID] = agentVersion
		}
		agentID = agentVersions[input.AgentVersionID].AgentID

		inputSnapshot := InputSnapshot{
			ID:             input.ID,
			AgentID:        agentID,
			AgentVersionID: input.AgentVersionID,
			Name:           input.Name,
			Responses:      inputResponses,
		}

		inputSnapshots = append(inputSnapshots, inputSnapshot)
	}

	slices.SortFunc(inputSnapshots, func(a, b InputSnapshot) int {
		if a.ID < b.ID {
			return -1
		}

		return 1
	})

	links, err := p.linkQueries.FindLinksForMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}

	linkSnapshots := []LinkSnapshot{}

	for _, link := range links {
		responses, err := p.linkResponseQueries.FindResponsesForLink(ctx, link.ID)
		if err != nil {
			return nil, err
		}

		linkResponses := make([]LinkResponseSnapshot, 0, len(responses))
		for _, response := range responses {
			responseSnap := LinkResponseSnapshot{
				ID:          response.ID,
				Name:        response.Name,
				Description: optional.Of(response.Description),
				MessageType: MessageType{response.MessageType},
			}

			linkResponses = append(linkResponses, responseSnap)
		}

		slices.SortFunc(linkResponses, func(a, b LinkResponseSnapshot) int {
			if a.ID < b.ID {
				return -1
			}

			return 1
		})

		var fromAgentID configuration.AgentID
		if _, ok := agentVersions[link.FromAgentVersionID]; !ok {
			agentVersion, err := p.agentVersionQueries.GetAgentVersion(ctx, link.FromAgentVersionID)
			if err != nil {
				return nil, err
			}
			agentVersions[link.FromAgentVersionID] = agentVersion

		}
		fromAgentID = agentVersions[link.FromAgentVersionID].AgentID

		var toAgentID configuration.AgentID
		if _, ok := agentVersions[link.ToAgentVersionID]; !ok {
			agentVersion, err := p.agentVersionQueries.GetAgentVersion(ctx, link.ToAgentVersionID)
			if err != nil {
				return nil, err
			}
			agentVersions[link.ToAgentVersionID] = agentVersion
		}
		toAgentID = agentVersions[link.ToAgentVersionID].AgentID

		linkSnapshots = append(linkSnapshots, LinkSnapshot{
			ID:                 link.ID,
			FromAgentID:        fromAgentID,
			FromAgentVersionID: link.FromAgentVersionID,
			ToAgentID:          toAgentID,
			ToAgentVersionID:   link.ToAgentVersionID,
			Name:               link.Name,
			Description:        link.Description,
			TransfersControl:   link.TransfersControl,
			Responses:          linkResponses,
		})
	}

	slices.SortFunc(linkSnapshots, func(a, b LinkSnapshot) int {
		if a.ID < b.ID {
			return -1
		}
		return 1
	})

	agentSnapshots := make([]AgentSnapshot, 0, len(agentVersions))
	for _, agentVersion := range agentVersions {
		agent, err := p.agentQueries.GetAgent(ctx, agentVersion.AgentID)
		if err != nil {
			return nil, err
		}
		agentSnapshots = append(agentSnapshots, AgentSnapshot{
			ID:               agent.ID,
			Name:             agent.Name,
			Description:      agent.Description,
			VersionID:        agentVersion.ID,
			Ordinal:          agentVersion.Ordinal,
			Label:            agentVersion.Label,
			Identity:         agentVersion.Identity,
			TaskInstructions: agentVersion.TaskInstructions,
			InputMessageType: MessageType{agentVersion.InputMessageType},
		})
	}

	slices.SortFunc(agentSnapshots, func(a, b AgentSnapshot) int {
		if a.ID < b.ID {
			return -1
		}
		return 1
	})

	snapshot := &MeshSnapshot{
		ID:             meshRow.ID,
		Name:           meshRow.Name,
		Description:    meshRow.Description,
		VersionID:      meshVersion.ID,
		VersionOrdinal: meshVersion.Ordinal,
		ModelSetID:     meshVersion.ModelSetID,
		Agents:         agentSnapshots,
		Inputs:         inputSnapshots,
		Links:          linkSnapshots,
	}

	jsonBytes, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}

	hashBytes := sha256.Sum256(jsonBytes)
	hash := fmt.Sprintf("%x", hashBytes)

	snapshotID, err := p.snapshotQueries.GetSnapshotIDByHash(ctx, hash)
	if err == nil {
		return snapshotID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	created, err := p.snapshotQueries.CreateSnapshot(ctx, &trace.TraceSnapshotCreateParams{
		Hash:               hash,
		MeshID:             meshRow.ID,
		MeshVersionID:      meshVersion.ID,
		MeshVersionOrdinal: meshVersion.Ordinal,
		MeshConfig:         jsonBytes,
		Name:               meshRow.Name,
		Description:        meshRow.Description,
	})
	if err == nil {
		return &created.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	// Another conversation on the same mesh version wrote the snapshot first.
	return p.snapshotQueries.GetSnapshotIDByHash(ctx, hash)
}
