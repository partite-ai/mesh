package trace

import (
	"cmp"
	"context"
	"slices"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
)

// A MeshSnapshotLoader reads what a trace records of a mesh version. A mesh
// version that does not exist is sql.ErrNoRows.
type MeshSnapshotLoader interface {
	LoadMeshSnapshot(ctx context.Context, meshVersionID configuration.MeshVersionID) (*MeshSnapshot, error)
}

type meshSnapshotLoader struct {
	meshQueries          configuration.MeshQueries
	meshVersionQueries   configuration.MeshVersionQueries
	inputQueries         configuration.InputQueries
	inputResponseQueries configuration.InputResponseQueries
	linkQueries          configuration.LinkQueries
	linkResponseQueries  configuration.LinkResponseQueries
	agentQueries         configuration.AgentQueries
	agentVersionQueries  configuration.AgentVersionQueries
}

// NewMeshSnapshotLoader returns a loader that reads the snapshot of a mesh
// version from the configuration tables.
func NewMeshSnapshotLoader(db *tx.DB) MeshSnapshotLoader {
	return &meshSnapshotLoader{
		meshQueries:          configuration.NewMeshQueries(db),
		meshVersionQueries:   configuration.NewMeshVersionQueries(db),
		inputQueries:         configuration.NewInputQueries(db),
		inputResponseQueries: configuration.NewInputResponseQueries(db),
		linkQueries:          configuration.NewLinkQueries(db),
		linkResponseQueries:  configuration.NewLinkResponseQueries(db),
		agentQueries:         configuration.NewAgentQueries(db),
		agentVersionQueries:  configuration.NewAgentVersionQueries(db),
	}
}

func (l *meshSnapshotLoader) LoadMeshSnapshot(ctx context.Context, meshVersionID configuration.MeshVersionID) (*MeshSnapshot, error) {
	meshVersion, err := l.meshVersionQueries.GetMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	meshRow, err := l.meshQueries.GetMesh(ctx, meshVersion.MeshID)
	if err != nil {
		return nil, err
	}

	// The agent versions the inputs and links name, read once each.
	agentVersions := map[configuration.AgentVersionID]*configuration.AgentVersion{}
	agentVersion := func(id configuration.AgentVersionID) (*configuration.AgentVersion, error) {
		if av, ok := agentVersions[id]; ok {
			return av, nil
		}
		av, err := l.agentVersionQueries.GetAgentVersion(ctx, id)
		if err != nil {
			return nil, err
		}
		agentVersions[id] = av
		return av, nil
	}

	inputs, err := l.inputQueries.FindInputsForMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	inputSnapshots := []InputSnapshot{}
	for _, input := range inputs {
		responses, err := l.inputResponseQueries.FindResponsesForInput(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		inputResponses := make([]InputResponseSnapshot, 0, len(responses))
		for _, response := range responses {
			inputResponses = append(inputResponses, InputResponseSnapshot{
				ID:          response.ID,
				Name:        response.Name,
				Description: optional.Of(response.Description),
				MessageType: MessageType{response.MessageType},
			})
		}
		slices.SortFunc(inputResponses, func(a, b InputResponseSnapshot) int { return cmp.Compare(a.ID, b.ID) })

		av, err := agentVersion(input.AgentVersionID)
		if err != nil {
			return nil, err
		}
		inputSnapshots = append(inputSnapshots, InputSnapshot{
			ID:             input.ID,
			AgentID:        av.AgentID,
			AgentVersionID: input.AgentVersionID,
			Name:           input.Name,
			Responses:      inputResponses,
		})
	}
	slices.SortFunc(inputSnapshots, func(a, b InputSnapshot) int { return cmp.Compare(a.ID, b.ID) })

	links, err := l.linkQueries.FindLinksForMeshVersion(ctx, meshVersionID)
	if err != nil {
		return nil, err
	}
	linkSnapshots := []LinkSnapshot{}
	for _, link := range links {
		responses, err := l.linkResponseQueries.FindResponsesForLink(ctx, link.ID)
		if err != nil {
			return nil, err
		}
		linkResponses := make([]LinkResponseSnapshot, 0, len(responses))
		for _, response := range responses {
			linkResponses = append(linkResponses, LinkResponseSnapshot{
				ID:          response.ID,
				Name:        response.Name,
				Description: optional.Of(response.Description),
				MessageType: MessageType{response.MessageType},
			})
		}
		slices.SortFunc(linkResponses, func(a, b LinkResponseSnapshot) int { return cmp.Compare(a.ID, b.ID) })

		from, err := agentVersion(link.FromAgentVersionID)
		if err != nil {
			return nil, err
		}
		to, err := agentVersion(link.ToAgentVersionID)
		if err != nil {
			return nil, err
		}
		linkSnapshots = append(linkSnapshots, LinkSnapshot{
			ID:                 link.ID,
			FromAgentID:        from.AgentID,
			FromAgentVersionID: link.FromAgentVersionID,
			ToAgentID:          to.AgentID,
			ToAgentVersionID:   link.ToAgentVersionID,
			Name:               link.Name,
			Description:        link.Description,
			TransfersControl:   link.TransfersControl,
			Responses:          linkResponses,
		})
	}
	slices.SortFunc(linkSnapshots, func(a, b LinkSnapshot) int { return cmp.Compare(a.ID, b.ID) })

	agentSnapshots := make([]AgentSnapshot, 0, len(agentVersions))
	for _, av := range agentVersions {
		agent, err := l.agentQueries.GetAgent(ctx, av.AgentID)
		if err != nil {
			return nil, err
		}
		agentSnapshots = append(agentSnapshots, AgentSnapshot{
			ID:               agent.ID,
			Name:             agent.Name,
			Description:      agent.Description,
			VersionID:        av.ID,
			Ordinal:          av.Ordinal,
			Label:            av.Label,
			Identity:         av.Identity,
			TaskInstructions: av.TaskInstructions,
			InputMessageType: MessageType{av.InputMessageType},
		})
	}
	slices.SortFunc(agentSnapshots, func(a, b AgentSnapshot) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.VersionID, b.VersionID))
	})

	return &MeshSnapshot{
		ID:             meshRow.ID,
		Name:           meshRow.Name,
		Description:    meshRow.Description,
		VersionID:      meshVersion.ID,
		VersionOrdinal: meshVersion.Ordinal,
		ModelSetID:     meshVersion.ModelSetID,
		Agents:         agentSnapshots,
		Inputs:         inputSnapshots,
		Links:          linkSnapshots,
	}, nil
}
