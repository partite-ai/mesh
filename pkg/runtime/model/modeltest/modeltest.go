// Package modeltest holds a model for tests that answers from a script.
package modeltest

import (
	"context"
	"fmt"
	"sync"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
)

// ToolUse is a call the scripted model makes to a tool. It is stored with the
// checkpoints of a node like the calls of a real model.
type ToolUse struct {
	ID    string
	Name  string
	Input serializable.VMap
}

func (p ToolUse) GetToolCallID() string       { return p.ID }
func (p ToolUse) GetToolName() string         { return p.Name }
func (p ToolUse) GetInput() serializable.VMap { return p.Input }
func (p ToolUse) EncodeMessagePart(encoder model.MessagePartEncoder) {
	encoder.EncodeModelResponsePart(p)
}

type toolUseSerde struct{}

func (toolUseSerde) Encode(p ToolUse) (serializable.Value, error) {
	return serializable.NewMap(
		serializable.ObjectProperty{Key: "id", Value: serializable.VString(p.ID)},
		serializable.ObjectProperty{Key: "name", Value: serializable.VString(p.Name)},
		serializable.ObjectProperty{Key: "input", Value: p.Input},
	), nil
}

func (toolUseSerde) Decode(v serializable.Value) (ToolUse, error) {
	id, _ := serializable.GetMapValue[string](v, "id")
	name, _ := serializable.GetMapValue[string](v, "name")
	input, _ := serializable.GetMapValue[serializable.VMap](v, "input")
	return ToolUse{ID: id, Name: name, Input: input}, nil
}

func init() {
	serde.RegisterSerde[ToolUse](toolUseSerde{})
}

// Call is a response that calls one tool.
func Call(id, name string, props ...serializable.ObjectProperty) []model.ModelResponsePart {
	return []model.ModelResponsePart{ToolUse{ID: id, Name: name, Input: serializable.NewMap(props...)}}
}

// A Step answers one call to the model.
type Step func(req *model.Request) ([]model.ModelResponsePart, error)

// Respond is a step that answers with parts.
func Respond(parts []model.ModelResponsePart) Step {
	return func(*model.Request) ([]model.ModelResponsePart, error) { return parts, nil }
}

// Fail is a step that fails with err.
func Fail(err error) Step {
	return func(*model.Request) ([]model.ModelResponsePart, error) { return nil, err }
}

// Script answers each call with the next of its steps, for every complexity.
// It keeps the requests it was given.
type Script struct {
	// A test sees every resource's content where it is first referred to.
	model.RendersAllResourceContent

	mu       sync.Mutex
	steps    []Step
	requests []*model.Request
}

func NewScript(steps ...Step) *Script {
	return &Script{steps: steps}
}

func (s *Script) ModelFor(context.Context, model.Complexity, map[string]string) model.Model {
	return s
}

func (s *Script) CountTokens(context.Context, []model.MessagePart) (int, error) {
	return 0, nil
}

func (s *Script) HandleRequest(_ context.Context, req *model.Request) ([]model.ModelResponsePart, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, req)
	if len(s.steps) == 0 {
		return nil, fmt.Errorf("the model was called more times than scripted")
	}
	step := s.steps[0]
	s.steps = s.steps[1:]
	return step(req)
}

// Requests are the requests the model was given, in order.
func (s *Script) Requests() []*model.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]*model.Request(nil), s.requests...)
}

// Calls counts the requests the model was given.
func (s *Script) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}
