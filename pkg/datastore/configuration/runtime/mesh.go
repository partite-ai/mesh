package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	convruntime "github.com/partite-ai/mesh/pkg/datastore/conversation/runtime"
	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/optional"
)

type MeshProvider struct {
	meshVersionQueries                              configuration.MeshVersionQueries
	inputQueries                                    configuration.InputQueries
	agentVersionQueries                             configuration.AgentVersionQueries
	linkQueries                                     configuration.LinkQueries
	mcpConnectionQueries                            configuration.McpConnectionQueries
	mcpConnectionAgentAssociationQueries            configuration.McpConnectionAgentAssociationQueries
	inputResponseQueries                            configuration.InputResponseQueries
	linkResponseQueries                             configuration.LinkResponseQueries
	modelSetRuleQueries                             configuration.ModelSetRuleQueries
	memoryInteractionProfileAgentAssociationQueries configuration.MemoryInteractionProfileAgentAssociationQueries
	memoryService                                   AgentMemoryProvider

	// db is where particles keep their KV.
	db          *tx.DB
	credentials credential.Service

	// Every mesh runs against these. Each mesh gets its own model set and
	// tool executors.
	checkpointer  mesh.Checkpointer
	dispatcher    mesh.Dispatcher
	eventHooks    []eventhooks.EventHook
	maxIterations int

	maxToolFailures        int
	maxToolFailuresPerTool int
	mcpGateway             *mcp.Gateway

	// boundarySource resolves the boundaries of a conversation's mesh, and
	// decisions keeps the tool calls they refuse.
	boundarySource *BoundarySource
	decisions      boundary.DecisionRecorder

	// wrapToolExecutor, when set, is given the tool executor of each mesh and
	// returns the one the mesh uses.
	wrapToolExecutor func(externaltool.ToolExecutor) externaltool.ToolExecutor

	particleService                 *particle.Service
	particleLoader                  particle.Loader
	particleAgentAssociationQueries configuration.ParticleAgentAssociationQueries
	installedParticleQueries        configuration.InstalledParticleQueries

	routeProvider *RouteProvider

	taskDefinitionQueries       configuration.TaskDefinitionQueries
	taskDefinitionUIFormQueries configuration.TaskDefinitionUIFormQueries
	skillQueries                configuration.SkillQueries
	skillFileQueries            configuration.SkillFileQueries
}

// An AgentMemoryProvider is what one agent contributes to its own turns
// from the memory its mesh holds.
//
// It is the memory engine, named here as the little of it that building a mesh
// needs. The interface is stated by the caller so that the configuration of a
// mesh does not depend on the engine that serves it.
type AgentMemoryProvider interface {
	AgentContextProvider(
		meshID string,
		profiles []*memory.InteractionProfile,
	) *memory.AgentContextProvider

	// ToolExecutors answer the memory tools that the providers above offer, by
	// the URL scheme of each one.
	ToolExecutors() map[string]externaltool.ToolExecutor

	// ToolDescriber says what those tools are as boundary rules see them, and
	// what input each takes. profileNames are the names of the profiles, by
	// ID, filled in as the mesh is built.
	ToolDescriber(profileNames map[string]string) boundary.ToolDescriber
}

// A MeshProviderOption changes how a MeshProvider builds its meshes.
type MeshProviderOption func(*MeshProvider)

// WithToolExecutorWrapper has each mesh call its tools through what wrap
// returns for the tool executor the mesh would use otherwise.
func WithToolExecutorWrapper(wrap func(externaltool.ToolExecutor) externaltool.ToolExecutor) MeshProviderOption {
	return func(m *MeshProvider) {
		m.wrapToolExecutor = wrap
	}
}

func NewMeshProvider(
	db *tx.DB,
	credentials credential.Service,
	mcpGateway *mcp.Gateway,
	checkpointer mesh.Checkpointer,
	dispatcher mesh.Dispatcher,
	eventHooks []eventhooks.EventHook,
	maxIterations int,
	maxToolFailures int,
	maxToolFailuresPerTool int,
	particleService *particle.Service,
	memoryService AgentMemoryProvider,
	decisions boundary.DecisionRecorder,
	opts ...MeshProviderOption,
) *MeshProvider {
	meshVersionQueries := configuration.NewMeshVersionQueries(db)
	inputQueries := configuration.NewInputQueries(db)
	agentVersionQueries := configuration.NewAgentVersionQueries(db)
	linkQueries := configuration.NewLinkQueries(db)
	mcpConnectionQueries := configuration.NewMcpConnectionQueries(db)
	mcpConnectionAgentAssociationQueries := configuration.NewMcpConnectionAgentAssociationQueries(db)
	inputResponseQueries := configuration.NewInputResponseQueries(db)
	linkResponseQueries := configuration.NewLinkResponseQueries(db)
	modelSetRuleQueries := configuration.NewModelSetRuleQueries(db)
	memoryInteractionProfileAgentAssociationQueries := configuration.NewMemoryInteractionProfileAgentAssociationQueries(db)
	routeProvider := NewRouteProvider(db)

	m := &MeshProvider{
		db:                                   db,
		credentials:                          credentials,
		meshVersionQueries:                   meshVersionQueries,
		inputQueries:                         inputQueries,
		agentVersionQueries:                  agentVersionQueries,
		linkQueries:                          linkQueries,
		mcpConnectionQueries:                 mcpConnectionQueries,
		mcpConnectionAgentAssociationQueries: mcpConnectionAgentAssociationQueries,
		modelSetRuleQueries:                  modelSetRuleQueries,
		memoryInteractionProfileAgentAssociationQueries: memoryInteractionProfileAgentAssociationQueries,
		memoryService:        memoryService,
		inputResponseQueries: inputResponseQueries,
		linkResponseQueries:  linkResponseQueries,

		mcpGateway:     mcpGateway,
		boundarySource: NewBoundarySource(db),
		decisions:      decisions,
		checkpointer:   checkpointer,
		dispatcher:     dispatcher,
		eventHooks:     eventHooks,
		maxIterations:  maxIterations,

		maxToolFailures:        maxToolFailures,
		maxToolFailuresPerTool: maxToolFailuresPerTool,

		particleService: particleService,
		particleLoader: NewLocalParticleLoader(
			configuration.NewInstalledParticleQueries(db),
			configuration.NewParticleArtifactQueries(db),
		),
		particleAgentAssociationQueries: configuration.NewParticleAgentAssociationQueries(db),
		installedParticleQueries:        configuration.NewInstalledParticleQueries(db),
		routeProvider:                   routeProvider,

		taskDefinitionQueries:       configuration.NewTaskDefinitionQueries(db),
		taskDefinitionUIFormQueries: configuration.NewTaskDefinitionUIFormQueries(db),
		skillQueries:                configuration.NewSkillQueries(db),
		skillFileQueries:            configuration.NewSkillFileQueries(db),
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

func (m *MeshProvider) GetMesh(ctx context.Context, meshIDStr optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeIDStr optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	resolvedVersion, err := m.referencedVersion(ctx, meshIDStr, meshOrdinal, meshVersionLabel, routeIDStr)
	if err != nil {
		return "", nil, "", err
	}
	m2, err := m.createMeshFromVersion(ctx, resolvedVersion, nil)
	if err != nil {
		return "", nil, "", err
	}
	return mesh.ID(resolvedVersion.MeshID.ExternalRepresentation()), m2, mesh.VersionID(resolvedVersion.ID.ExternalRepresentation()), nil
}

func (m *MeshProvider) ResolveMeshVersion(ctx context.Context, meshIDStr optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeIDStr optional.Optional[mesh.RouteID]) (mesh.ID, mesh.VersionID, error) {
	resolvedVersion, err := m.referencedVersion(ctx, meshIDStr, meshOrdinal, meshVersionLabel, routeIDStr)
	if err != nil {
		return "", "", err
	}
	return mesh.ID(resolvedVersion.MeshID.ExternalRepresentation()), mesh.VersionID(resolvedVersion.ID.ExternalRepresentation()), nil
}

// referencedVersion reads the mesh version a mesh ID with an ordinal, a label
// or neither (the draft), or a route names.
func (m *MeshProvider) referencedVersion(ctx context.Context, meshIDStr optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeIDStr optional.Optional[mesh.RouteID]) (*configuration.MeshVersion, error) {
	var resolvedVersion *configuration.MeshVersion
	if meshIDStr.HasValue() {
		meshID, err := common.ParseID[configuration.Mesh](string(meshIDStr.Value()))
		if err != nil {
			return nil, fmt.Errorf("invalid mesh_id %q: %w", meshIDStr.Value(), err)
		}
		if meshOrdinal.HasValue() {
			version, err := m.meshVersionQueries.GetMeshVersionByOrdinal(ctx, meshID, meshOrdinal.Value())
			if err != nil {
				return nil, err
			}

			resolvedVersion = version
		} else if meshVersionLabel.HasValue() {
			version, err := m.meshVersionQueries.GetMeshVersionByLabel(ctx, meshID, meshVersionLabel.Value())
			if err != nil {
				return nil, err
			}

			resolvedVersion = version
		} else {
			version, err := m.meshVersionQueries.GetDraftMeshVersion(ctx, meshID)
			if err != nil {
				return nil, err
			}
			resolvedVersion = version
		}
	} else if routeIDStr.HasValue() {
		routeID, err := common.ParseID[configuration.Route](string(routeIDStr.Value()))
		if err != nil {
			return nil, fmt.Errorf("invalid route_id %q: %w", routeIDStr.Value(), err)
		}

		version, err := m.routeProvider.GetRouteVersion(ctx, routeID)
		if err != nil {
			return nil, err
		}

		resolvedVersion = version
	} else {
		return nil, fmt.Errorf("invalid request, mesh_id or route_id are required.")
	}

	return resolvedVersion, nil
}

// GetMeshVersion builds a mesh version for queueing requests. Its agents run
// no steps and make no tool calls: those run on the mesh GetConversationMesh
// builds, with the conversation's boundaries.
func (m *MeshProvider) GetMeshVersion(ctx context.Context, meshVersionID mesh.VersionID) (*mesh.Mesh, error) {
	mv, err := m.meshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	return m.createMeshFromVersion(ctx, mv, nil)
}

// GetConversationMesh builds the mesh convo runs on, with the boundaries of
// its mesh and of the access point it was created through applied to what
// its agents are given and the tools they call.
func (m *MeshProvider) GetConversationMesh(ctx context.Context, convo *convruntime.Conversation) (*mesh.Mesh, error) {
	mv, err := m.meshVersion(ctx, convo.MeshVersionID)
	if err != nil {
		return nil, err
	}
	boundaryMesh, route, _, boundaries, err := m.boundarySource.ResolveBoundaryTarget(ctx, string(convo.MeshVersionID), convo.RouteID.Value(), convo.AccessPointID, boundary.Caller{})
	if err != nil {
		return nil, err
	}
	scope := boundary.NewConversationScope(boundaries, boundaryMesh, route, convo.BoundaryConversation(), m.decisions)
	return m.createMeshFromVersion(ctx, mv, scope)
}

// meshVersion reads a mesh version, or mesh.ErrVersionNotFound.
func (m *MeshProvider) meshVersion(ctx context.Context, meshVersionIDStr mesh.VersionID) (*configuration.MeshVersion, error) {
	meshVersionID, err := common.ParseID[configuration.MeshVersion](string(meshVersionIDStr))
	if err != nil {
		return nil, fmt.Errorf("invalid mesh_version_id %q: %w", meshVersionIDStr, err)
	}
	mv, err := m.meshVersionQueries.GetMeshVersion(ctx, meshVersionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", mesh.ErrVersionNotFound, meshVersionIDStr)
	}
	return mv, err
}

// createMeshFromVersion builds meshVersion with scope applied to its agents
// and tool calls. A nil scope runs no step or call.
func (m *MeshProvider) createMeshFromVersion(ctx context.Context, meshVersion *configuration.MeshVersion, scope *boundary.ConversationScope) (*mesh.Mesh, error) {
	inputs, err := m.inputQueries.FindInputsForMeshVersion(ctx, meshVersion.ID)
	if err != nil {
		return nil, err
	}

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

	agentNodeBuilders := make(map[configuration.AgentVersionID]*mesh.AgentNodeBuilder)
	addAgentVersion := func(agentVersionID configuration.AgentVersionID) (*mesh.AgentNodeBuilder, error) {
		if b, ok := agentNodeBuilders[agentVersionID]; ok {
			return b, nil
		}

		av, err := m.agentVersionQueries.GetAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}

		connectionAssocs, err := m.mcpConnectionAgentAssociationQueries.FindMcpConnectionAgentAssociationsForAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}

		selectors := make([]mcp.ConnectionToolSelector, 0, len(connectionAssocs))
		for _, connectionAssoc := range connectionAssocs {
			selectors = append(selectors, &mcpConnectionAssociationSelector{assoc: connectionAssoc})
			id := connectionAssoc.McpConnectionID.ExternalRepresentation()
			if _, named := connectionNames[id]; !named {
				connection, err := m.mcpConnectionQueries.GetMcpConnectionByID(ctx, connectionAssoc.McpConnectionID)
				if err != nil {
					return nil, err
				}
				connectionNames[id] = connection.Name
			}
		}

		sources := []boundary.ContextSource{
			mcp.NewAgentToolsProvider(m.mcpGateway, selectors, connectionNames),
		}

		particleAssocs, err := m.particleAgentAssociationQueries.FindParticleAgentAssociationsForAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}
		for _, particleAssoc := range particleAssocs {
			id := particleAssoc.InstalledParticleID.ExternalRepresentation()
			if _, named := particleNames[id]; !named {
				installed, err := m.installedParticleQueries.GetInstalledParticle(ctx, particleAssoc.InstalledParticleID)
				if err != nil {
					return nil, err
				}
				particleNames[id] = installed.Name
			}
		}
		if len(particleAssocs) > 0 {
			sources = append(sources, particle.NewAgentToolsProvider(m.particleLoader, localParticleAssociations(particleAssocs), particleNames))
		}

		if m.memoryService != nil {
			profiles, err := m.memoryInteractionProfileAgentAssociationQueries.
				FindMemoryInteractionProfilesForAgentVersion(ctx, agentVersionID)
			if err != nil {
				return nil, err
			}
			for _, profile := range profiles {
				profileNames[profile.ID.ExternalRepresentation()] = profile.Name
			}
			if len(profiles) > 0 {
				sources = append(sources, m.memoryService.AgentContextProvider(
					meshVersion.MeshID.ExternalRepresentation(), memoryProfilesOf(profiles)))
			}
		}

		taskDefinitions, err := m.taskDefinitionQueries.FindTaskDefinitionsForAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}

		var taskDefs []task.TaskDefinition
		for _, t := range taskDefinitions {
			td, err := m.taskDefinitionFromConfig(ctx, t)
			if err != nil {
				return nil, err
			}
			taskDefs = append(taskDefs, td)
			taskDefUnion[td.Name] = td
		}

		if len(taskDefs) > 0 {
			sources = append(sources, task.NewConfiguredToolsProvider(taskDefs))
		}

		skillRows, err := m.skillQueries.FindSkillsForAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}
		skillFileRows, err := m.skillFileQueries.FindSkillFilesForAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}
		filePathsBySkill := make(map[configuration.SkillID][]string)
		for _, f := range skillFileRows {
			filePathsBySkill[f.SkillID] = append(filePathsBySkill[f.SkillID], f.Path)
		}
		skills := make([]skill.Skill, 0, len(skillRows))
		for _, row := range skillRows {
			skills = append(skills, skillFromConfig(row, filePathsBySkill[row.ID]))
		}
		if name, ok := skill.DuplicateName(skills); ok {
			return nil, fmt.Errorf("agent version %s has two skills named %q", agentVersionID.ExternalRepresentation(), name)
		}
		if len(skills) > 0 {
			agentKey := agentVersionID.ExternalRepresentation()
			skillsByAgent[agentKey] = skills
			sources = append(sources, skill.NewContextProvider(agentKey, skills))
		}

		tags := make(map[string]string, len(av.Tags))
		for _, tag := range av.Tags {
			tags[tag.Name] = tag.Value
		}

		b := builder.AddAgentNode(fmt.Sprintf("agent_version:%s", agentVersionID.ExternalRepresentation()), av.InputMessageType, av.Identity.Value(), av.TaskInstructions, tags, av.ModelComplexity, scope.ContextProvider(toolDescribers, append(sources, m.mcpGateway.ResourceReadTool())...))
		b.SetSendThinkingToUser(av.SendThinkingToUser.Value())
		b.SetSendMessagesToUser(av.SendMessagesToUser.Value())

		agentNodeBuilders[agentVersionID] = b
		return b, nil
	}

	for _, input := range inputs {
		agentVersion, err := m.agentVersionQueries.GetAgentVersion(ctx, input.AgentVersionID)
		if err != nil {
			return nil, err
		}

		ab, err := addAgentVersion(agentVersion.ID)
		if err != nil {
			return nil, err
		}

		inputResponses, err := m.inputResponseQueries.FindResponsesForInput(ctx, input.ID)
		if err != nil {
			return nil, err
		}

		if len(inputResponses) == 0 {
			return nil, fmt.Errorf("mesh input %q has no responses", input.Name)
		}

		inputResponse := inputResponses[0]
		ib := builder.AddInput(fmt.Sprintf("input:%s", input.ID.ExternalRepresentation()), input.Name, ab, &mesh.ResponseDescription{
			Name:        inputResponse.Name,
			Description: inputResponse.Description,
			MessageType: inputResponse.MessageType,
		})
		for _, inputResponse := range inputResponses[1:] {
			ib.AddResponse(inputResponse.Name, &mesh.ResponseDescription{
				Name:        inputResponse.Name,
				Description: inputResponse.Description,
				MessageType: inputResponse.MessageType,
			})
		}
	}

	links, err := m.linkQueries.FindLinksForMeshVersion(ctx, meshVersion.ID)
	if err != nil {
		return nil, err
	}

	for _, link := range links {
		from, err := addAgentVersion(link.FromAgentVersionID)
		if err != nil {
			return nil, err
		}

		to, err := addAgentVersion(link.ToAgentVersionID)
		if err != nil {
			return nil, err
		}

		if link.TransfersControl {
			from.AddTransferLink(fmt.Sprintf("link:%s", link.ID.ExternalRepresentation()), link.Name, link.Description.Value(), to)
		} else {
			linkResponses, err := m.linkResponseQueries.FindResponsesForLink(ctx, link.ID)
			if err != nil {
				return nil, err
			}

			if len(linkResponses) == 0 {
				return nil, fmt.Errorf("link %s does not have any responses", link.ID.ExternalRepresentation())
			}

			linkResponse := linkResponses[0]
			rlb := from.AddResponseLink(fmt.Sprintf("link:%s", link.ID.ExternalRepresentation()), link.Name, link.Description.Value(), to, &mesh.ResponseDescription{
				Name:        linkResponse.Name,
				Description: linkResponse.Description,
				MessageType: linkResponse.MessageType,
			})

			for _, linkResponse := range linkResponses[1:] {
				rlb.AddResponse(linkResponse.Name, &mesh.ResponseDescription{
					Name:        linkResponse.Name,
					Description: linkResponse.Description,
					MessageType: linkResponse.MessageType,
				})
			}
		}
	}

	rules, err := m.modelSetRuleQueries.GetAllModelSetRulesByModelSet(ctx, meshVersion.ModelSetID)
	if err != nil {
		return nil, err
	}

	modelSet, err := NewModelSet(ctx, m.credentials, rules)
	if err != nil {
		return nil, err
	}

	taskDefs := make([]task.TaskDefinition, 0, len(taskDefUnion))
	for _, td := range taskDefUnion {
		taskDefs = append(taskDefs, td)
	}
	toolExecutors := map[string]externaltool.ToolExecutor{
		"mcp":                   m.mcpGateway,
		resource.ReadToolScheme: m.mcpGateway.ResourceReadTool(),
		"task":                  task.NewToolHandler(taskDefs),
		"particle":              particle.NewToolExecutor(m.particleService, m.db),
		skill.URLScheme:         skill.NewToolHandler(skillsByAgent, localSkillFileReader{m.skillFileQueries}),
	}
	if m.memoryService != nil {
		maps.Copy(toolExecutors, m.memoryService.ToolExecutors())
	}
	var toolHandler externaltool.ToolExecutor = externaltool.NewSchemeToolExecutor(toolExecutors)
	if m.wrapToolExecutor != nil {
		toolHandler = m.wrapToolExecutor(toolHandler)
	}
	// A call is checked before anything else sees it.
	toolHandler = scope.ToolExecutor(toolHandler, toolDescribers)

	mesh, err := builder.Build(modelSet, toolHandler, m.checkpointer, m.dispatcher, m.eventHooks, m.maxIterations, m.maxToolFailures, m.maxToolFailuresPerTool)
	if err != nil {
		return nil, err
	}
	return mesh, nil
}

func (m *MeshProvider) taskDefinitionFromConfig(ctx context.Context, t *configuration.TaskDefinition) (task.TaskDefinition, error) {
	forms, err := m.taskDefinitionUIFormQueries.FindTaskDefinitionUIFormsForTaskDefinition(ctx, t.ID)
	if err != nil {
		return task.TaskDefinition{}, err
	}
	uiForms := make([]task.UIForm, 0, len(forms))
	for _, f := range forms {
		uiForms = append(uiForms, task.UIForm{Type: task.UIFormType(f.Type), Definition: f.Definition})
	}
	return task.TaskDefinition{
		Name:             t.Name,
		Description:      t.Description,
		InputMessageType: messagetype.MessageTypeFromSerializableType(t.InputMessageType),
		OutputType:       t.OutputMessageType,
		UIForms:          uiForms,
	}, nil
}

func skillFromConfig(s *configuration.Skill, filePaths []string) skill.Skill {
	return skill.Skill{
		ID:           s.ID.ExternalRepresentation(),
		Name:         s.DeclaredName,
		Description:  s.Description,
		Instructions: s.Instructions,
		FilePaths:    filePaths,
	}
}

type mcpConnectionAssociationSelector struct {
	assoc *configuration.McpConnectionAgentAssociation
}

func (m *mcpConnectionAssociationSelector) ConnectionID() string {
	return m.assoc.McpConnectionID.ExternalRepresentation()
}

func (m *mcpConnectionAssociationSelector) SelectTools(tools []*mcp.ToolDefinition) []*mcp.ToolDefinition {
	if m.assoc.ToolFilter == nil {
		return tools
	}
	switch m.assoc.ToolFilter.FilterType {
	case configuration.McpConnectionToolFilterTypeNone:
		return tools
	case configuration.McpConnectionToolFilterTypeList:
		filtered := make([]*mcp.ToolDefinition, 0, len(m.assoc.ToolFilter.ToolList))
		for _, tool := range tools {
			if slices.Contains(m.assoc.ToolFilter.ToolList, tool.Name) {
				filtered = append(filtered, tool)
			}
		}
		return filtered
	case configuration.McpConnectionToolFilterTypePattern:
		pattern, err := regexp.Compile(m.assoc.ToolFilter.ToolPattern)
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

// localParticleAssociations rewraps the local typed associations into
// the opaque-ID shape the particle runtime consumes. The install id
// flips from configuration.InstalledParticleID (int64) to particle.ID
// (the local ExternalRep string); the executor looks bindings up by
// install id at dispatch time, since bindings live on the install.
func localParticleAssociations(in []*configuration.ParticleAgentAssociation) []*particle.Association {
	out := make([]*particle.Association, 0, len(in))
	for _, a := range in {
		out = append(out, &particle.Association{
			InstalledParticleID: particle.ID(a.InstalledParticleID.ExternalRepresentation()),
			ToolFilter:          a.ToolFilter,
		})
	}
	return out
}

// memoryProfilesOf turns the profile rows into the ones the memory engine
// reads.
func memoryProfilesOf(rows []*configuration.MemoryInteractionProfile) []*memory.InteractionProfile {
	out := make([]*memory.InteractionProfile, len(rows))
	for i, row := range rows {
		out[i] = profileOf(row)
	}
	return out
}
