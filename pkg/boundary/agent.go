package boundary

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// DecisionRecorder keeps the decisions an admin may need to look up:
// refusals, and what report-only rules would have refused.
type DecisionRecorder interface {
	RecordDecision(ctx context.Context, decision *Decision) error
}

// ContextSource is one source of an agent's context, such as its skills or
// the tools of an MCP connection. It gives only what allowed reports true
// for, and leaves out with each injection everything that injection brings.
type ContextSource interface {
	PrepareAllowedContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, allowed func(Injection) bool) (agentcontext.Context, error)
}

// ConversationScope is the boundaries of one conversation, with what their
// checks read of it, resolved when the conversation's mesh is built. The
// runtime knows nothing of boundaries: it is given an agent's context, and a
// tool executor, that already apply them.
//
// The zero value has no boundaries, and allows everything. A nil scope
// refuses every agent step and tool call: a mesh built with no conversation
// queues requests, and never runs them.
type ConversationScope struct {
	boundaries   []*Boundary
	mesh         Mesh
	route        *Route
	conversation Conversation
	decisions    DecisionRecorder
}

// NewConversationScope is the scope of conversation on mesh, through route
// when there is one, with boundaries the mesh's and those of the access point
// the conversation was created through. Refused tool calls go to decisions.
func NewConversationScope(boundaries []*Boundary, mesh Mesh, route *Route, conversation Conversation, decisions DecisionRecorder) *ConversationScope {
	return &ConversationScope{boundaries: boundaries, mesh: mesh, route: route, conversation: conversation, decisions: decisions}
}

// errNoScope is the error of an agent step or tool call run on a mesh built
// with no conversation.
var errNoScope = errors.New("this mesh was built with no conversation, so its boundaries are unknown")

// request is the request of requestID in convo, as rules see it.
func request(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) (Request, error) {
	tags, err := convo.RequestTags(ctx, requestID)
	if err != nil {
		return Request{}, err
	}
	return NewRequest(tags), nil
}

// NewRequest is a request with tags, as rules see it.
func NewRequest(tags []*conversation.Tag) Request {
	requestTags := make(Tags, len(tags))
	for _, tag := range tags {
		if tag != nil {
			requestTags[tag.Name] = append(requestTags[tag.Name], tag.Value)
		}
	}
	return Request{Tags: requestTags}
}

// ContextProvider is the provider of an agent's context made of sources. For
// each step it gives the agent only what the scope's boundaries allow it.
func (s *ConversationScope) ContextProvider(sources ...ContextSource) agentcontext.Provider {
	return contextProvider{scope: s, sources: sources}
}

type contextProvider struct {
	scope   *ConversationScope
	sources []ContextSource
}

func (p contextProvider) PrepareAgentContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) (agentcontext.Context, error) {
	if p.scope == nil {
		return nil, errNoScope
	}
	req, err := request(ctx, convo, requestID)
	if err != nil {
		return nil, err
	}
	allowed := func(injection Injection) bool {
		s := p.scope
		return !CheckContextInject(s.boundaries, s.mesh, s.route, s.conversation, req, injection).Refused()
	}
	contexts := make(agentcontext.Contexts, 0, len(p.sources))
	for _, source := range p.sources {
		c, err := source.PrepareAllowedContext(ctx, convo, requestID, allowed)
		if err != nil {
			return nil, err
		}
		contexts = append(contexts, c)
	}
	return contexts, nil
}

// ToolExecutor is executor with each call checked first. describers say,
// by URL scheme, what tool a call is to. A call no describer knows is
// refused, as is one the boundaries refuse; it fails, and the agent is told
// why.
func (s *ConversationScope) ToolExecutor(executor externaltool.ToolExecutor, describers map[string]ToolDescriber) externaltool.ToolExecutor {
	return toolExecutor{scope: s, executor: executor, describers: describers}
}

type toolExecutor struct {
	scope      *ConversationScope
	executor   externaltool.ToolExecutor
	describers map[string]ToolDescriber
}

func (e toolExecutor) PrepareToolRequest(ctx context.Context, call *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	s := e.scope
	if s == nil {
		return nil, errNoScope
	}
	req, err := request(ctx, call.Conversation, call.RequestID)
	if err != nil {
		return nil, err
	}
	describe, ok := e.describers[call.ToolURL.Scheme]
	if !ok {
		return nil, fmt.Errorf("no tool of kind %q can be checked against boundaries", call.ToolURL.Scheme)
	}
	tool, err := describe(call.ToolURL)
	if err != nil {
		return nil, err
	}
	arguments, err := callArguments(call.Input)
	if err != nil {
		return nil, err
	}
	decision := CheckToolCall(s.boundaries, s.mesh, s.route, s.conversation, req, tool, arguments)
	switch decision.Outcome {
	case Allowed:
		return e.executor.PrepareToolRequest(ctx, call)
	case Denied:
		return refusedCall{recorder: s.decisions, decision: decision}, nil
	}
	prepared, err := e.executor.PrepareToolRequest(ctx, call)
	if err != nil {
		return nil, err
	}
	return reportedCall{ToolRequest: prepared, recorder: s.decisions, decision: decision}, nil
}

// callArguments are a call's input as rules read it.
func callArguments(input serializable.VMap) (JSONObject, error) {
	if input == nil {
		return NewJSONObject(nil), nil
	}
	encoded, err := serializable.AppendJSON(nil, input)
	if err != nil {
		return JSONObject{}, err
	}
	var arguments map[string]any
	if err := json.Unmarshal(encoded, &arguments); err != nil {
		return JSONObject{}, err
	}
	return NewJSONObject(arguments), nil
}

// refusedCall is a call a boundary refused. Performing it records the
// decision, which happens with no transaction open, and fails.
type refusedCall struct {
	recorder DecisionRecorder
	decision *Decision
}

func (c refusedCall) Perform(ctx context.Context) error {
	record(ctx, c.recorder, c.decision)
	message := c.decision.Message
	if message == "" {
		message = "a boundary does not allow this call"
	}
	// The agent is shown the message, as it is shown a tool's own error.
	text := message + " (decision " + c.decision.ID + ")"
	return errors.Enhanced(errors.New(text)).WithUserMessage(text)
}

func (c refusedCall) Commit(context.Context, conversation.Request, externaltool.Suspend) (externaltool.ToolCallResult, error) {
	return nil, errors.New("a refused call is never committed")
}

// reportedCall is a call that report-only rules would have refused. It is
// made, and the decision recorded.
type reportedCall struct {
	externaltool.ToolRequest
	recorder DecisionRecorder
	decision *Decision
}

func (c reportedCall) Perform(ctx context.Context) error {
	record(ctx, c.recorder, c.decision)
	return c.ToolRequest.Perform(ctx)
}

// record gives decision to recorder. A decision that can't be recorded still
// holds, so the failure is only logged.
func record(ctx context.Context, recorder DecisionRecorder, decision *Decision) {
	if err := recorder.RecordDecision(ctx, decision); err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error recording boundary decision", slog.String("decision_id", decision.ID), slog.Any("error", err))
	}
}
