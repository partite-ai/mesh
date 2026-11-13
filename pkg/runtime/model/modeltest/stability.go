// Package modeltest holds checks that every model adapter runs in its tests.
package modeltest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

// RequestRecorder answers every request with the same response and keeps the
// body of each request it was sent.
type RequestRecorder struct {
	ContentType string
	Response    string

	mu     sync.Mutex
	bodies [][]byte
}

func (r *RequestRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	r.bodies = append(r.bodies, body)
	r.mu.Unlock()
	w.Header().Set("Content-Type", r.ContentType)
	io.WriteString(w, r.Response)
}

// LastBody returns the body of the last request.
func (r *RequestRecorder) LastBody() []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.bodies) == 0 {
		return nil
	}
	return r.bodies[len(r.bodies)-1]
}

// CheckPromptBytesAreStable checks that a model sends the same bytes for the
// same prompt, which prompt caching needs.
//
// The recorder must answer with a tool call whose arguments have several keys.
// The check sends the prompt, adds the answer and a tool result to it, and
// sends that history again and again. It then restores the answer the way the
// mesh restores node state, through serde and JSON, and sends it once more.
// Every one of those requests must be the same bytes.
//
// It also checks that a longer history only adds to the end: the request that
// follows a reply must start with everything the request before it sent.
// historyField is the field of the request body that holds the conversation.
func CheckPromptBytesAreStable(t *testing.T, m model.Model, rec *RequestRecorder, historyField string) {
	t.Helper()
	ctx := context.Background()

	answer, err := m.HandleRequest(ctx, model.NewRequest(promptParts(t)...))
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	var callID string
	for _, part := range answer {
		if call, ok := part.(model.ModelResponsePartToolUse); ok {
			callID = call.GetToolCallID()
		}
	}
	if callID == "" {
		t.Fatalf("the recorded response has no tool call: %#v", answer)
	}

	toolResult := model.NewToolOutputPart(callID, []serializable.Value{
		readJSON(t, `{"status":"ok","rows":[{"id":2,"name":"b"},{"id":1,"name":"a"}],"next":null,"count":2}`),
	}, false)
	history := promptParts(t)
	for _, part := range answer {
		history = append(history, part)
	}
	history = append(history, toolResult)

	send := func(label string, parts []model.MessagePart) []byte {
		t.Helper()
		if _, err := m.HandleRequest(ctx, model.NewRequest(parts...)); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		return rec.LastBody()
	}

	want := send("history", history)
	for range 20 {
		if got := send("history sent again", history); !bytes.Equal(got, want) {
			t.Fatalf("the same history was sent as different bytes:\n%s", firstDifference(want, got))
		}
	}

	restored := make([]model.MessagePart, 0, len(answer))
	for _, part := range answer {
		restored = append(restored, restorePart(t, part))
	}
	restoredHistory := append(append(promptParts(t), restored...), toolResult)
	if got := send("restored history", restoredHistory); !bytes.Equal(got, want) {
		t.Fatalf("a restored answer was sent as different bytes:\n%s", firstDifference(want, got))
	}

	// A reply with text and no tool call is answered with a reminder.
	var text model.MessagePart
	for _, part := range answer {
		if _, ok := part.(model.ModelResponsePartText); ok {
			text = part
		}
	}
	if text == nil {
		t.Fatalf("the recorded response has no text: %#v", answer)
	}
	reminder := model.NewUserMessagePart(serializable.VString("You did not call a tool."))
	prompt := send("prompt", promptParts(t))
	replied := send("prompt with a reply", append(promptParts(t), text, reminder))
	checkHistoryOnlyGrows(t, historyField, "a reply without a tool call", prompt, replied)

	// A tool call and its result are followed by the next call.
	grown := slices.Clone(history)
	for _, part := range answer {
		grown = append(grown, part)
	}
	grown = append(grown, toolResult)
	checkHistoryOnlyGrows(t, historyField, "a second tool call", want, send("grown history", grown))
}

// checkHistoryOnlyGrows checks that every field of the earlier request body is
// unchanged in the later one, and that the later history starts with every
// entry of the earlier one.
func checkHistoryOnlyGrows(t *testing.T, historyField, step string, before, after []byte) {
	t.Helper()
	var b, a map[string]any
	if err := json.Unmarshal(before, &b); err != nil {
		t.Fatalf("read the request body: %v", err)
	}
	if err := json.Unmarshal(after, &a); err != nil {
		t.Fatalf("read the request body: %v", err)
	}

	for key := range a {
		if _, ok := b[key]; !ok && key != historyField {
			t.Errorf("after %s the request gained the field %q", step, key)
		}
	}
	for key, value := range b {
		if key == historyField {
			continue
		}
		if !reflect.DeepEqual(value, a[key]) {
			t.Errorf("after %s the field %q changed:\nbefore: %s\n after: %s", step, key, marshal(value), marshal(a[key]))
		}
	}

	earlier, _ := b[historyField].([]any)
	later, _ := a[historyField].([]any)
	if len(earlier) == 0 {
		t.Fatalf("the request body has no %q list", historyField)
	}
	if len(later) < len(earlier) {
		t.Fatalf("after %s the history went from %d entries to %d", step, len(earlier), len(later))
	}
	for i := range earlier {
		if !reflect.DeepEqual(earlier[i], later[i]) {
			t.Fatalf("after %s entry %d of %q changed:\nbefore: %s\n after: %s", step, i, historyField, marshal(earlier[i]), marshal(later[i]))
		}
	}
}

func marshal(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// promptParts builds a prompt with every kind of part whose bytes could change
// between two encodings: tool schemas with many keys, structured input, memory
// and conversation history. Each call builds new values, as a resumed turn does.
func promptParts(t *testing.T) []model.MessagePart {
	t.Helper()

	typedSchema := model.ToolSchemaFromSerializableType(&serializable.TMap{
		Properties: []serializable.TProperty{
			{Name: "query", Type: &serializable.TString{}, Required: true, Description: "What to look up."},
			{Name: "limit", Type: &serializable.TNumber[serializable.VInt]{}, Description: "How many rows."},
			{Name: "filters", Type: &serializable.TMap{Properties: []serializable.TProperty{
				{Name: "status", Type: &serializable.TString{}, Description: "Row status."},
				{Name: "owner", Type: &serializable.TString{}, Description: "Row owner."},
			}}, Description: "Which rows."},
		},
		AdditionalProperties: optional.Of(false),
	})
	// A tool from an MCP server arrives as a parsed JSON schema.
	mcpSchema, err := messagetype.MessageTypeFromJSONSchema(map[string]any{
		"$schema":              "http://json-schema.org/draft-07/schema#",
		"type":                 "object",
		"title":                "Search",
		"description":          "Search arguments.",
		"additionalProperties": false,
		"required":             []any{"q"},
		"properties": map[string]any{
			"q":     map[string]any{"type": "string", "description": "Query."},
			"page":  map[string]any{"type": "integer", "minimum": 1},
			"order": map[string]any{"type": "string", "enum": []any{"asc", "desc"}},
		},
	})
	if err != nil {
		t.Fatalf("parse the MCP schema: %v", err)
	}

	return []model.MessagePart{
		model.NewIdentityPart("You are a test agent."),
		model.NewTaskInstructionsPart("Look things up."),
		model.NewSystemInstructionsPart("response_instructions", "Call answer to finish."),
		toolDefinitionPart{"lookup", "Look up rows.", typedSchema},
		toolDefinitionPart{"search", "Search the index.", mcpSchema},
		toolDefinitionPart{"answer", "Finish with an answer.", nil},
		model.NewMemoryPart("What you remember.", []model.MemoryRecord{
			{Kind: model.MemoryFact, Text: "The user likes tea.", Topic: "drinks"},
		}),
		model.NewConversationHistoryPart([]model.ConversationTurn{
			{Role: model.SpeakerUser, Content: "Hello", Sequence: 1},
			{Role: model.SpeakerAgent, Content: "Hi", Sequence: 2},
		}),
		model.NewUserMessagePart(readJSON(t, `{"question":"Which rows?","context":{"zone":"eu","account":7,"flags":["b","a"]},"urgent":true}`)),
	}
}

type toolDefinitionPart struct {
	name        string
	description string
	schema      model.ToolSchema
}

func (p toolDefinitionPart) EncodeMessagePart(enc model.MessagePartEncoder) {
	enc.EncodeToolDefinition(p.name, p.description, p.schema)
}

// restorePart stores a part and reads it back the way the agent node and the
// datastore do between two calls of a turn.
func restorePart(t *testing.T, part model.ModelResponsePart) model.MessagePart {
	t.Helper()
	encoded, err := serde.Encode(part)
	if err != nil {
		t.Fatalf("store %T: %v", part, err)
	}
	stored, err := serializable.AppendValueJSON(nil, encoded)
	if err != nil {
		t.Fatalf("write %T: %v", part, err)
	}
	read, err := serializable.ReadValueJSON(bytes.NewReader(stored))
	if err != nil {
		t.Fatalf("read %T: %v", part, err)
	}
	restored, err := serde.Decode[model.ModelResponsePart](read)
	if err != nil {
		t.Fatalf("restore %T: %v", part, err)
	}
	return restored
}

func readJSON(t *testing.T, s string) serializable.Value {
	t.Helper()
	v, err := serializable.ReadRawJSON(strings.NewReader(s))
	if err != nil {
		t.Fatalf("read %s: %v", s, err)
	}
	return v
}

// firstDifference shows where two request bodies part.
func firstDifference(want, got []byte) string {
	i := 0
	for i < len(want) && i < len(got) && want[i] == got[i] {
		i++
	}
	from := max(0, i-80)
	return "at byte " + strconv.Itoa(i) + "\nwant: …" + string(want[from:min(len(want), i+80)]) + "…\n got: …" + string(got[from:min(len(got), i+80)]) + "…"
}
