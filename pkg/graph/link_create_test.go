package graph

import (
	"context"
	"strings"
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
	r.inputResponseQueries = configuration.NewInputResponseQueries(txDB)
	r.linkQueries = configuration.NewLinkQueries(txDB)
	r.linkResponseQueries = configuration.NewLinkResponseQueries(txDB)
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
		draft, err := r.meshVersionQueries.GetDraftMeshVersion(ctx, meshID)
		if err != nil {
			return nil, err
		}
		if _, err := r.inputQueries.CreateInput(ctx, draft.ID, "ask", triage.ID); err != nil {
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

// A link that names a mesh or an agent that is not there says which one.
func TestALinkToSomethingMissingSaysWhatIsMissing(t *testing.T) {
	r, txDB := routeTestResolver(t)
	r.agentVersionQueries = configuration.NewAgentVersionQueries(txDB)
	r.inputQueries = configuration.NewInputQueries(txDB)
	r.inputResponseQueries = configuration.NewInputResponseQueries(txDB)
	r.linkQueries = configuration.NewLinkQueries(txDB)
	r.linkResponseQueries = configuration.NewLinkResponseQueries(txDB)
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

// An input or link whose agent fields are null is refused for naming no agent.
func TestNullAgentsNameNoAgent(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "support")
	ctx := context.Background()
	m := &mutationResolver{r}

	for _, input := range []model.NewInput{
		{Name: "ask", AgentID: graphql.OmittableOf[*common.EntityID[configuration.Agent]](nil)},
		{Name: "ask", Agent: graphql.OmittableOf[*model.NewMeshAgent](nil)},
	} {
		if _, err := m.AddMeshInput(ctx, meshID, input); err == nil || err.Error() != "either AgentID or NewAgent must be set" {
			t.Errorf("AddMeshInput() = %v, want either AgentID or NewAgent must be set", err)
		}
	}
	link := model.NewLink{Name: "escalate", ToAgent: graphql.OmittableOf[*model.NewMeshAgent](nil)}
	if _, err := m.AddMeshLink(ctx, meshID, link); err == nil || err.Error() != "either ToAgentID or ToAgent must be set" {
		t.Errorf("AddMeshLink() = %v, want either ToAgentID or ToAgent must be set", err)
	}
}

// A link end that names a version of another agent than the one it names is
// refused.
func TestALinkEndMustNameAVersionOfItsAgent(t *testing.T) {
	r, txDB := configTestResolver(t)
	meshID := routeTestMesh(t, r, txDB, "support")
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	m := &mutationResolver{r}
	triage := copyTestAgent(t, ctx, m, "triage", nil)
	billing := copyTestAgent(t, ctx, m, "billing", nil)
	if _, err := m.AddMeshInput(ctx, meshID, model.NewInput{Name: "ask", AgentID: graphql.OmittableOf(&triage.AgentID)}); err != nil {
		t.Fatal(err)
	}

	for _, link := range []model.NewLink{
		{FromAgentID: triage.AgentID, FromAgentVersionID: graphql.OmittableOf(&billing.ID), ToAgentID: graphql.OmittableOf(&billing.AgentID)},
		{FromAgentID: triage.AgentID, ToAgentID: graphql.OmittableOf(&billing.AgentID), ToAgentVersionID: graphql.OmittableOf(&triage.ID)},
	} {
		link.Name = "escalate"
		link.TransfersControl = true
		if _, err := m.AddMeshLink(ctx, meshID, link); err == nil || !strings.Contains(err.Error(), "is not a version of agent") {
			t.Errorf("AddMeshLink() = %v, want a refusal", err)
		}
	}
}
