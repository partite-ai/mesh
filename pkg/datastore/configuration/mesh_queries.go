package configuration

import "context"

func (q MeshQueries) CreateMesh(ctx context.Context, params *MeshCreateParams) (*Mesh, error) {
	mesh, err := q.createMesh(ctx, params)
	if err != nil {
		return nil, err
	}

	// Create the initial draft mesh version
	err = q.createInitialMeshVersion(ctx, mesh.ID, params.ModelSetID)
	if err != nil {
		return nil, err
	}

	return mesh, nil
}
