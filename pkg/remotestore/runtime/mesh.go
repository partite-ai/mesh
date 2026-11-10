package runtime

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/remotestore"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type MeshProvider struct {
	rsc *remoteStoreClient

	// db is the local database, where particles keep their KV.
	db          *tx.DB
	credentials credential.Service

	// Every mesh runs against these. Each mesh gets its own model set and
	// tool executors.
	checkpointer  mesh.Checkpointer
	dispatcher    mesh.Dispatcher
	eventHooks    []eventhooks.EventHook
	maxIterations int
	mcpGateway    *mcp.Gateway

	maxToolFailures        int
	maxToolFailuresPerTool int

	particleService *particle.Service
	particleLoader  particle.Loader

	memoryService *memory.Service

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
	db *tx.DB,
	credentials credential.Service,
	checkpointer mesh.Checkpointer,
	dispatcher mesh.Dispatcher,
	eventHooks []eventhooks.EventHook,
	maxIterations int,
	maxToolFailures int,
	maxToolFailuresPerTool int,
	particleService *particle.Service,
	particleLoader particle.Loader,
	memoryService *memory.Service,
	boundarySource *BoundarySource,
	decisions boundary.DecisionRecorder,
) *MeshProvider {
	rsc := &remoteStoreClient{
		baseURL:  serverURL,
		apiToken: apiToken,
		cache:    cache,
	}
	return &MeshProvider{
		rsc:                    rsc,
		mcpGateway:             mcpGateway,
		db:                     db,
		credentials:            credentials,
		checkpointer:           checkpointer,
		dispatcher:             dispatcher,
		eventHooks:             eventHooks,
		maxIterations:          maxIterations,
		maxToolFailures:        maxToolFailures,
		maxToolFailuresPerTool: maxToolFailuresPerTool,
		particleService:        particleService,
		particleLoader:         particleLoader,
		memoryService:          memoryService,
		boundarySource:         boundarySource,
		decisions:              decisions,
	}
}

func (m *MeshProvider) GetMesh(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	meshVersionInfo, err := m.referencedVersion(ctx, meshID, meshOrdinal, meshVersionLabel, routeID)
	if err != nil {
		return "", nil, "", err
	}
	m2, err := m.createMeshFromVersion(ctx, meshVersionInfo, nil)
	if err != nil {
		return "", nil, "", fmt.Errorf("error creating mesh from version: %w", err)
	}
	return mesh.ID(meshVersionInfo.MeshID), m2, mesh.VersionID(meshVersionInfo.MeshVersionID), nil
}

func (m *MeshProvider) ResolveMeshVersion(ctx context.Context, meshID optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeID optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	meshVersionInfo, err := m.referencedVersion(ctx, meshID, meshOrdinal, meshVersionLabel, routeID)
	if err != nil {
		return "", "", err
	}
	return mesh.ID(meshVersionInfo.MeshID), mesh.VersionID(meshVersionInfo.MeshVersionID), nil
}

// referencedVersion fetches the mesh version a mesh ID with an ordinal, a
// label or neither (the draft), or a route names.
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
		query.Set("route_id", string(routeID.Value()))
	} else {
		return nil, fmt.Errorf("invalid request, mesh_id or route_id are required.")
	}

	var meshVersionInfo remotestore.MeshVersionInfo
	err := m.rsc.Get(ctx, requestInfo{
		Path:   "/meshversion",
		Query:  query,
		Target: &meshVersionInfo,
	})

	var status *statusError
	if errors.As(err, &status) {
		switch status.code {
		case http.StatusNotFound:
			return nil, fmt.Errorf("mesh version not found: %w", sql.ErrNoRows)
		case http.StatusBadRequest:
			return nil, errors.Enhanced(err).WithCategory(errors.ErrorCategoryValidation).WithUserMessage("invalid mesh reference")
		}
	}
	if err != nil {
		return nil, fmt.Errorf("error fetching mesh version: %w", err)
	}

	return &meshVersionInfo, nil
}

// GetMeshVersion builds a mesh version for queueing requests. Its agents run
// no steps and make no tool calls: those run on the mesh GetConversationMesh
// builds, with the conversation's boundaries.
func (m *MeshProvider) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
	info, err := m.meshVersionInfo(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	return m.createMeshFromVersion(ctx, info, nil)
}

// GetConversationMesh builds the mesh convo runs on, with the boundaries of
// its mesh and of the access point it was created through applied to what
// its agents are given and the tools they call.
func (m *MeshProvider) GetConversationMesh(ctx context.Context, convo *convruntime.Conversation) (*mesh.Mesh, error) {
	info, err := m.meshVersionInfo(ctx, convo.MeshVersionID)
	if err != nil {
		return nil, err
	}
	boundaryMesh, route, _, boundaries, err := m.boundarySource.ResolveBoundaryTarget(ctx, string(convo.MeshVersionID), convo.RouteID.Value(), convo.AccessPointID, boundary.Caller{})
	if err != nil {
		return nil, err
	}
	scope := boundary.NewConversationScope(boundaries, boundaryMesh, route, convo.BoundaryConversation(), m.decisions)
	return m.createMeshFromVersion(ctx, info, scope)
}

// meshVersionInfo fetches a mesh version, or mesh.ErrVersionNotFound.
func (m *MeshProvider) meshVersionInfo(ctx context.Context, meshVersionID mesh.VersionID) (*remotestore.MeshVersionInfo, error) {
	var meshVersionInfo remotestore.MeshVersionInfo
	query := make(url.Values)
	query.Set("mesh_version_id", string(meshVersionID))
	err := m.rsc.Get(ctx, requestInfo{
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

// createMeshFromVersion builds a mesh version with scope applied to its
// agents and tool calls. A nil scope runs no step or call.
func (m *MeshProvider) createMeshFromVersion(ctx context.Context, meshVersionInfo *remotestore.MeshVersionInfo, scope *boundary.ConversationScope) (*mesh.Mesh, error) {
	var builder mesh.Builder

	// Each kind of tool says what its definitions and calls are, as
	// boundary rules see them, with the names of the connections, particles
	// and memory profiles the agents have, filled in as the agents are added.
	connectionNames := map[string]string{}
	particleNames := map[string]string{}
	profileNames := map[string]string{}
	taskDefUnion := make(map[string]task.TaskDefinition)
	skillsByAgent := make(map[string][]skill.Skill)
	toolDescribers := map[string]boundary.ToolDescriber{
		"mcp":                   mcp.ToolDescriber(m.mcpGateway, connectionNames),
		resource.ReadToolScheme: mcp.ResourceReaderDescriber,
		"task":                  task.ToolDescriber(taskDefUnion),
		"particle":              particle.ToolDescriber(m.particleLoader, particleNames),
		skill.URLScheme:         skill.ToolDescriber(skillsByAgent),
	}
	if m.memoryService != nil {
		for scheme := range m.memoryService.ToolExecutors() {
			toolDescribers[scheme] = m.memoryService.ToolDescriber(profileNames)
		}
	}

	agentVersionsByID := make(map[string]*remotestore.AgentVersionInfo, len(meshVersionInfo.Agents))
	for _, agentVersionInfo := range meshVersionInfo.Agents {
		agentVersionsByID[agentVersionInfo.AgentVersionID] = agentVersionInfo
	}

	agentNodeBuilders := make(map[string]*mesh.AgentNodeBuilder)
	addAgentVersion := func(agentVersionInfo *remotestore.AgentVersionInfo) (*mesh.AgentNodeBuilder, error) {
		if b, ok := agentNodeBuilders[agentVersionInfo.AgentVersionID]; ok {
			return b, nil
		}

		selectors := make([]mcp.ConnectionToolSelector, 0, len(agentVersionInfo.McpConnections))
		for _, conn := range agentVersionInfo.McpConnections {
			selectors = append(selectors, &mcpConnectionAssociationSelector{assoc: conn})
			connectionNames[conn.McpConnectionID] = conn.McpConnectionName
		}
		sources := []boundary.ContextSource{
			mcp.NewAgentToolsProvider(m.mcpGateway, selectors, connectionNames),
		}

		for _, info := range agentVersionInfo.Particles {
			particleNames[info.InstalledParticleID] = info.InstalledParticleName
		}
		if len(agentVersionInfo.Particles) > 0 && m.particleLoader != nil {
			sources = append(sources, particle.NewAgentToolsProvider(m.particleLoader, remoteParticleAssociations(agentVersionInfo.Particles), particleNames))
		}

		for _, info := range agentVersionInfo.MemoryProfiles {
			profileNames[info.MemoryInteractionProfileID] = info.Name
		}
		if m.memoryService != nil && len(agentVersionInfo.MemoryProfiles) > 0 {
			sources = append(sources, m.memoryService.AgentContextProvider(
				meshVersionInfo.MeshID,
				memoryProfilesOf(agentVersionInfo.MemoryProfiles)))
		}

		if len(agentVersionInfo.Tasks) > 0 {
			defs := make([]task.TaskDefinition, 0, len(agentVersionInfo.Tasks))
			for _, ti := range agentVersionInfo.Tasks {
				td, err := taskDefinitionFromInfo(ti)
				if err != nil {
					return nil, fmt.Errorf("error parsing task %q: %w", ti.Name, err)
				}
				defs = append(defs, td)
				taskDefUnion[td.Name] = td
			}
			sources = append(sources, task.NewConfiguredToolsProvider(defs))
		}

		skills := make([]skill.Skill, 0, len(agentVersionInfo.Skills))
		for _, info := range agentVersionInfo.Skills {
			skills = append(skills, skillFromInfo(info))
		}
		if name, ok := skill.DuplicateName(skills); ok {
			return nil, fmt.Errorf("agent version %s has two skills named %q", agentVersionInfo.AgentVersionID, name)
		}
		if len(skills) > 0 {
			skillsByAgent[agentVersionInfo.AgentVersionID] = skills
			sources = append(sources, skill.NewContextProvider(agentVersionInfo.AgentVersionID, skills))
		}

		aimt, err := serializable.TypeFromJsonSchema(bytes.NewReader(agentVersionInfo.InputMessageType))
		if err != nil {
			return nil, fmt.Errorf("error parsing agent input message type: %w", err)
		}
		aimtm, ok := aimt.(*serializable.TMap)
		if !ok {
			return nil, fmt.Errorf("agent input message type must be a map, got %T", aimt)
		}

		b := builder.AddAgentNode(fmt.Sprintf("agent_version:%v", agentVersionInfo.AgentVersionID), aimtm, agentVersionInfo.Identity, agentVersionInfo.TaskInstructions, agentVersionInfo.Tags, agentVersionInfo.ModelComplexity.ToModelComplexity(), scope.ContextProvider(toolDescribers, append(sources, m.mcpGateway.ResourceReadTool())...))
		b.SetSendThinkingToUser(agentVersionInfo.SendThinkingToUser.Value())
		b.SetSendMessagesToUser(agentVersionInfo.SendMessagesToUser.Value())
		agentNodeBuilders[agentVersionInfo.AgentVersionID] = b
		return b, nil
	}

	for _, input := range meshVersionInfo.Inputs {
		ab, err := addAgentVersion(agentVersionsByID[input.TargetAgent])
		if err != nil {
			return nil, err
		}

		if len(input.Responses) == 0 {
			return nil, fmt.Errorf("mesh input %q has no responses", input.Name)
		}

		inputResponses := make([]*mesh.ResponseDescription, 0, len(input.Responses))
		for _, inputResponse := range input.Responses {
			rmt, err := serializable.TypeFromJsonSchema(bytes.NewReader(inputResponse.MessageType))
			if err != nil {
				return nil, fmt.Errorf("error parsing input response message type for %q: %w", inputResponse.Name, err)
			}
			rmtm, ok := rmt.(*serializable.TMap)
			if !ok {
				return nil, fmt.Errorf("input response message type must be a map, got %T", rmt)
			}
			inputResponses = append(inputResponses, &mesh.ResponseDescription{
				Name:        inputResponse.Name,
				Description: inputResponse.Description,
				MessageType: rmtm,
			})
		}
		inputResponse := inputResponses[0]
		ib := builder.AddInput(fmt.Sprintf("input:%v", input.InputID), input.Name, ab, inputResponse)
		for _, inputResponse := range inputResponses[1:] {
			ib.AddResponse(inputResponse.Name, inputResponse)
		}
	}

	for _, link := range meshVersionInfo.Links {
		from, err := addAgentVersion(agentVersionsByID[link.SourceAgent])
		if err != nil {
			return nil, err
		}

		to, err := addAgentVersion(agentVersionsByID[link.TargetAgent])
		if err != nil {
			return nil, err
		}

		if link.TransfersControl {
			from.AddTransferLink(fmt.Sprintf("link:%v", link.LinkID), link.Name, link.Description, to)
		} else {

			linkResponses := make([]*mesh.ResponseDescription, 0, len(link.Responses))
			for _, lr := range link.Responses {
				lmt, err := serializable.TypeFromJsonSchema(bytes.NewReader(lr.MessageType))
				if err != nil {
					return nil, fmt.Errorf("error parsing link response message type for %q: %w", lr.Name, err)
				}
				lmtm, ok := lmt.(*serializable.TMap)
				if !ok {
					return nil, fmt.Errorf("link response message type must be a map, got %T", lmt)
				}
				linkResponses = append(linkResponses, &mesh.ResponseDescription{
					Name:        lr.Name,
					Description: lr.Description,
					MessageType: lmtm,
				})
			}

			linkResponse := linkResponses[0]
			rlb := from.AddResponseLink(fmt.Sprintf("link:%v", link.LinkID), link.Name, link.Description, to, linkResponse)

			for _, linkResponse := range linkResponses[1:] {
				rlb.AddResponse(linkResponse.Name, linkResponse)
			}
		}
	}

	taskDefs := make([]task.TaskDefinition, 0, len(taskDefUnion))
	for _, td := range taskDefUnion {
		taskDefs = append(taskDefs, td)
	}
	toolExecutors := map[string]externaltool.ToolExecutor{
		"mcp":                   m.mcpGateway,
		resource.ReadToolScheme: m.mcpGateway.ResourceReadTool(),
		"task":                  task.NewToolHandler(taskDefs),
		skill.URLScheme:         skill.NewToolHandler(skillsByAgent, remoteSkillFileReader{m.rsc}),
	}
	if m.particleService != nil {
		toolExecutors["particle"] = particle.NewToolExecutor(m.particleService, m.db)
	}
	if m.memoryService != nil {
		maps.Copy(toolExecutors, m.memoryService.ToolExecutors())
	}
	toolHandler := scope.ToolExecutor(externaltool.NewSchemeToolExecutor(toolExecutors), toolDescribers)

	rules, err := rulesOf(ctx, m.credentials, meshVersionInfo.ModelSelectionRules)
	if err != nil {
		return nil, err
	}
	modelSet := provider.NewRuleSet(rules)
	mesh, err := builder.Build(modelSet, toolHandler, m.checkpointer, m.dispatcher, m.eventHooks, m.maxIterations, m.maxToolFailures, m.maxToolFailuresPerTool)
	if err != nil {
		return nil, err
	}
	return mesh, nil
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

// remoteParticleAssociations rewraps the wire DTO into the opaque-ID shape
// the particle runtime consumes. The install id flows through as a
// particle.ID without parsing — in cloud mode the mesh has no key for
// decoding it.
func remoteParticleAssociations(infos []*remotestore.ParticleAgentAssociationInfo) []*particle.Association {
	out := make([]*particle.Association, 0, len(infos))
	for _, info := range infos {
		var filter *configuration.InstalledParticleToolFilterSpec
		switch info.FilterType {
		case configuration.InstalledParticleToolFilterTypeList:
			filter = &configuration.InstalledParticleToolFilterSpec{
				FilterType: configuration.InstalledParticleToolFilterTypeList,
				ToolList:   info.ToolNames,
			}
		case configuration.InstalledParticleToolFilterTypePattern:
			filter = &configuration.InstalledParticleToolFilterSpec{
				FilterType:  configuration.InstalledParticleToolFilterTypePattern,
				ToolPattern: info.ToolNamePattern,
			}
		}
		out = append(out, &particle.Association{
			InstalledParticleID: particle.ID(info.InstalledParticleID),
			ToolFilter:          filter,
		})
	}
	return out
}

type mcpConnectionAssociationSelector struct {
	assoc *remotestore.McpConnectionAssociationInfo
}

func (m *mcpConnectionAssociationSelector) ConnectionID() string {
	return m.assoc.McpConnectionID
}

func (m *mcpConnectionAssociationSelector) SelectTools(tools []*mcp.ToolDefinition) []*mcp.ToolDefinition {
	switch m.assoc.FilterType {
	case configuration.McpConnectionToolFilterTypeNone:
		return tools
	case configuration.McpConnectionToolFilterTypeList:
		filtered := make([]*mcp.ToolDefinition, 0, len(m.assoc.ToolNames))
		for _, tool := range tools {
			if slices.Contains(m.assoc.ToolNames, tool.Name) {
				filtered = append(filtered, tool)
			}
		}
		return filtered
	case configuration.McpConnectionToolFilterTypePattern:
		pattern, err := regexp.Compile(m.assoc.ToolNamePattern)
		if err != nil {
			return nil
		}
		filtered := make([]*mcp.ToolDefinition, 0, len(tools))
		for _, tool := range tools {
			if pattern.MatchString(tool.Name) {
				filtered = append(filtered, tool)
			}
		}
		return filtered
	default:
		return nil
	}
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
