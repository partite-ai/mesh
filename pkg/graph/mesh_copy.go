package graph

import (
	"context"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/optional"
)

// copyMeshDraft adds the inputs and links of mesh version from, with their
// responses, to the draft of mesh, at the agent versions from uses.
//
// Inputs come first, since a link starts at an agent version the mesh
// already uses. Each one is made with its responses, since a link that keeps
// control can't be made without them.
func (r *mutationResolver) copyMeshDraft(ctx context.Context, from configuration.MeshVersionID, mesh configuration.MeshID) error {
	inputs, err := r.inputQueries.FindInputsForMeshVersion(ctx, from)
	if err != nil {
		return err
	}
	for _, inp := range inputs {
		agentVersion, err := r.agentVersionQueries.GetAgentVersion(ctx, inp.AgentVersionID)
		if err != nil {
			return err
		}
		held, err := r.inputResponseQueries.FindResponsesForInput(ctx, inp.ID)
		if err != nil {
			return err
		}
		responses := make([]*model.NewInputResponse, 0, len(held))
		for _, resp := range held {
			responses = append(responses, &model.NewInputResponse{Name: resp.Name, Description: resp.Description, MessageType: resp.MessageType})
		}
		if _, err := r.AddMeshInput(ctx, mesh, model.NewInput{
			Name:      inp.Name,
			AgentID:   graphql.OmittableOf(&agentVersion.AgentID),
			Responses: graphql.OmittableOf(responses),
		}); err != nil {
			return err
		}
		// A new input takes the agent's latest version.
		if _, err := r.inputQueries.UpdateInput(ctx, mesh, inp.Name, &configuration.InputUpdateParams{
			NewAgentVersionID: optional.Of(inp.AgentVersionID),
		}); err != nil {
			return err
		}
	}

	links, err := r.linkQueries.FindLinksForMeshVersion(ctx, from)
	if err != nil {
		return err
	}
	for _, link := range links {
		fromAgentVersion, err := r.agentVersionQueries.GetAgentVersion(ctx, link.FromAgentVersionID)
		if err != nil {
			return err
		}
		toAgentVersion, err := r.agentVersionQueries.GetAgentVersion(ctx, link.ToAgentVersionID)
		if err != nil {
			return err
		}
		held, err := r.linkResponseQueries.FindResponsesForLink(ctx, link.ID)
		if err != nil {
			return err
		}
		responses := make([]*model.NewLinkResponse, 0, len(held))
		for _, resp := range held {
			responses = append(responses, &model.NewLinkResponse{Name: resp.Name, Description: resp.Description, MessageType: resp.MessageType})
		}
		if _, err := r.AddMeshLink(ctx, mesh, model.NewLink{
			Name:               link.Name,
			Description:        link.Description.Value(),
			FromAgentID:        fromAgentVersion.AgentID,
			FromAgentVersionID: graphql.OmittableOf(&link.FromAgentVersionID),
			ToAgentID:          graphql.OmittableOf(&toAgentVersion.AgentID),
			ToAgentVersionID:   graphql.OmittableOf(&link.ToAgentVersionID),
			TransfersControl:   link.TransfersControl,
			Responses:          graphql.OmittableOf(responses),
		}); err != nil {
			return err
		}
	}
	return nil
}
