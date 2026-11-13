package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/common"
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

// Editing an agent through a mesh starts from the version the mesh uses, not the
// agent's latest: what the edit leaves out keeps that version's values.
func TestUpdateMeshAgentKeepsWhatTheMeshsVersionHas(t *testing.T) {
	test := newDraftEditTest(t, func(*draftEditTest) []*model.NewMeshLink { return nil })

	// A newer version the mesh does not use, with tags and an identity.
	identity := "The newer version's identity."
	moveDrafts := false
	if _, err := test.m.UpdateAgent(test.ctx, test.a.AgentID, model.UpdateAgent{
		Tags:     graphql.OmittableOf([]*common.Tag{{Name: "env", Value: "dev"}}),
		Identity: graphql.OmittableOf(&identity),
	}, &moveDrafts); err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}

	instructions := "Answer briefly."
	edited, err := test.m.UpdateMeshAgent(test.ctx, test.meshID, test.a.ID, model.UpdateMeshAgent{
		TaskInstructions: graphql.OmittableOf(&instructions),
	})
	if err != nil {
		t.Fatalf("UpdateMeshAgent: %v", err)
	}
	if edited.TaskInstructions != instructions {
		t.Errorf("task instructions = %q, want the edit's", edited.TaskInstructions)
	}
	if edited.Identity != test.a.Identity {
		t.Errorf("identity = %v, want the mesh's version's %v", edited.Identity, test.a.Identity)
	}
	if got, want := tagText(edited.Tags), tagText(test.a.Tags); got != want {
		t.Errorf("tags = %s, want the mesh's version's %s", got, want)
	}
}

func tagText(tags []*common.Tag) string {
	var text []string
	for _, tag := range tags {
		text = append(text, tag.Name+"="+tag.Value)
	}
	return strings.Join(text, ",")
}
