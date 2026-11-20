package meshgraph

import (
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/eventhooks"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
)

// An AgentMemoryProvider is what one agent contributes to its own turns
// from the memory its mesh holds.
//
// It is the memory engine, named here as the little of it that building a mesh
// needs. The interface is stated by the caller so that building a mesh does
// not depend on the engine that serves it.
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

// A Builder builds meshes from graphs. Every mesh it builds runs against the
// same checkpointer, dispatcher, hooks and limits; each gets its own model set
// and tool executors.
type Builder struct {
	credentials credential.Service
	mcpGateway  *mcp.Gateway

	// particleTools and particleManifests are nil where particles do not run.
	particleTools     *particle.ToolExecutor
	particleManifests particle.ManifestReader
	// memoryProvider is nil where agents have no memory.
	memoryProvider AgentMemoryProvider
	skillFiles     skill.FileReader

	checkpointer           mesh.Checkpointer
	dispatcher             mesh.Dispatcher
	eventHooks             []eventhooks.EventHook
	maxIterations          int
	maxToolFailures        int
	maxToolFailuresPerTool int

	// wrapToolExecutor, when set, is given the tool executor of each mesh and
	// returns the one the mesh uses.
	wrapToolExecutor func(externaltool.ToolExecutor) externaltool.ToolExecutor
}

// NewBuilder returns a builder of meshes. wrapToolExecutor is nil when each
// mesh calls its tools directly.
func NewBuilder(
	credentials credential.Service,
	mcpGateway *mcp.Gateway,
	particleTools *particle.ToolExecutor,
	particleManifests particle.ManifestReader,
	memoryProvider AgentMemoryProvider,
	skillFiles skill.FileReader,
	checkpointer mesh.Checkpointer,
	dispatcher mesh.Dispatcher,
	eventHooks []eventhooks.EventHook,
	maxIterations int,
	maxToolFailures int,
	maxToolFailuresPerTool int,
	wrapToolExecutor func(externaltool.ToolExecutor) externaltool.ToolExecutor,
) *Builder {
	return &Builder{
		credentials:            credentials,
		mcpGateway:             mcpGateway,
		particleTools:          particleTools,
		particleManifests:      particleManifests,
		memoryProvider:         memoryProvider,
		skillFiles:             skillFiles,
		checkpointer:           checkpointer,
		dispatcher:             dispatcher,
		eventHooks:             eventHooks,
		maxIterations:          maxIterations,
		maxToolFailures:        maxToolFailures,
		maxToolFailuresPerTool: maxToolFailuresPerTool,
		wrapToolExecutor:       wrapToolExecutor,
	}
}

// Build builds the mesh of graph with scope applied to its agents and tool
// calls. A nil scope runs no step or call.
func (b *Builder) Build(graph *Graph, scope *boundary.ConversationScope) (*mesh.Mesh, error) {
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
		"mcp":                   mcp.ToolDescriber(b.mcpGateway, connectionNames),
		resource.ReadToolScheme: mcp.ResourceReaderDescriber,
		"task":                  task.ToolDescriber(taskDefUnion),
		"particle":              particle.ToolDescriber(b.particleManifests, particleNames),
		skill.URLScheme:         skill.ToolDescriber(skillsByAgent),
	}
	if b.memoryProvider != nil {
		for scheme := range b.memoryProvider.ToolExecutors() {
			toolDescribers[scheme] = b.memoryProvider.ToolDescriber(profileNames)
		}
	}

	agentNodeBuilders := make(map[configuration.EncodedAgentVersionID]*mesh.AgentNodeBuilder)
	addAgentVersion := func(agentVersionID configuration.EncodedAgentVersionID) (*mesh.AgentNodeBuilder, error) {
		if nb, ok := agentNodeBuilders[agentVersionID]; ok {
			return nb, nil
		}
		av, ok := graph.AgentVersions[agentVersionID]
		if !ok {
			return nil, fmt.Errorf("the mesh version names agent version %s, which it does not have", agentVersionID)
		}

		selectors := make([]mcp.ConnectionToolSelector, 0, len(av.McpConnections))
		for _, connection := range av.McpConnections {
			selectors = append(selectors, &mcpConnectionToolSelector{connection: connection})
			connectionNames[string(connection.ID)] = connection.Name
		}
		sources := []boundary.ContextSource{
			mcp.NewAgentToolsProvider(b.mcpGateway, selectors, connectionNames),
		}

		associations := make([]*particle.Association, 0, len(av.Particles))
		for _, p := range av.Particles {
			particleNames[string(p.InstalledParticleID)] = p.Name
			associations = append(associations, &particle.Association{
				InstalledParticleID: p.InstalledParticleID,
				ToolFilter:          p.ToolFilter,
			})
		}
		if len(associations) > 0 && b.particleManifests != nil {
			sources = append(sources, particle.NewAgentToolsProvider(b.particleManifests, associations, particleNames))
		}

		if b.memoryProvider != nil && len(av.MemoryProfiles) > 0 {
			for _, profile := range av.MemoryProfiles {
				profileNames[string(profile.ID)] = profile.Name
			}
			sources = append(sources, b.memoryProvider.AgentContextProvider(string(graph.MeshID), av.MemoryProfiles))
		}

		if len(av.Tasks) > 0 {
			for _, td := range av.Tasks {
				taskDefUnion[td.Name] = td
			}
			sources = append(sources, task.NewConfiguredToolsProvider(av.Tasks))
		}

		if name, ok := skill.DuplicateName(av.Skills); ok {
			return nil, fmt.Errorf("agent version %s has two skills named %q", av.ID, name)
		}
		if len(av.Skills) > 0 {
			skillsByAgent[string(av.ID)] = av.Skills
			sources = append(sources, skill.NewContextProvider(string(av.ID), av.Skills))
		}

		nb := builder.AddAgentNode(fmt.Sprintf("agent_version:%s", av.ID), av.InputMessageType, av.Identity, av.TaskInstructions, av.Tags, av.ModelComplexity, scope.ContextProvider(toolDescribers, append(sources, b.mcpGateway.ResourceReadTool())...))
		nb.SetSendThinkingToUser(av.SendThinkingToUser)
		nb.SetSendMessagesToUser(av.SendMessagesToUser)
		agentNodeBuilders[agentVersionID] = nb
		return nb, nil
	}

	for _, input := range graph.Inputs {
		nb, err := addAgentVersion(input.AgentVersionID)
		if err != nil {
			return nil, err
		}
		if len(input.Responses) == 0 {
			return nil, fmt.Errorf("mesh input %q has no responses", input.Name)
		}
		responses := responseDescriptionsOf(input.Responses)
		ib := builder.AddInput(fmt.Sprintf("input:%s", input.ID), input.Name, nb, responses[0])
		for _, response := range responses[1:] {
			ib.AddResponse(response.Name, response)
		}
	}

	for _, link := range graph.Links {
		from, err := addAgentVersion(link.FromAgentVersionID)
		if err != nil {
			return nil, err
		}
		to, err := addAgentVersion(link.ToAgentVersionID)
		if err != nil {
			return nil, err
		}
		if link.TransfersControl {
			from.AddTransferLink(fmt.Sprintf("link:%s", link.ID), link.Name, link.Description, to)
			continue
		}
		if len(link.Responses) == 0 {
			return nil, fmt.Errorf("link %s does not have any responses", link.ID)
		}
		responses := responseDescriptionsOf(link.Responses)
		rlb := from.AddResponseLink(fmt.Sprintf("link:%s", link.ID), link.Name, link.Description, to, responses[0])
		for _, response := range responses[1:] {
			rlb.AddResponse(response.Name, response)
		}
	}

	taskDefs := make([]task.TaskDefinition, 0, len(taskDefUnion))
	for _, td := range taskDefUnion {
		taskDefs = append(taskDefs, td)
	}
	toolExecutors := map[string]externaltool.ToolExecutor{
		"mcp":                   b.mcpGateway,
		resource.ReadToolScheme: b.mcpGateway.ResourceReadTool(),
		"task":                  task.NewToolHandler(taskDefs),
		skill.URLScheme:         skill.NewToolHandler(skillsByAgent, b.skillFiles),
	}
	if b.particleTools != nil {
		toolExecutors["particle"] = b.particleTools
	}
	if b.memoryProvider != nil {
		maps.Copy(toolExecutors, b.memoryProvider.ToolExecutors())
	}
	var toolExecutor externaltool.ToolExecutor = externaltool.NewSchemeToolExecutor(toolExecutors)
	if b.wrapToolExecutor != nil {
		toolExecutor = b.wrapToolExecutor(toolExecutor)
	}
	// A call is checked before anything else sees it.
	toolExecutor = scope.ToolExecutor(toolExecutor, toolDescribers)

	modelSet := provider.NewRuleSet(b.credentials, graph.ModelSetRules)
	return builder.Build(modelSet, toolExecutor, b.checkpointer, b.dispatcher, b.eventHooks, b.maxIterations, b.maxToolFailures, b.maxToolFailuresPerTool)
}

// mcpConnectionToolSelector picks the tools of a connection its filter allows.
type mcpConnectionToolSelector struct {
	connection *McpConnection
}

func (s *mcpConnectionToolSelector) ConnectionID() string {
	return string(s.connection.ID)
}

func (s *mcpConnectionToolSelector) SelectTools(tools []*mcp.ToolDefinition) []*mcp.ToolDefinition {
	filter := s.connection.ToolFilter
	if filter == nil {
		return tools
	}
	switch filter.FilterType {
	case configuration.McpConnectionToolFilterTypeNone:
		return tools
	case configuration.McpConnectionToolFilterTypeList:
		filtered := make([]*mcp.ToolDefinition, 0, len(filter.ToolList))
		for _, tool := range tools {
			if slices.Contains(filter.ToolList, tool.Name) {
				filtered = append(filtered, tool)
			}
		}
		return filtered
	case configuration.McpConnectionToolFilterTypePattern:
		pattern, err := regexp.Compile(filter.ToolPattern)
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

func responseDescriptionsOf[T any](responses []*Response[T]) []*mesh.ResponseDescription {
	descriptions := make([]*mesh.ResponseDescription, 0, len(responses))
	for _, response := range responses {
		descriptions = append(descriptions, &mesh.ResponseDescription{Name: response.Name, Description: response.Description, MessageType: response.MessageType})
	}
	return descriptions
}
