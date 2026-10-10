package graph

import (
	"context"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	runtimemodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// A link that names its agents and no versions takes the version each agent
// is on. This is how the assistant's link tools call it.
func TestALinkThatNamesNoVersionsTakesTheLatest(t *testing.T) {
	r, txDB := routeTestResolver(t)
	r.agentQueries = configuration.NewAgentQueries(txDB)
	r.agentVersionQueries = configuration.NewAgentVersionQueries(txDB)
	r.inputQueries = configuration.NewInputQueries(txDB)
	r.linkQueries = configuration.NewLinkQueries(txDB)
	meshID := routeTestMesh(t, r, txDB, "support")

	newAgent := func(ctx context.Context, name string) (*configuration.AgentVersion, error) {
		agent, err := r.agentQueries.CreateAgent(ctx, &configuration.AgentCreateParams{Name: name})
		if err != nil {
			return nil, err
		}
		return r.agentVersionQueries.CreateAgentVersion(ctx, &configuration.AgentVersionCreateParams{
			AgentID:          agent.ID,
			TaskInstructions: optional.Of("Help."),
			ModelComplexity:  optional.Of(runtimemodel.ComplexityMedium),
			InputMessageType: optional.Of(&serializable.TMap{}),
		})
	}

	link, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.Link, error) {
		triage, err := newAgent(ctx, "triage")
		if err != nil {
			return nil, err
		}
		billing, err := newAgent(ctx, "billing")
		if err != nil {
			return nil, err
		}
		if _, err := r.inputQueries.CreateInput(ctx, &configuration.InputCreateParams{
			MeshID: meshID, AgentID: triage.AgentID, Name: "ask",
		}); err != nil {
			return nil, err
		}

		link, err := r.Mutation().AddMeshLink(ctx, meshID, model.NewLink{
			Name:             "escalate",
			FromAgentID:      triage.AgentID,
			ToAgentID:        graphql.OmittableOf(&billing.AgentID),
			TransfersControl: true,
		})
		if err != nil {
			return nil, err
		}
		if link.FromAgentVersionID != triage.ID || link.ToAgentVersionID != billing.ID {
			t.Errorf("the link joins %v to %v, want %v to %v",
				link.FromAgentVersionID, link.ToAgentVersionID, triage.ID, billing.ID)
		}
		return link, nil
	})
	if err != nil {
		t.Fatalf("AddMeshLink() = %v", err)
	}
	if link == nil {
		t.Fatal("AddMeshLink() returned no link")
	}
}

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
