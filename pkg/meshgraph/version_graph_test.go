package meshgraph

import (
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
)

// Agent versions are named by the letters of their IDs in these tests: a is
// 1, b is 2 and so on.
func agentVersion(name string) configuration.AgentVersionID {
	return configuration.AgentVersionID(name[0] - 'a' + 1)
}

func input(name, at string) VersionInput {
	return VersionInput{Name: name, AgentVersionID: agentVersion(at), Responses: []VersionResponse{{Name: "answer", MessageType: anyMap()}}}
}

func transferLink(from, to string) VersionLink {
	return VersionLink{FromAgentVersionID: agentVersion(from), ToAgentVersionID: agentVersion(to), Name: from + to, TransfersControl: true}
}

func checkCategory(t *testing.T, err error, category errors.ErrorCategory, contains string) {
	t.Helper()
	if err == nil {
		t.Fatalf("got no error, want one containing %q", contains)
	}
	categorized, ok := errors.AsT[errors.CategorizedError](err)
	if !ok || categorized.ErrorCategory() != category || !strings.Contains(err.Error(), contains) {
		t.Fatalf("got %v, want a category %d error containing %q", err, category, contains)
	}
}

func TestLinksCanBeGivenInAnyOrder(t *testing.T) {
	graph := &VersionGraph{
		Links:  []VersionLink{transferLink("b", "c"), transferLink("a", "b")},
		Inputs: []VersionInput{input("ask", "a")},
	}
	if err := graph.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
}

func TestALinkNoInputReachesIsRefused(t *testing.T) {
	graph := &VersionGraph{
		Inputs: []VersionInput{input("ask", "a")},
		Links:  []VersionLink{transferLink("a", "b"), transferLink("c", "d")},
	}
	checkCategory(t, graph.Check(), errors.ErrorCategoryValidation, `link "cd" starts at agent version`)
}

func TestACycleIsAcceptedOnlyWhenAnInputReachesIt(t *testing.T) {
	reached := &VersionGraph{
		Inputs: []VersionInput{input("ask", "a")},
		Links:  []VersionLink{transferLink("a", "b"), transferLink("b", "a")},
	}
	if err := reached.Check(); err != nil {
		t.Fatalf("Check: %v", err)
	}
	unreached := &VersionGraph{
		Inputs: []VersionInput{input("ask", "a")},
		Links:  []VersionLink{transferLink("c", "d"), transferLink("d", "c")},
	}
	checkCategory(t, unreached.Check(), errors.ErrorCategoryValidation, "which no input of the mesh reaches")
}

func TestAGraphWithNoInputsHasNoLinks(t *testing.T) {
	if err := (&VersionGraph{}).Check(); err != nil {
		t.Fatalf("Check of an empty graph: %v", err)
	}
	graph := &VersionGraph{Links: []VersionLink{transferLink("a", "b")}}
	checkCategory(t, graph.Check(), errors.ErrorCategoryValidation, "which no input of the mesh reaches")
}

func TestALinkThatKeepsControlNeedsAResponse(t *testing.T) {
	link := transferLink("a", "b")
	link.TransfersControl = false
	graph := &VersionGraph{Inputs: []VersionInput{input("ask", "a")}, Links: []VersionLink{link}}
	checkCategory(t, graph.Check(), errors.ErrorCategoryValidation, "needs at least one response")

	graph.Links[0].Responses = []VersionResponse{{Name: "reply", MessageType: anyMap()}}
	if err := graph.Check(); err != nil {
		t.Fatalf("Check with a response: %v", err)
	}
}

func TestAGraphThatNamesTwoOfOneThingIsRefused(t *testing.T) {
	twoInputs := &VersionGraph{Inputs: []VersionInput{input("ask", "a"), input("ask", "b")}}
	checkCategory(t, twoInputs.Check(), errors.ErrorCategoryConflict, `two inputs named "ask"`)

	twoLinks := &VersionGraph{Inputs: []VersionInput{input("ask", "a")}, Links: []VersionLink{transferLink("a", "b"), transferLink("a", "b")}}
	checkCategory(t, twoLinks.Check(), errors.ErrorCategoryConflict, "two links from agent version")

	twoInputResponses := &VersionGraph{Inputs: []VersionInput{input("ask", "a")}}
	twoInputResponses.Inputs[0].Responses = append(twoInputResponses.Inputs[0].Responses, VersionResponse{Name: "answer"})
	checkCategory(t, twoInputResponses.Check(), errors.ErrorCategoryConflict, `input "ask" has two responses named "answer"`)

	link := transferLink("a", "b")
	link.Responses = []VersionResponse{{Name: "reply"}, {Name: "reply"}}
	twoLinkResponses := &VersionGraph{Inputs: []VersionInput{input("ask", "a")}, Links: []VersionLink{link}}
	checkCategory(t, twoLinkResponses.Check(), errors.ErrorCategoryConflict, `link "ab" has two responses named "reply"`)
}

func TestReplacingAnAgentVersionMovesEveryInputAndLinkEnd(t *testing.T) {
	graph := &VersionGraph{
		Inputs: []VersionInput{input("ask", "b")},
		Links:  []VersionLink{transferLink("b", "c"), transferLink("c", "b")},
	}
	if err := graph.ReplaceAgentVersion(agentVersion("b"), agentVersion("d")); err != nil {
		t.Fatalf("ReplaceAgentVersion: %v", err)
	}
	want := []configuration.AgentVersionID{agentVersion("c"), agentVersion("d")}
	if got := graph.AgentVersionIDs(); !slices.Equal(got, want) {
		t.Errorf("agent versions %v, want %v", got, want)
	}
	if graph.Inputs[0].AgentVersionID != agentVersion("d") || graph.Links[0].FromAgentVersionID != agentVersion("d") || graph.Links[1].ToAgentVersionID != agentVersion("d") {
		t.Errorf("graph = %+v, want every b moved to d", graph)
	}
}

func TestReplacingAnAgentVersionThatJoinsTwoLinksIsRefused(t *testing.T) {
	graph := &VersionGraph{
		Inputs: []VersionInput{input("ask", "a")},
		Links:  []VersionLink{transferLink("a", "b"), transferLink("a", "c")},
	}
	checkCategory(t, graph.ReplaceAgentVersion(agentVersion("b"), agentVersion("c")), errors.ErrorCategoryConflict, "two links")
}

func TestAStoredVersionIsReadWithEachResponseUnderItsOwner(t *testing.T) {
	graph := NewVersionGraph(
		[]*configuration.Input{{ID: 1, Name: "ask", AgentVersionID: agentVersion("a")}, {ID: 2, Name: "other", AgentVersionID: agentVersion("b")}},
		[]*configuration.InputResponse{{InputID: 2, Name: "two"}, {InputID: 1, Name: "one"}},
		[]*configuration.Link{{ID: 7, Name: "ab", FromAgentVersionID: agentVersion("a"), ToAgentVersionID: agentVersion("b")}},
		[]*configuration.LinkResponse{{LinkID: 7, Name: "reply"}},
	)
	if len(graph.Inputs) != 2 || graph.Inputs[0].Responses[0].Name != "one" || graph.Inputs[1].Responses[0].Name != "two" {
		t.Errorf("inputs = %+v, want each with its own response", graph.Inputs)
	}
	if len(graph.Links) != 1 || len(graph.Links[0].Responses) != 1 || graph.Links[0].Responses[0].Name != "reply" {
		t.Errorf("links = %+v, want ab with its reply", graph.Links)
	}
}
