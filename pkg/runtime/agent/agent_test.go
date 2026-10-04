package agent

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/go-test/deep"

	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

type toolCallSpec struct {
	toolName       string
	toolArgs       serializable.VMap
	expectResponse []serializable.Value
}

func TestAgent(t *testing.T) {

	tests := []struct {
		name         string
		toolCalls    []*toolCallSpec
		toolErr      error
		expectResult *Response
		wantErr      bool
	}{

		{
			name: "execute-link",
			toolCalls: []*toolCallSpec{
				{
					toolName: "link-transfer",
					toolArgs: serializable.NewMap(
						serializable.ObjectProperty{Key: "input", Value: serializable.VString("link call input")},
					),
				},
			},
			expectResult: &Response{
				SelectedActions: []*Action{
					{
						CallID:  "link-transfer",
						ToolURL: makeUrl("link:///link-transfer"),
						Input: serializable.NewMap(
							serializable.ObjectProperty{Key: "input", Value: serializable.VString("link call input")},
						),
					},
				},
				ConversationHistory: []model.MessagePart{
					model.NewUserMessagePart(serializable.VString("test")),
					toolCallPart{
						callID:   "link-transfer",
						toolName: "link-transfer",
						input: serializable.NewMap(
							serializable.ObjectProperty{Key: "input", Value: serializable.VString("link call input")},
						),
					},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := NewAgent(
				"test-agent",
				"test-task-instructions",
				map[string]string{"tagname": "test-model-hint"},
				model.ComplexityMedium,
			)

			var enc mockPartEncoder

			mm := &mockModel{toolCalls: tt.toolCalls, enc: &enc}
			req := &Request{
				ConversationHistory: []model.MessagePart{
					model.NewUserMessagePart(serializable.VString("test")),
				},
				ModelSet:   mockModelSet{model: mm},
				Interactor: &mockInteractor{},
				Tools: []*externaltool.Definition{
					{
						Name: "response",
						URL:  makeUrl("link:///response"),
						MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{
							AdditionalProperties: optional.Of(true),
						}),
						Enabled: binding.Const(true),
					},
					{
						Name:        "done",
						URL:         makeUrl("link:///done"),
						Enabled:     binding.Const(true),
						MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{}),
					},
					{
						Name:    "link-transfer",
						URL:     makeUrl("link:///link-transfer"),
						Enabled: binding.Const(true),
						MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{
							Properties: serializable.TProperties{
								{
									Name: "input",
									Type: &serializable.TString{},
								},
							},
						}),
					},
				},
			}

			result, err := agent.HandleRequest(context.Background(), req)
			if (err != nil) != tt.wantErr {
				t.Errorf("Agent.HandleRequest() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			for _, a := range result.SelectedActions {
				a.MessageType = nil // we don't care about the message type in this test
			}
			if diff := deep.Equal(result, tt.expectResult); diff != nil {
				t.Errorf("Agent.HandleRequest() result diff: %v", diff)
			}

		})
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
			var enc mockPartEncoder
			req := &Request{
				ConversationHistory: []model.MessagePart{
					model.NewUserMessagePart(serializable.VString("test")),
				},
				ModelSet: mockModelSet{model: &mockModel{
					toolCalls: []*toolCallSpec{{toolName: "done", toolArgs: serializable.NewMap()}},
					enc:       &enc,
				}},
				ResponseTools: []*externaltool.Definition{
					{
						Name:        "done",
						URL:         makeUrl("response-link:///done"),
						Enabled:     binding.Const(true),
						MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{}),
					},
				},
				Interactor: &mockInteractor{progressMessages: tt.progressMessages},
			}

			a := NewAgent("test-agent", "test-task-instructions", nil, model.ComplexityMedium)
			result, err := a.HandleRequest(context.Background(), req)
			if err != nil {
				t.Fatalf("Agent.HandleRequest() = %v", err)
			}
			if len(result.SelectedActions) != 1 {
				t.Fatalf("the agent took %d actions, want the response", len(result.SelectedActions))
			}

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

// A reply that calls no tool leaves the turn where it was, so the next request
// carries a reminder of what a reply has to do.
func TestAReplyThatCallsNoToolGetsAReminder(t *testing.T) {
	mm := &replyThenRespondModel{enc: &mockPartEncoder{}}
	interactor := &mockInteractor{progressMessages: true}

	req := &Request{
		ConversationHistory: []model.MessagePart{
			model.NewUserMessagePart(serializable.VString("test")),
		},
		ModelSet: mockModelSet{model: mm},
		ResponseTools: []*externaltool.Definition{
			{
				Name:        "done",
				URL:         makeUrl("response-link:///done"),
				Enabled:     binding.Const(true),
				MessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{}),
			},
		},
		Interactor: interactor,
	}

	a := NewAgent("test-agent", "test-task-instructions", nil, model.ComplexityMedium)
	if _, err := a.HandleRequest(context.Background(), req); err != nil {
		t.Fatalf("Agent.HandleRequest() = %v", err)
	}
	if mm.calls != 2 {
		t.Fatalf("the model was called %d times, want the reply and the retry", mm.calls)
	}

	if !strings.Contains(mm.lastUserPrompt, "did not call a tool") || !strings.Contains(mm.lastUserPrompt, "`done`") {
		t.Errorf("the retry does not end with the reminder: %s", mm.lastUserPrompt)
	}

	// The reply called no tool, so what it said went nowhere - which is what
	// the reminder tells the model.
	if len(interactor.messages) != 0 {
		t.Errorf("the user was sent %v, want nothing", interactor.messages)
	}
}

type replyThenRespondModel struct {
	enc   *mockPartEncoder
	calls int

	// lastUserPrompt is the last user prompt of the most recent request.
	lastUserPrompt string
}

func (m *replyThenRespondModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	return 0, fmt.Errorf("not implemented")
}

func (m *replyThenRespondModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	for _, part := range request.Parts {
		part.EncodeMessagePart(m.enc)
	}
	if n := len(m.enc.userPrompts); n > 0 {
		if text, ok := m.enc.userPrompts[n-1].(serializable.VString); ok {
			m.lastUserPrompt = string(text)
		}
	}
	defer m.enc.AfterCall()
	m.calls++

	if m.calls == 1 {
		return []model.ModelResponsePart{textPart{"I have finished the task."}}, nil
	}
	return []model.ModelResponsePart{
		toolCallPart{callID: "done", toolName: "done", input: serializable.NewMap()},
	}, nil
}

type textPart struct {
	text string
}

func (p textPart) GetText() string { return p.text }

func (p textPart) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

type mockInteractor struct {
	progressMessages bool
	messages         []string
}

func (i *mockInteractor) SendMessage(ctx context.Context, message string) error {
	i.messages = append(i.messages, message)
	return nil
}
func (i *mockInteractor) SendThinking(ctx context.Context, thinking string) error { return nil }
func (i *mockInteractor) SendProgressMessages() bool                              { return i.progressMessages }

type mockModel struct {
	toolCalls       []*toolCallSpec
	enc             *mockPartEncoder
	currentToolCall *toolCallSpec
}

type mockModelSet struct {
	model model.Model
}

func (p mockModelSet) ModelFor(ctx context.Context, c model.Complexity, tags map[string]string) model.Model {
	return p.model
}

func (mm *mockModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	return 0, fmt.Errorf("not implemented")
}

func (mm *mockModel) HandleRequest(ctx context.Context, request *model.Request) ([]model.ModelResponsePart, error) {
	for _, part := range request.Parts {
		part.EncodeMessagePart(mm.enc)
	}
	defer mm.enc.AfterCall()

	if mm.currentToolCall != nil {
		if mm.currentToolCall.expectResponse != nil {
			if len(mm.enc.toolOutputs) == 0 {
				return nil, fmt.Errorf("expected a tool call result to be present in the parts passed to model")
			}
			if diff := deep.Equal(mm.currentToolCall.expectResponse, mm.enc.toolOutputs[len(mm.enc.toolOutputs)-1].output); diff != nil {
				return nil, fmt.Errorf("unexpected tool call result: %v", diff)
			}
		} else if len(mm.enc.toolOutputs) > 0 && mm.enc.toolOutputs[len(mm.enc.toolOutputs)-1].isError {
			return nil, fmt.Errorf("unexpected tool call error: %v", mm.enc.toolOutputs[len(mm.enc.toolOutputs)-1].output)
		}
	}
	if len(mm.toolCalls) == 0 {
		if mm.currentToolCall != nil {
			return nil, fmt.Errorf("unexpected model call, last call was %s", mm.currentToolCall.toolName)
		}
		return nil, fmt.Errorf("unexpected model call")
	}

	mm.currentToolCall = mm.toolCalls[0]
	mm.toolCalls = mm.toolCalls[1:]

	return []model.ModelResponsePart{
		toolCallPart{
			callID:   mm.currentToolCall.toolName,
			toolName: mm.currentToolCall.toolName,
			input:    mm.currentToolCall.toolArgs,
		},
	}, nil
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
