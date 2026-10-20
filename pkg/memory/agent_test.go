package memory_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/memory"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// fakeConversation is the little of a conversation that a context provider and
// a memory tool read.
type fakeConversation struct {
	conversation.Conversation
	id string

	// tags are the tags of every request of this conversation. A tool call
	// reads them by the request ID it came from.
	tags []*conversation.Tag

	// conversationTags are the tags of the conversation itself.
	conversationTags []*conversation.Tag
}

func (f fakeConversation) ID() string                { return f.id }
func (f fakeConversation) Tags() []*conversation.Tag { return f.conversationTags }

func (f fakeConversation) RequestTags(context.Context, conversation.RequestID) ([]*conversation.Tag, error) {
	return f.tags, nil
}

// sectionOf renders the parts a provider contributed and returns the text of
// the one section they hold.
func sectionOf(t *testing.T, parts []model.MessagePart) (string, string) {
	t.Helper()
	var enc sectionEncoder
	for _, part := range parts {
		part.EncodeMessagePart(&enc)
	}
	if len(enc.names) != 1 {
		t.Fatalf("%d sections contributed, want 1: %v", len(enc.names), enc.names)
	}
	return enc.names[0], enc.texts[0]
}

type sectionEncoder struct {
	model.NullMessagePartEncoder
	names []string
	texts []string
}

func (e *sectionEncoder) EncodeSystemInstructionsPart(name, text string) {
	e.names = append(e.names, name)
	e.texts = append(e.texts, text)
}

// EncodeConversationHistoryPart reads what was said in the conversation, under
// the element name that carries it.
func (e *sectionEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	e.names = append(e.names, "conversation_history")
	e.texts = append(e.texts, model.RenderConversationHistoryXML(turns))
}

// EncodeMemoryPart reads what a recall put in the prompt. It is written into the
// conversation rather than into the system prompt, and the tests read it under
// the element name that carries it.
func (e *sectionEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	e.names = append(e.names, "memories")
	e.texts = append(e.texts, model.RenderMemoriesXML(description, records))
}

// withHistory seeds a mesh with a memory store and a profile that asks for the
// conversation, records the turns given, and returns an agent's provider
// holding that profile.
func withHistory(t *testing.T, budget int, turns ...conversation.Turn) (recorded, []*memory.InteractionProfile) {
	t.Helper()
	r := setupRecorded(t, &configuration.MemoryStoreCreateParams{
		Name:                "support",
		IngestConversations: true,
		UserNameTagKey:      optional.Of("user"),
	})
	for _, turn := range turns {
		r.record(t, turn)
	}
	profile, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name:                "remembers",
				ConversationHistory: &memory.ConversationHistoryInjection{TokenBudget: budget},
			})
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	return r, memoryProfilesOf(profile)
}

func said(id, text string, role conversation.SpeakerRole, seq int64) conversation.Turn {
	return conversation.Turn{
		ConversationID: "rcnv_one",
		ExternalID:     id,
		Role:           role,
		Tags:           []*conversation.Tag{{Name: "user", Value: "Ada"}},
		Content:        serializable.NewMap(serializable.ObjectProperty{Key: "text", Value: serializable.VString(text)}),
		At:             time.Date(2026, 9, 17, 18, 42, int(seq), 0, time.UTC),
		Sequence:       seq,
	}
}

func TestAgentProviderPutsTheConversationInThePrompt(t *testing.T) {
	r, profiles := withHistory(t, 4000,
		said("request:1", "where is my order", conversation.SpeakerRoleUser, 1),
		said("output:1", "it shipped on Tuesday", conversation.SpeakerRoleAgent, 2),
	)

	parts, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]model.MessagePart, error) {
		return r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
			GetAgentContextParts(ctx, fakeConversation{id: "rcnv_one"}, nil, nil)
	})
	if err != nil {
		t.Fatalf("GetAgentContextParts: %v", err)
	}

	name, text := sectionOf(t, parts)
	if name != "conversation_history" {
		t.Errorf("the section is %q, want the conversation history", name)
	}
	// The turns read oldest first, each attributed.
	for _, want := range []string{
		`<turn seq="1" from="user" name="Ada"`,
		`{"text":"where is my order"}`,
		`<turn seq="2" from="agent"`,
		`{"text":"it shipped on Tuesday"}`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the history does not hold %q:\n%s", want, text)
		}
	}
	if strings.Index(text, `seq="1"`) > strings.Index(text, `seq="2"`) {
		t.Errorf("the turns are not oldest first:\n%s", text)
	}
	if strings.Contains(text, "earlier_turns_omitted") {
		t.Errorf("the history states that it left turns out, and it did not:\n%s", text)
	}
}

// The turn the agent is answering is the input it was entered with, and that is
// in the prompt already, so the history leaves it out.
func TestAgentProviderLeavesOutTheTurnItIsAnswering(t *testing.T) {
	r, profiles := withHistory(t, 4000,
		said("request:rreq_1", "where is my order", conversation.SpeakerRoleUser, 1),
		said("output:1", "it shipped on Tuesday", conversation.SpeakerRoleAgent, 2),
		said("request:rreq_2", "which courier", conversation.SpeakerRoleUser, 3),
	)

	history := func(t *testing.T, id string) string {
		t.Helper()
		parts, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]model.MessagePart, error) {
			return r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
				GetAgentContextParts(ctx, fakeConversation{id: "rcnv_one"}, fakeRequest{id: id}, nil)
		})
		if err != nil {
			t.Fatalf("GetAgentContextParts: %v", err)
		}
		_, text := sectionOf(t, parts)
		return text
	}

	text := history(t, "rreq_2")
	if strings.Contains(text, "which courier") {
		t.Errorf("the history holds the turn the agent is answering:\n%s", text)
	}
	if !strings.Contains(text, "where is my order") {
		t.Errorf("the history does not hold the turns before it:\n%s", text)
	}
	if !strings.Contains(text, "it shipped on Tuesday") {
		t.Errorf("the history does not hold the turns before it:\n%s", text)
	}

	// The same conversation read for another request holds that turn like any
	// other, so it is left out for being the one answered and for nothing else.
	other := history(t, "rreq_1")
	if !strings.Contains(other, "which courier") {
		t.Errorf("the history leaves out a turn the agent is not answering:\n%s", other)
	}
	if strings.Contains(other, "where is my order") {
		t.Errorf("the history holds the turn the agent is answering:\n%s", other)
	}
}

func TestAgentProviderStatesTheTurnsABudgetLeftOut(t *testing.T) {
	var turns []conversation.Turn
	for i := 1; i <= 8; i++ {
		turns = append(turns, said("request:"+string(rune('0'+i)), strings.Repeat("a long turn ", 20),
			conversation.SpeakerRoleUser, int64(i)))
	}
	// A budget that holds a few of the turns and not all of them.
	r, profiles := withHistory(t, 120, turns...)

	parts, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]model.MessagePart, error) {
		return r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
			GetAgentContextParts(ctx, fakeConversation{id: "rcnv_one"}, nil, nil)
	})
	if err != nil {
		t.Fatalf("GetAgentContextParts: %v", err)
	}
	_, text := sectionOf(t, parts)

	if !strings.Contains(text, "turns_omitted") {
		t.Errorf("the history does not state the turns the budget left out:\n%s", text)
	}
	// The newest turn is always the one kept, because the read walks back from
	// it.
	if !strings.Contains(text, `seq="8"`) {
		t.Errorf("the newest turn is absent:\n%s", text)
	}
	if strings.Contains(text, `seq="1"`) {
		t.Errorf("an oldest turn survived a budget that cannot hold them all:\n%s", text)
	}
}

func TestAgentProviderTakesTheLargestBudget(t *testing.T) {
	r, profiles := withHistory(t, 10,
		said("request:1", "where is my order", conversation.SpeakerRoleUser, 1),
		said("output:1", "it shipped on Tuesday", conversation.SpeakerRoleAgent, 2),
	)
	generous, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (*configuration.MemoryInteractionProfile, error) {
		return configuration.NewMemoryInteractionProfileQueries(r.db).CreateMemoryInteractionProfile(ctx,
			&configuration.MemoryInteractionProfileCreateParams{
				Name:                "remembers more",
				ConversationHistory: &memory.ConversationHistoryInjection{TokenBudget: 4000},
			})
	})
	if err != nil {
		t.Fatalf("create the second profile: %v", err)
	}

	parts, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]model.MessagePart, error) {
		return r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), append(profiles, memoryProfilesOf(generous)...)).
			GetAgentContextParts(ctx, fakeConversation{id: "rcnv_one"}, nil, nil)
	})
	if err != nil {
		t.Fatalf("GetAgentContextParts: %v", err)
	}
	_, text := sectionOf(t, parts)
	// The larger of the two budgets holds both turns.
	if !strings.Contains(text, `seq="1"`) || !strings.Contains(text, `seq="2"`) {
		t.Errorf("the larger budget was not the one served:\n%s", text)
	}
}

func TestAgentProviderWithNoProfileContributesNothing(t *testing.T) {
	r, _ := withHistory(t, 4000, said("request:1", "hello", conversation.SpeakerRoleUser, 1))

	parts, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]model.MessagePart, error) {
		return r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), nil).
			GetAgentContextParts(ctx, fakeConversation{id: "rcnv_one"}, nil, nil)
	})
	if err != nil {
		t.Fatalf("GetAgentContextParts: %v", err)
	}
	if len(parts) != 0 {
		t.Errorf("%d parts contributed, want none for an agent with no profile", len(parts))
	}
}

func TestAgentProviderContributesNoTools(t *testing.T) {
	r, profiles := withHistory(t, 4000)
	tools, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) (int, error) {
		defs, err := r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
			GetAgentToolDefinitions(ctx, fakeConversation{id: "rcnv_one"}, nil)
		return len(defs), err
	})
	if err != nil {
		t.Fatalf("GetAgentToolDefinitions: %v", err)
	}
	if tools != 0 {
		t.Errorf("%d tools contributed, want none yet", tools)
	}
}

// A conversation's history the agent isn't allowed adds nothing; the same
// history allowed is added.
func TestAgentProviderLeavesOutRefusedHistory(t *testing.T) {
	r, profiles := withHistory(t, 4000, said("request:1", "hello", conversation.SpeakerRoleUser, 1))
	partsAllowing := func(allowed func(boundary.Provided) bool) int {
		t.Helper()
		parts, err := tx.DoTx(t.Context(), r.db, nil, func(ctx context.Context) ([]model.MessagePart, error) {
			c, err := r.svc.AgentContextProvider(r.meshID.ExternalRepresentation(), profiles).
				PrepareAllowedContext(ctx, fakeConversation{id: "rcnv_one"}, "", allowed)
			if err != nil {
				return nil, err
			}
			return c.ContextParts(ctx, nil)
		})
		if err != nil {
			t.Fatal(err)
		}
		return len(parts)
	}
	var asked []boundary.Provided
	if n := partsAllowing(func(provided boundary.Provided) bool {
		asked = append(asked, provided)
		return false
	}); n != 0 {
		t.Errorf("%d parts from refused history, want none", n)
	}
	if len(asked) == 0 {
		t.Fatal("asked about nothing")
	}
	if history, ok := asked[0].(boundary.ConversationHistory); !ok || history.Profile.ID != string(profiles[0].ID) {
		t.Errorf("asked about %+v", asked)
	}
	if n := partsAllowing(func(boundary.Provided) bool { return true }); n == 0 {
		t.Error("no parts from allowed history")
	}
}
