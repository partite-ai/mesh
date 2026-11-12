package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

// draftEditTest is a mesh with an input at agent a, and agents b and c that
// links can join, in a transaction that is rolled back when the test ends.
type draftEditTest struct {
	t       *testing.T
	ctx     context.Context
	r       *Resolver
	m       *mutationResolver
	meshID  configuration.MeshID
	a, b, c *configuration.AgentVersion
}

// newDraftEditTest creates the mesh with the links links gives, which names
// the test's agents.
func newDraftEditTest(t *testing.T, links func(test *draftEditTest) []*model.NewMeshLink) *draftEditTest {
	r, txDB := configTestResolver(t)
	set := testModelSet(t, txDB, "draft-edit")
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(done)
	m := &mutationResolver{r}
	test := &draftEditTest{t: t, ctx: ctx, r: r, m: m}
	// copyTestAgent returns an agent's first version; the mesh uses the
	// latest, so each is read back.
	for _, agent := range []struct {
		name string
		into **configuration.AgentVersion
	}{{"a", &test.a}, {"b", &test.b}, {"c", &test.c}} {
		first := copyTestAgent(t, ctx, m, agent.name, nil)
		latest, err := r.agentVersionQueries.GetLatestAgentVersion(ctx, first.AgentID)
		if err != nil {
			t.Fatal(err)
		}
		*agent.into = latest
	}
	version, err := m.CreateMesh(ctx, model.NewMesh{
		Name:       "draft-edit",
		ModelSetID: set,
		Inputs: graphql.OmittableOf([]*model.NewMeshInput{{
			Name:      "ask",
			AgentID:   graphql.OmittableOf(&test.a.AgentID),
			Responses: graphql.OmittableOf([]*model.NewInputResponse{{Name: "answer", Description: "d", MessageType: responseType()}}),
		}}),
		Links: graphql.OmittableOf(links(test)),
	})
	if err != nil {
		t.Fatalf("CreateMesh: %v", err)
	}
	test.meshID = version.MeshID
	return test
}

func meshLink(from, to *configuration.AgentVersion) *model.NewMeshLink {
	return &model.NewMeshLink{
		Name:             "link",
		TransfersControl: true,
		FromAgentID:      graphql.OmittableOf(&from.AgentID),
		ToAgentID:        graphql.OmittableOf(&to.AgentID),
	}
}

// links are the draft's links, as from -> to pairs of agent versions.
func (test *draftEditTest) links() map[[2]configuration.AgentVersionID]bool {
	test.t.Helper()
	draft, err := test.r.meshVersionQueries.GetDraftMeshVersion(test.ctx, test.meshID)
	if err != nil {
		test.t.Fatal(err)
	}
	links, err := test.r.linkQueries.FindLinksForMeshVersion(test.ctx, draft.ID)
	if err != nil {
		test.t.Fatal(err)
	}
	ends := map[[2]configuration.AgentVersionID]bool{}
	for _, link := range links {
		ends[[2]configuration.AgentVersionID{link.FromAgentVersionID, link.ToAgentVersionID}] = true
	}
	return ends
}

func (test *draftEditTest) wantLinks(want ...[2]*configuration.AgentVersion) {
	test.t.Helper()
	got := test.links()
	if len(got) != len(want) {
		test.t.Fatalf("the draft has links %v, want %d", got, len(want))
	}
	for _, ends := range want {
		if !got[[2]configuration.AgentVersionID{ends[0].ID, ends[1].ID}] {
			test.t.Errorf("the draft has links %v, want one from %v to %v", got, ends[0].ID, ends[1].ID)
		}
	}
}

func TestCreateMeshTakesLinksInAnyOrder(t *testing.T) {
	test := newDraftEditTest(t, func(test *draftEditTest) []*model.NewMeshLink {
		return []*model.NewMeshLink{meshLink(test.b, test.c), meshLink(test.a, test.b)}
	})
	test.wantLinks([2]*configuration.AgentVersion{test.a, test.b}, [2]*configuration.AgentVersion{test.b, test.c})
}

func TestALinkNoInputReachesIsRefusedAndNothingIsWritten(t *testing.T) {
	test := newDraftEditTest(t, func(test *draftEditTest) []*model.NewMeshLink {
		return []*model.NewMeshLink{meshLink(test.a, test.b)}
	})
	_, err := test.m.AddMeshLink(test.ctx, test.meshID, model.NewLink{
		Name:             "stray",
		FromAgentID:      test.c.AgentID,
		ToAgentID:        graphql.OmittableOf(&test.b.AgentID),
		TransfersControl: true,
	})
	if err == nil || !strings.Contains(err.Error(), "which no input of the mesh reaches") {
		t.Fatalf("AddMeshLink = %v, want a link no input reaches refused", err)
	}
	test.wantLinks([2]*configuration.AgentVersion{test.a, test.b})
}

func TestRemovingALinkRemovesTheLinksOnlyItReached(t *testing.T) {
	test := newDraftEditTest(t, func(test *draftEditTest) []*model.NewMeshLink {
		return []*model.NewMeshLink{meshLink(test.a, test.b), meshLink(test.b, test.c)}
	})
	if _, err := test.m.RemoveMeshLink(test.ctx, test.meshID, test.a.ID, test.b.ID); err != nil {
		t.Fatalf("RemoveMeshLink: %v", err)
	}
	test.wantLinks()
}

func TestRemovingAnInputRemovesTheLinksOnlyItReached(t *testing.T) {
	test := newDraftEditTest(t, func(test *draftEditTest) []*model.NewMeshLink {
		return []*model.NewMeshLink{meshLink(test.a, test.b)}
	})
	if _, err := test.m.RemoveMeshInput(test.ctx, test.meshID, "ask"); err != nil {
		t.Fatalf("RemoveMeshInput: %v", err)
	}
	test.wantLinks()
}

func TestALinkTheDraftAlreadyLeftUnreachedGoesAtTheNextEdit(t *testing.T) {
	test := newDraftEditTest(t, func(test *draftEditTest) []*model.NewMeshLink {
		return []*model.NewMeshLink{meshLink(test.a, test.b)}
	})
	draft, err := test.r.meshVersionQueries.GetDraftMeshVersion(test.ctx, test.meshID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := test.r.linkQueries.CreateLink(test.ctx, &configuration.LinkCreateParams{
		MeshVersionID: draft.ID, FromAgentVersionID: test.c.ID, ToAgentVersionID: test.b.ID, Name: "stray", TransfersControl: true,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := test.m.AddInputResponse(test.ctx, test.meshID, "ask", model.NewInputResponse{Name: "escalate", Description: "d", MessageType: responseType()}); err != nil {
		t.Fatalf("AddInputResponse: %v", err)
	}
	test.wantLinks([2]*configuration.AgentVersion{test.a, test.b})
}

func TestUpdateAgentMovesDraftsToTheNewVersion(t *testing.T) {
	test := newDraftEditTest(t, func(test *draftEditTest) []*model.NewMeshLink {
		return []*model.NewMeshLink{meshLink(test.a, test.b)}
	})
	instructions := "Do it best."
	updateDraftMeshes := true
	newer, err := test.m.UpdateAgent(test.ctx, test.b.AgentID, model.UpdateAgent{TaskInstructions: graphql.OmittableOf(&instructions)}, &updateDraftMeshes)
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}
	test.wantLinks([2]*configuration.AgentVersion{test.a, newer})
}
