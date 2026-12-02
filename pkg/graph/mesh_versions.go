package graph

// Mesh versions are written here, from a graph a mutation gives or from one
// already stored. This lives apart from the resolvers that call it because
// gqlgen rewrites schema.resolvers.go from the schema and drops whatever it
// does not recognise as a resolver.

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/meshgraph"
)

// meshVersionGraph reads the inputs and links of a stored mesh version.
func (r *mutationResolver) meshVersionGraph(ctx context.Context, versionID configuration.MeshVersionID) (*meshgraph.VersionGraph, error) {
	inputs, err := r.inputQueries.FindInputsForMeshVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	inputResponses, err := r.inputResponseQueries.FindInputResponsesForMeshVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	links, err := r.linkQueries.FindLinksForMeshVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	linkResponses, err := r.linkResponseQueries.FindLinkResponsesForMeshVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	return meshgraph.NewVersionGraph(inputs, inputResponses, links, linkResponses), nil
}

// writeMeshVersion saves a new version of a mesh with this model set and
// graph. It becomes the mesh's latest version.
func (r *mutationResolver) writeMeshVersion(ctx context.Context, meshID configuration.MeshID, modelSetID configuration.ModelSetID, graph *meshgraph.VersionGraph) (*configuration.MeshVersion, error) {
	version, err := r.meshVersionQueries.CreateMeshVersion(ctx, meshID, modelSetID)
	if err != nil {
		return nil, err
	}
	if err := r.writeMeshVersionGraph(ctx, version.ID, graph); err != nil {
		return nil, err
	}
	return version, nil
}

// writeMeshVersionGraph writes a graph's inputs and links, with their
// responses, into a mesh version created in this transaction.
func (r *mutationResolver) writeMeshVersionGraph(ctx context.Context, versionID configuration.MeshVersionID, graph *meshgraph.VersionGraph) error {
	for _, versionInput := range graph.Inputs {
		input, err := r.inputQueries.CreateInput(ctx, versionID, versionInput.Name, versionInput.AgentVersionID)
		if err != nil {
			return err
		}
		for _, response := range versionInput.Responses {
			if _, err := r.inputResponseQueries.CreateInputResponse(ctx, input.ID, &configuration.InputResponseCreateParams{
				Name: response.Name, Description: response.Description, MessageType: response.MessageType,
			}); err != nil {
				return err
			}
		}
	}
	for _, versionLink := range graph.Links {
		link, err := r.linkQueries.CreateLink(ctx, &configuration.LinkCreateParams{
			MeshVersionID:      versionID,
			FromAgentVersionID: versionLink.FromAgentVersionID,
			ToAgentVersionID:   versionLink.ToAgentVersionID,
			Name:               versionLink.Name,
			Description:        versionLink.Description,
			TransfersControl:   versionLink.TransfersControl,
		})
		if err != nil {
			return err
		}
		for _, response := range versionLink.Responses {
			if _, err := r.linkResponseQueries.CreateLinkResponse(ctx, link.ID, &configuration.LinkResponseCreateParams{
				Name: response.Name, Description: response.Description, MessageType: response.MessageType,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkMeshGraphSettings reports the first thing wrong with how a graph names
// its agents: an entry of agents that gives neither or both of newAgent and
// changedAgent, two entries that change the same agent version, an input or an
// end of a link that names no agent, names two, or names a position agents
// does not have, or an entry of agents that no input or link names.
func checkMeshGraphSettings(settings *model.MeshGraphSettings) error {
	agents := settings.Agents.Value()
	changedVersions := make(map[configuration.AgentVersionID]int, len(agents))
	for i, agent := range agents {
		changedAgent := agent.ChangedAgent.Value()
		if (agent.NewAgent.Value() == nil) == (changedAgent == nil) {
			return validationError("agents[%d] has to give exactly one of newAgent and changedAgent", i)
		}
		if changedAgent == nil {
			continue
		}
		if earlier, ok := changedVersions[changedAgent.AgentVersionID]; ok {
			return validationError("agents[%d] and agents[%d] both change agent version %s",
				earlier, i, changedAgent.AgentVersionID.ExternalRepresentation())
		}
		changedVersions[changedAgent.AgentVersionID] = i
	}
	namedAgents := make([]bool, len(agents))
	for i, input := range settings.Inputs {
		if err := checkMeshAgentRef(len(agents), input.AgentVersionID, input.AgentIndex,
			fmt.Sprintf("inputs[%d]", i), "agentVersionID", "agentIndex"); err != nil {
			return err
		}
		if index := input.AgentIndex.Value(); index != nil {
			namedAgents[*index] = true
		}
	}
	for i, link := range settings.Links {
		where := fmt.Sprintf("links[%d]", i)
		if err := checkMeshAgentRef(len(agents), link.FromAgentVersionID, link.FromAgentIndex,
			where, "fromAgentVersionID", "fromAgentIndex"); err != nil {
			return err
		}
		if err := checkMeshAgentRef(len(agents), link.ToAgentVersionID, link.ToAgentIndex,
			where, "toAgentVersionID", "toAgentIndex"); err != nil {
			return err
		}
		for _, index := range []*int{link.FromAgentIndex.Value(), link.ToAgentIndex.Value()} {
			if index != nil {
				namedAgents[*index] = true
			}
		}
	}
	for i, named := range namedAgents {
		if !named {
			return validationError("agents[%d] is named by no input or link", i)
		}
	}
	return nil
}

// checkMeshAgentRef reports whether one input or end of a link of a graph
// names exactly one agent, by an agent version ID or by a position in agents.
func checkMeshAgentRef(
	agentCount int,
	versionID graphql.Omittable[*common.EntityID[configuration.AgentVersion]],
	index graphql.Omittable[*int],
	where, versionIDField, indexField string,
) error {
	byVersionID := versionID.Value() != nil
	byIndex := index.Value() != nil
	switch {
	case byVersionID && byIndex:
		return validationError("%s gives both %s and %s, and takes one of them", where, versionIDField, indexField)
	case !byVersionID && !byIndex:
		return validationError("%s has to give one of %s and %s", where, versionIDField, indexField)
	case byIndex && (*index.Value() < 0 || *index.Value() >= agentCount):
		return validationError("%s names agents[%d], which agents does not have", where, *index.Value())
	}
	return nil
}

// meshGraphOf writes the agents a graph creates or changes, and returns the
// graph with each of its agents named by version. The graph is checked whole
// before it is returned.
func (r *mutationResolver) meshGraphOf(ctx context.Context, settings *model.MeshGraphSettings) (*meshgraph.VersionGraph, error) {
	if err := checkMeshGraphSettings(settings); err != nil {
		return nil, err
	}

	// The agents come first, because the inputs and links name their versions.
	agents := settings.Agents.Value()
	agentVersionIDs := make([]configuration.AgentVersionID, len(agents))
	for i, agent := range agents {
		var version *configuration.AgentVersion
		var err error
		if newAgent := agent.NewAgent.Value(); newAgent != nil {
			version, err = r.CreateAgent(ctx, *newAgent)
		} else {
			version, err = r.changedAgentVersion(ctx, agent.ChangedAgent.Value())
		}
		if err != nil {
			return nil, fmt.Errorf("agents[%d]: %w", i, err)
		}
		agentVersionIDs[i] = version.ID
	}

	// An agent version named by its ID is looked up once, so a graph that names
	// one that isn't there says which.
	foundVersions := map[configuration.AgentVersionID]bool{}
	versionOf := func(
		versionID graphql.Omittable[*common.EntityID[configuration.AgentVersion]],
		index graphql.Omittable[*int],
		where string,
	) (configuration.AgentVersionID, error) {
		if index.Value() != nil {
			return agentVersionIDs[*index.Value()], nil
		}
		id := *versionID.Value()
		if !foundVersions[id] {
			_, err := r.agentVersionQueries.GetAgentVersion(ctx, id)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.WithErrorCategory(fmt.Errorf("%s names agent version %s, which does not exist",
					where, id.ExternalRepresentation()), errors.ErrorCategoryNotFound)
			}
			if err != nil {
				return 0, err
			}
			foundVersions[id] = true
		}
		return id, nil
	}

	graph := &meshgraph.VersionGraph{
		Inputs: make([]meshgraph.VersionInput, 0, len(settings.Inputs)),
		Links:  make([]meshgraph.VersionLink, 0, len(settings.Links)),
	}
	for i, input := range settings.Inputs {
		agentVersionID, err := versionOf(input.AgentVersionID, input.AgentIndex, fmt.Sprintf("inputs[%d]", i))
		if err != nil {
			return nil, err
		}
		responses := make([]meshgraph.VersionResponse, 0, len(input.Responses.Value()))
		for _, response := range input.Responses.Value() {
			responses = append(responses, meshgraph.VersionResponse{Name: response.Name, Description: response.Description, MessageType: response.MessageType})
		}
		graph.Inputs = append(graph.Inputs, meshgraph.VersionInput{Name: input.Name, AgentVersionID: agentVersionID, Responses: responses})
	}
	for i, link := range settings.Links {
		where := fmt.Sprintf("links[%d]", i)
		from, err := versionOf(link.FromAgentVersionID, link.FromAgentIndex, where)
		if err != nil {
			return nil, err
		}
		to, err := versionOf(link.ToAgentVersionID, link.ToAgentIndex, where)
		if err != nil {
			return nil, err
		}
		responses := make([]meshgraph.VersionResponse, 0, len(link.Responses.Value()))
		for _, response := range link.Responses.Value() {
			responses = append(responses, meshgraph.VersionResponse{Name: response.Name, Description: response.Description, MessageType: response.MessageType})
		}
		graph.Links = append(graph.Links, meshgraph.VersionLink{
			FromAgentVersionID: from,
			ToAgentVersionID:   to,
			Name:               link.Name,
			Description:        OptOfOmittable(link.Description),
			TransfersControl:   link.TransfersControl,
			Responses:          responses,
		})
	}
	if err := graph.Check(); err != nil {
		return nil, err
	}
	return graph, nil
}

// changedAgentVersion makes a new version of an agent from changes to one of
// its versions. A field the changes leave out is copied from that version,
// where updateAgent would copy it from the agent's latest version.
func (r *mutationResolver) changedAgentVersion(ctx context.Context, changed *model.ChangedMeshAgent) (*configuration.AgentVersion, error) {
	av, err := r.agentVersionQueries.GetAgentVersion(ctx, changed.AgentVersionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.WithErrorCategory(fmt.Errorf("agent version %s does not exist",
			changed.AgentVersionID.ExternalRepresentation()), errors.ErrorCategoryNotFound)
	}
	if err != nil {
		return nil, err
	}

	// The name and description are the agent's, and one left out is kept.
	updateAgent := *changed.Changes

	if !updateAgent.Tags.IsSet() {
		updateAgent.Tags = graphql.OmittableOf(av.Tags)
	}
	if !updateAgent.Identity.IsSet() {
		if av.Identity.HasValue() {
			v := av.Identity.Value()
			updateAgent.Identity = graphql.OmittableOf(&v)
		} else {
			updateAgent.Identity = graphql.OmittableOf[*string](nil)
		}
	}
	if !updateAgent.TaskInstructions.IsSet() {
		v := av.TaskInstructions
		updateAgent.TaskInstructions = graphql.OmittableOf(&v)
	}
	if !updateAgent.ModelComplexity.IsSet() {
		v := av.ModelComplexity
		updateAgent.ModelComplexity = graphql.OmittableOf(&v)
	}
	if !updateAgent.InputMessageType.IsSet() {
		updateAgent.InputMessageType = graphql.OmittableOf(av.InputMessageType)
	}
	if !updateAgent.SendThinkingToUser.IsSet() {
		v := av.SendThinkingToUser.Value()
		updateAgent.SendThinkingToUser = graphql.OmittableOf(&v)
	}
	if !updateAgent.SendMessagesToUser.IsSet() {
		v := av.SendMessagesToUser.Value()
		updateAgent.SendMessagesToUser = graphql.OmittableOf(&v)
	}

	if !updateAgent.McpConnections.IsSet() {
		mcpAssocs, err := r.mcpConnectionAgentAssociationQueries.FindMcpConnectionAgentAssociationsForAgentVersion(ctx, av.ID)
		if err != nil {
			return nil, err
		}
		modelMcpAssocs := make([]*model.NewMcpConnectionAgentAssociation, 0, len(mcpAssocs))
		for _, assoc := range mcpAssocs {
			modelAssoc := model.NewMcpConnectionAgentAssociation{McpConnectionID: assoc.McpConnectionID, FilterType: model.ToolFilterTypeNone}
			if assoc.ToolFilter != nil {
				switch assoc.ToolFilter.FilterType {
				case configuration.McpConnectionToolFilterTypeList:
					modelAssoc.FilterType = model.ToolFilterTypeList
					modelAssoc.ToolNames = graphql.OmittableOf(assoc.ToolFilter.ToolList)
				case configuration.McpConnectionToolFilterTypePattern:
					modelAssoc.FilterType = model.ToolFilterTypePattern
					modelAssoc.ToolNamePattern = graphql.OmittableOf(&assoc.ToolFilter.ToolPattern)
				}
			}
			modelMcpAssocs = append(modelMcpAssocs, &modelAssoc)
		}
		updateAgent.McpConnections = graphql.OmittableOf(modelMcpAssocs)
	}

	if !updateAgent.Particles.IsSet() {
		particleAssocs, err := r.particleAgentAssociationQueries.FindParticleAgentAssociationsForAgentVersion(ctx, av.ID)
		if err != nil {
			return nil, err
		}
		modelParticleAssocs := make([]*model.NewParticleAgentAssociation, 0, len(particleAssocs))
		for _, assoc := range particleAssocs {
			modelAssoc := model.NewParticleAgentAssociation{InstalledParticleID: assoc.InstalledParticleID, FilterType: model.ToolFilterTypeNone}
			if assoc.ToolFilter != nil {
				switch assoc.ToolFilter.FilterType {
				case configuration.InstalledParticleToolFilterTypeList:
					modelAssoc.FilterType = model.ToolFilterTypeList
					modelAssoc.ToolNames = graphql.OmittableOf(assoc.ToolFilter.ToolList)
				case configuration.InstalledParticleToolFilterTypePattern:
					modelAssoc.FilterType = model.ToolFilterTypePattern
					modelAssoc.ToolNamePattern = graphql.OmittableOf(&assoc.ToolFilter.ToolPattern)
				}
			}
			modelParticleAssocs = append(modelParticleAssocs, &modelAssoc)
		}
		updateAgent.Particles = graphql.OmittableOf(modelParticleAssocs)
	}

	if !updateAgent.ClientTasks.IsSet() {
		taskAssocs, err := r.taskAgentAssociationQueries.FindTaskAgentAssociationsForAgentVersion(ctx, av.ID)
		if err != nil {
			return nil, err
		}
		modelTaskAssocs := make([]*model.NewClientTaskAgentAssociation, 0, len(taskAssocs))
		for _, assoc := range taskAssocs {
			modelTaskAssocs = append(modelTaskAssocs, &model.NewClientTaskAgentAssociation{ClientTaskDefinitionID: assoc.TaskDefinitionID})
		}
		updateAgent.ClientTasks = graphql.OmittableOf(modelTaskAssocs)
	}

	if !updateAgent.Skills.IsSet() {
		skillAssocs, err := r.skillAgentAssociationQueries.FindSkillAgentAssociationsForAgentVersion(ctx, av.ID)
		if err != nil {
			return nil, err
		}
		modelSkillAssocs := make([]*model.NewSkillAgentAssociation, 0, len(skillAssocs))
		for _, assoc := range skillAssocs {
			modelSkillAssocs = append(modelSkillAssocs, &model.NewSkillAgentAssociation{SkillID: assoc.SkillID})
		}
		updateAgent.Skills = graphql.OmittableOf(modelSkillAssocs)
	}

	if !updateAgent.MemoryInteractionProfiles.IsSet() {
		profileAssocs, err := r.memoryInteractionProfileAgentAssociationQueries.FindMemoryInteractionProfileAgentAssociationsForAgentVersion(ctx, av.ID)
		if err != nil {
			return nil, err
		}
		modelProfileAssocs := make([]*model.NewMemoryInteractionProfileAgentAssociation, 0, len(profileAssocs))
		for _, assoc := range profileAssocs {
			modelProfileAssocs = append(modelProfileAssocs, &model.NewMemoryInteractionProfileAgentAssociation{MemoryInteractionProfileID: assoc.MemoryInteractionProfileID})
		}
		updateAgent.MemoryInteractionProfiles = graphql.OmittableOf(modelProfileAssocs)
	}

	return r.UpdateAgent(ctx, av.AgentID, updateAgent, nil)
}

// moveMeshesToAgentVersion saves a new latest version of each mesh whose
// latest version uses another version of the agent, with this version in its
// place.
func (r *mutationResolver) moveMeshesToAgentVersion(ctx context.Context, version *configuration.AgentVersion) error {
	latestVersions, err := r.meshVersionQueries.FindLatestMeshVersionsUsingAgent(ctx, version.AgentID)
	if err != nil {
		return err
	}
	agentOfVersion := map[configuration.AgentVersionID]configuration.AgentID{}
	for _, latest := range latestVersions {
		graph, err := r.meshVersionGraph(ctx, latest.ID)
		if err != nil {
			return err
		}
		for _, used := range graph.AgentVersionIDs() {
			if _, ok := agentOfVersion[used]; !ok {
				usedVersion, err := r.agentVersionQueries.GetAgentVersion(ctx, used)
				if err != nil {
					return err
				}
				agentOfVersion[used] = usedVersion.AgentID
			}
			if used != version.ID && agentOfVersion[used] == version.AgentID {
				if err := graph.ReplaceAgentVersion(used, version.ID); err != nil {
					return fmt.Errorf("mesh %s: %w", latest.MeshID.ExternalRepresentation(), err)
				}
			}
		}
		if _, err := r.writeMeshVersion(ctx, latest.MeshID, latest.ModelSetID, graph); err != nil {
			return fmt.Errorf("mesh %s: %w", latest.MeshID.ExternalRepresentation(), err)
		}
	}
	return nil
}
