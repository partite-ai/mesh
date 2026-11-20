package graph

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/trace"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// The reader takes what the trace wrote for one block of memory and gives it
// back record by record. The keys here are the ones pkg/trace writes.
func TestAMemoryBlockOfATraceIsReadRecordByRecord(t *testing.T) {
	got := traceMemoryPart(map[string]any{
		"description": "what support learns",
		"records": []any{
			map[string]any{
				"kind":    "fact",
				"text":    "Bob prefers mornings",
				"id":      "fact-7",
				"topic":   "when Bob works",
				"speaker": "",
				"at":      "",
				"from":    "2026-09-21T14:30:00Z",
				"until":   "",
			},
		},
	})

	if got.Description == nil || *got.Description != "what support learns" {
		t.Errorf("description = %v, want what the injection named", got.Description)
	}
	if len(got.Records) != 1 {
		t.Fatalf("the block holds %d records, want 1", len(got.Records))
	}
	record := got.Records[0]
	if record.Kind != "fact" || record.Text != "Bob prefers mornings" {
		t.Errorf("the record reads %q/%q, want the fact that was written", record.Kind, record.Text)
	}
	if record.ID == nil || *record.ID != "fact-7" {
		t.Errorf("id = %v, want the identity the agent was given", record.ID)
	}
	// A field the record does not hold was written as the empty string, and it
	// reads back as absent rather than as an empty value.
	if record.Speaker != nil {
		t.Errorf("speaker = %v, want none for a fact", *record.Speaker)
	}
	if record.At != nil {
		t.Errorf("at = %v, want none for a fact", *record.At)
	}
	want := time.Date(2026, 9, 21, 14, 30, 0, 0, time.UTC)
	if record.From == nil || !record.From.Equal(want) {
		t.Errorf("from = %v, want %v", record.From, want)
	}
}

func TestAConversationHistoryBlockOfATraceIsReadTurnByTurn(t *testing.T) {
	got := traceConversationHistoryPart(map[string]any{
		"turns": []any{
			map[string]any{
				"role":     "user",
				"content":  "the printer jams",
				"sequence": float64(4),
				"name":     "Bob",
				"at":       "2026-09-21T14:30:00Z",
				"partial":  true,
			},
			map[string]any{
				"role":     "agent",
				"content":  "which printer",
				"sequence": float64(5),
				"name":     "",
				"at":       "",
				"partial":  false,
			},
		},
	})

	if len(got.Turns) != 2 {
		t.Fatalf("the block holds %d turns, want 2", len(got.Turns))
	}
	first, second := got.Turns[0], got.Turns[1]
	if first.Role != "user" || first.Content != "the printer jams" || first.Sequence != 4 {
		t.Errorf("the first turn reads %+v, want what was said", first)
	}
	if first.Name == nil || *first.Name != "Bob" || !first.Partial {
		t.Errorf("the first turn reads name %v, partial %v, want Bob and a turn that was cut",
			first.Name, first.Partial)
	}
	if second.Name != nil || second.At != nil || second.Partial {
		t.Errorf("the second turn reads %+v, want no name, no time and a whole turn", second)
	}
}

// A block a trace wrote before the records were kept holds the text a model was
// given, and reading it gives an empty block rather than failing.
func TestABlockWithoutRecordsReadsEmpty(t *testing.T) {
	if got := traceMemoryPart(map[string]any{"records": "<memories/>"}); len(got.Records) != 0 {
		t.Errorf("the block holds %d records, want none", len(got.Records))
	}
	if got := traceConversationHistoryPart(map[string]any{}); len(got.Turns) != 0 {
		t.Errorf("the block holds %d turns, want none", len(got.Turns))
	}
}

// readMessageParts reads message parts stored as the JSON parts.
func readMessageParts(t *testing.T, parts string) *model.TraceMessageParts {
	t.Helper()
	var decoded any
	if err := json.Unmarshal([]byte(parts), &decoded); err != nil {
		t.Fatal(err)
	}
	value, err := serializable.ReadRawDeserializedJSON(decoded)
	if err != nil {
		t.Fatal(err)
	}
	got, err := (&traceMessageResolver{}).MessageParts(t.Context(), &model.TraceMessage{TraceMessage: &trace.TraceMessage{MessageParts: value}})
	if err != nil {
		t.Fatalf("message parts %s: %v", parts, err)
	}
	return got
}

// A mesh with cloud config uploads message parts that the cloud stores as they
// came, so they may have any shape. What has the wrong shape is left out, and
// the rest is read.
func TestMessagePartsOfAnyShapeAreRead(t *testing.T) {
	for _, parts := range []string{
		`[]`,
		`null`,
		`{"tool_definitions":[{"name":1}]}`,
		`{"system_instructions":[true,{"text":2}],"tool_definitions":["add"],"tool_outputs":[null,{"is_error":"yes"}],"tool_uses":[3,{"call_id":[]}],"thinking":[1],"model_response_text":[{}]}`,
	} {
		readMessageParts(t, parts)
	}

	got := readMessageParts(t, `{"tool_definitions":[1,{"name":"add","description":"Adds two numbers."}],"thinking":["first",2,"second"]}`)
	if len(got.UserToolDefinitions) != 1 || got.UserToolDefinitions[0].Name != "add" || got.UserToolDefinitions[0].Description != "Adds two numbers." {
		t.Errorf("tool definitions = %+v, want add alone", got.UserToolDefinitions)
	}
	if len(got.AgentThinking) != 2 || got.AgentThinking[0] != "first" || got.AgentThinking[1] != "second" {
		t.Errorf("thinking = %v, want the two texts", got.AgentThinking)
	}
}
