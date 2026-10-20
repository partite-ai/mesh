package boundary

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// DecisionRecorder keeps the decisions an admin may need to look up:
// refusals, and what report-only rules would have refused.
type DecisionRecorder interface {
	RecordDecision(ctx context.Context, decision *Decision) error
}

// ContextSource is one source of an agent's context, such as its skills or
// the tools of an MCP connection. It gives only what allowed reports true
// for, and leaves out with each thing it doesn't provide everything that
// thing brings.
type ContextSource interface {
	PrepareAllowedContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID, allowed func(Provided) bool) (agentcontext.Context, error)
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
// each step it gives the agent only what the scope's boundaries allow it, and
// takes out of each tool the arguments modifications fix. describers say, by
// URL scheme, what tool a definition is.
func (s *ConversationScope) ContextProvider(describers map[string]ToolDescriber, sources ...ContextSource) agentcontext.Provider {
	return contextProvider{scope: s, describers: describers, sources: sources}
}

type contextProvider struct {
	scope      *ConversationScope
	describers map[string]ToolDescriber
	sources    []ContextSource
}

func (p contextProvider) PrepareAgentContext(ctx context.Context, convo conversation.Conversation, requestID conversation.RequestID) (agentcontext.Context, error) {
	if p.scope == nil {
		return nil, errNoScope
	}
	req, err := request(ctx, convo, requestID)
	if err != nil {
		return nil, err
	}
	allowed := func(provided Provided) bool {
		s := p.scope
		return !CheckProvide(s.boundaries, s.mesh, s.route, s.conversation, req, provided).Refused()
	}
	contexts := make(agentcontext.Contexts, 0, len(p.sources))
	for _, source := range p.sources {
		c, err := source.PrepareAllowedContext(ctx, convo, requestID, allowed)
		if err != nil {
			return nil, err
		}
		contexts = append(contexts, c)
	}
	return fixedArgumentsContext{Context: contexts, scope: p.scope, request: req, describers: p.describers}, nil
}

// fixedArgumentsContext is a context whose tools are offered without the
// arguments modifications fix: the call sets them, so the agent isn't asked
// for them.
type fixedArgumentsContext struct {
	agentcontext.Context
	scope      *ConversationScope
	request    Request
	describers map[string]ToolDescriber
}

func (c fixedArgumentsContext) ToolDefinitions(ctx context.Context) ([]*externaltool.Definition, error) {
	defs, err := c.Context.ToolDefinitions(ctx)
	if err != nil {
		return nil, err
	}
	offered := make([]*externaltool.Definition, 0, len(defs))
	for _, def := range defs {
		describe, ok := c.describers[def.URL.Scheme]
		if !ok || def.MessageType == nil {
			offered = append(offered, def)
			continue
		}
		tool, err := describe.DescribeTool(def.URL)
		if err != nil {
			return nil, err
		}
		s := c.scope
		fixed := FixedArguments(s.boundaries, s.mesh, s.route, s.conversation, c.request, tool)
		if len(fixed) == 0 {
			offered = append(offered, def)
			continue
		}
		narrowed := *def
		if narrowed.MessageType, err = withoutArguments(def.MessageType, fixed); err != nil {
			return nil, fmt.Errorf("tool %s: %w", def.Name, err)
		}
		offered = append(offered, &narrowed)
	}
	return offered, nil
}

// withoutArguments is messageType without the named arguments: they are
// taken out of its properties, and of those it requires.
func withoutArguments(messageType messagetype.MessageType, names []string) (messagetype.MessageType, error) {
	encoded, err := json.Marshal(messageType.EncodeJSONSchema())
	if err != nil {
		return nil, err
	}
	schema, err := serializable.ReadJSON(bytes.NewReader(encoded))
	if err != nil {
		return nil, err
	}
	schemaMap, ok := schema.(serializable.VMap)
	if !ok {
		return nil, errors.New("its schema is not an object")
	}
	var properties []serializable.ObjectProperty
	for key, value := range schemaMap.Items() {
		switch key {
		case "properties":
			if kept, ok := value.(serializable.VMap); ok {
				var keptProperties []serializable.ObjectProperty
				for name, property := range kept.Items() {
					if !slices.Contains(names, name) {
						keptProperties = append(keptProperties, serializable.ObjectProperty{Key: name, Value: property})
					}
				}
				value = serializable.NewMap(keptProperties...)
			}
		case "required":
			if required, ok := value.(serializable.VList); ok {
				var keptRequired []serializable.Value
				var iterErr error
				for _, name := range required.Items(&iterErr) {
					if text, ok := name.(serializable.VString); !ok || !slices.Contains(names, string(text)) {
						keptRequired = append(keptRequired, name)
					}
				}
				if iterErr != nil {
					return nil, iterErr
				}
				value = serializable.NewList(keptRequired...)
			}
		}
		properties = append(properties, serializable.ObjectProperty{Key: key, Value: value})
	}
	narrowed, err := serializable.AppendJSON(nil, serializable.NewMap(properties...))
	if err != nil {
		return nil, err
	}
	return messagetype.MessageTypeFromRawJSONSchema(narrowed)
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
	return e.check(ctx, call, false)
}

func (e toolExecutor) ResumeToolRequest(ctx context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	// A suspension of the executor this one wraps is of a call this one let
	// through, which may already have been made: it goes on as it is.
	if resume.WaitName != approvalWaitName {
		return e.executor.ResumeToolRequest(ctx, resume)
	}
	if resume.Response.IsError {
		return declinedCall{}, nil
	}
	if ok, _ := serializable.GetMapValue[bool](resume.Response.Value, "approved"); !ok {
		comment, _ := serializable.GetMapValue[string](resume.Response.Value, "comment")
		return declinedCall{comment: comment}, nil
	}
	// The call wasn't made yet, so it is checked again, with the arguments the
	// agent passed, which the approval saved.
	input, _ := resume.State.(serializable.VMap)
	return e.check(ctx, &externaltool.CallRequest{
		Conversation: resume.Conversation,
		RequestID:    resume.RequestID,
		ToolURL:      resume.ToolURL,
		Input:        input,
	}, true)
}

// check checks call against the boundaries, and prepares it with the executor
// this one wraps when they let it through. A call the user approved doesn't
// wait for approval again.
func (e toolExecutor) check(ctx context.Context, call *externaltool.CallRequest, approved bool) (externaltool.ToolRequest, error) {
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
	tool, err := describe.DescribeTool(call.ToolURL)
	if err != nil {
		return nil, err
	}
	arguments, err := callArguments(call.Input)
	if err != nil {
		return nil, err
	}

	decision := CheckToolCall(s.boundaries, s.mesh, s.route, s.conversation, req, tool, arguments)
	if decision.Outcome == Denied {
		return refusedCall{recorder: s.decisions, decision: decision}, nil
	}
	if decision.Outcome == Asked && approved {
		decision.Outcome = Allowed
	}
	if decision.Outcome == Asked {
		data, err := approvalTask(decision, tool, arguments)
		if err != nil {
			return nil, err
		}
		return approvalCall{recorder: s.decisions, decision: decision, data: data, input: call.Input}, nil
	}

	// Modifications set the arguments they fix, whatever the agent passed.
	var fetchInput ToolInputFetch
	if decision.Arguments != nil {
		modified := *call
		if modified.Input, err = callInput(decision.Arguments); err != nil {
			return nil, err
		}
		call = &modified
		if fetchInput, err = describe.PrepareToolInput(ctx, call.Conversation, call.ToolURL); err != nil {
			return nil, err
		}
	}
	prepared, err := e.executor.PrepareToolRequest(ctx, call)
	if err != nil {
		return nil, err
	}
	if decision.Outcome != Allowed {
		prepared = reportedCall{ToolRequest: prepared, recorder: s.decisions, decision: decision}
	}
	if fetchInput != nil {
		prepared = argumentsCheckedCall{ToolRequest: prepared, recorder: s.decisions, decision: decision, fetchInput: fetchInput}
	}
	return prepared, nil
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

// approvalResponseSchema is what completes a tool call approval.
var approvalResponseSchema = mustReadJSON(`{
  "type": "object",
  "properties": {
    "approved": {"type": "boolean", "description": "Whether the tool call may be made."},
    "comment": {"type": "string", "description": "Why, for the agent to read when the call is declined."}
  },
  "required": ["approved"]
}`)

func mustReadJSON(text string) serializable.Value {
	value, err := serializable.ReadJSON(strings.NewReader(text))
	if err != nil {
		panic(err)
	}
	return value
}

// approvalTask is the task that asks the user to approve a tool call: the
// tool, the arguments that would be sent, with those modifications fix, the
// rule's message and the decision ID.
func approvalTask(decision *Decision, tool Tool, arguments JSONObject) (serializable.Value, error) {
	sent := decision.Arguments
	if sent == nil {
		sent = arguments.values
	}
	details, err := toSerializable(map[string]any{
		"tool":        tool,
		"arguments":   sent,
		"message":     decision.Message,
		"decision_id": decision.ID,
	})
	if err != nil {
		return nil, err
	}
	detailsMap, _ := details.(serializable.VMap)
	return conversation.TaskData{
		Kind:           conversation.TaskKindToolCallApproval,
		ResponseSchema: approvalResponseSchema,
		Details:        detailsMap,
	}.Value(), nil
}

// approvalWaitName is the wait of a call for the user's approval.
const approvalWaitName = "boundary.approval"

// approvalCall waits for the user to approve a tool call. Performing it
// records the decision, with no transaction open. It saves the arguments the
// agent passed, to check the call with once it is approved.
type approvalCall struct {
	recorder DecisionRecorder
	decision *Decision
	data     serializable.Value
	input    serializable.VMap
}

func (c approvalCall) Perform(ctx context.Context) error {
	record(ctx, c.recorder, c.decision)
	return nil
}

func (c approvalCall) Commit(ctx context.Context, req conversation.Request, suspend externaltool.Suspend) (externaltool.ToolCallResult, error) {
	token, result := suspend(approvalWaitName, c.input)
	if err := req.AddTask(ctx, c.data, token); err != nil {
		return nil, err
	}
	return result, nil
}

// declinedCall is a call the user didn't approve, or whose approval was
// cancelled. The agent is told so, with the user's comment when they gave
// one.
type declinedCall struct {
	comment string
}

func (c declinedCall) Perform(context.Context) error {
	return nil
}

func (c declinedCall) Commit(context.Context, conversation.Request, externaltool.Suspend) (externaltool.ToolCallResult, error) {
	message := "The user declined this tool call."
	if c.comment != "" {
		message += " They said: " + c.comment
	}
	return externaltool.ToolCallResultOf(&externaltool.CallResponse{Output: []any{serializable.VString(message)}, IsError: true}), nil
}

// toSerializable is a JSON value as a serializable value.
func toSerializable(value any) (serializable.Value, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return serializable.ReadJSON(bytes.NewReader(encoded))
}

// callInput is arguments as a call's input.
func callInput(arguments map[string]any) (serializable.VMap, error) {
	input, err := toSerializable(arguments)
	if err != nil {
		return nil, err
	}
	inputMap, ok := input.(serializable.VMap)
	if !ok {
		return nil, errors.New("the arguments are not an object")
	}
	return inputMap, nil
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

// argumentsCheckedCall is a call whose arguments modifications set. Before
// it is made, with no transaction open, each argument set is checked against
// the tool's input. One the tool doesn't take fails the modification that set
// it, which refuses the call.
type argumentsCheckedCall struct {
	externaltool.ToolRequest
	recorder   DecisionRecorder
	decision   *Decision
	fetchInput ToolInputFetch
}

func (c argumentsCheckedCall) Perform(ctx context.Context) error {
	input, err := c.fetchInput(ctx)
	if err != nil {
		names := slices.Sorted(maps.Keys(c.decision.argumentSetters))
		return c.refuse(ctx, names[0], fmt.Sprintf("set_arguments: the tool's input can't be read: %v", err))
	}
	for _, name := range slices.Sorted(maps.Keys(c.decision.argumentSetters)) {
		if problem := argumentProblem(input, name, c.decision.Arguments[name]); problem != "" {
			return c.refuse(ctx, name, "set_arguments "+name+": "+problem)
		}
	}
	return c.ToolRequest.Perform(ctx)
}

// refuse fails the modification that set the argument name with problem, and
// so refuses the call.
func (c argumentsCheckedCall) refuse(ctx context.Context, name, problem string) error {
	trace := &c.decision.Modifications[c.decision.argumentSetters[name]]
	trace.Applied = false
	trace.Error = problem
	c.decision.Outcome = Denied
	c.decision.Reason = ReasonError
	c.decision.Message = ""
	c.decision.Boundary = trace.Boundary
	c.decision.Rule = trace.Name
	return refusedCall{recorder: c.recorder, decision: c.decision}.Perform(ctx)
}

// argumentProblem is why the tool whose input is input doesn't take value as
// its argument name, or empty when it does. The argument is checked against
// its own schema, with the definitions it may refer to.
func argumentProblem(input messagetype.MessageType, name string, value any) string {
	// A schema's keywords may hold JSON as it was written, so it is read
	// back whole.
	encoded, err := json.Marshal(input.EncodeJSONSchema())
	if err != nil {
		return err.Error()
	}
	var schema map[string]any
	if err := json.Unmarshal(encoded, &schema); err != nil {
		return err.Error()
	}
	properties, _ := schema["properties"].(map[string]any)
	property, ok := properties[name]
	if !ok {
		return "the tool takes no argument " + name
	}
	alone := map[string]any{
		"type":       "object",
		"properties": map[string]any{name: property},
		"required":   []any{name},
	}
	for _, key := range []string{"$schema", "$defs", "definitions"} {
		if v, ok := schema[key]; ok {
			alone[key] = v
		}
	}
	encoded, err = json.Marshal(alone)
	if err != nil {
		return err.Error()
	}
	argumentType, err := messagetype.MessageTypeFromRawJSONSchema(encoded)
	if err != nil {
		return "the tool's schema for it can't be read: " + err.Error()
	}
	given, err := callInput(map[string]any{name: value})
	if err != nil {
		return err.Error()
	}
	if err := argumentType.Validate(given); err != nil {
		shown, _ := json.Marshal(value)
		return fmt.Sprintf("the tool doesn't take %s: %v", shown, err)
	}
	return ""
}

// record gives decision to recorder. A decision that can't be recorded still
// holds, so the failure is only logged.
func record(ctx context.Context, recorder DecisionRecorder, decision *Decision) {
	if err := recorder.RecordDecision(ctx, decision); err != nil {
		log.LogAttrs(ctx, slog.LevelError, "error recording boundary decision", slog.String("decision_id", decision.ID), slog.Any("error", err))
	}
}
