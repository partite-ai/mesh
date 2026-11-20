package meshgraph

import (
	"cmp"
	"slices"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/trace"
)

// BuildSnapshot builds what a trace records of the mesh version. Everything
// in it is sorted by ID, so the same mesh version gives the same snapshot
// wherever its graph was read from.
func (g *Graph) BuildSnapshot() *trace.MeshSnapshot {
	snapshot := &trace.MeshSnapshot{
		ID:             configuration.EncodedMeshID(g.MeshID),
		Name:           g.MeshName,
		Description:    g.MeshDescription,
		VersionID:      configuration.EncodedMeshVersionID(g.VersionID),
		VersionOrdinal: g.VersionOrdinal,
		ModelSetID:     g.ModelSetID,
		Agents:         make([]trace.AgentSnapshot, 0, len(g.AgentVersions)),
		Inputs:         make([]trace.InputSnapshot, 0, len(g.Inputs)),
		Links:          make([]trace.LinkSnapshot, 0, len(g.Links)),
	}
	for _, av := range g.AgentVersions {
		snapshot.Agents = append(snapshot.Agents, trace.AgentSnapshot{
			ID:               av.AgentID,
			Name:             av.AgentName,
			Description:      av.AgentDescription,
			VersionID:        av.ID,
			Ordinal:          av.Ordinal,
			Label:            av.Label,
			Identity:         optionalText(av.Identity),
			TaskInstructions: av.TaskInstructions,
			InputMessageType: trace.MessageType{TMap: av.InputMessageType},
		})
	}
	slices.SortFunc(snapshot.Agents, func(a, b trace.AgentSnapshot) int {
		return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.VersionID, b.VersionID))
	})

	for _, input := range g.Inputs {
		responses := make([]trace.InputResponseSnapshot, 0, len(input.Responses))
		for _, response := range input.Responses {
			responses = append(responses, trace.InputResponseSnapshot{
				ID:          response.ID,
				Name:        response.Name,
				Description: optional.Of(response.Description),
				MessageType: trace.MessageType{TMap: response.MessageType},
			})
		}
		slices.SortFunc(responses, func(a, b trace.InputResponseSnapshot) int { return cmp.Compare(a.ID, b.ID) })
		snapshot.Inputs = append(snapshot.Inputs, trace.InputSnapshot{
			ID:             input.ID,
			AgentID:        g.agentIDOf(input.AgentVersionID),
			AgentVersionID: input.AgentVersionID,
			Name:           input.Name,
			Responses:      responses,
		})
	}
	slices.SortFunc(snapshot.Inputs, func(a, b trace.InputSnapshot) int { return cmp.Compare(a.ID, b.ID) })

	for _, link := range g.Links {
		responses := make([]trace.LinkResponseSnapshot, 0, len(link.Responses))
		for _, response := range link.Responses {
			responses = append(responses, trace.LinkResponseSnapshot{
				ID:          response.ID,
				Name:        response.Name,
				Description: optional.Of(response.Description),
				MessageType: trace.MessageType{TMap: response.MessageType},
			})
		}
		slices.SortFunc(responses, func(a, b trace.LinkResponseSnapshot) int { return cmp.Compare(a.ID, b.ID) })
		snapshot.Links = append(snapshot.Links, trace.LinkSnapshot{
			ID:                 link.ID,
			FromAgentID:        g.agentIDOf(link.FromAgentVersionID),
			FromAgentVersionID: link.FromAgentVersionID,
			ToAgentID:          g.agentIDOf(link.ToAgentVersionID),
			ToAgentVersionID:   link.ToAgentVersionID,
			Name:               link.Name,
			Description:        optionalText(link.Description),
			TransfersControl:   link.TransfersControl,
			Responses:          responses,
		})
	}
	slices.SortFunc(snapshot.Links, func(a, b trace.LinkSnapshot) int { return cmp.Compare(a.ID, b.ID) })
	return snapshot
}

// agentIDOf returns the agent of an agent version of the graph, or "" if the
// graph doesn't have the agent version.
func (g *Graph) agentIDOf(agentVersionID configuration.EncodedAgentVersionID) configuration.EncodedAgentID {
	av := g.AgentVersions[agentVersionID]
	if av == nil {
		return ""
	}
	return av.AgentID
}

// optionalText is text a graph has as a string, which is empty when it is
// unset.
func optionalText(text string) optional.Optional[string] {
	if text == "" {
		return optional.Nil[string]()
	}
	return optional.Of(text)
}
