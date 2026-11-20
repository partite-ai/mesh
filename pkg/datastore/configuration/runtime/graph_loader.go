package runtime

import (
	"context"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/memory"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	"github.com/partite-ai/mesh/pkg/particle"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
)

// A MeshVersionGraphLoader reads the graph a mesh version is built from, as
// it is now.
type MeshVersionGraphLoader interface {
	LoadMeshVersionGraph(ctx context.Context, meshVersion *configuration.MeshVersion) (*meshgraph.Graph, error)
}

type meshGraphLoader struct {
	meshQueries                                     configuration.MeshQueries
	agentQueries                                    configuration.AgentQueries
	inputQueries                                    configuration.InputQueries
	inputResponseQueries                            configuration.InputResponseQueries
	linkQueries                                     configuration.LinkQueries
	linkResponseQueries                             configuration.LinkResponseQueries
	agentVersionQueries                             configuration.AgentVersionQueries
	mcpConnectionQueries                            configuration.McpConnectionQueries
	mcpConnectionAgentAssociationQueries            configuration.McpConnectionAgentAssociationQueries
	particleAgentAssociationQueries                 configuration.ParticleAgentAssociationQueries
	installedParticleQueries                        configuration.InstalledParticleQueries
	memoryInteractionProfileAgentAssociationQueries configuration.MemoryInteractionProfileAgentAssociationQueries
	taskDefinitionQueries                           configuration.TaskDefinitionQueries
	taskDefinitionUIFormQueries                     configuration.TaskDefinitionUIFormQueries
	skillQueries                                    configuration.SkillQueries
	skillFileQueries                                configuration.SkillFileQueries
	modelSetRuleQueries                             configuration.ModelSetRuleQueries
}

// NewMeshGraphLoader returns a loader that reads the graph of a mesh version
// from the configuration tables.
func NewMeshGraphLoader(db *tx.DB) MeshVersionGraphLoader {
	return &meshGraphLoader{
		meshQueries:                          configuration.NewMeshQueries(db),
		agentQueries:                         configuration.NewAgentQueries(db),
		inputQueries:                         configuration.NewInputQueries(db),
		inputResponseQueries:                 configuration.NewInputResponseQueries(db),
		linkQueries:                          configuration.NewLinkQueries(db),
		linkResponseQueries:                  configuration.NewLinkResponseQueries(db),
		agentVersionQueries:                  configuration.NewAgentVersionQueries(db),
		mcpConnectionQueries:                 configuration.NewMcpConnectionQueries(db),
		mcpConnectionAgentAssociationQueries: configuration.NewMcpConnectionAgentAssociationQueries(db),
		particleAgentAssociationQueries:      configuration.NewParticleAgentAssociationQueries(db),
		installedParticleQueries:             configuration.NewInstalledParticleQueries(db),
		memoryInteractionProfileAgentAssociationQueries: configuration.NewMemoryInteractionProfileAgentAssociationQueries(db),
		taskDefinitionQueries:                           configuration.NewTaskDefinitionQueries(db),
		taskDefinitionUIFormQueries:                     configuration.NewTaskDefinitionUIFormQueries(db),
		skillQueries:                                    configuration.NewSkillQueries(db),
		skillFileQueries:                                configuration.NewSkillFileQueries(db),
		modelSetRuleQueries:                             configuration.NewModelSetRuleQueries(db),
	}
}

func (l *meshGraphLoader) LoadMeshVersionGraph(ctx context.Context, meshVersion *configuration.MeshVersion) (*meshgraph.Graph, error) {
	meshRow, err := l.meshQueries.GetMesh(ctx, meshVersion.MeshID)
	if err != nil {
		return nil, err
	}
	graph := &meshgraph.Graph{
		MeshID:          mesh.ID(meshVersion.MeshID.ExternalRepresentation()),
		MeshName:        meshRow.Name,
		MeshDescription: meshRow.Description,
		VersionID:       mesh.VersionID(meshVersion.ID.ExternalRepresentation()),
		VersionOrdinal:  meshVersion.Ordinal,
		ModelSetID:      meshVersion.ModelSetID.Encode(),
		AgentVersions:   map[configuration.EncodedAgentVersionID]*meshgraph.AgentVersion{},
	}
	connectionNames := map[configuration.McpConnectionID]string{}
	particleNames := map[configuration.InstalledParticleID]string{}
	addAgentVersion := func(id configuration.AgentVersionID) error {
		if _, ok := graph.AgentVersions[id.Encode()]; ok {
			return nil
		}
		av, err := l.agentVersion(ctx, id, connectionNames, particleNames)
		if err != nil {
			return err
		}
		graph.AgentVersions[av.ID] = av
		return nil
	}

	inputs, err := l.inputQueries.FindInputsForMeshVersion(ctx, meshVersion.ID)
	if err != nil {
		return nil, err
	}
	for _, input := range inputs {
		if err := addAgentVersion(input.AgentVersionID); err != nil {
			return nil, err
		}
		rows, err := l.inputResponseQueries.FindResponsesForInput(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		responses := make([]*meshgraph.Response[configuration.InputResponse], 0, len(rows))
		for _, row := range rows {
			responses = append(responses, &meshgraph.Response[configuration.InputResponse]{
				ID:          row.ID.Encode(),
				Name:        row.Name,
				Description: row.Description,
				MessageType: row.MessageType,
			})
		}
		graph.Inputs = append(graph.Inputs, &meshgraph.Input{
			ID:             input.ID.Encode(),
			Name:           input.Name,
			AgentVersionID: input.AgentVersionID.Encode(),
			Responses:      responses,
		})
	}

	links, err := l.linkQueries.FindLinksForMeshVersion(ctx, meshVersion.ID)
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		if err := addAgentVersion(link.FromAgentVersionID); err != nil {
			return nil, err
		}
		if err := addAgentVersion(link.ToAgentVersionID); err != nil {
			return nil, err
		}
		rows, err := l.linkResponseQueries.FindResponsesForLink(ctx, link.ID)
		if err != nil {
			return nil, err
		}
		responses := make([]*meshgraph.Response[configuration.LinkResponse], 0, len(rows))
		for _, row := range rows {
			responses = append(responses, &meshgraph.Response[configuration.LinkResponse]{
				ID:          row.ID.Encode(),
				Name:        row.Name,
				Description: row.Description,
				MessageType: row.MessageType,
			})
		}
		graph.Links = append(graph.Links, &meshgraph.Link{
			ID:                 link.ID.Encode(),
			Name:               link.Name,
			Description:        link.Description.Value(),
			FromAgentVersionID: link.FromAgentVersionID.Encode(),
			ToAgentVersionID:   link.ToAgentVersionID.Encode(),
			TransfersControl:   link.TransfersControl,
			Responses:          responses,
		})
	}

	rules, err := l.modelSetRuleQueries.GetAllModelSetRulesByModelSet(ctx, meshVersion.ModelSetID)
	if err != nil {
		return nil, err
	}
	graph.ModelSetRules = ModelSetRulesOf(rules)
	return graph, nil
}

// agentVersion reads one agent version with what it is given. The names of
// connections and particles are read once per graph, into connectionNames and
// particleNames.
func (l *meshGraphLoader) agentVersion(ctx context.Context, id configuration.AgentVersionID, connectionNames map[configuration.McpConnectionID]string, particleNames map[configuration.InstalledParticleID]string) (*meshgraph.AgentVersion, error) {
	row, err := l.agentVersionQueries.GetAgentVersion(ctx, id)
	if err != nil {
		return nil, err
	}
	agent, err := l.agentQueries.GetAgent(ctx, row.AgentID)
	if err != nil {
		return nil, err
	}
	tags := make(map[string]string, len(row.Tags))
	for _, tag := range row.Tags {
		tags[tag.Name] = tag.Value
	}
	av := &meshgraph.AgentVersion{
		ID:                 id.Encode(),
		AgentID:            agent.ID.Encode(),
		AgentName:          agent.Name,
		AgentDescription:   agent.Description,
		Ordinal:            row.Ordinal,
		Label:              row.Label,
		InputMessageType:   row.InputMessageType,
		Identity:           row.Identity.Value(),
		TaskInstructions:   row.TaskInstructions,
		Tags:               tags,
		ModelComplexity:    row.ModelComplexity,
		SendThinkingToUser: row.SendThinkingToUser.Value(),
		SendMessagesToUser: row.SendMessagesToUser.Value(),
	}

	connectionAssocs, err := l.mcpConnectionAgentAssociationQueries.FindMcpConnectionAgentAssociationsForAgentVersion(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, assoc := range connectionAssocs {
		name, named := connectionNames[assoc.McpConnectionID]
		if !named {
			connection, err := l.mcpConnectionQueries.GetMcpConnectionByID(ctx, assoc.McpConnectionID)
			if err != nil {
				return nil, err
			}
			name = connection.Name
			connectionNames[assoc.McpConnectionID] = name
		}
		av.McpConnections = append(av.McpConnections, &meshgraph.McpConnection{
			ID:         assoc.McpConnectionID.Encode(),
			Name:       name,
			ToolFilter: assoc.ToolFilter,
		})
	}

	particleAssocs, err := l.particleAgentAssociationQueries.FindParticleAgentAssociationsForAgentVersion(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, assoc := range particleAssocs {
		name, named := particleNames[assoc.InstalledParticleID]
		if !named {
			installed, err := l.installedParticleQueries.GetInstalledParticle(ctx, assoc.InstalledParticleID)
			if err != nil {
				return nil, err
			}
			name = installed.Name
			particleNames[assoc.InstalledParticleID] = name
		}
		av.Particles = append(av.Particles, &meshgraph.Particle{
			InstalledParticleID: particle.ID(assoc.InstalledParticleID.ExternalRepresentation()),
			Name:                name,
			ToolFilter:          assoc.ToolFilter,
		})
	}

	profiles, err := l.memoryInteractionProfileAgentAssociationQueries.FindMemoryInteractionProfilesForAgentVersion(ctx, id)
	if err != nil {
		return nil, err
	}
	av.MemoryProfiles = make([]*memory.InteractionProfile, 0, len(profiles))
	for _, profile := range profiles {
		av.MemoryProfiles = append(av.MemoryProfiles, profileOf(profile))
	}

	taskDefinitions, err := l.taskDefinitionQueries.FindTaskDefinitionsForAgentVersion(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, t := range taskDefinitions {
		forms, err := l.taskDefinitionUIFormQueries.FindTaskDefinitionUIFormsForTaskDefinition(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		uiForms := make([]task.UIForm, 0, len(forms))
		for _, f := range forms {
			uiForms = append(uiForms, task.UIForm{Type: task.UIFormType(f.Type), Definition: f.Definition})
		}
		av.Tasks = append(av.Tasks, task.TaskDefinition{
			Name:             t.Name,
			Description:      t.Description,
			InputMessageType: messagetype.MessageTypeFromSerializableType(t.InputMessageType),
			OutputType:       t.OutputMessageType,
			UIForms:          uiForms,
		})
	}

	skillRows, err := l.skillQueries.FindSkillsForAgentVersion(ctx, id)
	if err != nil {
		return nil, err
	}
	skillFileRows, err := l.skillFileQueries.FindSkillFilesForAgentVersion(ctx, id)
	if err != nil {
		return nil, err
	}
	filePathsBySkill := make(map[configuration.SkillID][]string)
	for _, f := range skillFileRows {
		filePathsBySkill[f.SkillID] = append(filePathsBySkill[f.SkillID], f.Path)
	}
	for _, s := range skillRows {
		av.Skills = append(av.Skills, skill.Skill{
			ID:           s.ID.ExternalRepresentation(),
			Name:         s.DeclaredName,
			Description:  s.Description,
			Instructions: s.Instructions,
			FilePaths:    filePathsBySkill[s.ID],
		})
	}
	return av, nil
}
