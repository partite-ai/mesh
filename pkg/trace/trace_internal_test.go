package trace

import (
	"net/url"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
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

	value, err := serializable.ToRawDeserializedJSON(enc.value())
	if err != nil {
		t.Fatalf("ToRawDeserializedJSON() = %v", err)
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

// A model response part ends the user message that was being gathered, and
// clears the memories that were added to it.
func TestAModelResponseEndsTheMemoryOfAUserMessage(t *testing.T) {
	enc := &userPartEncoder{}
	model.NewMemoryPart("", []model.MemoryRecord{{Kind: model.MemoryFact, Text: "Bob prefers mornings"}}).
		EncodeMessagePart(enc)
	enc.EncodeModelResponsePart(nil)

	value, err := serializable.ToRawDeserializedJSON(enc.value())
	if err != nil {
		t.Fatalf("ToRawDeserializedJSON() = %v", err)
	}
	parts := value.(map[string]any)
	if got, ok := parts["memories"].([]any); ok && len(got) != 0 {
		t.Errorf("memories = %v, want none after a model response", got)
	}
}

// A trace keeps what each tool call returned, after the model response that
// made the call.
func TestAUserMessageKeepsToolOutputs(t *testing.T) {
	enc := &userPartEncoder{}
	model.NewToolOutputPart("call-1", []serializable.Value{serializable.VString("Five, seven, five.")}, false).EncodeMessagePart(enc)
	model.NewToolOutputPart("call-2", []serializable.Value{serializable.VString("There is no skill named \"nope\".")}, true).EncodeMessagePart(enc)

	value, err := serializable.ToRawDeserializedJSON(enc.value())
	if err != nil {
		t.Fatalf("ToRawDeserializedJSON() = %v", err)
	}
	outputs, ok := value.(map[string]any)["tool_outputs"].([]any)
	if !ok || len(outputs) != 2 {
		t.Fatalf("tool_outputs = %v, want the two that were encoded", value.(map[string]any)["tool_outputs"])
	}
	first := outputs[0].(map[string]any)
	if first["call_id"] != "call-1" || first["is_error"] != false {
		t.Errorf("first output = %v", first)
	}
	if text := first["output"].([]any); len(text) != 1 || text[0] != "Five, seven, five." {
		t.Errorf("first output text = %v", first["output"])
	}
	if second := outputs[1].(map[string]any); second["call_id"] != "call-2" || second["is_error"] != true {
		t.Errorf("second output = %v", second)
	}
}

type thinkingPart struct {
	model.MessagePart
	thoughts string
}

func (p thinkingPart) GetThoughts() string { return p.thoughts }

// A thinking block with no text has nothing to show, so the trace leaves it
// out and keeps the ones that have some.
func TestAnAgentMessageSkipsEmptyThinking(t *testing.T) {
	enc := &agentPartEncoder{}
	for _, thoughts := range []string{"", "  \n\t", "Count the syllables.", ""} {
		enc.EncodeModelResponsePart(thinkingPart{thoughts: thoughts})
	}

	value, err := serializable.ToRawDeserializedJSON(enc.value())
	if err != nil {
		t.Fatalf("ToRawDeserializedJSON() = %v", err)
	}
	thinking, ok := value.(map[string]any)["thinking"].([]any)
	if !ok || len(thinking) != 1 || thinking[0] != "Count the syllables." {
		t.Errorf("thinking = %v, want only the block with text", value.(map[string]any)["thinking"])
	}
}

func TestUserToolDefinitionsKeepActualURLs(t *testing.T) {
	for _, tc := range []struct {
		name  string
		tools map[string]*externaltool.Definition
		want  string
	}{
		{"task", map[string]*externaltool.Definition{"lookup": {URL: &url.URL{Scheme: "task", Path: "/collect_trip_preferences"}}}, "task:///collect_trip_preferences"},
		{"ordinary", map[string]*externaltool.Definition{"lookup": {URL: &url.URL{Scheme: "https", Host: "example.test", Path: "/lookup"}}}, "https://example.test/lookup"},
		{"nil map", nil, ""},
		{"missing name", map[string]*externaltool.Definition{}, ""},
		{"nil definition", map[string]*externaltool.Definition{"lookup": nil}, ""},
		{"nil URL", map[string]*externaltool.Definition{"lookup": {}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enc := &userPartEncoder{tools: tc.tools}
			enc.EncodeToolDefinition("lookup", "Find things", messagetype.MessageTypeFromSerializableType(&serializable.TMap{}))
			value, err := serializable.ToRawDeserializedJSON(enc.value())
			if err != nil {
				t.Fatal(err)
			}
			def := value.(map[string]any)["tool_definitions"].([]any)[0].(map[string]any)
			if def["name"] != "lookup" || def["description"] != "Find things" {
				t.Fatalf("definition = %#v", def)
			}
			if schema, ok := def["schema"].(map[string]any); !ok || schema["type"] != "object" {
				t.Fatalf("tool schema was not preserved: %#v", def["schema"])
			}
			got, present := def["tool_url"]
			if tc.want == "" {
				if present {
					t.Fatalf("unexpected URL: %v", got)
				}
			} else if got != tc.want {
				t.Fatalf("URL = %v, want %s", got, tc.want)
			}
		})
	}
}

func TestToolURLLookupSurvivesEncoderResponseReset(t *testing.T) {
	enc := &userPartEncoder{tools: map[string]*externaltool.Definition{
		"preferences": {URL: &url.URL{Scheme: "task", Path: "/preferences"}},
	}}
	enc.EncodeToolDefinition("old", "", nil)
	enc.EncodeModelResponsePart(nil)
	enc.EncodeToolDefinition("preferences", "", nil)
	value, err := serializable.ToRawDeserializedJSON(enc.value())
	if err != nil {
		t.Fatal(err)
	}
	defs := value.(map[string]any)["tool_definitions"].([]any)
	if len(defs) != 1 || defs[0].(map[string]any)["tool_url"] != "task:///preferences" {
		t.Fatalf("definitions = %#v", defs)
	}
}
