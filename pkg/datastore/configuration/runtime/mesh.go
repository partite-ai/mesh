package runtime

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/agent"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/modelg"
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

	actionDispatcherProvider mesh.ActionDispatcherProvider
	mcpGateway               *mcp.Gateway
	eventHooks               []eventhooks.EventHook

	particleService                 *particle.Service
	particleLoader                  particle.Loader
	particleAgentAssociationQueries configuration.ParticleAgentAssociationQueries

	routeProvider *RouteProvider

	taskDefinitionQueries configuration.TaskDefinitionQueries
	skillQueries          configuration.SkillQueries
	skillFileQueries      configuration.SkillFileQueries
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
}

func NewMeshProvider(
	db modelg.DB,
	mcpGateway *mcp.Gateway,
	actionDispatcherProvider mesh.ActionDispatcherProvider,
	eventHooks []eventhooks.EventHook,
	particleService *particle.Service,
	memoryService AgentMemoryProvider,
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

	return &MeshProvider{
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

		mcpGateway:               mcpGateway,
		actionDispatcherProvider: actionDispatcherProvider,
		eventHooks:               eventHooks,

		particleService: particleService,
		particleLoader: NewLocalParticleLoader(
			configuration.NewInstalledParticleQueries(db),
			configuration.NewParticleArtifactQueries(db),
		),
		particleAgentAssociationQueries: configuration.NewParticleAgentAssociationQueries(db),
		routeProvider:                   routeProvider,

		taskDefinitionQueries: configuration.NewTaskDefinitionQueries(db),
		skillQueries:          configuration.NewSkillQueries(db),
		skillFileQueries:      configuration.NewSkillFileQueries(db),
	}
}

func (m *MeshProvider) GetMesh(ctx context.Context, meshIDStr optional.Optional[mesh.ID], meshOrdinal optional.Optional[int], meshVersionLabel optional.Optional[string], routeIDStr optional.Optional[mesh.RouteID]) (mesh.ID, *mesh.Mesh, mesh.VersionID, error) {
	var resolvedVersion *configuration.MeshVersion
	if meshIDStr.HasValue() {
		meshID, err := common.ParseID[configuration.Mesh](string(meshIDStr.Value()))
		if err != nil {
			return "", nil, "", fmt.Errorf("invalid mesh_id %q: %w", meshIDStr.Value(), err)
		}
		if meshOrdinal.HasValue() {
			version, err := m.meshVersionQueries.GetMeshVersionByOrdinal(ctx, meshID, meshOrdinal.Value())
			if err != nil {
				return "", nil, "", err
			}

			resolvedVersion = version
		} else if meshVersionLabel.HasValue() {
			version, err := m.meshVersionQueries.GetMeshVersionByLabel(ctx, meshID, meshVersionLabel.Value())
			if err != nil {
				return "", nil, "", err
			}

			resolvedVersion = version
		} else {
			version, err := m.meshVersionQueries.GetDraftMeshVersion(ctx, meshID)
			if err != nil {
				return "", nil, "", err
			}
			resolvedVersion = version
		}
	} else if routeIDStr.HasValue() {
		routeID, err := common.ParseID[configuration.Route](string(routeIDStr.Value()))
		if err != nil {
			return "", nil, "", fmt.Errorf("invalid route_id %q: %w", routeIDStr.Value(), err)
		}

		version, err := m.routeProvider.GetRouteVersion(ctx, routeID)
		if err != nil {
			return "", nil, "", err
		}

		resolvedVersion = version
	} else {
		return "", nil, "", fmt.Errorf("invalid request, mesh_id or route_id are required.")
	}

	m2, err := m.createMeshFromVersion(ctx, resolvedVersion)
	if err != nil {
		return "", nil, "", err
	}

	return mesh.ID(resolvedVersion.MeshID.ExternalRepresentation()), m2, mesh.VersionID(resolvedVersion.ID.ExternalRepresentation()), nil
}

func (m *MeshProvider) GetMeshVersion(ctx context.Context, meshVersionIDStr mesh.VersionID) (*mesh.Mesh, error) {
	meshVersionID, err := common.ParseID[configuration.MeshVersion](string(meshVersionIDStr))
	if err != nil {
		return nil, fmt.Errorf("invalid mesh_version_id %q: %w", meshVersionIDStr, err)
	}
	mv, err := m.meshVersionQueries.GetMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	return m.createMeshFromVersion(ctx, mv)
}

func (m *MeshProvider) createMeshFromVersion(ctx context.Context, meshVersion *configuration.MeshVersion) (*mesh.Mesh, error) {
	inputs, err := m.inputQueries.FindInputsForMeshVersion(ctx, meshVersion.ID)
	if err != nil {
		return nil, err
	}

	var builder mesh.Builder

	agentNodeBuilders := make(map[configuration.AgentVersionID]*mesh.AgentNodeBuilder)
	taskDefUnion := make(map[string]task.TaskDefinition)
	skillsByAgent := make(map[string][]skill.Skill)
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
		}

		contextProvider := mesh.MultiContextProvider{
			mcp.NewAgentToolsProvider(m.mcpGateway, selectors),
		}

		particleAssocs, err := m.particleAgentAssociationQueries.FindParticleAgentAssociationsForAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}
		if len(particleAssocs) > 0 {
			contextProvider = append(contextProvider, particle.NewAgentToolsProvider(m.particleLoader, localParticleAssociations(particleAssocs)))
		}

		if m.memoryService != nil {
			profiles, err := m.memoryInteractionProfileAgentAssociationQueries.
				FindMemoryInteractionProfilesForAgentVersion(ctx, agentVersionID)
			if err != nil {
				return nil, err
			}
			if len(profiles) > 0 {
				contextProvider = append(contextProvider, m.memoryService.AgentContextProvider(
					meshVersion.MeshID.ExternalRepresentation(), memoryProfilesOf(profiles)))
			}
		}

		taskDefinitions, err := m.taskDefinitionQueries.FindTaskDefinitionsForAgentVersion(ctx, agentVersionID)
		if err != nil {
			return nil, err
		}

		var taskDefs []task.TaskDefinition
		for _, t := range taskDefinitions {
			td := taskDefinitionFromConfig(t)
			taskDefs = append(taskDefs, td)
			taskDefUnion[td.Name] = td
		}

		if av.AskQuestionsToUser.Value() {
			const askQuestion = "ask_question"
			alreadyLocal := slices.ContainsFunc(taskDefs, func(td task.TaskDefinition) bool {
				return td.Name == askQuestion
			})
			if !alreadyLocal {
				aqDef, ok := taskDefUnion[askQuestion]
				if !ok {
					aq, err := m.taskDefinitionQueries.GetTaskDefinitionByName(ctx, askQuestion)
					if err != nil && !errors.Is(err, sql.ErrNoRows) {
						return nil, err
					}
					if aq != nil {
						aqDef, ok = taskDefinitionFromConfig(aq), true
						taskDefUnion[askQuestion] = aqDef
					}
				}
				if ok {
					taskDefs = append(taskDefs, aqDef)
				}
			}
		}

		if len(taskDefs) > 0 {
			contextProvider = append(contextProvider, task.NewConfiguredToolsProvider(taskDefs))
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
			contextProvider = append(contextProvider, skill.NewContextProvider(agentKey, skills))
		}

		tags := make(map[string]string, len(av.Tags))
		for _, tag := range av.Tags {
			tags[tag.Name] = tag.Value
		}
		agent := agent.NewAgent(
			av.Identity.Value(),
			av.TaskInstructions,
			tags,
			av.ModelComplexity,
		)

		b := builder.AddAgentNode(fmt.Sprintf("agent_version:%s", agentVersionID.ExternalRepresentation()), av.InputMessageType, agent, contextProvider)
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

	modelSet := NewModelSet(rules)

	taskDefs := make([]task.TaskDefinition, 0, len(taskDefUnion))
	for _, td := range taskDefUnion {
		taskDefs = append(taskDefs, td)
	}
	toolExecutors := map[string]externaltool.ToolExecutor{
		"mcp":                   m.mcpGateway,
		resource.ReadToolScheme: m.mcpGateway.ResourceReadTool(),
		"task":                  task.NewToolHandler(taskDefs),
		"particle":              particle.NewToolExecutor(m.particleService),
		skill.URLScheme:         skill.NewToolHandler(skillsByAgent, localSkillFileReader{m.skillFileQueries}),
	}
	if m.memoryService != nil {
		maps.Copy(toolExecutors, m.memoryService.ToolExecutors())
	}
	toolHandler := externaltool.NewSchemeToolExecutor(toolExecutors)

	mesh, err := builder.Build(modelSet, toolHandler, m.actionDispatcherProvider, m.eventHooks)
	if err != nil {
		return nil, err
	}
	return mesh, nil
}

func taskDefinitionFromConfig(t *configuration.TaskDefinition) task.TaskDefinition {
	return task.TaskDefinition{
		Name:             t.Name,
		Description:      t.Description,
		InputMessageType: messagetype.MessageTypeFromSerializableType(t.InputMessageType),
		OutputType:       t.OutputMessageType,
	}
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
