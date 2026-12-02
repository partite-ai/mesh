package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/meshgraph"
	runtimemodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// graphInput is an input of a graph at an agent version that exists, with one
// response.
func graphInput(name string, at configuration.AgentVersionID) *model.MeshInputSettings {
	return &model.MeshInputSettings{
		Name:           name,
		AgentVersionID: graphql.OmittableOf(&at),
		Responses:      graphql.OmittableOf([]*model.NewInputResponse{{Name: "answer", Description: "d", MessageType: responseType()}}),
	}
}

// graphLink is a link of a graph between agent versions that exist. It
// transfers control.
func graphLink(name string, from, to configuration.AgentVersionID) *model.MeshLinkSettings {
	return &model.MeshLinkSettings{
		Name:               name,
		TransfersControl:   true,
		FromAgentVersionID: graphql.OmittableOf(&from),
		ToAgentVersionID:   graphql.OmittableOf(&to),
	}
}

func agentIndex(i int) graphql.Omittable[*int] {
	return graphql.OmittableOf(&i)
}

func newTestAgent(name string) *model.NewAgent {
	return &model.NewAgent{Name: name, TaskInstructions: "Help.", ModelComplexity: runtimemodel.ComplexityMedium, InputMessageType: &serializable.TMap{}}
}

// meshVersionTest is two model sets, and agents a, b and c at their latest
// versions, in a transaction that is rolled back when the test ends.
type meshVersionTest struct {
	t                *testing.T
	ctx              context.Context
	r                *Resolver
	m                *mutationResolver
	modelSetID       configuration.ModelSetID
	otherModelSetID  configuration.ModelSetID
	a, b, c          *configuration.AgentVersion
	createdMeshCount int
}

func newMeshVersionTest(t *testing.T) *meshVersionTest {
	r, txDB := configTestResolver(t)
	test := &meshVersionTest{
		t:               t,
		r:               r,
		m:               &mutationResolver{r},
		modelSetID:      testModelSet(t, txDB, "versions"),
		otherModelSetID: testModelSet(t, txDB, "versions-other"),
	}
	ctx, _, done, err := r.db.TransactionCtx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(done)
	test.ctx = ctx
	// copyTestAgent returns an agent's first version, and the graphs here use
	// the latest, so each is read back.
	for name, into := range map[string]**configuration.AgentVersion{"a": &test.a, "b": &test.b, "c": &test.c} {
		first := copyTestAgent(t, ctx, test.m, name, nil)
		latest, err := r.agentVersionQueries.GetLatestAgentVersion(ctx, first.AgentID)
		if err != nil {
			t.Fatal(err)
		}
		*into = latest
	}
	return test
}

// createMesh creates a mesh with this graph.
func (test *meshVersionTest) createMesh(graph *model.MeshGraphSettings) *configuration.MeshVersion {
	test.t.Helper()
	test.createdMeshCount++
	version, err := test.m.CreateMesh(test.ctx, model.NewMesh{
		Name:       "mesh " + string(rune('A'+test.createdMeshCount)),
		ModelSetID: test.modelSetID,
		Graph:      graphql.OmittableOf(graph),
	})
	if err != nil {
		test.t.Fatalf("CreateMesh: %v", err)
	}
	return version
}

func (test *meshVersionTest) graphOf(versionID configuration.MeshVersionID) *meshgraph.VersionGraph {
	test.t.Helper()
	graph, err := test.m.meshVersionGraph(test.ctx, versionID)
	if err != nil {
		test.t.Fatal(err)
	}
	return graph
}

func (test *meshVersionTest) latest(meshID configuration.MeshID) *configuration.MeshVersion {
	test.t.Helper()
	latest, err := test.r.meshVersionQueries.GetLatestMeshVersion(test.ctx, meshID)
	if err != nil {
		test.t.Fatal(err)
	}
	return latest
}

// wantLinks checks that a graph's links run between exactly these agent
// versions.
func wantLinks(t *testing.T, graph *meshgraph.VersionGraph, want ...[2]configuration.AgentVersionID) {
	t.Helper()
	got := map[[2]configuration.AgentVersionID]bool{}
	for _, link := range graph.Links {
		got[[2]configuration.AgentVersionID{link.FromAgentVersionID, link.ToAgentVersionID}] = true
	}
	if len(got) != len(want) {
		t.Fatalf("the links run %v, want %v", got, want)
	}
	for _, ends := range want {
		if !got[ends] {
			t.Errorf("the links run %v, want one from %v to %v", got, ends[0], ends[1])
		}
	}
}

// A new mesh's graph is its first version. Its links can come in any order,
// and name agents the graph creates by position.
func TestCreateMeshWritesItsGraphAsTheFirstVersion(t *testing.T) {
	test := newMeshVersionTest(t)
	version := test.createMesh(&model.MeshGraphSettings{
		Agents: graphql.OmittableOf([]*model.MeshAgentSettings{{NewAgent: graphql.OmittableOf(newTestAgent("triage"))}}),
		Inputs: []*model.MeshInputSettings{{Name: "ask", AgentIndex: agentIndex(0)}},
		Links: []*model.MeshLinkSettings{
			graphLink("escalate", test.b.ID, test.c.ID),
			{Name: "hand_off", TransfersControl: true, FromAgentIndex: agentIndex(0), ToAgentVersionID: graphql.OmittableOf(&test.b.ID)},
		},
	})
	if version.Ordinal != 1 || !version.IsLatest {
		t.Errorf("version = %+v, want the first, and the latest", version)
	}

	graph := test.graphOf(version.ID)
	if len(graph.Inputs) != 1 {
		t.Fatalf("inputs = %+v, want ask", graph.Inputs)
	}
	triage := graph.Inputs[0].AgentVersionID
	triageVersion, err := test.r.agentVersionQueries.GetAgentVersion(test.ctx, triage)
	if err != nil {
		t.Fatal(err)
	}
	if agent, err := test.r.agentQueries.GetAgent(test.ctx, triageVersion.AgentID); err != nil || agent.Name != "triage" {
		t.Errorf("ask enters at agent %v, %v; want the triage agent the graph created", agent, err)
	}
	wantLinks(t, graph, [2]configuration.AgentVersionID{triage, test.b.ID}, [2]configuration.AgentVersionID{test.b.ID, test.c.ID})
}

// Saving a graph makes a new latest version, and leaves the version before it
// as it was.
func TestUpdateMeshWithAGraphSavesANewLatestVersion(t *testing.T) {
	test := newMeshVersionTest(t)
	first := test.createMesh(&model.MeshGraphSettings{
		Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)},
		Links:  []*model.MeshLinkSettings{graphLink("consult", test.a.ID, test.b.ID)},
	})

	saved, err := test.m.UpdateMesh(test.ctx, first.MeshID, model.UpdateMesh{
		Graph: graphql.OmittableOf(&model.MeshGraphSettings{
			Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)},
			Links:  []*model.MeshLinkSettings{graphLink("consult", test.a.ID, test.c.ID)},
		}),
	})
	if err != nil {
		t.Fatalf("UpdateMesh: %v", err)
	}
	if saved.ID == first.ID || saved.Ordinal != 2 || !saved.IsLatest || saved.ModelSetID != first.ModelSetID {
		t.Errorf("saved = %+v, want version 2, the latest, with the first version's model set", saved)
	}
	if test.latest(first.MeshID).ID != saved.ID {
		t.Errorf("the latest version is not the one saved")
	}
	wantLinks(t, test.graphOf(saved.ID), [2]configuration.AgentVersionID{test.a.ID, test.c.ID})
	wantLinks(t, test.graphOf(first.ID), [2]configuration.AgentVersionID{test.a.ID, test.b.ID})
}

// A model set given alone makes a new version with the latest version's graph.
func TestUpdateMeshWithAModelSetAloneKeepsTheGraph(t *testing.T) {
	test := newMeshVersionTest(t)
	first := test.createMesh(&model.MeshGraphSettings{
		Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)},
		Links:  []*model.MeshLinkSettings{graphLink("consult", test.a.ID, test.b.ID)},
	})

	saved, err := test.m.UpdateMesh(test.ctx, first.MeshID, model.UpdateMesh{ModelSetID: graphql.OmittableOf(&test.otherModelSetID)})
	if err != nil {
		t.Fatalf("UpdateMesh: %v", err)
	}
	if saved.ID == first.ID || saved.ModelSetID != test.otherModelSetID {
		t.Errorf("saved = %+v, want a new version with model set %v", saved, test.otherModelSetID)
	}
	graph := test.graphOf(saved.ID)
	if len(graph.Inputs) != 1 || graph.Inputs[0].Name != "ask" || len(graph.Inputs[0].Responses) != 1 {
		t.Errorf("inputs = %+v, want ask with its response", graph.Inputs)
	}
	wantLinks(t, graph, [2]configuration.AgentVersionID{test.a.ID, test.b.ID})
}

// A change to the mesh's own fields makes no version.
func TestUpdateMeshOfItsOwnFieldsMakesNoVersion(t *testing.T) {
	test := newMeshVersionTest(t)
	first := test.createMesh(&model.MeshGraphSettings{Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)}})

	name := "renamed"
	saved, err := test.m.UpdateMesh(test.ctx, first.MeshID, model.UpdateMesh{Name: graphql.OmittableOf(&name)})
	if err != nil {
		t.Fatalf("UpdateMesh: %v", err)
	}
	if saved.ID != first.ID {
		t.Errorf("UpdateMesh returned version %v, want the first, %v", saved.ID, first.ID)
	}
	count, err := test.r.meshVersionQueries.FindAllMeshVersionsCount(test.ctx, first.MeshID, optional.Uninitialized[string]())
	if err != nil || count != 1 {
		t.Errorf("the mesh has %d versions, %v; want 1", count, err)
	}
}

// A graph that doesn't hold together saves no version.
func TestARefusedGraphSavesNoVersion(t *testing.T) {
	test := newMeshVersionTest(t)
	first := test.createMesh(&model.MeshGraphSettings{Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)}})

	_, err := test.m.UpdateMesh(test.ctx, first.MeshID, model.UpdateMesh{
		Graph: graphql.OmittableOf(&model.MeshGraphSettings{
			Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)},
			Links:  []*model.MeshLinkSettings{graphLink("stray", test.c.ID, test.b.ID)},
		}),
	})
	if err == nil || !strings.Contains(err.Error(), "which no input of the mesh reaches") {
		t.Fatalf("UpdateMesh = %v, want a link no input reaches refused", err)
	}
	if test.latest(first.MeshID).ID != first.ID {
		t.Errorf("a version was saved for a refused graph")
	}
}

// How a graph names its agents is checked before anything is written.
func TestAGraphThatNamesItsAgentsBadlyIsRefused(t *testing.T) {
	version := common.EntityID[configuration.AgentVersion](7)
	changed := &model.ChangedMeshAgent{AgentVersionID: version, Changes: &model.UpdateAgent{}}
	oneNewAgent := graphql.OmittableOf([]*model.MeshAgentSettings{{NewAgent: graphql.OmittableOf(newTestAgent("triage"))}})

	for _, tc := range []struct {
		name     string
		settings model.MeshGraphSettings
		want     string
	}{
		{
			name:     "an entry of agents that gives neither",
			settings: model.MeshGraphSettings{Agents: graphql.OmittableOf([]*model.MeshAgentSettings{{}})},
			want:     "agents[0] has to give exactly one of newAgent and changedAgent",
		},
		{
			name: "an entry of agents that gives both",
			settings: model.MeshGraphSettings{Agents: graphql.OmittableOf([]*model.MeshAgentSettings{{
				NewAgent: graphql.OmittableOf(newTestAgent("triage")), ChangedAgent: graphql.OmittableOf(changed),
			}})},
			want: "agents[0] has to give exactly one of newAgent and changedAgent",
		},
		{
			name: "two changes made from one version",
			settings: model.MeshGraphSettings{Agents: graphql.OmittableOf([]*model.MeshAgentSettings{
				{ChangedAgent: graphql.OmittableOf(changed)}, {ChangedAgent: graphql.OmittableOf(changed)},
			})},
			want: "agents[0] and agents[1] both change agent version " + version.ExternalRepresentation(),
		},
		{
			name:     "an input that names no agent",
			settings: model.MeshGraphSettings{Inputs: []*model.MeshInputSettings{{Name: "ask"}}},
			want:     "inputs[0] has to give one of agentVersionID and agentIndex",
		},
		{
			name: "a link end that names an agent two ways",
			settings: model.MeshGraphSettings{
				Agents: oneNewAgent,
				Links: []*model.MeshLinkSettings{{
					Name: "escalate", FromAgentIndex: agentIndex(0), FromAgentVersionID: graphql.OmittableOf(&version), ToAgentVersionID: graphql.OmittableOf(&version),
				}},
			},
			want: "links[0] gives both fromAgentVersionID and fromAgentIndex, and takes one of them",
		},
		{
			name: "an entry of agents no input or link names",
			settings: model.MeshGraphSettings{
				Agents: oneNewAgent,
				Inputs: []*model.MeshInputSettings{{Name: "ask", AgentVersionID: graphql.OmittableOf(&version)}},
			},
			want: "agents[0] is named by no input or link",
		},
		{
			name:     "agents with no inputs or links",
			settings: model.MeshGraphSettings{Agents: oneNewAgent},
			want:     "agents[0] is named by no input or link",
		},
		{
			name: "a position agents does not have",
			settings: model.MeshGraphSettings{
				Agents: oneNewAgent,
				Links:  []*model.MeshLinkSettings{{Name: "escalate", FromAgentIndex: agentIndex(0), ToAgentIndex: agentIndex(1)}},
			},
			want: "links[0] names agents[1], which agents does not have",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkMeshGraphSettings(&tc.settings)
			if err == nil || err.Error() != tc.want {
				t.Errorf("checkMeshGraphSettings() = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestAGraphThatNamesAMissingAgentVersionSaysWhich(t *testing.T) {
	test := newMeshVersionTest(t)
	missing := common.EntityID[configuration.AgentVersion](999999)
	_, err := test.m.CreateMesh(test.ctx, model.NewMesh{
		Name:       "missing",
		ModelSetID: test.modelSetID,
		Graph:      graphql.OmittableOf(&model.MeshGraphSettings{Inputs: []*model.MeshInputSettings{graphInput("ask", missing)}}),
	})
	want := "inputs[0] names agent version " + missing.ExternalRepresentation() + ", which does not exist"
	ce, ok := errors.AsT[errors.CategorizedError](err)
	if !ok || ce.ErrorCategory() != errors.ErrorCategoryNotFound || err.Error() != want {
		t.Errorf("CreateMesh = %v, want a not-found error %q", err, want)
	}
}

// A changed agent is a new version made from the version named, not from the
// agent's latest: what the changes leave out keeps that version's values. The
// graph names the new version by position, and the version's ID still names
// the version it was made from.
func TestAChangedAgentStartsFromTheVersionItNames(t *testing.T) {
	test := newMeshVersionTest(t)

	// A newer version than test.a, with tags and an identity.
	identity := "The newer version's identity."
	if _, err := test.m.UpdateAgent(test.ctx, test.a.AgentID, model.UpdateAgent{
		Tags:     graphql.OmittableOf([]*common.Tag{{Name: "env", Value: "dev"}}),
		Identity: graphql.OmittableOf(&identity),
	}, nil); err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}

	instructions := "Answer briefly."
	version := test.createMesh(&model.MeshGraphSettings{
		Agents: graphql.OmittableOf([]*model.MeshAgentSettings{{ChangedAgent: graphql.OmittableOf(&model.ChangedMeshAgent{
			AgentVersionID: test.a.ID,
			Changes:        &model.UpdateAgent{TaskInstructions: graphql.OmittableOf(&instructions)},
		})}}),
		Inputs: []*model.MeshInputSettings{
			{Name: "ask", AgentIndex: agentIndex(0)},
			graphInput("old", test.a.ID),
		},
	})

	changed, err := test.r.agentVersionQueries.GetLatestAgentVersion(test.ctx, test.a.AgentID)
	if err != nil {
		t.Fatal(err)
	}
	if changed.TaskInstructions != instructions {
		t.Errorf("task instructions = %q, want the change's", changed.TaskInstructions)
	}
	if changed.Identity != test.a.Identity {
		t.Errorf("identity = %v, want the named version's %v", changed.Identity, test.a.Identity)
	}
	if got, want := tagText(changed.Tags), tagText(test.a.Tags); got != want {
		t.Errorf("tags = %s, want the named version's %s", got, want)
	}

	atVersion := map[string]configuration.AgentVersionID{}
	for _, input := range test.graphOf(version.ID).Inputs {
		atVersion[input.Name] = input.AgentVersionID
	}
	if atVersion["ask"] != changed.ID || atVersion["old"] != test.a.ID {
		t.Errorf("the inputs enter at %v, want ask at the new version %v and old at %v", atVersion, changed.ID, test.a.ID)
	}
}

// updateAgent with updateMeshes saves a new latest version of each mesh whose
// latest version uses the agent, and leaves the versions before alone.
func TestUpdateAgentWithUpdateMeshesSavesANewVersionOfEachMeshUsingIt(t *testing.T) {
	test := newMeshVersionTest(t)
	usesB := test.createMesh(&model.MeshGraphSettings{
		Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)},
		Links:  []*model.MeshLinkSettings{graphLink("consult", test.a.ID, test.b.ID)},
	})
	usesC := test.createMesh(&model.MeshGraphSettings{Inputs: []*model.MeshInputSettings{graphInput("ask", test.c.ID)}})

	instructions := "Do it best."
	updateMeshes := true
	newer, err := test.m.UpdateAgent(test.ctx, test.b.AgentID, model.UpdateAgent{TaskInstructions: graphql.OmittableOf(&instructions)}, &updateMeshes)
	if err != nil {
		t.Fatalf("UpdateAgent: %v", err)
	}

	latest := test.latest(usesB.MeshID)
	if latest.ID == usesB.ID || latest.ModelSetID != usesB.ModelSetID {
		t.Fatalf("the latest version is %+v, want a new one with the same model set", latest)
	}
	wantLinks(t, test.graphOf(latest.ID), [2]configuration.AgentVersionID{test.a.ID, newer.ID})
	wantLinks(t, test.graphOf(usesB.ID), [2]configuration.AgentVersionID{test.a.ID, test.b.ID})
	if test.latest(usesC.MeshID).ID != usesC.ID {
		t.Errorf("a mesh that does not use the agent got a new version")
	}
}

func tagText(tags []*common.Tag) string {
	var text []string
	for _, tag := range tags {
		text = append(text, tag.Name+"="+tag.Value)
	}
	return strings.Join(text, ",")
}

// updateMeshAgentVersion saves a new version with the agent version it names in
// place of another at every input and end of a link, and leaves the version
// before alone.
func TestUpdateMeshAgentVersionSavesANewVersion(t *testing.T) {
	test := newMeshVersionTest(t)
	first := test.createMesh(&model.MeshGraphSettings{
		Inputs: []*model.MeshInputSettings{graphInput("ask", test.b.ID)},
		Links:  []*model.MeshLinkSettings{graphLink("consult", test.b.ID, test.c.ID), graphLink("back", test.c.ID, test.b.ID)},
	})
	instructions := "Do it best."
	newer, err := test.m.UpdateAgent(test.ctx, test.b.AgentID, model.UpdateAgent{TaskInstructions: graphql.OmittableOf(&instructions)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	newerB := newer.ID

	saved, err := test.m.UpdateMeshAgentVersion(test.ctx, first.MeshID, test.b.ID, newerB)
	if err != nil {
		t.Fatalf("UpdateMeshAgentVersion: %v", err)
	}
	if saved.ID == first.ID || !saved.IsLatest || saved.ModelSetID != first.ModelSetID {
		t.Errorf("saved = %+v, want a new latest version with the first one's model set", saved)
	}
	graph := test.graphOf(saved.ID)
	if graph.Inputs[0].AgentVersionID != newerB {
		t.Errorf("ask enters at %v, want %v", graph.Inputs[0].AgentVersionID, newerB)
	}
	wantLinks(t, graph, [2]configuration.AgentVersionID{newerB, test.c.ID}, [2]configuration.AgentVersionID{test.c.ID, newerB})
	wantLinks(t, test.graphOf(first.ID), [2]configuration.AgentVersionID{test.b.ID, test.c.ID}, [2]configuration.AgentVersionID{test.c.ID, test.b.ID})
}

func TestUpdateMeshAgentVersionNeedsAVersionTheMeshUses(t *testing.T) {
	test := newMeshVersionTest(t)
	first := test.createMesh(&model.MeshGraphSettings{Inputs: []*model.MeshInputSettings{graphInput("ask", test.a.ID)}})

	_, err := test.m.UpdateMeshAgentVersion(test.ctx, first.MeshID, test.b.ID, test.c.ID)
	ce, ok := errors.AsT[errors.CategorizedError](err)
	if !ok || ce.ErrorCategory() != errors.ErrorCategoryNotFound || !strings.Contains(err.Error(), "does not use agent version") {
		t.Errorf("UpdateMeshAgentVersion = %v, want a not-found refusal", err)
	}
	if test.latest(first.MeshID).ID != first.ID {
		t.Errorf("a refused replacement saved a version")
	}
}
