package agent

import (
	"context"
	"fmt"
	"net/url"
	"testing"

	"github.com/go-test/deep"

	"github.com/partite-ai/mesh/pkg/runtime/binding"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/memory"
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
		name          string
		toolCalls     []*toolCallSpec
		toolErr       error
		expectResult  *Response
		expectedSlots map[string]serializable.Value
		wantErr       bool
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
		{
			name: "memory-slot-rw",
			toolCalls: []*toolCallSpec{
				{
					toolName: "Memorize_memory-slot-rw",
					toolArgs: serializable.NewMap(
						serializable.ObjectProperty{Key: "value", Value: serializable.VString("remember me")},
					),
					expectResponse: []serializable.Value{
						serializable.VString("successfully updated the memory slot"),
					},
				},
				{
					toolName: "done",
					toolArgs: serializable.NewMap(),
				},
			},
			expectResult: &Response{
				SelectedActions: []*Action{
					{
						CallID:  "done",
						ToolURL: makeUrl("link:///done"),
						Input:   serializable.NewMap(),
					},
				},
				ConversationHistory: []model.MessagePart{
					model.NewUserMessagePart(serializable.VString("test")),
					toolCallPart{
						callID:   "Memorize_memory-slot-rw",
						toolName: "Memorize_memory-slot-rw",
						input: serializable.NewMap(
							serializable.ObjectProperty{Key: "value", Value: serializable.VString("remember me")},
						),
					},
					model.NewToolOutputPart(
						"Memorize_memory-slot-rw",
						[]serializable.Value{
							serializable.VString("successfully updated the memory slot"),
						},
						false,
					),
					toolCallPart{
						callID:   "done",
						toolName: "done",
						input:    serializable.NewMap(),
					},
				},
			},
			expectedSlots: map[string]serializable.Value{
				"memory-slot-rw": serializable.VString("remember me"),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			agent := NewAgent(
				"test-agent",
				"test-task-instructions",
				[]*MemorySlot{
					{
						Name:          "memory-slot-rw",
						AgentCanRead:  binding.Const(true),
						AgentCanWrite: binding.Const(true),
						Scope:         memory.ScopeLocal,
						Type:          &serializable.TString{},
					},
					{
						Name:          "memory-slot-w",
						AgentCanRead:  binding.Const(false),
						AgentCanWrite: binding.Const(true),
						Scope:         memory.ScopeLocal,
						Type:          &serializable.TString{},
					},
					{
						Name:          "memory-slot-r",
						AgentCanRead:  binding.Const(true),
						AgentCanWrite: binding.Const(false),
						Scope:         memory.ScopeLocal,
						Type:          &serializable.TString{},
					},
				},

				map[string]string{"tagname": "test-model-hint"},
				model.ComplexityMedium,
			)

			var enc mockPartEncoder
			var store mockMemoryStore

			mm := &mockModel{toolCalls: tt.toolCalls, enc: &enc}
			req := &Request{
				ConversationHistory: []model.MessagePart{
					model.NewUserMessagePart(serializable.VString("test")),
				},
				ModelSet: mockModelSet{model: mm},
				Memory:   &store,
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

			for name, value := range tt.expectedSlots {
				var slotDef *MemorySlot
				for _, slot := range agent.memorySlots {
					if slot.Name == name {
						slotDef = slot
						break
					}
				}

				if slotDef == nil {
					panic("test error: slot is not defined")
				}

				slotValue, err := store.Get(context.Background(), slotDef.Scope, slotDef.Name)
				if err != nil {
					t.Errorf("Agent.HandleRequest() error getting memory slot %s: %v", name, err)
				}

				if diff := deep.Equal(value, slotValue); diff != nil {
					t.Errorf("Agent.HandleRequest() memory slot %s diff: %v", name, diff)
				}
			}
		})
	}
}

type mockModel struct {
	toolCalls       []*toolCallSpec
	enc             *mockPartEncoder
	currentToolCall *toolCallSpec
}

type mockModelSet struct {
	model *mockModel
}

func (p mockModelSet) ModelFor(ctx context.Context, c model.Complexity, tags map[string]string) model.Model {
	return p.model
}

func (mm *mockModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	return 0, fmt.Errorf("not implemented")
}

func (mm *mockModel) HandleRequest(ctx context.Context, input []model.MessagePart) ([]model.ModelResponsePart, error) {
	for _, part := range input {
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

type memorySlotPart struct {
	slotName string
	value    serializable.Value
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
	memorySlots        []memorySlotPart
	userPrompts        []serializable.Value
	modelResponses     []model.ModelResponsePart
	toolOutputs        []toolOutputPart
	artifacts          []*model.Artifact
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
func (e *mockPartEncoder) EncodeMemorySlotPart(slotName string, value serializable.Value) {
	e.memorySlots = append(e.memorySlots, memorySlotPart{slotName, value})
}
func (e *mockPartEncoder) EncodeUserPromptPart(data serializable.Value) {
	e.userPrompts = append(e.userPrompts, data)
}
func (e *mockPartEncoder) EncodeModelResponsePart(part model.ModelResponsePart) {
	e.modelResponses = append(e.modelResponses, part)
}
func (e *mockPartEncoder) EncodeToolOutput(callID string, output []serializable.Value, isError bool) {
	e.toolOutputs = append(e.toolOutputs, toolOutputPart{callID, output, isError})
}
func (e *mockPartEncoder) EncodeArtifact(art *model.Artifact) {
	e.artifacts = append(e.artifacts, art)
}
func (e *mockPartEncoder) AfterCall() {
	if e.afterCall != nil {
		e.afterCall(e)
	}
	e.identity = ""
	e.taskInstructions = ""
	e.memorySlots = nil
	e.userPrompts = nil
	e.modelResponses = nil
	e.toolOutputs = nil
	e.artifacts = nil
}

type mockMemoryStore struct {
	memory map[memory.Scope]map[string]serializable.Value
}

var _ memory.Store = &mockMemoryStore{}

func (s *mockMemoryStore) Get(ctx context.Context, scope memory.Scope, name string) (serializable.Value, error) {
	if scopeMemory, ok := s.memory[scope]; ok {
		return scopeMemory[name], nil
	}
	return nil, nil
}

func (s *mockMemoryStore) Set(ctx context.Context, scope memory.Scope, name string, value serializable.Value) error {
	if s.memory == nil {
		s.memory = make(map[memory.Scope]map[string]serializable.Value)
	}
	if s.memory[scope] == nil {
		s.memory[scope] = make(map[string]serializable.Value)
	}
	s.memory[scope][name] = value
	return nil
}

func (s *mockMemoryStore) Clear(ctx context.Context, scope memory.Scope, name string) error {
	if scopeMemory, ok := s.memory[scope]; ok {
		delete(scopeMemory, name)
	}
	return nil
}

func makeUrl(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(fmt.Sprintf("failed to parse URL %s: %v", s, err))
	}
	return u
}
