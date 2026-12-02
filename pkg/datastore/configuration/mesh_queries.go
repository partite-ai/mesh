package configuration

import "context"

func (q MeshQueries) CreateMesh(ctx context.Context, params *MeshCreateParams) (*Mesh, error) {
	mesh, err := q.createMesh(ctx, params)
	if err != nil {
		return nil, err
	}

	// A mesh always has a version, so it is created with its first one.
	err = q.createInitialMeshVersion(ctx, mesh.ID, params.ModelSetID)
	if err != nil {
		return nil, err
	}

	return mesh, nil
}
