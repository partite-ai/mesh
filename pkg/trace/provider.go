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
	// is idempotent: a second call against the same conversation returns
	// the existing trace rather than creating a duplicate. Called from the
	// trace.Start free function at conversation-creation time so the rest
	// of the codebase can assume the trace is already there.
	startTrace(ctx context.Context, conversationID string, meshVersionID string) (*trace.Trace, error)

	// getTrace is a pure lookup; if no trace exists for the conversation
	// it returns sql.ErrNoRows. Callers that want create-on-miss should
	// go through startTrace instead.
	getTrace(ctx context.Context, conversationID string) (*trace.Trace, error)
	createTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (*trace.TraceRequest, error)
	createRootHop(ctx context.Context, requestID trace.TraceRequestID, linkID string, actionID string) (*trace.TraceHop, error)
	createTraceHop(ctx context.Context, parentHopID trace.TraceHopID, conversationRequestID convoruntime.RequestID, linkID string, actionID string) (*trace.TraceHop, error)
	createTraceHopCheckpoint(ctx context.Context, hopID trace.TraceHopID, checkpointID checkpoint.ID) (*trace.TraceHopCheckpoint, error)
	findHopByCheckpoint(ctx context.Context, checkpointID checkpoint.ID) (*trace.TraceHopCheckpoint, error)
	createTraceMessage(ctx context.Context, hopID trace.TraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (*trace.TraceMessage, error)
	createModelTrace(ctx context.Context, providerType configuration.ModelProviderType, traceMessageID trace.TraceMessageID, timeStart, timeEnd time.Time, tokensIn, tokensOut optional.Optional[int], modelName optional.Optional[string], config optional.Optional[json.RawMessage], usage optional.Optional[json.RawMessage]) (*trace.TraceModel, error)
}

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
	memorySlotQueries    configuration.MemorySlotQueries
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
	memorySlotQueries := configuration.NewMemorySlotQueries(db)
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
		memorySlotQueries:    memorySlotQueries,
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

func (p *dbTraceProvider) createTraceHopCheckpoint(ctx context.Context, hopID trace.TraceHopID, checkpointID checkpoint.ID) (*trace.TraceHopCheckpoint, error) {
	return p.hopCheckpointQueries.CreateTraceHopCheckpoint(ctx, hopID, checkpointID)
}

func (p *dbTraceProvider) findHopByCheckpoint(ctx context.Context, checkpoint checkpoint.ID) (*trace.TraceHopCheckpoint, error) {
	return p.hopCheckpointQueries.FindHopByCheckpoint(ctx, checkpoint)
}

func (p *dbTraceProvider) createModelTrace(ctx context.Context, provider configuration.ModelProviderType, traceMessageID trace.TraceMessageID, timeStart, timeEnd time.Time, tokensIn, tokensOut optional.Optional[int], modelName optional.Optional[string], config optional.Optional[json.RawMessage], usage optional.Optional[json.RawMessage]) (*trace.TraceModel, error) {
	params := &trace.TraceModelCreateParams{
		ProviderType:   provider,
		TraceMessageID: traceMessageID,
		TimeStart:      timeStart,
		TimeEnd:        timeEnd,
		TokensIn:       tokensIn,
		TokensOut:      tokensOut,
		ModelName:      modelName,
		Config:         config,
		Usage:          usage,
	}
	return p.modelTraceQueries.CreateTraceModel(ctx, params)
}

func (p *dbTraceProvider) createRootHop(ctx context.Context, requestID trace.TraceRequestID, linkID string, actionID string) (*trace.TraceHop, error) {
	return p.saveTraceHop(ctx, optional.Nil[trace.TraceHopID](), requestID, linkID, actionID)
}

func (p *dbTraceProvider) createTraceHop(ctx context.Context, parentHopID trace.TraceHopID, conversationRequestID convoruntime.RequestID, linkID string, actionID string) (*trace.TraceHop, error) {
	request, err := p.requestQueries.FindByConversationRequestID(ctx, conversationRequestID)
	if err != nil {
		return nil, err
	}

	return p.saveTraceHop(ctx, optional.Of(parentHopID), request.ID, linkID, actionID)
}

func (p *dbTraceProvider) saveTraceHop(ctx context.Context, parentHopID optional.Optional[trace.TraceHopID], requestID trace.TraceRequestID, linkID string, actionID string) (*trace.TraceHop, error) {

	params := &trace.TraceHopCreateParams{
		LinkID:         linkID,
		TraceRequestID: requestID,
		ParentID:       parentHopID,
		ActionID:       actionID,
	}

	return p.hopQueries.CreateTraceHop(ctx, params)
}

func (p *dbTraceProvider) createTraceRequest(ctx context.Context, conversationID string, conversationRequestID convoruntime.RequestID) (*trace.TraceRequest, error) {
	trce, err := p.getTrace(ctx, conversationID)
	if err != nil {
		return nil, err
	}

	if trce == nil {
		return nil, fmt.Errorf("no trace found for conversation %s", conversationID)
	}

	params := &trace.TraceRequestCreateParams{
		TraceID:               trce.ID,
		ConversationRequestID: conversationRequestID,
	}

	return p.requestQueries.CreateTraceRequest(ctx, params)
}

func (p *dbTraceProvider) getTrace(ctx context.Context, conversationID string) (*trace.Trace, error) {
	return p.traceQueries.FindTraceByConversationID(ctx, conversationID)
}

// startTrace is idempotent: it returns the existing trace for the
// conversation if one is already there, otherwise it snapshots the mesh
// version and creates the trace row. trace.Start (the package-level free
// function) calls this once at conversation-creation time, so getTrace
// can later assume a row exists.
//
// meshVersionID rides as a plain string rather than runtime/mesh.VersionID
// because pkg/runtime/mesh imports pkg/runtime/agent which imports
// pkg/trace; the import cycle prevents trace from referencing the typed
// alias. The caller (trace.Start) converts at the boundary.
func (p *dbTraceProvider) startTrace(ctx context.Context, conversationID string, meshVersionID string) (*trace.Trace, error) {
	if existing, err := p.traceQueries.FindTraceByConversationID(ctx, conversationID); err == nil {
		return existing, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	snap, err := p.takeMeshSnapshot(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}

	params := &trace.TraceCreateParams{
		ConversationID: conversationID,
		SnapshotID:     *snap,
	}

	return p.traceQueries.CreateTrace(ctx, params)
}

func (p *dbTraceProvider) createTraceMessage(ctx context.Context, hopID trace.TraceHopID, role trace.TraceRole, parts serializable.Value, isError bool, errorMessage optional.Optional[string]) (*trace.TraceMessage, error) {
	log.Debug(ctx, "Creating trace message", "hopID", hopID, "role", role)

	params := &trace.TraceMessageCreateParams{
		HopID:        hopID,
		MessageRole:  role,
		MessageParts: parts,
		IsError:      isError,
		ErrorMessage: errorMessage,
	}

	return p.messageQueries.CreateTraceMessage(ctx, params)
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
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			params := &trace.TraceSnapshotCreateParams{
				Hash:               hash,
				MeshID:             meshRow.ID,
				MeshVersionID:      meshVersion.ID,
				MeshVersionOrdinal: meshVersion.Ordinal,
				MeshConfig:         jsonBytes,
				Name:               meshRow.Name,
				Description:        meshRow.Description,
			}

			snapshot, err := p.snapshotQueries.CreateSnapshot(ctx, params)
			if err != nil {
				return nil, err
			}

			return &snapshot.ID, nil
		}

		return nil, err
	}

	return snapshotID, nil
}
