package configuration

import (
	"context"
	"errors"
)

func (q MeshVersionQueries) DeleteMeshVersion(ctx context.Context, meshVersionID MeshVersionID) error {
	mv, err := q.GetMeshVersion(ctx, meshVersionID)
	if err != nil {
		return err
	}

	if mv.IsDraft {
		return errors.New("cannot delete a draft mesh version")
	}

	return q.deleteMeshVersion(ctx, meshVersionID)
}

func (q MeshVersionQueries) CopyMeshVersion(ctx context.Context, sourceMeshVersionID MeshVersionID, isDraft bool) (*MeshVersion, error) {
	sourceMeshVersion, err := q.GetMeshVersion(ctx, sourceMeshVersionID)
	if err != nil {
		return nil, err
	}

	newMeshVersion, err := q.createMeshVersion(ctx, sourceMeshVersion.MeshID, sourceMeshVersion.ModelSetID, isDraft)
	if err != nil {
		return nil, err
	}

	sourceInputs, err := q.findMeshInputs(ctx, sourceMeshVersionID)
	if err != nil {
		return nil, err
	}

	for _, sourceInput := range sourceInputs {
		newInput, err := q.copyInput(ctx, sourceInput.ID, newMeshVersion.ID)
		if err != nil {
			return nil, err
		}

		if _, err := q.copyInputResponses(ctx, sourceInput.ID, newInput.ID); err != nil {
			return nil, err
		}
	}

	sourceLinks, err := q.findMeshLinks(ctx, sourceMeshVersionID)
	if err != nil {
		return nil, err
	}

	for _, link := range sourceLinks {
		newLink, err := q.copyLink(ctx, link.ID, newMeshVersion.ID)
		if err != nil {
			return nil, err
		}

		if _, err := q.copyLinkResponses(ctx, link.ID, newLink.ID); err != nil {
			return nil, err
		}
	}

	return newMeshVersion, nil
}

func (q MeshVersionQueries) LabelMeshVersion(ctx context.Context, meshVersionID MeshVersionID, label string) (*MeshVersion, error) {
	mv, err := q.labelMeshVersion(ctx, meshVersionID, label)
	if err != nil {
		return nil, err
	}

	if !mv.IsDraft {
		return mv, nil
	}

	return q.CopyMeshVersion(ctx, mv.ID, true)
}
