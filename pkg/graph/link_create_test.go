package graph

import (
	"context"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// A link that names a mesh or an agent that is not there says which one. The
// insert alone would write a NULL, which Postgres reports as a row-level
// security failure.
func TestALinkToSomethingMissingSaysWhatIsMissing(t *testing.T) {
	r, txDB := routeTestResolver(t)
	r.agentVersionQueries = configuration.NewAgentVersionQueries(txDB)
	r.linkQueries = configuration.NewLinkQueries(txDB)
	meshID := routeTestMesh(t, r, txDB, "support")

	missingAgent := common.EntityID[configuration.Agent](999)
	missingMesh := common.EntityID[configuration.Mesh](999)

	for _, tc := range []struct {
		name   string
		meshID common.EntityID[configuration.Mesh]
		want   string
	}{
		{
			name:   "a mesh that is not there",
			meshID: missingMesh,
			want:   "mesh " + missingMesh.ExternalRepresentation() + " was not found",
		},
		{
			name:   "an agent that is not there",
			meshID: meshID,
			want:   "the from agent " + missingAgent.ExternalRepresentation() + " was not found",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.Link, error) {
				return r.Mutation().AddMeshLink(ctx, tc.meshID, model.NewLink{
					Name:             "escalate",
					FromAgentID:      missingAgent,
					ToAgentID:        graphql.OmittableOf(&missingAgent),
					TransfersControl: true,
				})
			})
			if err == nil {
				t.Fatalf("AddMeshLink() = nil, want %q", tc.want)
			}
			if err.Error() != tc.want {
				t.Errorf("AddMeshLink() = %q, want %q", err, tc.want)
			}
		})
	}
}
