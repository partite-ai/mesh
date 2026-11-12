package graph

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	runtimemodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// copyTestAgent creates an agent, then gives it a second version, and returns
// the first.
func copyTestAgent(t *testing.T, ctx context.Context, m *mutationResolver, name string, extra func(*model.NewAgent)) *configuration.AgentVersion {
	t.Helper()
	in := model.NewAgent{
		Name:             name,
		TaskInstructions: "Do it.",
		ModelComplexity:  runtimemodel.ComplexityMedium,
		InputMessageType: &serializable.TMap{},
	}
	if extra != nil {
		extra(&in)
	}
	first, err := m.CreateAgent(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	newer := "Do it better."
	if _, err := m.UpdateAgent(ctx, first.AgentID, model.UpdateAgent{TaskInstructions: graphql.OmittableOf(&newer)}, nil); err != nil {
		t.Fatal(err)
	}
	return first
}

func responseType() *serializable.TMap {
	return &serializable.TMap{Properties: serializable.TProperties{{Name: "text", Type: &serializable.TString{}, Required: true}}}
}

// A copy of an agent is named "X Copy", then "X Copy 2", and keeps the memory
// profiles of the agent's latest version. A copy of an agent that doesn't
// exist says so.
func TestCopyAgent(t *testing.T) {
	r, _ := configTestResolver(t)
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	m := &mutationResolver{r}

	profile, err := r.memoryInteractionProfileQueries.CreateMemoryInteractionProfile(ctx, &configuration.MemoryInteractionProfileCreateParams{Name: "recall"})
	if err != nil {
		t.Fatal(err)
	}
	source := copyTestAgent(t, ctx, m, "planner", func(in *model.NewAgent) {
		in.MemoryInteractionProfiles = graphql.OmittableOf([]*model.NewMemoryInteractionProfileAgentAssociation{{MemoryInteractionProfileID: profile.ID}})
	})

	for _, want := range []string{"planner Copy", "planner Copy 2"} {
		copied, err := m.CopyAgent(ctx, source.AgentID)
		if err != nil {
			t.Fatal(err)
		}
		agent, err := r.agentQueries.GetAgent(ctx, copied.AgentID)
		if err != nil {
			t.Fatal(err)
		}
		if agent.Name != want {
			t.Errorf("copy is named %q, want %q", agent.Name, want)
		}
		profiles, err := r.memoryInteractionProfileAgentAssociationQueries.FindMemoryInteractionProfileAgentAssociationsForAgentVersion(ctx, copied.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(profiles) != 1 || profiles[0].MemoryInteractionProfileID != profile.ID {
			t.Errorf("%s has memory profiles %v, want %v", want, profiles, profile.ID)
		}
	}

	if _, err := m.CopyAgent(ctx, common.EntityID[configuration.Agent](999999)); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("copy of a missing agent: err = %v, want not found", err)
	}
}

// A copy of a mesh keeps its draft: its memory store, its inputs and links
// at the agent versions the draft uses, and their responses, including those
// of a link that keeps control. A copy of a mesh that doesn't exist says so.
func TestCopyMesh(t *testing.T) {
	r, txDB := configTestResolver(t)
	set := testModelSet(t, txDB, "copy")
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	m := &mutationResolver{r}

	store, err := r.memoryStoreQueries.CreateMemoryStore(ctx, &configuration.MemoryStoreCreateParams{Name: "notes", ExtractIntervalSeconds: 300, ConsolidateIntervalSeconds: 28800})
	if err != nil {
		t.Fatal(err)
	}
	a := copyTestAgent(t, ctx, m, "a", nil)
	b := copyTestAgent(t, ctx, m, "b", nil)
	source, err := m.CreateMesh(ctx, model.NewMesh{
		Name:          "source",
		ModelSetID:    set,
		MemoryStoreID: graphql.OmittableOf(&store.ID),
		Inputs: graphql.OmittableOf([]*model.NewMeshInput{{
			Name:      "ask",
			AgentID:   graphql.OmittableOf(&a.AgentID),
			Responses: graphql.OmittableOf([]*model.NewInputResponse{{Name: "respond", Description: "d", MessageType: responseType()}}),
		}}),
		Links: graphql.OmittableOf([]*model.NewMeshLink{{
			Name:        "consult",
			Description: "ask b",
			FromAgentID: graphql.OmittableOf(&a.AgentID),
			ToAgentID:   graphql.OmittableOf(&b.AgentID),
			Responses:   graphql.OmittableOf([]*model.NewLinkResponse{{Name: "advice", Description: "d", MessageType: responseType()}}),
		}}),
	})
	if err != nil {
		t.Fatal(err)
	}
	// The draft uses the agents' latest versions; move it back to the first
	// ones, so the copy has to keep versions that aren't the latest.
	if _, err := m.UpdateMeshAgentVersion(ctx, source.MeshID, mustLatest(t, ctx, r, a.AgentID), a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.UpdateMeshAgentVersion(ctx, source.MeshID, mustLatest(t, ctx, r, b.AgentID), b.ID); err != nil {
		t.Fatal(err)
	}

	copied, err := m.CopyMesh(ctx, source.MeshID)
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := r.meshQueries.GetMesh(ctx, copied.MeshID)
	if err != nil {
		t.Fatal(err)
	}
	if mesh.Name != "source Copy" || mesh.MemoryStoreID.Value() != store.ID {
		t.Errorf("copy %q has memory store %v, want source Copy with %v", mesh.Name, mesh.MemoryStoreID, store.ID)
	}
	inputs, err := r.inputQueries.FindInputsForMeshVersion(ctx, copied.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(inputs) != 1 || inputs[0].AgentVersionID != a.ID {
		t.Errorf("inputs = %+v, want ask at %v", inputs, a.ID)
	}
	links, err := r.linkQueries.FindLinksForMeshVersion(ctx, copied.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 1 || links[0].FromAgentVersionID != a.ID || links[0].ToAgentVersionID != b.ID || links[0].TransfersControl {
		t.Fatalf("links = %+v, want consult from %v to %v, keeping control", links, a.ID, b.ID)
	}
	responses, err := r.linkResponseQueries.FindResponsesForLink(ctx, links[0].ID)
	if err != nil || len(responses) != 1 || responses[0].Name != "advice" {
		t.Errorf("link responses = %v, %v; want advice", responses, err)
	}

	if _, err := m.CopyMesh(ctx, common.EntityID[configuration.Mesh](999999)); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("copy of a missing mesh: err = %v, want not found", err)
	}
}

// A mesh whose second link ends at an older agent version than its first
// link can be copied and frozen. SQLite returns the links by the agent
// version they end at, so a link can come back before the one that reaches
// its start.
func TestCopyAndFreezeAMeshWhoseLaterLinkEndsAtAnOlderAgentVersion(t *testing.T) {
	r, txDB := configTestResolver(t)
	set := testModelSet(t, txDB, "copy-order")
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	m := &mutationResolver{r}

	a := copyTestAgent(t, ctx, m, "a", nil)
	c := copyTestAgent(t, ctx, m, "c", nil)
	b := copyTestAgent(t, ctx, m, "b", nil)
	source, err := m.CreateMesh(ctx, model.NewMesh{
		Name:       "source",
		ModelSetID: set,
		Inputs:     graphql.OmittableOf([]*model.NewMeshInput{{Name: "ask", AgentID: graphql.OmittableOf(&a.AgentID)}}),
		Links: graphql.OmittableOf([]*model.NewMeshLink{
			{Name: "consult", Description: "ask b", FromAgentID: graphql.OmittableOf(&a.AgentID), ToAgentID: graphql.OmittableOf(&b.AgentID), TransfersControl: true},
			{Name: "escalate", Description: "ask c", FromAgentID: graphql.OmittableOf(&b.AgentID), ToAgentID: graphql.OmittableOf(&c.AgentID), TransfersControl: true},
		}),
	})
	if err != nil {
		t.Fatal(err)
	}

	copied, err := m.CopyMesh(ctx, source.MeshID)
	if err != nil {
		t.Fatalf("CopyMesh: %v", err)
	}
	if _, err := m.LabelMeshDraft(ctx, source.MeshID, "v1"); err != nil {
		t.Fatalf("LabelMeshDraft: %v", err)
	}
	newDraft, err := r.meshVersionQueries.GetDraftMeshVersion(ctx, source.MeshID)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []configuration.MeshVersionID{copied.ID, newDraft.ID} {
		links, err := r.linkQueries.FindLinksForMeshVersion(ctx, version)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 2 {
			t.Errorf("mesh version %v has %d links, want 2", version, len(links))
		}
	}
}

func mustLatest(t *testing.T, ctx context.Context, r *Resolver, agentID configuration.AgentID) configuration.AgentVersionID {
	t.Helper()
	av, err := r.agentVersionQueries.GetLatestAgentVersion(ctx, agentID)
	if err != nil {
		t.Fatal(err)
	}
	return av.ID
}

// deleteAgentVersions deletes a version, and so does deleteAgentVerions, the
// misspelled name it replaces.
func TestDeleteAgentVersions(t *testing.T) {
	r, _ := configTestResolver(t)
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	m := &mutationResolver{r}

	for name, deleteVersions := range map[string]func(context.Context, []common.EntityID[configuration.AgentVersion]) (*model.DeleteResults, error){
		"deleteAgentVersions": m.DeleteAgentVersions,
		"deleteAgentVerions":  m.DeleteAgentVerions,
	} {
		version := copyTestAgent(t, ctx, m, name, nil)
		deleted, err := deleteVersions(ctx, []common.EntityID[configuration.AgentVersion]{version.ID})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(deleted.Ids) != 1 || deleted.Ids[0] != version.ID.ExternalRepresentation() {
			t.Errorf("%s: deleted %v, want %s", name, deleted.Ids, version.ID.ExternalRepresentation())
		}
		if _, err := r.agentVersionQueries.GetAgentVersion(ctx, version.ID); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("%s: reading the deleted version = %v, want no rows", name, err)
		}
	}
}
