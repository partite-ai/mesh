package memory_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mnemonic"

	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// fakeRequest is the little of a request that a context provider reads.
type fakeRequest struct {
	conversation.Request
	id   string
	tags []*conversation.Tag
}

func (f fakeRequest) ID() conversation.RequestID { return conversation.RequestID(f.id) }
func (f fakeRequest) Tags() []*conversation.Tag  { return f.tags }

// saidBy is one turn of a conversation, tagged with who it came from.
func saidBy(id, user, text string, seq int64) conversation.Turn {
	return conversation.Turn{
		ConversationID: "rcnv_" + user,
		ExternalID:     id,
		Role:           conversation.SpeakerRoleUser,
		Tags:           []*conversation.Tag{{Name: "user", Value: user}},
		Content: serializable.NewMap(
			serializable.ObjectProperty{Key: "text", Value: serializable.VString(text)}),
		At:       time.Date(2026, 9, 17, 18, 42, int(seq), 0, time.UTC),
		Sequence: seq,
	}
}

// withInjection seeds a mesh whose memory holds what two people said, and
// returns an agent's provider holding one profile with the injection given.
func withInjection(
	t *testing.T,
	injection memory.ContextInjection,
	allowExpansion bool,
) (recorded, []*memory.InteractionProfile) {
	t.Helper()
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                      "support",
		IngestConversations:       true,
		IndexConversationMessages: true,
		UserNameTagKey:            optional.Of("user"),
	})
	r.record(t, saidBy("request:1", "Ada", "my label printer jams every few labels", 1))
	r.record(t, saidBy("request:2", "Bo", "my label printer is out of ribbon", 1))

	profile, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name:              "remembers",
				ContextInjections: []memory.ContextInjection{injection},
				AllowExpansion:    allowExpansion,
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return r, memoryProfilesOf(profile)
}

// contextOf runs the provider and returns the parts it contributed.
func contextOf(
	t *testing.T,
	r recorded,
	profiles []*memory.InteractionProfile,
	request conversation.Request,
	input serializable.Value,
) []model.MessagePart {
	t.Helper()
	return contextIn(t, r, profiles, fakeConversation{id: "rcnv_Ada"}, request, input)
}

// contextIn is contextOf for a request of the conversation given.
func contextIn(
	t *testing.T,
	r recorded,
	profiles []*memory.InteractionProfile,
	convo conversation.Conversation,
	request conversation.Request,
	input serializable.Value,
) []model.MessagePart {
	t.Helper()
	parts, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]model.MessagePart, error) {
		return r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
			GetAgentContextParts(ctx, convo, request, input)
	})
	if err != nil {
		t.Fatalf("GetAgentContextParts: %v", err)
	}
	return parts
}

// withFacts seeds a mesh whose memory holds facts under one scope, and returns
// an agent's provider holding one profile with the injection given.
func withFacts(t *testing.T, injection memory.ContextInjection) (recorded, []*memory.InteractionProfile) {
	t.Helper()
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                      "support",
		IngestConversations:       true,
		IndexConversationMessages: true,
		UserNameTagKey:            optional.Of("user"),
	})
	// A fact belongs to a scope, and a written fact enters the consolidation of
	// the scopes its tags select, so the scope runs that layer. The model the
	// scope names is never called here: the facts are written whole rather than
	// distilled from content.
	if _, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (struct{}, error) {
		_, err := configuration.NewMemoryStoreScopeQueries(r.db).CreateMemoryStoreScope(ctx,
			&configuration.MemoryStoreScopeCreateParams{
				MemoryStoreID:               r.storeID,
				Kind:                        configuration.MemoryStoreScopeKindSliced,
				Key:                         "user",
				Match:                       "user",
				ConsolidationEnabled:        true,
				ConsolidationModelProfileID: optional.Of(r.modelProfileID),
			})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("create scope: %v", err)
	}

	// A fact stands on its own, so it is written whole rather than extracted
	// from a turn by a model.
	scopes, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (memory.Scopes, error) {
		return r.svc.ScopesOf(ctx, memory.StoreID(r.storeID.ExternalRepresentation()))
	})
	if err != nil {
		t.Fatalf("ScopesOf: %v", err)
	}
	if err := r.svc.Engine().WriteFact(t.Context(), mnemonic.Partition(r.storeID.ExternalRepresentation()), scopes.All(), mnemonic.WrittenFact{
		Text:       "Ada ordered 500 thermal rolls for the label printer.",
		Class:      mnemonic.ClassWorld,
		ObservedAt: time.Date(2026, 9, 11, 9, 0, 0, 0, time.UTC),
		Tags:       []mnemonic.Tag{{Key: "user", Value: "Ada"}},
		Entities:   []string{"Ada"},
	}); err != nil {
		t.Fatalf("WriteFact: %v", err)
	}
	r.record(t, saidBy("request:1", "Ada", "my label printer jams every few labels", 1))

	profile, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name:              "remembers",
				ContextInjections: []memory.ContextInjection{injection},
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return r, memoryProfilesOf(profile)
}

// An injection over facts returns what was distilled from the content, and not
// the content it came from.
func TestAnInjectionOverFactsReturnsTheFacts(t *testing.T) {
	r, profiles := withFacts(t, memory.ContextInjection{
		Description: "What this customer has told us before.",
		TokenBudget: 500,
		RecordTypes: []memory.RecordType{memory.RecordTypeFact},
		Selection:   memory.Selection{Kind: memory.SelectionKindAll},
		Query: memory.QuerySource{
			Kind: memory.QuerySourceKindFixed,
			Text: "label printer",
		},
	})

	_, text := sectionOf(t, contextOf(t, r, profiles, nil, nil))
	if !strings.HasPrefix(text, "<memories>\nWhat this customer has told us before.\n") {
		t.Errorf("the element does not open with the description of the injection:\n%s", text)
	}
	if !strings.Contains(text, `<fact on="2026-09-11">`) {
		t.Errorf("the fact is not written as a fact on the day it was said:\n%s", text)
	}
	if !strings.Contains(text, "500 thermal rolls") {
		t.Errorf("the section left out the fact:\n%s", text)
	}
	// A turn of the conversation matches the same words, and it is not a fact.
	if strings.Contains(text, "<quote") {
		t.Errorf("an injection over facts returned what was said:\n%s", text)
	}
}

// chunksOf is an injection over what was said, which is what a store holds
// before any fact has been extracted from it.
func chunksOf(name string, selection memory.Selection, query memory.QuerySource) memory.ContextInjection {
	return memory.ContextInjection{
		Name:        name,
		Description: "Remembered from before: " + name + ".",
		TokenBudget: 500,
		RecordTypes: []memory.RecordType{memory.RecordTypeChunk},
		Selection:   selection,
		Query:       query,
	}
}

// An injection puts what it found in a section of its own, under the name the
// profile gave it.
func TestAnInjectionPutsWhatItFoundInThePrompt(t *testing.T) {
	r, profiles := withInjection(t, chunksOf(
		"what we know about this customer",
		memory.Selection{Kind: memory.SelectionKindAll},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	), false)

	name, text := sectionOf(t, contextOf(t, r, profiles, nil, nil))
	if name != "memories" {
		t.Errorf("the section is %q, want the memories", name)
	}
	if !strings.HasPrefix(text, "<memories>\nRemembered from before: what we know about this customer.\n") {
		t.Errorf("the element does not open with the description of the injection:\n%s", text)
	}
	if !strings.Contains(text, "jams every few labels") || !strings.Contains(text, "out of ribbon") {
		t.Errorf("a selection of every record left one out:\n%s", text)
	}
	// What a person said is a quote, and it records who said it.
	if !strings.Contains(text, "<quote") || !strings.Contains(text, `said_by="Ada"`) {
		t.Errorf("the section does not state what was said or who said it:\n%s", text)
	}
	if strings.Contains(text, "<chunk") {
		t.Errorf("the section states the record in the words of the store:\n%s", text)
	}
}

// A selection of one fixed tag reads the records that carry it, and no other.
func TestAnInjectionOfOneTagReadsOnlyThatTag(t *testing.T) {
	r, profiles := withInjection(t, chunksOf(
		"what Ada said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindFixed,
				TagKey: "user", TagValue: "Ada",
			}},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	), false)

	_, text := sectionOf(t, contextOf(t, r, profiles, nil, nil))
	if !strings.Contains(text, "jams every few labels") {
		t.Errorf("the section left out the records of the tag:\n%s", text)
	}
	if strings.Contains(text, "out of ribbon") {
		t.Errorf("the section holds a record of another tag:\n%s", text)
	}
}

// A selection that matches a tag of the request reads the value the request
// supplied.
func TestAnInjectionMatchesTheTagOfTheRequest(t *testing.T) {
	injection := chunksOf(
		"what this customer said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, false)

	request := fakeRequest{tags: []*conversation.Tag{{Name: "user", Value: "Bo"}}}
	_, text := sectionOf(t, contextOf(t, r, profiles, request, nil))
	if !strings.Contains(text, "out of ribbon") {
		t.Errorf("the section left out the records of the tag the request carried:\n%s", text)
	}
	if strings.Contains(text, "jams every few labels") {
		t.Errorf("the section holds a record of another value of that key:\n%s", text)
	}
}

// An injection reads the tags of the conversation as well as the request's. A
// conversation tagged user:Bo reads Bo's records for a request with no tags.
func TestAnInjectionMatchesTheTagOfTheConversation(t *testing.T) {
	injection := chunksOf(
		"what this customer said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, false)

	convo := fakeConversation{id: "rcnv_Ada", conversationTags: []*conversation.Tag{{Name: "user", Value: "Bo"}}}
	_, text := sectionOf(t, contextIn(t, r, profiles, convo, fakeRequest{}, nil))
	if !strings.Contains(text, "out of ribbon") {
		t.Errorf("the section left out the records of the tag the conversation carried:\n%s", text)
	}
	if strings.Contains(text, "jams every few labels") {
		t.Errorf("the section holds a record of another value of that key:\n%s", text)
	}
}

// The key a request is tagged by and the key a store is queried by are
// separate. A request tagged handle:Bo reads the records tagged user:Bo, which
// is what lets a scope read one key and write another.
func TestAnInjectionMapsARequestTagOntoAStoreTag(t *testing.T) {
	injection := chunksOf(
		"what this customer said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source:        memory.TagSourceKindRequestTag,
				TagKey:        "user",
				RequestTagKey: "handle",
			}},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, false)

	request := fakeRequest{tags: []*conversation.Tag{{Name: "handle", Value: "Bo"}}}
	_, text := sectionOf(t, contextOf(t, r, profiles, request, nil))
	if !strings.Contains(text, "out of ribbon") {
		t.Errorf("the section left out the records the mapping names:\n%s", text)
	}
	if strings.Contains(text, "jams every few labels") {
		t.Errorf("the section holds a record of another value of that key:\n%s", text)
	}

	// The request is read under the key the mapping names, and not under the
	// one it queries the store by.
	under := fakeRequest{tags: []*conversation.Tag{{Name: "user", Value: "Bo"}}}
	if parts := contextOf(t, r, profiles, under, nil); len(parts) != 0 {
		t.Errorf("%d parts contributed for a request tagged by the store key, want none", len(parts))
	}
}

// A mapping that reads the request takes every value the request holds under
// its key, and those values are alternatives. A request about two teams
// therefore reads the records of either.
func TestAMappingReadsEveryValueTheRequestHoldsUnderItsKey(t *testing.T) {
	injection := chunksOf(
		"what these customers said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, false)

	request := fakeRequest{tags: []*conversation.Tag{
		{Name: "user", Value: "Ada"},
		{Name: "user", Value: "Bo"},
	}}
	_, text := sectionOf(t, contextOf(t, r, profiles, request, nil))
	for _, want := range []string{"jams every few labels", "out of ribbon"} {
		if !strings.Contains(text, want) {
			t.Errorf("the section left out %q, which one value of the key reads:\n%s", want, text)
		}
	}
}

// A selection maps more than one tag, and a record is read when it carries
// every one of them. A broader read is two injections.
func TestAnInjectionReadsTheRecordsThatCarryEveryTagItMaps(t *testing.T) {
	// Both mappings name the user key: the fixed one asks for Bo, and the one
	// that reads the request asks for whoever the request carries.
	injection := chunksOf(
		"what this customer said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{
				{
					Source:   memory.TagSourceKindFixed,
					TagKey:   "user",
					TagValue: "Bo",
				},
				{
					Source: memory.TagSourceKindRequestTag,
					TagKey: "user",
				},
			},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, false)

	// A request that carries the same user reads the records of that user,
	// because they carry both tags the selection maps.
	agrees := fakeRequest{tags: []*conversation.Tag{{Name: "user", Value: "Bo"}}}
	_, text := sectionOf(t, contextOf(t, r, profiles, agrees, nil))
	if !strings.Contains(text, "out of ribbon") {
		t.Errorf("the section left out the records that carry both tags:\n%s", text)
	}
	if strings.Contains(text, "jams every few labels") {
		t.Errorf("the section holds a record that carries one tag of the two:\n%s", text)
	}

	// A request that carries another user reads nothing: no record carries
	// both, and a broader read is two injections.
	differs := fakeRequest{tags: []*conversation.Tag{{Name: "user", Value: "Ada"}}}
	if parts := contextOf(t, r, profiles, differs, nil); len(parts) != 0 {
		t.Errorf("%d parts contributed where no record carries both tags, want none", len(parts))
	}
}

// A request with no tag under that key is about nobody the memory knows,
// so the injection contributes nothing.
func TestAnInjectionThatMatchesNoTagOfTheRequestContributesNothing(t *testing.T) {
	injection := chunksOf(
		"what this customer said",
		memory.Selection{
			Kind: memory.SelectionKindTags,
			Tags: []memory.SelectionTag{{
				Source: memory.TagSourceKindRequestTag,
				TagKey: "user",
			}},
		},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, false)

	request := fakeRequest{tags: []*conversation.Tag{{Name: "channel", Value: "email"}}}
	if parts := contextOf(t, r, profiles, request, nil); len(parts) != 0 {
		t.Errorf("%d parts contributed, want none", len(parts))
	}
}

// A derived query searches for the input the agent was entered with.
func TestADerivedQuerySearchesTheInputOfTheTurn(t *testing.T) {
	injection := chunksOf(
		"what we know",
		memory.Selection{Kind: memory.SelectionKindAll},
		memory.QuerySource{Kind: memory.QuerySourceKindDerived},
	)
	r, profiles := withInjection(t, injection, false)

	input := serializable.NewMap(
		serializable.ObjectProperty{Key: "message", Value: serializable.VString("the ribbon ran out")})
	_, text := sectionOf(t, contextOf(t, r, profiles, nil, input))
	if !strings.Contains(text, "out of ribbon") {
		t.Errorf("a query derived from the input did not find what it is about:\n%s", text)
	}

	// The same injection, entered with something else, searches for that.
	other := serializable.NewMap(
		serializable.ObjectProperty{Key: "message", Value: serializable.VString("the labels jam")})
	_, second := sectionOf(t, contextOf(t, r, profiles, nil, other))
	if !strings.Contains(second, "jams every few labels") {
		t.Errorf("a query derived from another input searched for the first one:\n%s", second)
	}
}

// An agent that can read further around what it was given is told what each
// record is, so that it can name one back.
func TestARecordStatesItsIdentityWhereExpansionIsAllowed(t *testing.T) {
	injection := chunksOf(
		"what we know",
		memory.Selection{Kind: memory.SelectionKindAll},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)

	r, profiles := withInjection(t, injection, false)
	_, text := sectionOf(t, contextOf(t, r, profiles, nil, nil))
	if strings.Contains(text, " id=") {
		t.Errorf("a record states its identity to an agent that cannot read further:\n%s", text)
	}

	r, profiles = withInjection(t, injection, true)
	_, text = sectionOf(t, contextOf(t, r, profiles, nil, nil))
	if !strings.Contains(text, ` id="chunk-`) {
		t.Errorf("a record states no identity to an agent that can read further:\n%s", text)
	}
}

// A mesh that has no memory reads nothing, whatever its agents are configured
// to read.
func TestAnAgentOfAMeshWithNoMemoryReadsNothing(t *testing.T) {
	injection := chunksOf(
		"what we know",
		memory.Selection{Kind: memory.SelectionKindAll},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	)
	r, profiles := withInjection(t, injection, false)

	if _, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (struct{}, error) {
		_, err := configuration.NewMeshQueries(r.db).UpdateMesh(ctx, r.meshID,
			&configuration.MeshUpdateParams{MemoryStoreID: optional.Nil[configuration.MemoryStoreID]()})
		return struct{}{}, err
	}); err != nil {
		t.Fatalf("ClearMeshMemoryStore: %v", err)
	}

	if parts := contextOf(t, r, profiles, nil, nil); len(parts) != 0 {
		t.Errorf("%d parts contributed by a mesh with no memory, want none", len(parts))
	}
}

// Two profiles that ask for the same injection are served the larger budget,
// and the injection is written one time.
func TestTwoProfilesAskingForOneInjectionAreServedOnce(t *testing.T) {
	r, profiles := withInjection(t, chunksOf(
		"what we know",
		memory.Selection{Kind: memory.SelectionKindAll},
		memory.QuerySource{Kind: memory.QuerySourceKindFixed, Text: "label printer"},
	), false)

	second, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				ContextInjections: []memory.ContextInjection{{
					Name:        "what we know",
					TokenBudget: 4000,
					RecordTypes: []memory.RecordType{memory.RecordTypeChunk},
					Selection:   memory.Selection{Kind: memory.SelectionKindAll},
					Query: memory.QuerySource{
						Kind: memory.QuerySourceKindFixed,
						Text: "label printer",
					},
				}},
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}

	// One section, not two.
	if _, text := sectionOf(t, contextOf(t, r, append(profiles, memoryProfilesOf(second)...), nil, nil)); text == "" {
		t.Error("the injection contributed nothing")
	}
}
