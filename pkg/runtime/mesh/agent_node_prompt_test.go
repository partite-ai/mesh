package mesh

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-test/deep"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

// promptOf builds the prompt of one call, with the tools the tests offer.
func promptOf(t *testing.T, sendProgress bool, tools []*externaltool.Definition, responseTools []*externaltool.Definition) (*agentPrompt, *mockPartEncoder) {
	t.Helper()
	built := (&agentConfig{identity: "test-agent", taskInstructions: "test-task-instructions"}).buildPrompt(context.Background(), &promptInput{
		History:              []model.MessagePart{model.NewUserMessagePart(serializable.VString("test"))},
		Tools:                tools,
		ResponseTools:        responseTools,
		SendProgressMessages: sendProgress,
	})
	var enc mockPartEncoder
	for _, part := range built.parts {
		part.EncodeMessagePart(&enc)
	}
	return built, &enc
}

var testTools = []*externaltool.Definition{
	{
		Name: "response",
		URL:  makeUrl("link:///response"),
		MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{
			AdditionalProperties: optional.Of(true),
		}),
	},
	{
		Name: "link-transfer",
		URL:  makeUrl("link:///link-transfer"),
		MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{
			Properties: serializable.TProperties{
				{
					Name: "input",
					Type: &serializable.TString{},
				},
			},
		}),
	},
}

var doneTool = []*externaltool.Definition{
	{
		Name:        "done",
		URL:         makeUrl("response-link:///done"),
		MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{}),
	},
}

// A call to a tool the agent is offered, with input that fits it, selects the
// action.
func TestACallToAnOfferedToolSelectsItsAction(t *testing.T) {
	prompt, _ := promptOf(t, false, testTools, nil)
	input := serializable.NewMap(
		serializable.ObjectProperty{Key: "input", Value: serializable.VString("link call input")},
	)
	interp := interpretResponse(context.Background(), prompt, nil, []model.ModelResponsePart{
		toolCallPart{callID: "link-transfer", toolName: "link-transfer", input: input},
	})
	if interp.reprompt() {
		t.Fatalf("the response was refused: %v", interp.followUp)
	}
	if len(interp.actions) != 1 {
		t.Fatalf("selected %d actions, want 1", len(interp.actions))
	}
	got := interp.actions[0]
	if got.callID != "link-transfer" || got.toolURL.String() != "link:///link-transfer" {
		t.Errorf("selected %s at %s", got.callID, got.toolURL)
	}
	if diff := deep.Equal(got.input, input); diff != nil {
		t.Errorf("input diff: %v", diff)
	}
}

// A call is refused when its input refers to a resource the model may not
// use: a read result, one only for the user, or one that doesn't exist. The
// input is as every provider reads it, with {"$ref": ...} objects that the
// tool's type makes references of.
func TestACallReferringToAResourceTheModelMayNotUseIsRefused(t *testing.T) {
	prompt, _ := promptOf(t, false, []*externaltool.Definition{{
		Name: "response",
		URL:  makeUrl("link:///response"),
		MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{
			Properties: serializable.TProperties{{Name: "document", Type: &serializable.TReference{ReferenceType: resource.ReferenceType}}},
		}),
	}}, nil)
	note := assettest.New("a1", "text/plain", []byte("hello"))
	resources := model.NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewFile(note)),
		resource.NewHandle("r2", resource.NewReadResult(note, "r1", time.Now(), optional.Uninitialized[int](), optional.Uninitialized[int]())),
		resource.NewHandle("r3", resource.NewToolMedia(assettest.New("a2", "image/png", []byte("png")), "conn", true)),
	}, nil)
	for handle, refused := range map[string]bool{"r1": false, "r2": true, "r3": true, "r9": true} {
		input := serializable.NewMap(serializable.ObjectProperty{Key: "document", Value: serializable.NewMap(
			serializable.ObjectProperty{Key: "$ref", Value: serializable.VString("resource://" + handle)},
		)})
		interp := interpretResponse(context.Background(), prompt, resources, []model.ModelResponsePart{
			toolCallPart{callID: "1", toolName: "response", input: input},
		})
		if interp.reprompt() != refused {
			t.Errorf("a response handing on %s: refused = %v, want %v", handle, interp.reprompt(), refused)
		}
		if !refused {
			continue
		}
		var enc mockPartEncoder
		for _, part := range interp.followUp {
			part.EncodeMessagePart(&enc)
		}
		if len(enc.toolOutputs) != 1 || !enc.toolOutputs[0].isError {
			t.Errorf("a response handing on %s: follow-up %+v, want an error for the call", handle, enc.toolOutputs)
		}
	}
}

// A call to a tool the agent is not offered is answered with an error, and the
// model is asked again.
func TestABadToolCallIsAnsweredAndTheModelIsAskedAgain(t *testing.T) {
	prompt, _ := promptOf(t, false, testTools, nil)
	interp := interpretResponse(context.Background(), prompt, nil, []model.ModelResponsePart{
		toolCallPart{callID: "1", toolName: "missing", input: serializable.NewMap()},
		toolCallPart{callID: "2", toolName: "also-missing", input: serializable.NewMap()},
	})
	if !interp.reprompt() {
		t.Fatalf("selected %d actions, want the model asked again", len(interp.actions))
	}
	if len(interp.followUp) != 2 {
		t.Fatalf("follow-up has %d parts, want an error for each call", len(interp.followUp))
	}
	var enc mockPartEncoder
	for _, part := range interp.followUp {
		part.EncodeMessagePart(&enc)
	}
	for _, out := range enc.toolOutputs {
		if !out.isError {
			t.Errorf("the output of %s is not an error", out.callID)
		}
	}
}

// The agent says which tools end the turn, and asks for a message before the
// others only when the user reads what it writes.
func TestTheAgentSaysHowTheTurnEnds(t *testing.T) {
	tests := []struct {
		name             string
		progressMessages bool
		wantSections     []string
	}{
		{"user reads what the agent writes", true, []string{"response_instructions", "progress_message_instructions"}},
		{"user reads nothing", false, []string{"response_instructions"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, enc := promptOf(t, tt.progressMessages, nil, doneTool)

			var sections []string
			for _, part := range enc.systemInstructions {
				sections = append(sections, part.sectionName)
			}
			if diff := deep.Equal(sections, tt.wantSections); diff != nil {
				t.Errorf("system prompt sections diff: %v", diff)
			}
			if !strings.Contains(enc.systemInstructions[0].text, "`done`") {
				t.Errorf("the instructions do not name the response tool: %s", enc.systemInstructions[0].text)
			}

			offered := false
			for _, def := range enc.toolDefinitions {
				if def.name == "done" {
					offered = true
				}
			}
			if !offered {
				t.Errorf("the response tool was not offered to the model: %v", enc.toolDefinitions)
			}
		})
	}
}

// A reply that calls no tool leaves the turn where it was, so the model is
// asked again with a reminder of what a reply has to do. What the reply said
// reaches nobody.
func TestAReplyThatCallsNoToolGetsAReminder(t *testing.T) {
	prompt, _ := promptOf(t, true, nil, doneTool)
	interp := interpretResponse(context.Background(), prompt, nil, []model.ModelResponsePart{
		textPart{"I have finished the task."},
	})
	if !interp.reprompt() {
		t.Fatal("a reply with no tool call selected actions")
	}
	if len(interp.progress) != 0 {
		t.Errorf("the user would be sent %v, want nothing", interp.progress)
	}
	var enc mockPartEncoder
	for _, part := range interp.followUp {
		part.EncodeMessagePart(&enc)
	}
	if len(enc.userPrompts) != 1 {
		t.Fatalf("follow-up has %d user prompts, want the reminder", len(enc.userPrompts))
	}
	reminder, _ := enc.userPrompts[0].(serializable.VString)
	if !strings.Contains(string(reminder), "did not call a tool") || !strings.Contains(string(reminder), "`done`") {
		t.Errorf("the follow-up is not the reminder: %s", reminder)
	}
}

// What the model writes next to a call that selects an action reaches the user.
func TestProgressGoesWithSelectedActions(t *testing.T) {
	prompt, _ := promptOf(t, true, nil, doneTool)
	interp := interpretResponse(context.Background(), prompt, nil, []model.ModelResponsePart{
		textPart{"Finishing up."},
		toolCallPart{callID: "1", toolName: "done", input: serializable.NewMap()},
	})
	if interp.reprompt() {
		t.Fatal("the response was refused")
	}
	if len(interp.progress) != 1 {
		t.Errorf("progress = %v, want the text", interp.progress)
	}
}

type textPart struct {
	text string
}

func (p textPart) GetText() string { return p.text }

func (p textPart) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

type systemInstructionsPart struct {
	sectionName string
	text        string
}

type toolDefinitionPart struct {
	name        string
	description string
	schema      model.ToolSchema
}

type toolCallPart struct {
	callID   string
	toolName string
	input    serializable.VMap
}

func (p toolCallPart) GetToolCallID() string {
	return p.callID
}

func (p toolCallPart) GetToolName() string {
	return p.toolName
}

func (p toolCallPart) GetInput() serializable.VMap {
	return p.input
}

func (p toolCallPart) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

type toolOutputPart struct {
	callID  string
	output  []serializable.Value
	isError bool
}

type mockPartEncoder struct {
	toolDefinitions    []toolDefinitionPart
	identity           string
	systemInstructions []systemInstructionsPart
	taskInstructions   string
	userPrompts        []serializable.Value
	memories           []string
	modelResponses     []model.ModelResponsePart
	toolOutputs        []toolOutputPart
	resources          *model.Resources
	afterCall          func(e *mockPartEncoder)
}

func (e *mockPartEncoder) EncodeToolDefinition(name string, description string, schema model.ToolSchema) {
	e.toolDefinitions = append(e.toolDefinitions, toolDefinitionPart{name, description, schema})
}
func (e *mockPartEncoder) EncodeIdentityPart(id string) {
	if e.identity != "" {
		panic("identity already set")
	}
	e.identity = id
}
func (e *mockPartEncoder) EncodeSystemInstructionsPart(sectionName, text string) {
	e.systemInstructions = append(e.systemInstructions, systemInstructionsPart{sectionName, text})
}
func (e *mockPartEncoder) EncodeTaskInstructionsPart(text string) {
	if e.taskInstructions != "" {
		panic("task instructions already set")
	}
	e.taskInstructions = text
}
func (e *mockPartEncoder) EncodeUserPromptPart(data serializable.Value) {
	e.userPrompts = append(e.userPrompts, data)
}
func (e *mockPartEncoder) EncodeMemoryPart(description string, records []model.MemoryRecord) {
	e.memories = append(e.memories, model.RenderMemoriesXML(description, records))
}
func (e *mockPartEncoder) EncodeConversationHistoryPart(turns []model.ConversationTurn) {
	e.memories = append(e.memories, model.RenderConversationHistoryXML(turns))
}
func (e *mockPartEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	e.modelResponses = append(e.modelResponses, part)
}
func (e *mockPartEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	e.toolOutputs = append(e.toolOutputs, toolOutputPart{callID, output, isError})
}
func (e *mockPartEncoder) EncodeResources(resources *model.Resources) {
	e.resources = resources
}
func (e *mockPartEncoder) AfterCall() {
	if e.afterCall != nil {
		e.afterCall(e)
	}
	e.identity = ""
	e.taskInstructions = ""
	e.userPrompts = nil
	e.modelResponses = nil
	e.toolOutputs = nil
	e.resources = nil
}

func makeUrl(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(fmt.Sprintf("failed to parse URL %s: %v", s, err))
	}
	return u
}
