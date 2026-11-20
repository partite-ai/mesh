package graph

// Every edit to a mesh draft's inputs, links and their responses is made by
// editMeshDraft. It lives here rather than beside the resolvers that call it
// because gqlgen rewrites schema.resolvers.go from the schema and drops
// whatever it does not recognise as a resolver.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	perrors "github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/meshgraph"
)

// An editedMeshDraft is a mesh draft's inputs and links after edits were
// written to it.
type editedMeshDraft struct {
	version *configuration.MeshVersion
	inputs  []*configuration.Input
	links   []*configuration.Link
}

func (d *editedMeshDraft) input(name string) *configuration.Input {
	for _, input := range d.inputs {
		if input.Name == name {
			return input
		}
	}
	return nil
}

func (d *editedMeshDraft) link(from, to configuration.AgentVersionID) *configuration.Link {
	for _, link := range d.links {
		if link.FromAgentVersionID == from && link.ToAgentVersionID == to {
			return link
		}
	}
	return nil
}

// editMeshDraft loads the draft of the mesh, makes the edits, and writes what
// the edits come to, or returns why they can't be made and writes nothing.
func (r *mutationResolver) editMeshDraft(ctx context.Context, meshID configuration.MeshID, edit func(*meshgraph.DraftEditor) error) (*editedMeshDraft, error) {
	version, err := r.meshVersionQueries.GetDraftMeshVersion(ctx, meshID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, perrors.WithErrorCategory(fmt.Errorf("mesh %s was not found", meshID.ExternalRepresentation()), perrors.ErrorCategoryNotFound)
	}
	if err != nil {
		return nil, err
	}
	inputs, err := r.inputQueries.FindInputsForMeshVersion(ctx, version.ID)
	if err != nil {
		return nil, err
	}
	inputResponses, err := r.inputResponseQueries.FindInputResponsesForMeshVersion(ctx, version.ID)
	if err != nil {
		return nil, err
	}
	links, err := r.linkQueries.FindLinksForMeshVersion(ctx, version.ID)
	if err != nil {
		return nil, err
	}
	linkResponses, err := r.linkResponseQueries.FindLinkResponsesForMeshVersion(ctx, version.ID)
	if err != nil {
		return nil, err
	}

	editor := meshgraph.NewDraftEditor(inputs, inputResponses, links, linkResponses)
	if err := edit(editor); err != nil {
		return nil, err
	}
	plan, err := editor.Plan()
	if err != nil {
		return nil, err
	}

	for _, id := range plan.RemovedLinks {
		if err := r.linkQueries.DeleteLink(ctx, id); err != nil {
			return nil, err
		}
	}
	for _, id := range plan.RemovedInputs {
		if err := r.inputQueries.DeleteInput(ctx, id); err != nil {
			return nil, err
		}
	}
	for _, change := range plan.ChangedInputs {
		for _, id := range change.RemovedResponses {
			if err := r.inputResponseQueries.DeleteInputResponse(ctx, id); err != nil {
				return nil, err
			}
		}
		for id, params := range change.ChangedResponses {
			if _, err := r.inputResponseQueries.UpdateInputResponse(ctx, id, params); err != nil {
				return nil, err
			}
		}
		if _, err := r.inputQueries.UpdateInput(ctx, change.ID, change.Params); err != nil {
			return nil, err
		}
		for _, params := range change.NewResponses {
			if _, err := r.inputResponseQueries.CreateInputResponse(ctx, change.ID, params); err != nil {
				return nil, err
			}
		}
	}
	for _, change := range plan.ChangedLinks {
		for _, id := range change.RemovedResponses {
			if err := r.linkResponseQueries.DeleteLinkResponse(ctx, id); err != nil {
				return nil, err
			}
		}
		for id, params := range change.ChangedResponses {
			if _, err := r.linkResponseQueries.UpdateLinkResponse(ctx, id, params); err != nil {
				return nil, err
			}
		}
		if _, err := r.linkQueries.UpdateLink(ctx, change.ID, change.Params); err != nil {
			return nil, err
		}
		for _, params := range change.NewResponses {
			if _, err := r.linkResponseQueries.CreateLinkResponse(ctx, change.ID, params); err != nil {
				return nil, err
			}
		}
	}
	for _, newInput := range plan.NewInputs {
		input, err := r.inputQueries.CreateInput(ctx, version.ID, newInput.Name, newInput.AgentVersionID)
		if err != nil {
			return nil, err
		}
		for _, response := range newInput.Responses {
			if _, err := r.inputResponseQueries.CreateInputResponse(ctx, input.ID, &configuration.InputResponseCreateParams{
				Name: response.Name, Description: response.Description, MessageType: response.MessageType,
			}); err != nil {
				return nil, err
			}
		}
	}
	for _, newLink := range plan.NewLinks {
		link, err := r.linkQueries.CreateLink(ctx, &configuration.LinkCreateParams{
			MeshVersionID:      version.ID,
			FromAgentVersionID: newLink.FromAgentVersionID,
			ToAgentVersionID:   newLink.ToAgentVersionID,
			Name:               newLink.Name,
			Description:        newLink.Description,
			TransfersControl:   newLink.TransfersControl,
		})
		if err != nil {
			return nil, err
		}
		for _, response := range newLink.Responses {
			if _, err := r.linkResponseQueries.CreateLinkResponse(ctx, link.ID, &configuration.LinkResponseCreateParams{
				Name: response.Name, Description: response.Description, MessageType: response.MessageType,
			}); err != nil {
				return nil, err
			}
		}
	}

	edited := &editedMeshDraft{version: version}
	if edited.inputs, err = r.inputQueries.FindInputsForMeshVersion(ctx, version.ID); err != nil {
		return nil, err
	}
	if edited.links, err = r.linkQueries.FindLinksForMeshVersion(ctx, version.ID); err != nil {
		return nil, err
	}
	return edited, nil
}

// inputDraftResponses are an input's responses as the draft editor takes them.
func inputDraftResponses(responses []*model.NewInputResponse) []meshgraph.DraftResponse {
	drafts := make([]meshgraph.DraftResponse, 0, len(responses))
	for _, response := range responses {
		drafts = append(drafts, meshgraph.DraftResponse{Name: response.Name, Description: response.Description, MessageType: response.MessageType})
	}
	return drafts
}

// linkDraftResponses are a link's responses as the draft editor takes them.
func linkDraftResponses(responses []*model.NewLinkResponse) []meshgraph.DraftResponse {
	drafts := make([]meshgraph.DraftResponse, 0, len(responses))
	for _, response := range responses {
		drafts = append(drafts, meshgraph.DraftResponse{Name: response.Name, Description: response.Description, MessageType: response.MessageType})
	}
	return drafts
}

// draftLinkByStableID finds the link of a mesh draft with this stable ID, and
// the mesh it belongs to.
func (r *mutationResolver) draftLinkByStableID(ctx context.Context, stableID configuration.LinkStableID) (*configuration.Link, configuration.MeshID, error) {
	link, err := r.linkQueries.GetDraftLinkByStableID(ctx, stableID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, perrors.WithErrorCategory(fmt.Errorf("no mesh draft has link %s", stableID), perrors.ErrorCategoryNotFound)
	}
	if err != nil {
		return nil, 0, err
	}
	version, err := r.meshVersionQueries.GetMeshVersion(ctx, link.MeshVersionID)
	if err != nil {
		return nil, 0, err
	}
	return link, version.MeshID, nil
}

// moveDraftMeshesToAgentVersion puts version in place of every other version
// of its agent in every mesh draft.
func (r *mutationResolver) moveDraftMeshesToAgentVersion(ctx context.Context, version *configuration.AgentVersion) error {
	drafts, err := r.meshVersionQueries.FindDraftMeshVersionsUsingAgent(ctx, version.AgentID)
	if err != nil {
		return err
	}
	agentOfVersion := map[configuration.AgentVersionID]configuration.AgentID{}
	for _, draft := range drafts {
		if _, err := r.editMeshDraft(ctx, draft.MeshID, func(editor *meshgraph.DraftEditor) error {
			for _, used := range editor.AgentVersionIDs() {
				if _, ok := agentOfVersion[used]; !ok {
					usedVersion, err := r.agentVersionQueries.GetAgentVersion(ctx, used)
					if err != nil {
						return err
					}
					agentOfVersion[used] = usedVersion.AgentID
				}
				if used != version.ID && agentOfVersion[used] == version.AgentID {
					if err := editor.ReplaceAgentVersion(used, version.ID); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("mesh %s: %w", draft.MeshID.ExternalRepresentation(), err)
		}
	}
	return nil
}
