package configuration

import (
	"context"
	"database/sql"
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

// ErrDraftChanged means that another operation replaced the mesh's draft while
// LabelMeshDraft labeled it.
var ErrDraftChanged = errors.New("the mesh's draft changed")

// LabelMeshDraft labels the mesh's draft, which freezes it, and starts a new
// draft. It returns the frozen version. If the mesh does not exist, it returns
// sql.ErrNoRows. If another operation replaces the draft at the same time, it
// returns ErrDraftChanged.
func (q MeshVersionQueries) LabelMeshDraft(ctx context.Context, meshID MeshID, label string) (*MeshVersion, error) {
	mv, err := q.labelDraftMeshVersion(ctx, meshID, label)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := q.GetDraftMeshVersion(ctx, meshID); err != nil {
			return nil, err
		}
		return nil, ErrDraftChanged
	}
	if err != nil {
		return nil, err
	}

	if _, err := q.CopyMeshVersion(ctx, mv.ID, true); err != nil {
		return nil, err
	}
	return q.GetMeshVersion(ctx, mv.ID)
}
