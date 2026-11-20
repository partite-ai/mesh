package meshgraph

import (
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/errors"
)

// A storedDraft is a mesh draft as the database holds it, for tests. Agent
// versions are named by the letters of their IDs: a is 1, b is 2 and so on.
type storedDraft struct {
	inputs         []*configuration.Input
	inputResponses []*configuration.InputResponse
	links          []*configuration.Link
	linkResponses  []*configuration.LinkResponse
}

func agentVersion(name string) configuration.AgentVersionID {
	return configuration.AgentVersionID(name[0] - 'a' + 1)
}

func (d *storedDraft) input(id int, name, at string) *storedDraft {
	d.inputs = append(d.inputs, &configuration.Input{ID: configuration.InputID(id), Name: name, AgentVersionID: agentVersion(at)})
	d.inputResponses = append(d.inputResponses, &configuration.InputResponse{
		ID: configuration.InputResponseID(id), InputID: configuration.InputID(id), Name: "answer", MessageType: anyMap(),
	})
	return d
}

// link stores a link between two agent versions that transfers control.
func (d *storedDraft) link(id int, from, to string) *storedDraft {
	d.links = append(d.links, &configuration.Link{
		ID: configuration.LinkID(id), Name: from + to, FromAgentVersionID: agentVersion(from), ToAgentVersionID: agentVersion(to), TransfersControl: true,
	})
	return d
}

// respondingLink stores a link that keeps control, with one response.
func (d *storedDraft) respondingLink(id int, from, to string) *storedDraft {
	d.links = append(d.links, &configuration.Link{
		ID: configuration.LinkID(id), Name: from + to, FromAgentVersionID: agentVersion(from), ToAgentVersionID: agentVersion(to),
	})
	d.linkResponses = append(d.linkResponses, &configuration.LinkResponse{
		ID: configuration.LinkResponseID(id), LinkID: configuration.LinkID(id), Name: "reply", MessageType: anyMap(),
	})
	return d
}

func (d *storedDraft) editor() *DraftEditor {
	return NewDraftEditor(d.inputs, d.inputResponses, d.links, d.linkResponses)
}

func transferLink(from, to string) DraftLink {
	return DraftLink{FromAgentVersionID: agentVersion(from), ToAgentVersionID: agentVersion(to), Name: from + to, TransfersControl: true}
}

func mustPlan(t *testing.T, editor *DraftEditor) *DraftEditPlan {
	t.Helper()
	plan, err := editor.Plan()
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	return plan
}

func mustEdit(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
}

func linkIDs(ids ...int) []configuration.LinkID {
	var linkIDs []configuration.LinkID
	for _, id := range ids {
		linkIDs = append(linkIDs, configuration.LinkID(id))
	}
	return linkIDs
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

func TestLinksCanBeAddedInAnyOrder(t *testing.T) {
	editor := (&storedDraft{}).editor()
	mustEdit(t, editor.AddLink(transferLink("b", "c")))
	mustEdit(t, editor.AddInput(DraftInput{Name: "ask", AgentVersionID: agentVersion("a")}))
	mustEdit(t, editor.AddLink(transferLink("a", "b")))

	plan := mustPlan(t, editor)
	if len(plan.NewInputs) != 1 || len(plan.NewLinks) != 2 || len(plan.RemovedLinks) != 0 {
		t.Fatalf("plan = %+v, want one new input and two new links", plan)
	}
}

func TestAnAddedLinkNoInputReachesIsRefused(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").editor()
	mustEdit(t, editor.AddLink(transferLink("b", "c")))

	_, err := editor.Plan()
	checkCategory(t, err, errors.ErrorCategoryValidation, `link "bc" starts at agent version`)
}

func TestMovingALinksStartWhereNoInputReachesIsRefused(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b").editor()
	mustEdit(t, editor.UpdateLink(agentVersion("a"), agentVersion("b"), LinkChanges{FromAgentVersionID: optional.Of(agentVersion("c"))}))

	_, err := editor.Plan()
	checkCategory(t, err, errors.ErrorCategoryValidation, "which no input of the mesh reaches")
}

func TestRemovingALinkDropsWhatOnlyItReached(t *testing.T) {
	// ask -> a -> b -> c -> d, and a -> e -> c: removing a -> b leaves b -> c
	// with nothing reaching it, while c -> d is still reached through e.
	editor := (&storedDraft{}).input(1, "ask", "a").
		link(1, "a", "b").link(2, "b", "c").link(3, "c", "d").link(4, "a", "e").link(5, "e", "c").
		editor()
	removed, err := editor.RemoveLink(agentVersion("a"), agentVersion("b"))
	mustEdit(t, err)
	if removed != 1 {
		t.Errorf("RemoveLink returned %v, want 1", removed)
	}

	plan := mustPlan(t, editor)
	if !slices.Equal(plan.RemovedLinks, linkIDs(1, 2)) {
		t.Errorf("removed links %v, want 1 and 2", plan.RemovedLinks)
	}
}

func TestMovingALinksEndDropsWhatOnlyItReached(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b").link(2, "b", "c").editor()
	mustEdit(t, editor.UpdateLink(agentVersion("a"), agentVersion("b"), LinkChanges{ToAgentVersionID: optional.Of(agentVersion("d"))}))

	plan := mustPlan(t, editor)
	if !slices.Equal(plan.RemovedLinks, linkIDs(2)) || len(plan.ChangedLinks) != 1 || !plan.ChangedLinks[0].Params.NewToAgentVersionID.HasValue() {
		t.Errorf("plan = %+v, want link 1 moved and link 2 removed", plan)
	}
}

func TestRemovingAnInputDropsWhatOnlyItReached(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").input(2, "other", "c").
		link(1, "a", "b").link(2, "c", "d").
		editor()
	removed, err := editor.RemoveInput("ask")
	mustEdit(t, err)
	if removed != 1 {
		t.Errorf("RemoveInput returned %v, want 1", removed)
	}

	plan := mustPlan(t, editor)
	if !slices.Equal(plan.RemovedInputs, []configuration.InputID{1}) || !slices.Equal(plan.RemovedLinks, linkIDs(1)) {
		t.Errorf("plan = %+v, want input 1 and link 1 removed", plan)
	}
}

func TestLinksTheDraftAlreadyLeftUnreachedAreDroppedByTheNextEdit(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b").link(2, "x", "y").editor()
	mustEdit(t, editor.AddInputResponse("ask", DraftResponse{Name: "escalate", MessageType: anyMap()}))

	plan := mustPlan(t, editor)
	if !slices.Equal(plan.RemovedLinks, linkIDs(2)) || len(plan.ChangedInputs) != 1 {
		t.Errorf("plan = %+v, want link 2 removed and the input's response added", plan)
	}
}

func TestACycleIsKeptOnlyWhenAnInputReachesIt(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").
		link(1, "a", "b").link(2, "b", "a").
		link(3, "c", "d").link(4, "d", "c").
		editor()
	mustEdit(t, editor.AddInputResponse("ask", DraftResponse{Name: "escalate", MessageType: anyMap()}))

	plan := mustPlan(t, editor)
	if !slices.Equal(plan.RemovedLinks, linkIDs(3, 4)) {
		t.Errorf("removed links %v, want 3 and 4", plan.RemovedLinks)
	}
}

func TestADraftWithNoInputsKeepsNoLinks(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b").editor()
	_, err := editor.RemoveInput("ask")
	mustEdit(t, err)

	plan := mustPlan(t, editor)
	if !slices.Equal(plan.RemovedLinks, linkIDs(1)) {
		t.Errorf("removed links %v, want 1", plan.RemovedLinks)
	}
}

func TestALinkThatKeepsControlNeedsAResponse(t *testing.T) {
	t.Run("added without one", func(t *testing.T) {
		editor := (&storedDraft{}).input(1, "ask", "a").editor()
		link := transferLink("a", "b")
		link.TransfersControl = false
		mustEdit(t, editor.AddLink(link))
		_, err := editor.Plan()
		checkCategory(t, err, errors.ErrorCategoryValidation, "needs at least one response")
	})
	t.Run("its last response removed", func(t *testing.T) {
		editor := (&storedDraft{}).input(1, "ask", "a").respondingLink(1, "a", "b").editor()
		mustEdit(t, editor.RemoveLinkResponse(agentVersion("a"), agentVersion("b"), "reply"))
		_, err := editor.Plan()
		checkCategory(t, err, errors.ErrorCategoryValidation, "needs at least one response")
	})
	t.Run("made to keep control", func(t *testing.T) {
		editor := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b").editor()
		mustEdit(t, editor.UpdateLink(agentVersion("a"), agentVersion("b"), LinkChanges{TransfersControl: optional.Of(false)}))
		_, err := editor.Plan()
		checkCategory(t, err, errors.ErrorCategoryValidation, "needs at least one response")
	})
	t.Run("stored without one and left alone", func(t *testing.T) {
		draft := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b")
		draft.links[0].TransfersControl = false
		editor := draft.editor()
		mustEdit(t, editor.AddInputResponse("ask", DraftResponse{Name: "escalate", MessageType: anyMap()}))
		mustPlan(t, editor)
	})
}

func TestReplacingAnAgentVersionMovesEveryInputAndLinkEnd(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b").link(2, "b", "c").editor()
	mustEdit(t, editor.ReplaceAgentVersion(agentVersion("b"), agentVersion("d")))

	plan := mustPlan(t, editor)
	if len(plan.ChangedLinks) != 2 || len(plan.RemovedLinks) != 0 || len(plan.ChangedInputs) != 0 {
		t.Fatalf("plan = %+v, want both links changed", plan)
	}
	for _, change := range plan.ChangedLinks {
		moved := change.Params.NewFromAgentVersionID
		if change.ID == 1 {
			moved = change.Params.NewToAgentVersionID
		}
		if moved.Value() != agentVersion("d") {
			t.Errorf("link %v changes %+v, want its end at b moved to d", change.ID, change.Params)
		}
	}
}

func TestReplacingAnAgentVersionThatJoinsTwoLinksIsRefused(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").link(1, "a", "b").link(2, "a", "c").editor()
	err := editor.ReplaceAgentVersion(agentVersion("b"), agentVersion("c"))
	checkCategory(t, err, errors.ErrorCategoryConflict, "two links")
}

func TestReplacingAnAgentVersionTheDraftDoesNotUseIsNotFound(t *testing.T) {
	editor := (&storedDraft{}).input(1, "ask", "a").editor()
	err := editor.ReplaceAgentVersion(agentVersion("b"), agentVersion("c"))
	checkCategory(t, err, errors.ErrorCategoryNotFound, "does not use agent version")
}

func TestResponsesAreChangedInPlaceOrReplaced(t *testing.T) {
	t.Run("one renamed", func(t *testing.T) {
		editor := (&storedDraft{}).input(1, "ask", "a").editor()
		mustEdit(t, editor.UpdateInputResponse("ask", "answer", ResponseChanges{Name: optional.Of("reply")}))
		plan := mustPlan(t, editor)
		if len(plan.ChangedInputs) != 1 {
			t.Fatalf("plan = %+v, want the input changed", plan)
		}
		change := plan.ChangedInputs[0]
		if params := change.ChangedResponses[1]; params == nil || params.Name.Value() != "reply" || len(change.RemovedResponses) != 0 || len(change.NewResponses) != 0 {
			t.Errorf("change = %+v, want response 1 renamed to reply", change)
		}
	})
	t.Run("all replaced", func(t *testing.T) {
		editor := (&storedDraft{}).input(1, "ask", "a").editor()
		mustEdit(t, editor.UpdateInput("ask", InputChanges{Responses: optional.Of([]DraftResponse{{Name: "answer", MessageType: anyMap()}})}))
		plan := mustPlan(t, editor)
		change := plan.ChangedInputs[0]
		if !slices.Equal(change.RemovedResponses, []configuration.InputResponseID{1}) || len(change.NewResponses) != 1 {
			t.Errorf("change = %+v, want response 1 removed and one added", change)
		}
	})
}

func TestEditsThatNameTwoOfOneThingAreRefused(t *testing.T) {
	draft := (&storedDraft{}).input(1, "ask", "a").input(2, "other", "a").link(1, "a", "b")
	checkCategory(t, draft.editor().AddInput(DraftInput{Name: "ask", AgentVersionID: agentVersion("a")}), errors.ErrorCategoryConflict, "already has an input")
	checkCategory(t, draft.editor().UpdateInput("other", InputChanges{Name: optional.Of("ask")}), errors.ErrorCategoryConflict, "already has an input")
	checkCategory(t, draft.editor().AddLink(transferLink("a", "b")), errors.ErrorCategoryConflict, "already has a link")
	checkCategory(t, draft.editor().AddInputResponse("ask", DraftResponse{Name: "answer"}), errors.ErrorCategoryConflict, "already has a response")
	checkCategory(t, draft.editor().RemoveInputResponse("ask", "missing"), errors.ErrorCategoryNotFound, "has no response")
	checkCategory(t, draft.editor().UpdateLink(agentVersion("b"), agentVersion("a"), LinkChanges{}), errors.ErrorCategoryNotFound, "has no link")
}

func TestACopyDropsTheLinksItsInputsDoNotReach(t *testing.T) {
	source := (&storedDraft{}).input(1, "ask", "a").respondingLink(1, "a", "b").link(2, "x", "y")
	editor := (&storedDraft{}).editor()
	mustEdit(t, editor.AddCopyOf(source.inputs, source.inputResponses, source.links, source.linkResponses))

	plan := mustPlan(t, editor)
	if len(plan.NewInputs) != 1 || len(plan.NewInputs[0].Responses) != 1 || len(plan.NewLinks) != 1 || len(plan.NewLinks[0].Responses) != 1 {
		t.Fatalf("plan = %+v, want the input and link a -> b with their responses", plan)
	}
	if plan.NewLinks[0].FromAgentVersionID != agentVersion("a") {
		t.Errorf("new link starts at %v, want a", plan.NewLinks[0].FromAgentVersionID)
	}
}
