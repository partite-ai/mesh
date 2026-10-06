package mesh

import (
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// The records a recall put in the prompt are held in the node state, so
// a tool call that resumes the turn is given the same ones.
func TestAMemoryPartRoundTripsThroughTheStateOfTheNode(t *testing.T) {
	day := time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)
	want := []model.MemoryRecord{
		{
			Kind: model.MemoryQuote, Text: "the printer jams", ID: "chunk-3",
			Speaker: "Ada", At: day,
		},
		{
			Kind: model.MemorySummary, Text: "Ada runs a print shop",
			Topic: "Ada", From: day, Until: day.AddDate(0, 1, 0),
		},
	}

	var enc messageStateEncoder
	model.NewMemoryPart("what we know", want).EncodeMessagePart(&enc)
	if enc.err != nil {
		t.Fatalf("encode: %v", enc.err)
	}

	held, err := restoreMessageParts(serializable.NewList(enc.vals...))
	if err != nil {
		t.Fatalf("restoreMessageParts() = %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("restored %d parts, want the one that was held", len(held))
	}

	var got readMemoryEncoder
	held[0].EncodeMessagePart(&got)
	if got.description != "what we know" {
		t.Errorf("the description came back as %q", got.description)
	}
	if len(got.records) != len(want) {
		t.Fatalf("%d records came back, want %d", len(got.records), len(want))
	}
	for i, record := range got.records {
		if record != want[i] {
			t.Errorf("record %d came back as %+v, want %+v", i, record, want[i])
		}
	}
}

// The turns of a conversation are held in the node state in the same
// way, so a resume reads the conversation the agent was first given.
func TestAConversationHistoryPartRoundTripsThroughTheStateOfTheNode(t *testing.T) {
	want := []model.ConversationTurn{
		{
			Role: model.SpeakerUser, Content: `{"question":"where is my order"}`,
			Sequence: 12, Name: "Ada",
			At:      time.Date(2026, 9, 17, 18, 42, 3, 0, time.UTC),
			Partial: true,
		},
		{Role: model.SpeakerAgent, Content: `{"answer":"Tuesday"}`, Sequence: 13},
	}

	var enc messageStateEncoder
	model.NewConversationHistoryPart(want).EncodeMessagePart(&enc)
	if enc.err != nil {
		t.Fatalf("encode: %v", enc.err)
	}

	held, err := restoreMessageParts(serializable.NewList(enc.vals...))
	if err != nil {
		t.Fatalf("restoreMessageParts() = %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("restored %d parts, want the one that was held", len(held))
	}

	var got readHistoryEncoder
	held[0].EncodeMessagePart(&got)
	if len(got.turns) != len(want) {
		t.Fatalf("%d turns came back, want %d", len(got.turns), len(want))
	}
	for i, turn := range got.turns {
		if turn != want[i] {
			t.Errorf("turn %d came back as %+v, want %+v", i, turn, want[i])
		}
	}
}

type readHistoryEncoder struct {
	model.NullMessagePartEncoder
	turns []model.ConversationTurn
}

func (e *readHistoryEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	e.turns = turns
}

type readMemoryEncoder struct {
	model.NullMessagePartEncoder
	description string
	records     []model.MemoryRecord
}

func (e *readMemoryEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	e.description, e.records = description, records
}

// A section a provider adds to the system prompt is held in the node state
// too, so a resumed turn keeps it.
func TestASystemInstructionsPartRoundTripsThroughTheStateOfTheNode(t *testing.T) {
	var enc messageStateEncoder
	model.NewSystemInstructionsPart("skill_instructions", "You have skills.").EncodeMessagePart(&enc)
	if enc.err != nil {
		t.Fatalf("encode: %v", enc.err)
	}

	held, err := restoreMessageParts(serializable.NewList(enc.vals...))
	if err != nil {
		t.Fatalf("restoreMessageParts() = %v", err)
	}
	if len(held) != 1 {
		t.Fatalf("restored %d parts, want the one that was held", len(held))
	}

	var got readSystemInstructionsEncoder
	held[0].EncodeMessagePart(&got)
	if got.sectionName != "skill_instructions" || got.text != "You have skills." {
		t.Errorf("the part came back as %q: %q", got.sectionName, got.text)
	}
}

type readSystemInstructionsEncoder struct {
	model.NullMessagePartEncoder
	sectionName, text string
}

func (e *readSystemInstructionsEncoder) EncodeSystemInstructionsPart(sectionName, text string) {
	e.sectionName, e.text = sectionName, text
}
