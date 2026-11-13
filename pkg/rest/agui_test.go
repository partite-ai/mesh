package rest

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/mesh"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func chatIntent(name string) *mesh.IntentDescription {
	return &mesh.IntentDescription{
		Name: name,
		InputMessageType: &serializable.TMap{Properties: serializable.TProperties{
			{Name: "user_request", Type: &serializable.TString{}, Required: true},
			{Name: "tone", Type: &serializable.TString{}},
		}},
	}
}

func runErrorCode(t *testing.T, err error) string {
	t.Helper()
	runErr, ok := errors.AsT[*aguiRunError](err)
	if !ok {
		t.Fatalf("error = %v, want an aguiRunError", err)
	}
	return runErr.code
}

func TestAGUIIntent(t *testing.T) {
	chat := chatIntent("chat")
	other := chatIntent("other")

	got, err := aguiIntent([]*mesh.IntentDescription{chat}, "")
	if err != nil || got != chat {
		t.Errorf("only intent: got %v, %v", got, err)
	}

	got, err = aguiIntent([]*mesh.IntentDescription{chat, other}, "other")
	if err != nil || got != other {
		t.Errorf("named intent: got %v, %v", got, err)
	}

	_, err = aguiIntent([]*mesh.IntentDescription{chat, other}, "")
	if code := runErrorCode(t, err); code != "intent_required" {
		t.Errorf("several intents, none named: code = %q", code)
	}

	_, err = aguiIntent([]*mesh.IntentDescription{chat}, "missing")
	if code := runErrorCode(t, err); code != "intent_not_found" {
		t.Errorf("unknown intent: code = %q", code)
	}
}

func TestAGUITextProperty(t *testing.T) {
	tests := []struct {
		name  string
		input *serializable.TMap
		want  string
		ok    bool
	}{
		{"one required string", chatIntent("chat").InputMessageType, "user_request", true},
		{"no schema", nil, "", false},
		{"no required property", &serializable.TMap{Properties: serializable.TProperties{
			{Name: "text", Type: &serializable.TString{}},
		}}, "", false},
		{"two required properties", &serializable.TMap{Properties: serializable.TProperties{
			{Name: "text", Type: &serializable.TString{}, Required: true},
			{Name: "quarter", Type: &serializable.TString{}, Required: true},
		}}, "", false},
		{"required property is not a string", &serializable.TMap{Properties: serializable.TProperties{
			{Name: "done", Type: &serializable.TBool{}, Required: true},
		}}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := aguiTextProperty(tt.input)
			if got != tt.want || ok != tt.ok {
				t.Errorf("got %q, %v, want %q, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestAGUILastUserText(t *testing.T) {
	tests := []struct {
		name     string
		messages string
		want     string
		ok       bool
	}{
		{"string content", `[{"id":"1","role":"user","content":"hello"}]`, "hello", true},
		{"text parts", `[{"id":"1","role":"user","content":[{"type":"text","text":"a"},{"type":"image","source":{}},{"type":"text","text":"b"}]}]`, "a\nb", true},
		{"last is not from the user", `[{"id":"1","role":"user","content":"hi"},{"id":"2","role":"assistant","content":"hello"}]`, "", false},
		{"empty text", `[{"id":"1","role":"user","content":""}]`, "", false},
		{"no messages", `[]`, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var messages []aguiMessage
			if err := json.Unmarshal([]byte(tt.messages), &messages); err != nil {
				t.Fatal(err)
			}
			got, ok := aguiLastUserText(messages)
			if got != tt.want || ok != tt.ok {
				t.Errorf("got %q, %v, want %q, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestAGUIInputMessage(t *testing.T) {
	messages := []aguiMessage{{ID: "1", Role: "user", Content: json.RawMessage(`"summarize Q3"`)}}

	got, err := aguiInputMessage(chatIntent("chat"), nil, messages)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := got.Get("user_request"); v != serializable.VString("summarize Q3") {
		t.Errorf("text input: user_request = %v", v)
	}

	got, err = aguiInputMessage(chatIntent("chat"), json.RawMessage(`{"user_request":"structured","tone":"short"}`), messages)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := got.Get("tone"); v != serializable.VString("short") {
		t.Errorf("structured input: tone = %v", v)
	}

	_, err = aguiInputMessage(chatIntent("chat"), json.RawMessage(`"not an object"`), messages)
	if code := runErrorCode(t, err); code != "invalid_input" {
		t.Errorf("non-object input: code = %q", code)
	}

	structured := &mesh.IntentDescription{Name: "report", InputMessageType: &serializable.TMap{Properties: serializable.TProperties{
		{Name: "quarter", Type: &serializable.TString{}, Required: true},
		{Name: "segment", Type: &serializable.TString{}, Required: true},
	}}}
	_, err = aguiInputMessage(structured, nil, messages)
	if code := runErrorCode(t, err); code != "input_required" {
		t.Errorf("structured intent from text: code = %q", code)
	}
}

func eventTypes(events []aguiEvent) []string {
	types := make([]string, 0, len(events))
	for _, event := range events {
		types = append(types, event["type"].(string))
	}
	return types
}

func TestAGUIOutputEvents(t *testing.T) {
	tests := []struct {
		name   string
		output conversation.RequestOutput
		types  []string
		ended  bool
	}{
		{"message", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeMessage, Data: serializable.VString("working on it")},
			[]string{"TEXT_MESSAGE_START", "TEXT_MESSAGE_CONTENT", "TEXT_MESSAGE_END"}, false},
		{"empty message", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeMessage, Data: serializable.VString("")},
			[]string{}, false},
		{"thinking", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeThinking, Data: serializable.VString("hmm")},
			[]string{"REASONING_START", "REASONING_MESSAGE_START", "REASONING_MESSAGE_CONTENT", "REASONING_MESSAGE_END", "REASONING_END"}, false},
		{"response", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeResponse, Data: serializable.NewMap(serializable.ObjectProperty{Key: "answer", Value: serializable.VString("42")})},
			[]string{"TEXT_MESSAGE_START", "TEXT_MESSAGE_CONTENT", "TEXT_MESSAGE_END", "STATE_SNAPSHOT", "RUN_FINISHED"}, true},
		{"error", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeError, Data: serializable.VString("boom")},
			[]string{"RUN_ERROR"}, true},
		{"cancelled", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeCancelled},
			[]string{"RUN_FINISHED"}, true},
		{"task", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeTask},
			[]string{"RUN_FINISHED"}, true},
		{"task response", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeTaskResponse},
			[]string{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, ended := aguiOutputEvents("thread", "run", tt.output)
			if got := eventTypes(events); !reflect.DeepEqual(got, tt.types) {
				t.Errorf("types = %v, want %v", got, tt.types)
			}
			if ended != tt.ended {
				t.Errorf("ended = %v, want %v", ended, tt.ended)
			}
		})
	}
}

// TestAGUIReasoningIDs checks that a reasoning span and its message have
// different IDs, since AG-UI clients track both in one set.
func TestAGUIReasoningIDs(t *testing.T) {
	events, _ := aguiOutputEvents("thread", "run", conversation.RequestOutput{OutputType: conversation.RequestOutputTypeThinking, Data: serializable.VString("hmm")})
	if events[0]["messageId"] == events[1]["messageId"] {
		t.Errorf("span and message share ID %v", events[0]["messageId"])
	}
}

func TestAGUIResponseText(t *testing.T) {
	one := serializable.NewMap(serializable.ObjectProperty{Key: "answer", Value: serializable.VString("**42**")})
	if got := aguiResponseText(one); got != "**42**" {
		t.Errorf("one string property: got %q", got)
	}

	two := serializable.NewMap(
		serializable.ObjectProperty{Key: "answer", Value: serializable.VString("42")},
		serializable.ObjectProperty{Key: "confidence", Value: serializable.VFloat(0.9)},
	)
	if got, want := aguiResponseText(two), "```json\n{\"answer\":\"42\",\"confidence\":0.9}\n```"; got != want {
		t.Errorf("several properties: got %q, want %q", got, want)
	}
}

func TestAGUIThreadMessages(t *testing.T) {
	answer := serializable.NewMap(serializable.ObjectProperty{Key: "advice", Value: serializable.VString("use stink bait")})
	turns := []aguiThreadTurn{
		{
			requestID: "rreq_1",
			input:     serializable.NewMap(serializable.ObjectProperty{Key: "user_request", Value: serializable.VString("best catfish bait?")}),
			outputs: []conversation.RequestOutput{
				{OutputType: conversation.RequestOutputTypeThinking, Data: serializable.VString("hmm")},
				{OutputType: conversation.RequestOutputTypeMessage, Data: serializable.VString("checking")},
				{OutputType: conversation.RequestOutputTypeResponse, Data: answer},
			},
		},
		{
			requestID: "rreq_2",
			input: serializable.NewMap(
				serializable.ObjectProperty{Key: "quarter", Value: serializable.VString("Q3")},
				serializable.ObjectProperty{Key: "segment", Value: serializable.VString("smb")},
			),
			outputs: []conversation.RequestOutput{
				{OutputType: conversation.RequestOutputTypeTask},
				{OutputType: conversation.RequestOutputTypeError, Data: serializable.VString("boom")},
			},
		},
	}

	messages, state := aguiThreadMessages(turns)

	type message struct{ role, content string }
	var got []message
	for _, m := range messages {
		got = append(got, message{m["role"].(string), m["content"].(string)})
	}
	want := []message{
		{"user", "best catfish bait?"},
		{"reasoning", "hmm"},
		{"assistant", "checking"},
		{"assistant", "use stink bait"},
		{"user", `{"quarter":"Q3","segment":"smb"}`},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("messages = %v, want %v", got, want)
	}
	if messages[0]["id"] != "rreq_1" {
		t.Errorf("user message id = %v, want the request id", messages[0]["id"])
	}

	b, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"response":{"advice":"use stink bait"}}` {
		t.Errorf("state = %s", b)
	}
}

func TestAGUIThreadMessagesEmpty(t *testing.T) {
	messages, state := aguiThreadMessages(nil)
	if messages == nil || len(messages) != 0 {
		t.Errorf("messages = %#v, want an empty list", messages)
	}
	if state != nil {
		t.Errorf("state = %v, want none", state)
	}
}

// taskOutput is a task output as the task tool handler writes it.
func taskOutput(t *testing.T, data string) conversation.RequestOutput {
	t.Helper()
	v, err := serializable.ReadRawJSON(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return conversation.RequestOutput{ID: 7, OutputType: conversation.RequestOutputTypeTask, Data: v}
}

func eventJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAGUITaskEventsInterrupt(t *testing.T) {
	task := taskOutput(t, `{"input":{"question":"Ship it?"},"task_type":"confirmation",
		"output_schema":{"type":"object","properties":{"confirmed":{"type":"boolean"}},"required":["confirmed"]},
		"presentations":[]}`)
	events := aguiTaskEvents("thread", "run", task)
	if len(events) != 1 || events[0]["type"] != "RUN_FINISHED" {
		t.Fatalf("events = %v", events)
	}
	id := task.ID.ExternalRepresentation()
	want := `{"outcome":{"interrupts":[{"id":"` + id + `","metadata":{"client_task":{"name":"confirmation","input":{"question":"Ship it?"},"presentations":[]},"kind":"client_task"},"reason":"confirmation","responseSchema":{"type":"object","properties":{"confirmed":{"type":"boolean"}},"required":["confirmed"]}}],"type":"interrupt"},"runId":"run","threadId":"thread","type":"RUN_FINISHED"}`
	if got := eventJSON(t, events[0]); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestAGUITaskEventsA2UI(t *testing.T) {
	task := taskOutput(t, `{"input":{"question":"Ship it?"},"task_type":"confirmation","output_schema":{"type":"object"},
		"presentations":[{"type":"a2ui","content":{"catalogId":"cat","open":{"components":[{"id":"root","component":"Text","text":"hi"}]}}}]}`)
	events := aguiTaskEvents("thread", "run", task)
	if got := eventTypes(events); !reflect.DeepEqual(got, []string{"ACTIVITY_SNAPSHOT", "RUN_FINISHED"}) {
		t.Fatalf("types = %v", got)
	}
	if _, ok := events[1]["outcome"]; ok {
		t.Error("a run that shows a surface ends without an interrupt")
	}
	id := task.ID.ExternalRepresentation()
	want := `{"activityType":"a2ui-surface","content":{"a2ui_operations":[` +
		`{"createSurface":{"catalogId":"cat","surfaceId":"` + id + `"},"version":"v0.9"},` +
		`{"updateComponents":{"components":[{"id":"root","component":"Text","text":"hi"}],"surfaceId":"` + id + `"},"version":"v0.9"},` +
		`{"updateDataModel":{"path":"/","surfaceId":"` + id + `","value":{"question":"Ship it?"}},"version":"v0.9"}]},` +
		`"messageId":"` + id + `","replace":true,"type":"ACTIVITY_SNAPSHOT"}`
	if got := eventJSON(t, events[0]); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// a2uiTask is a task with an a2ui form whose completed surface shows the
// reason.
const a2uiTask = `{"input":{"question":"Ship it?"},"task_type":"confirmation","output_schema":{"type":"object"},
	"presentations":[{"type":"a2ui","content":{"catalogId":"cat",
	"open":{"components":[{"id":"root","component":"Text","text":"form"}]},
	"completed":{"components":[{"id":"root","component":"Text","text":{"path":"/reason"}}]}}}]}`

// taskResponse is the response to a task.
func taskResponse(t *testing.T, task conversation.RequestOutput, data string) conversation.RequestOutput {
	t.Helper()
	v, err := serializable.ReadRawJSON(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return conversation.RequestOutput{ID: task.ID + 100, OutputType: conversation.RequestOutputTypeTaskResponse,
		Data: v, InReplyTo: optional.Of(task.ID)}
}

func TestAGUIA2UIAnsweredOperations(t *testing.T) {
	task := taskOutput(t, a2uiTask)
	id := task.ID.ExternalRepresentation()
	output := serializable.NewMap(serializable.ObjectProperty{Key: "reason", Value: serializable.VString("ready")})

	operations, ok := aguiA2UIAnsweredOperations(task, output)
	if !ok {
		t.Fatal("no operations for a completed task")
	}
	want := `[{"createSurface":{"catalogId":"cat","surfaceId":"` + id + `"},"version":"v0.9"},` +
		`{"updateComponents":{"components":[{"id":"root","component":"Text","text":{"path":"/reason"}}],"surfaceId":"` + id + `"},"version":"v0.9"},` +
		`{"updateDataModel":{"path":"/","surfaceId":"` + id + `","value":{"reason":"ready"}},"version":"v0.9"}]`
	if got := eventJSON(t, operations); got != want {
		t.Errorf("completed:\ngot  %s\nwant %s", got, want)
	}

	operations, ok = aguiA2UIAnsweredOperations(task, nil)
	want = `[{"deleteSurface":{"surfaceId":"` + id + `"},"version":"v0.9"}]`
	if got := eventJSON(t, operations); !ok || got != want {
		t.Errorf("cancelled:\ngot  %s\nwant %s", got, want)
	}

	noCompleted := taskOutput(t, `{"input":{},"presentations":[{"type":"a2ui","content":{"catalogId":"cat",
		"open":{"components":[{"id":"root","component":"Text","text":"form"}]}}}]}`)
	operations, ok = aguiA2UIAnsweredOperations(noCompleted, output)
	want = `[{"deleteSurface":{"surfaceId":"` + id + `"},"version":"v0.9"}]`
	if got := eventJSON(t, operations); !ok || got != want {
		t.Errorf("no completed surface:\ngot  %s\nwant %s", got, want)
	}
	plain := taskOutput(t, `{"input":{},"presentations":[]}`)
	if operations, ok := aguiA2UIAnsweredOperations(plain, nil); ok {
		t.Errorf("a task with no form has no surface, got %v", operations)
	}
}

func TestAGUIThreadMessagesShowsSurfaces(t *testing.T) {
	open := taskOutput(t, a2uiTask)
	completed := taskOutput(t, a2uiTask)
	completed.ID = 8
	cancelled := taskOutput(t, a2uiTask)
	cancelled.ID = 9
	plain := taskOutput(t, `{"input":{},"task_type":"ask_question","output_schema":{"type":"object"},"presentations":[]}`)
	plain.ID = 10
	noCompleted := taskOutput(t, `{"input":{},"presentations":[{"type":"a2ui","content":{"catalogId":"cat",
		"open":{"components":[{"id":"root","component":"Text","text":"form"}]}}}]}`)
	noCompleted.ID = 11
	messages, _ := aguiThreadMessages([]aguiThreadTurn{{
		requestID: "rreq_1",
		input:     serializable.NewMap(serializable.ObjectProperty{Key: "user_request", Value: serializable.VString("hi")}),
		outputs: []conversation.RequestOutput{
			open, completed, cancelled, plain, noCompleted,
			taskResponse(t, completed, `{"reason":"ready"}`),
			taskResponse(t, cancelled, `"cancelled"`),
			taskResponse(t, noCompleted, `{"reason":"ready"}`),
		},
	}})
	if len(messages) != 3 {
		t.Fatalf("messages = %v, want the user message, the open surface and the completed surface", messages)
	}
	for i, task := range []conversation.RequestOutput{open, completed} {
		m := messages[i+1]
		if m["role"] != "activity" || m["activityType"] != "a2ui-surface" || m["id"] != task.ID.ExternalRepresentation() {
			t.Errorf("surface message %d = %v", i, m)
		}
	}
	if got := eventJSON(t, messages[1]["content"]); !strings.Contains(got, `"text":"form"`) {
		t.Errorf("open task shows %s, want the open surface", got)
	}
	if got := eventJSON(t, messages[2]["content"]); !strings.Contains(got, `"value":{"reason":"ready"}`) {
		t.Errorf("completed task shows %s, want the completed surface with the output", got)
	}
}

func TestAGUIThreadMessagesLeavesOutSurfacesOfEndedRequests(t *testing.T) {
	task := taskOutput(t, a2uiTask)
	cancelled := conversation.RequestOutput{ID: 20, OutputType: conversation.RequestOutputTypeCancelled}
	messages, _ := aguiThreadMessages([]aguiThreadTurn{{
		requestID: "rreq_1",
		input:     serializable.NewMap(serializable.ObjectProperty{Key: "user_request", Value: serializable.VString("hi")}),
		outputs:   []conversation.RequestOutput{task, cancelled},
	}})
	if len(messages) != 1 {
		t.Errorf("messages = %v, want only the user message", messages)
	}
}

func TestAGUITaskOutput(t *testing.T) {
	if v, err := aguiTaskOutput(nil); v != nil || err != nil {
		t.Errorf("nothing sent = %v, %v", v, err)
	}
	if v, err := aguiTaskOutput(json.RawMessage(`null`)); v != nil || err != nil {
		t.Errorf("null = %v, %v", v, err)
	}
	if _, err := aguiTaskOutput(json.RawMessage(`{`)); runErrorCode(t, err) != "invalid_task_output" {
		t.Errorf("bad JSON error = %v", err)
	}
}
