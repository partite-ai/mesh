package runtime

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type MeshProvider struct {
	rsc         *remoteStoreClient
	meshBuilder *meshgraph.Builder

	// boundarySource resolves the boundaries of a conversation's mesh, and
	// decisions keeps the tool calls they refuse.
	boundarySource *BoundarySource
	decisions      boundary.DecisionRecorder
}

func NewMeshProvider(
	serverURL *url.URL,
	apiToken string,
	cache *ConfigCache,
	mcpGateway *mcp.Gateway,
	credentials credential.Service,
	checkpointer mesh.Checkpointer,
	dispatcher mesh.Dispatcher,
	eventHooks []eventhooks.EventHook,
	maxIterations int,
	maxToolFailures int,
	maxToolFailuresPerTool int,
	particleTools *particle.ToolExecutor,
	particleManifests particle.ManifestReader,
	memoryService *memory.Service,
	boundarySource *BoundarySource,
	decisions boundary.DecisionRecorder,
) *MeshProvider {
	rsc := &remoteStoreClient{
		baseURL:  serverURL,
		apiToken: apiToken,
		cache:    cache,
	}
	// A nil service is no memory provider at all, not one that is nil.
	var memoryProvider meshgraph.AgentMemoryProvider
	if memoryService != nil {
		memoryProvider = memoryService
	}
	return &MeshProvider{
		rsc: rsc,
		meshBuilder: meshgraph.NewBuilder(
			credentials,
			mcpGateway,
			particleTools,
			particleManifests,
			memoryProvider,
			remoteSkillFileReader{rsc},
			checkpointer,
			dispatcher,
			eventHooks,
			maxIterations,
			maxToolFailures,
			maxToolFailuresPerTool,
			nil,
		),
		boundarySource: boundarySource,
		decisions:      decisions,
	}
}

func (m *MeshProvider) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*meshgraph.Graph, error) {
	meshVersionInfo, err := m.referencedVersion(ctx, meshID, meshOrdinal, meshVersionLabel, routeID)
	if err != nil {
		return nil, err
	}
	graph, err := graphOf(meshVersionInfo)
	if err != nil {
		return nil, fmt.Errorf("error reading mesh version: %w", err)
	}
	return graph, nil
}

func (m *MeshProvider) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	meshVersionInfo, err := m.referencedVersion(ctx, meshID, meshOrdinal, meshVersionLabel, routeID)
	if err != nil {
		return "", "", err
	}
	return mesh.ID(meshVersionInfo.MeshID), mesh.VersionID(meshVersionInfo.MeshVersionID), nil
}

// referencedVersion fetches the mesh version a mesh ID with an ordinal, a
// label or neither (the latest version) names, or one picked from a route.
func (m *MeshProvider) referencedVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (*remotestore.MeshVersionInfo, error) {
	query := make(url.Values)
	if meshID.HasValue() {
		query.Set("mesh_id", string(meshID.Value()))

		if meshOrdinal.Value() != 0 {
			query.Set("mesh_version_ordinal", fmt.Sprintf("%d", meshOrdinal.Value()))
		} else if meshVersionLabel.Value() != "" {
			query.Set("mesh_version_label", meshVersionLabel.Value())
		}
	} else if routeID.HasValue() {
		// The route is cached like the rest of the configuration, and the
		// version is picked here for each request, so traffic is split by the
		// route's weights.
		var route remotestore.RouteInfo
		err := m.rsc.Get(ctx, requestInfo{
			Path:   "/routes/" + url.PathEscape(string(routeID.Value())),
			Target: &route,
		})
		if err != nil {
			return nil, referenceFetchError("route", err)
		}

		weights := make([]int, len(route.Segments))
		for i, segment := range route.Segments {
			weights[i] = segment.Weight
		}
		index, err := configuration.PickRouteSegment(weights)
		if err != nil {
			return nil, fmt.Errorf("route %s: %w", routeID.Value(), err)
		}

		segment := route.Segments[index]
		if segment.MeshVersionID.HasValue() {
			query.Set("mesh_version_id", segment.MeshVersionID.Value())
		} else {
			query.Set("mesh_id", route.MeshID)
		}
	} else {
		return nil, fmt.Errorf("invalid request, mesh_id or route_id are required.")
	}

	var meshVersionInfo remotestore.MeshVersionInfo
	err := m.rsc.Get(ctx, requestInfo{
		Path:   "/meshversion",
		Query:  query,
		Target: &meshVersionInfo,
	})
	if err != nil {
		return nil, referenceFetchError("mesh version", err)
	}

	return &meshVersionInfo, nil
}

// referenceFetchError reports a failure to fetch what a mesh reference names.
// The cloud answers 404 for something that does not exist and 400 for a
// reference it cannot read.
func referenceFetchError(what string, err error) error {
	var status *statusError
	if errors.As(err, &status) {
		switch status.code {
		case http.StatusNotFound:
			return fmt.Errorf("%s not found: %w", what, sql.ErrNoRows)
		case http.StatusBadRequest:
			return errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("invalid mesh reference")
		}
	}
	return fmt.Errorf("error fetching %s: %w", what, err)
}

func (m *MeshProvider) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*meshgraph.Graph, error) {
	info, err := fetchMeshVersionInfo(ctx, m.rsc, meshVersionID)
	if err != nil {
		return nil, err
	}
	return graphOf(info)
}

func (m *MeshProvider) BuildMesh(graph *meshgraph.Graph) (*mesh.Mesh, error) {
	return m.meshBuilder.Build(graph, nil)
}

// GetConversationMesh builds the mesh convo runs on, with the boundaries of
// its mesh and of the access point it was created through applied to what
// its agents are given and the tools they call.
func (m *MeshProvider) GetConversationMesh(ctx context.Context, convo *convruntime.Conversation) (*mesh.Mesh, error) {
	info, err := fetchMeshVersionInfo(ctx, m.rsc, convo.MeshVersionID)
	if err != nil {
		return nil, err
	}
	// The route is how a user called in, and only the actions a user calls
	// check it, so the steps that run here don't need it.
	boundaryMesh, _, _, boundaries, err := m.boundarySource.ResolveBoundaryTarget(ctx, string(convo.MeshVersionID), "", convo.AccessPointID, boundary.Caller{})
	if err != nil {
		return nil, err
	}
	scope := boundary.NewConversationScope(boundaries, boundaryMesh, convo.BoundaryConversation(), m.decisions)
	graph, err := graphOf(info)
	if err != nil {
		return nil, err
	}
	return m.meshBuilder.Build(graph, scope)
}

// fetchMeshVersionInfo fetches a mesh version, or mesh.ErrVersionNotFound.
func fetchMeshVersionInfo(ctx context.Context, rsc *remoteStoreClient, meshVersionID mesh.VersionID) (*remotestore.MeshVersionInfo, error) {
	var meshVersionInfo remotestore.MeshVersionInfo
	query := make(url.Values)
	query.Set("mesh_version_id", string(meshVersionID))
	err := rsc.Get(ctx, requestInfo{
		Path:   "/meshversion",
		Query:  query,
		Target: &meshVersionInfo,
	})

	var status *statusError
	if errors.As(err, &status) && status.code == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", mesh.ErrVersionNotFound, meshVersionID)
	}
	if err != nil {
		return nil, fmt.Errorf("error fetching mesh version: %w", err)
	}

	return &meshVersionInfo, nil
}

// graphOf turns the mesh version the cloud sent into the graph a mesh is built
// from.
func graphOf(info *remotestore.MeshVersionInfo) (*meshgraph.Graph, error) {
	graph := &meshgraph.Graph{
		MeshID:          mesh.ID(info.MeshID),
		MeshName:        info.MeshName,
		MeshDescription: info.MeshDescription,
		VersionID:       mesh.VersionID(info.MeshVersionID),
		VersionOrdinal:  info.VersionOrdinal,
		ModelSetID:      configuration.EncodedModelSetID(info.ModelSetID),
		AgentVersions:   make(map[configuration.EncodedAgentVersionID]*meshgraph.AgentVersion, len(info.Agents)),
		ModelSetRules:   rulesOf(info.ModelSelectionRules),
	}
	for _, agentVersionInfo := range info.Agents {
		av, err := agentVersionOf(agentVersionInfo)
		if err != nil {
			return nil, err
		}
		graph.AgentVersions[av.ID] = av
	}
	for _, input := range info.Inputs {
		responses, err := responsesOf[configuration.InputResponse](input.Responses)
		if err != nil {
			return nil, fmt.Errorf("input %q: %w", input.Name, err)
		}
		graph.Inputs = append(graph.Inputs, &meshgraph.Input{
			ID:             configuration.EncodedInputID(input.InputID),
			Name:           input.Name,
			AgentVersionID: configuration.EncodedAgentVersionID(input.TargetAgent),
			Responses:      responses,
		})
	}
	for _, link := range info.Links {
		responses, err := responsesOf[configuration.LinkResponse](link.Responses)
		if err != nil {
			return nil, fmt.Errorf("link %q: %w", link.Name, err)
		}
		graph.Links = append(graph.Links, &meshgraph.Link{
			ID:                 configuration.EncodedLinkID(link.LinkID),
			Name:               link.Name,
			Description:        link.Description,
			FromAgentVersionID: configuration.EncodedAgentVersionID(link.SourceAgent),
			ToAgentVersionID:   configuration.EncodedAgentVersionID(link.TargetAgent),
			TransfersControl:   link.TransfersControl,
			Responses:          responses,
		})
	}
	return graph, nil
}

func agentVersionOf(info *remotestore.AgentVersionInfo) (*meshgraph.AgentVersion, error) {
	inputMessageType, err := mapTypeOf(info.InputMessageType)
	if err != nil {
		return nil, fmt.Errorf("agent version %s input message type: %w", info.AgentVersionID, err)
	}
	av := &meshgraph.AgentVersion{
		ID:                 configuration.EncodedAgentVersionID(info.AgentVersionID),
		AgentID:            configuration.EncodedAgentID(info.AgentID),
		AgentName:          info.Name,
		AgentDescription:   info.Description,
		Ordinal:            info.Ordinal,
		Label:              info.Label,
		InputMessageType:   inputMessageType,
		Identity:           info.Identity,
		TaskInstructions:   info.TaskInstructions,
		Tags:               info.Tags,
		ModelComplexity:    info.ModelComplexity.ToModelComplexity(),
		SendThinkingToUser: info.SendThinkingToUser.Value(),
		SendMessagesToUser: info.SendMessagesToUser.Value(),
		MemoryProfiles:     memoryProfilesOf(info.MemoryProfiles),
	}
	for _, conn := range info.McpConnections {
		av.McpConnections = append(av.McpConnections, &meshgraph.McpConnection{
			ID:   configuration.EncodedMcpConnectionID(conn.McpConnectionID),
			Name: conn.McpConnectionName,
			ToolFilter: &configuration.McpConnectionToolFilterSpec{
				FilterType:  conn.FilterType,
				ToolList:    conn.ToolNames,
				ToolPattern: conn.ToolNamePattern,
			},
		})
	}
	for _, p := range info.Particles {
		av.Particles = append(av.Particles, &meshgraph.Particle{
			// The install ID is kept as the cloud wrote it: in cloud mode the
			// mesh has no key for decoding it.
			InstalledParticleID: particle.ID(p.InstalledParticleID),
			Name:                p.InstalledParticleName,
			ToolFilter:          particleToolFilterOf(p),
		})
	}
	for _, ti := range info.Tasks {
		td, err := taskDefinitionFromInfo(ti)
		if err != nil {
			return nil, fmt.Errorf("error parsing task %q: %w", ti.Name, err)
		}
		av.Tasks = append(av.Tasks, td)
	}
	for _, s := range info.Skills {
		av.Skills = append(av.Skills, skillFromInfo(s))
	}
	return av, nil
}

// responsesOf reads the responses of an input or a link, whose IDs are IDs of
// a T: an input response or a link response.
func responsesOf[T any](infos []*remotestore.ResponseMessageType) ([]*meshgraph.Response[T], error) {
	out := make([]*meshgraph.Response[T], 0, len(infos))
	for _, info := range infos {
		messageType, err := mapTypeOf(info.MessageType)
		if err != nil {
			return nil, fmt.Errorf("response %q message type: %w", info.Name, err)
		}
		out = append(out, &meshgraph.Response[T]{
			ID:          common.EncodedID[T](info.ID),
			Name:        info.Name,
			Description: info.Description,
			MessageType: messageType,
		})
	}
	return out, nil
}

// mapTypeOf reads a message type from its JSON schema. It must be a map.
func mapTypeOf(schema []byte) (*serializable.TMap, error) {
	t, err := serializable.TypeFromJsonSchema(bytes.NewReader(schema))
	if err != nil {
		return nil, err
	}
	m, ok := t.(*serializable.TMap)
	if !ok {
		return nil, fmt.Errorf("must be a map, got %T", t)
	}
	return m, nil
}

func skillFromInfo(info *remotestore.SkillInfo) skill.Skill {
	return skill.Skill{
		ID:           info.SkillID,
		Name:         info.Name,
		Description:  info.Description,
		Instructions: info.Instructions,
		FilePaths:    info.FilePaths,
	}
}

// taskDefinitionFromInfo unmarshals the wire shape into the runtime task
// definition. Both schemas are stored as JSON-Schema bytes; the input is
// wrapped as a MessageType for use as the tool's argument schema, the output
// is kept as a serializable.Type for completion validation.
func taskDefinitionFromInfo(info *remotestore.TaskDefinitionInfo) (task.TaskDefinition, error) {
	inputType, err := serializable.TypeFromJsonSchema(bytes.NewReader(info.InputMessageType))
	if err != nil {
		return task.TaskDefinition{}, fmt.Errorf("input schema: %w", err)
	}
	outputType, err := serializable.TypeFromJsonSchema(bytes.NewReader(info.OutputMessageType))
	if err != nil {
		return task.TaskDefinition{}, fmt.Errorf("output schema: %w", err)
	}
	uiForms := make([]task.UIForm, 0, len(info.UIForms))
	for _, f := range info.UIForms {
		uiForms = append(uiForms, task.UIForm{Type: task.UIFormType(f.Type), Definition: f.Definition})
	}
	return task.TaskDefinition{
		Name:             info.Name,
		Description:      info.Description,
		InputMessageType: messagetype.MessageTypeFromSerializableType(inputType),
		OutputType:       outputType,
		UIForms:          uiForms,
	}, nil
}

// particleToolFilterOf is the tool filter of a particle association the cloud
// sent, or nil for every tool.
func particleToolFilterOf(info *remotestore.ParticleAgentAssociationInfo) *configuration.InstalledParticleToolFilterSpec {
	switch info.FilterType {
	case configuration.InstalledParticleToolFilterTypeList:
		return &configuration.InstalledParticleToolFilterSpec{
			FilterType: configuration.InstalledParticleToolFilterTypeList,
			ToolList:   info.ToolNames,
		}
	case configuration.InstalledParticleToolFilterTypePattern:
		return &configuration.InstalledParticleToolFilterSpec{
			FilterType:  configuration.InstalledParticleToolFilterTypePattern,
			ToolPattern: info.ToolNamePattern,
		}
	}
	return nil
}

// memoryProfilesOf turns the memory interaction profiles the cloud stated into
// the ones a memory provider reads.
func memoryProfilesOf(infos []*remotestore.MemoryInteractionProfileInfo) []*memory.InteractionProfile {
	out := make([]*memory.InteractionProfile, 0, len(infos))
	for _, info := range infos {
		profile, err := memoryProfileOf(info)
		if err != nil {
			continue
		}
		out = append(out, profile)
	}
	return out
}
