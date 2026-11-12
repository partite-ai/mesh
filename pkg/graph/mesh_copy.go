package graph

import (
	"context"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/meshgraph"
)

// copyMeshDraft adds the inputs and links of mesh version from, with their
// responses, to the draft of mesh, at the agent versions from uses.
func (r *mutationResolver) copyMeshDraft(ctx context.Context, from configuration.MeshVersionID, mesh configuration.MeshID) error {
	inputs, err := r.inputQueries.FindInputsForMeshVersion(ctx, from)
	if err != nil {
		return err
	}
	inputResponses, err := r.inputResponseQueries.FindInputResponsesForMeshVersion(ctx, from)
	if err != nil {
		return err
	}
	links, err := r.linkQueries.FindLinksForMeshVersion(ctx, from)
	if err != nil {
		return err
	}
	linkResponses, err := r.linkResponseQueries.FindLinkResponsesForMeshVersion(ctx, from)
	if err != nil {
		return err
	}
	_, err = r.editMeshDraft(ctx, mesh, func(editor *meshgraph.DraftEditor) error {
		return editor.AddCopyOf(inputs, inputResponses, links, linkResponses)
	})
	return err
}
