package trace

import (
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// A trace keeps what memory put in the prompt as the records and the turns
// themselves, so that a reader gets them back the way the agent was given them.
func TestAUserMessageKeepsTheMemoryItWasGiven(t *testing.T) {
	said := time.Date(2026, 9, 21, 14, 30, 0, 0, time.UTC)

	enc := &userPartEncoder{}
	model.NewMemoryPart("what support learns", []model.MemoryRecord{{
		Kind:  model.MemoryFact,
		Text:  "Bob prefers mornings",
		ID:    "fact-7",
		Topic: "when Bob works",
		From:  said,
	}}).EncodeMessagePart(enc)
	model.NewConversationHistoryPart([]model.ConversationTurn{{
		Role:     model.SpeakerUser,
		Content:  "the printer jams",
		Sequence: 4,
		Name:     "Bob",
		At:       said,
		Partial:  true,
	}}).EncodeMessagePart(enc)

	value, err := serializable.ToDeserializedJSON(enc.value())
	if err != nil {
		t.Fatalf("ToDeserializedJSON() = %v", err)
	}
	parts, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("the message reads as %T, want a map", value)
	}

	memories, ok := parts["memories"].([]any)
	if !ok || len(memories) != 1 {
		t.Fatalf("memories = %v, want the one block that was encoded", parts["memories"])
	}
	block, ok := memories[0].(map[string]any)
	if !ok {
		t.Fatalf("a memory block reads as %T, want a map", memories[0])
	}
	if got := block["description"]; got != "what support learns" {
		t.Errorf("description = %v, want what the injection named", got)
	}
	records, ok := block["records"].([]any)
	if !ok || len(records) != 1 {
		t.Fatalf("records = %v, want the one that was encoded", block["records"])
	}
	record := records[0].(map[string]any)
	for key, want := range map[string]any{
		"kind":  "fact",
		"text":  "Bob prefers mornings",
		"id":    "fact-7",
		"topic": "when Bob works",
		"from":  "2026-09-21T14:30:00Z",
		"at":    "",
	} {
		if got := record[key]; got != want {
			t.Errorf("the record reads %s = %v, want %v", key, got, want)
		}
	}

	history, ok := parts["conversation_history"].([]any)
	if !ok || len(history) != 1 {
		t.Fatalf("conversation_history = %v, want the one block that was encoded", parts["conversation_history"])
	}
	turns, ok := history[0].(map[string]any)["turns"].([]any)
	if !ok || len(turns) != 1 {
		t.Fatalf("turns = %v, want the one that was encoded", history[0])
	}
	turn := turns[0].(map[string]any)
	for key, want := range map[string]any{
		"role":    "user",
		"content": "the printer jams",
		"name":    "Bob",
		"at":      "2026-09-21T14:30:00Z",
		"partial": true,
	} {
		if got := turn[key]; got != want {
			t.Errorf("the turn reads %s = %v, want %v", key, got, want)
		}
	}
	if got := turn["sequence"]; got != float64(4) && got != int64(4) {
		t.Errorf("the turn reads sequence = %v, want 4", got)
	}
}

// A model response part ends the user message that was being gathered, and what
// memory put in that message goes with it.
func TestAModelResponseEndsTheMemoryOfAUserMessage(t *testing.T) {
	enc := &userPartEncoder{}
	model.NewMemoryPart("", []model.MemoryRecord{{Kind: model.MemoryFact, Text: "Bob prefers mornings"}}).
		EncodeMessagePart(enc)
	enc.EncodeModelResponsePart(nil)

	value, err := serializable.ToDeserializedJSON(enc.value())
	if err != nil {
		t.Fatalf("ToDeserializedJSON() = %v", err)
	}
	parts := value.(map[string]any)
	if got, ok := parts["memories"].([]any); ok && len(got) != 0 {
		t.Errorf("memories = %v, want none after a model response", got)
	}
}
