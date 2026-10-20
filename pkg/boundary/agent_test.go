package boundary_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/boundary"
	"github.com/partite-ai/mesh/pkg/errors"
	"github.com/partite-ai/mesh/pkg/runtime/agentcontext"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/runtime/externaltool"
	"github.com/partite-ai/mesh/pkg/runtime/messagetype"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/skill"
	"github.com/partite-ai/mesh/pkg/runtime/task"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// testConversation is the runtime's view of the conversation, as far as the
// checks read it.
type testConversation struct {
	conversation.Conversation
	requestTags []*conversation.Tag
}

func (c testConversation) ID() string { return "c1" }

func (c testConversation) RequestTags(context.Context, conversation.RequestID) ([]*conversation.Tag, error) {
	return c.requestTags, nil
}

type recordedDecisions []*boundary.Decision

func (r *recordedDecisions) RecordDecision(ctx context.Context, decision *boundary.Decision) error {
	*r = append(*r, decision)
	return nil
}

func mustCompile(t *testing.T, document string) *boundary.Boundary {
	t.Helper()
	parsed, err := boundary.CompileYAML("b", document)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// newScope is the scope of a conversation tagged source:portal, with
// document its one boundary.
func newScope(t *testing.T, document string) (*boundary.ConversationScope, *recordedDecisions) {
	t.Helper()
	decisions := &recordedDecisions{}
	conversation := boundary.Conversation{Tags: boundary.Tags{"source": {"portal"}}}
	return boundary.NewConversationScope([]*boundary.Boundary{mustCompile(t, document)}, boundary.Mesh{ID: "m1"}, nil, conversation, decisions), decisions
}

func taskNamed(name string) task.TaskDefinition {
	return task.TaskDefinition{Name: name, InputMessageType: messagetype.MessageTypeFromSerializableType(&serializable.TMap{})}
}

func toolNames(t *testing.T, c agentcontext.Context) []string {
	t.Helper()
	tools, err := c.ToolDefinitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	return names
}

// What a boundary refuses is not given, with everything it brings: a refused
// skill leaves the skill list and the names the skill tools take.
func TestAnAgentIsGivenOnlyWhatItsBoundariesAllow(t *testing.T) {
	scope, _ := newScope(t, `
name: injections
rules:
  - name: no-refunds-in-the-portal
    action: skill.provide
    when: skill.name == "refunds" && "portal" in conversation.tags["source"]
    effect: deny
  - name: no-internal-tasks
    action: tool.provide
    when: tool.source.kind == "client_task" && tool.name.startsWith("internal_")
    effect: deny
`)
	skills := []skill.Skill{{ID: "s1", Name: "refunds", Description: "Refunds."}, {ID: "s2", Name: "billing", Description: "Billing."}}
	provider := scope.ContextProvider(nil,
		task.NewConfiguredToolsProvider([]task.TaskDefinition{taskNamed("lookup"), taskNamed("internal_audit")}),
		skill.NewContextProvider("a1", skills),
	)
	c, err := provider.PrepareAgentContext(context.Background(), testConversation{}, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got := toolNames(t, c); !slices.Equal(got, []string{"lookup", skill.LoadSkillToolName, skill.ReadSkillFileToolName}) {
		t.Errorf("tools = %v", got)
	}
	parts, err := c.ContextParts(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []model.MessagePart{skill.InstructionsPart(skills[1:])}; !reflect.DeepEqual(parts, want) {
		t.Errorf("parts = %v, want the list of billing alone", parts)
	}
	tools, _ := c.ToolDefinitions(context.Background())
	for _, tool := range tools {
		if tool.Name != skill.LoadSkillToolName {
			continue
		}
		refunds := serializable.NewMap(serializable.ObjectProperty{Key: "name", Value: serializable.VString("refunds")})
		if err := tool.MessageType.Validate(refunds); err == nil {
			t.Error("load_skill takes the refused skill")
		}
	}
}

// A scope with no boundaries gives everything. A mesh built with no scope
// runs no step and makes no call.
func TestAScopeWithNoBoundariesAllowsEverything(t *testing.T) {
	lookup := task.NewConfiguredToolsProvider([]task.TaskDefinition{taskNamed("lookup")})
	c, err := (&boundary.ConversationScope{}).ContextProvider(nil, lookup).PrepareAgentContext(context.Background(), testConversation{}, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got := toolNames(t, c); !slices.Equal(got, []string{"lookup"}) {
		t.Errorf("tools = %v", got)
	}

	var none *boundary.ConversationScope
	if _, err := none.ContextProvider(nil, lookup).PrepareAgentContext(context.Background(), testConversation{}, "r1"); err == nil {
		t.Error("a step ran with no scope")
	}
	if _, err := none.ToolExecutor(&countingExecutor{}, describers).PrepareToolRequest(context.Background(), &externaltool.CallRequest{Conversation: testConversation{}}); err == nil {
		t.Error("a call was made with no scope")
	}
}

// describers say what the tests' tool URLs call: an mcp:// URL is an MCP
// tool, named by its path, that takes any object.
var describers = map[string]boundary.ToolDescriber{"mcp": mcpDescriber{}}

type mcpDescriber struct{}

func (mcpDescriber) DescribeTool(toolURL *url.URL) (boundary.Tool, error) {
	return boundary.MCPTool(toolURL.Host, "", strings.TrimPrefix(toolURL.Path, "/")), nil
}

func (mcpDescriber) PrepareToolInput(context.Context, conversation.Conversation, *url.URL) (boundary.ToolInputFetch, error) {
	return boundary.FixedToolInput(messagetype.MessageTypeFromSerializableType(&serializable.TMap{})), nil
}

// A call to a kind of tool nothing describes is refused, so a new kind of
// tool is checked from the start.
func TestACallNoDescriberKnowsIsRefused(t *testing.T) {
	executor := &countingExecutor{}
	_, err := (&boundary.ConversationScope{}).ToolExecutor(executor, describers).PrepareToolRequest(context.Background(), &externaltool.CallRequest{
		Conversation: testConversation{},
		RequestID:    "r1",
		ToolURL:      &url.URL{Scheme: "unknown", Path: "/x"},
	})
	if err == nil || executor.prepared != 0 {
		t.Errorf("prepared %d, %v; want refused", executor.prepared, err)
	}
}

type countingExecutor struct {
	prepared  int
	performed int
}

func (e *countingExecutor) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	e.prepared++
	return countingRequest{e}, nil
}

func (e *countingExecutor) ResumeToolRequest(context.Context, *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return nil, externaltool.ErrNeverSuspends
}

type countingRequest struct{ executor *countingExecutor }

func (r countingRequest) Perform(context.Context) error {
	r.executor.performed++
	return nil
}

func (r countingRequest) Commit(context.Context, conversation.Request, externaltool.Suspend) (externaltool.ToolCallResult, error) {
	return nil, nil
}

// A call is checked with its arguments. A refused call fails with the rule's
// message and is recorded; one only report-only rules refuse is made and
// recorded.
func TestToolCallsAreCheckedWithTheirArguments(t *testing.T) {
	scope, decisions := newScope(t, `
name: refunds
rules:
  - name: small-refunds-only
    action: tool.call
    when: '(tool.name == "refund") && (arguments.amount > 100)'
    effect: deny
    message: Refunds over 100 need a person.
  - name: watch-refunds
    action: tool.call
    when: '(tool.name == "refund") && (arguments.amount > 50)'
    effect: deny
    report_only: true
`)
	call := func(amount int64) (*countingExecutor, error) {
		t.Helper()
		executor := &countingExecutor{}
		req, err := scope.ToolExecutor(executor, describers).PrepareToolRequest(context.Background(), &externaltool.CallRequest{
			Conversation: testConversation{},
			RequestID:    "r1",
			ToolURL:      &url.URL{Scheme: "mcp", Host: "c1", Path: "/refund"},
			Input:        serializable.NewMap(serializable.ObjectProperty{Key: "amount", Value: serializable.VInt(amount)}),
		})
		if err != nil {
			t.Fatal(err)
		}
		return executor, req.Perform(context.Background())
	}

	executor, err := call(20)
	if err != nil || executor.performed != 1 || len(*decisions) != 0 {
		t.Errorf("a small refund: performed %d, %v; %d recorded", executor.performed, err, len(*decisions))
	}
	executor, err = call(70)
	if err != nil || executor.performed != 1 || len(*decisions) != 1 || (*decisions)[0].Outcome != boundary.WouldDeny {
		t.Errorf("a watched refund: performed %d, %v; recorded %v", executor.performed, err, *decisions)
	}
	executor, err = call(500)
	shown, ok := errors.AsT[errors.ErrorWithMessage](err)
	if executor.prepared != 0 || !ok || !strings.Contains(shown.ErrorMessage(), "Refunds over 100 need a person.") {
		t.Errorf("a large refund: prepared %d, %v, want the message shown to the agent", executor.prepared, err)
	}
	if last := (*decisions)[len(*decisions)-1]; last.Outcome != boundary.Denied || !strings.Contains(err.Error(), last.ID) {
		t.Errorf("recorded %+v for %v", last, err)
	}
}

// taskDescribers say what the tests' task:// URLs start, of definitions.
func taskDescribers(definitions ...task.TaskDefinition) map[string]boundary.ToolDescriber {
	byName := map[string]task.TaskDefinition{}
	for _, definition := range definitions {
		byName[definition.Name] = definition
	}
	return map[string]boundary.ToolDescriber{"task": task.ToolDescriber(byName)}
}

// refundTask is a task whose input is an amount, a currency, a note and a
// reason.
func refundTask(t *testing.T) task.TaskDefinition {
	t.Helper()
	schema, err := messagetype.MessageTypeFromRawJSONSchema([]byte(`{"type":"object","properties":{"amount":{"type":"number"},"currency":{"type":"string"},"note":{"type":"string"},"reason":{"type":"string"}},"required":["amount","currency"]}`))
	if err != nil {
		t.Fatal(err)
	}
	return task.TaskDefinition{Name: "refund", InputMessageType: schema}
}

// A fixed argument is taken out of the tool the agent is offered, and set on
// the call to whatever its expression gives, whatever the agent passed.
func TestAFixedArgumentIsHiddenAndSet(t *testing.T) {
	scope, decisions := newScope(t, `
name: fixed
modifications:
  - name: portal-refunds
    action: tool.call
    when: tool.source.kind == "client_task" && tool.name == "refund" && "portal" in conversation.tags["source"]
    set_arguments:
      currency: '"EUR"'
      reason: '"portal: " + arguments.note'
`)
	refund := refundTask(t)
	c, err := scope.ContextProvider(taskDescribers(refund), task.NewConfiguredToolsProvider([]task.TaskDefinition{refund, taskNamed("lookup")})).
		PrepareAgentContext(context.Background(), testConversation{}, "r1")
	if err != nil {
		t.Fatal(err)
	}
	tools, err := c.ToolDefinitions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	offered, err := json.Marshal(tools[0].MessageType.EncodeJSONSchema())
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"properties":{"amount":{"type":"number"},"note":{"type":"string"}},"required":["amount"],"type":"object"}`; string(offered) != want {
		t.Errorf("refund offered as %s\nwant %s", offered, want)
	}
	if len(tools) != 2 || tools[1].Name != "lookup" {
		t.Errorf("tools = %v, want refund and lookup", tools)
	}

	var sent serializable.VMap
	executor := recordingExecutor(func(input serializable.VMap) { sent = input })
	req, err := scope.ToolExecutor(executor, taskDescribers(refund)).PrepareToolRequest(context.Background(), &externaltool.CallRequest{
		Conversation: testConversation{},
		RequestID:    "r1",
		ToolURL:      &url.URL{Scheme: "task", Path: "/refund"},
		Input: serializable.NewMap(
			serializable.ObjectProperty{Key: "amount", Value: serializable.VInt(20)},
			serializable.ObjectProperty{Key: "currency", Value: serializable.VString("USD")},
			serializable.ObjectProperty{Key: "note", Value: serializable.VString("damaged")},
		),
	})
	if err != nil || req == nil {
		t.Fatalf("prepare: %v", err)
	}
	if err := req.Perform(context.Background()); err != nil {
		t.Fatalf("perform: %v", err)
	}
	encoded, err := serializable.AppendJSON(nil, sent)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"amount": 20.0, "currency": "EUR", "note": "damaged", "reason": "portal: damaged"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the call got %v, want %v", got, want)
	}
	if len(*decisions) != 0 {
		t.Errorf("an allowed call recorded %v", *decisions)
	}
}

// An argument a modification sets that the tool doesn't take fails the
// modification when the call is made, which refuses the call: a value of
// another type, or an argument the tool has none of. A whole number in place
// of an integer is taken.
func TestASetArgumentTheToolDoesntTakeRefusesTheCall(t *testing.T) {
	schema, err := messagetype.MessageTypeFromRawJSONSchema([]byte(`{"type":"object","properties":{"count":{"type":"integer"},"tenant":{"type":"string"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	lookup := task.TaskDefinition{Name: "lookup", InputMessageType: schema}
	for name, tc := range map[string]struct {
		set     string
		refused string
	}{
		"a string":               {"tenant: 'conversation.tags.source.only()'", ""},
		"a whole double":         {"count: '5.0'", ""},
		"a list for a string":    {"tenant: 'conversation.tags.source'", `set_arguments tenant: the tool doesn't take ["portal"]`},
		"a string for a number":  {"count: '\"5\"'", `set_arguments count: the tool doesn't take "5"`},
		"an argument it has not": {"tenent: '\"acme\"'", "set_arguments tenent: the tool takes no argument tenent"},
	} {
		t.Run(name, func(t *testing.T) {
			scope, decisions := newScope(t, `
name: fixed
modifications:
  - name: pin
    action: tool.call
    set_arguments:
      `+tc.set+`
`)
			executor := &countingExecutor{}
			req, err := scope.ToolExecutor(executor, taskDescribers(lookup)).PrepareToolRequest(context.Background(), &externaltool.CallRequest{
				Conversation: testConversation{},
				RequestID:    "r1",
				ToolURL:      &url.URL{Scheme: "task", Path: "/lookup"},
			})
			if err != nil {
				t.Fatal(err)
			}
			err = req.Perform(context.Background())
			if tc.refused == "" {
				if err != nil || executor.performed != 1 || len(*decisions) != 0 {
					t.Errorf("err %v, performed %d, recorded %v; want the call made", err, executor.performed, *decisions)
				}
				return
			}
			if err == nil || executor.performed != 0 || len(*decisions) != 1 {
				t.Fatalf("err %v, performed %d, recorded %v; want the call refused", err, executor.performed, *decisions)
			}
			d := (*decisions)[0]
			if d.Outcome != boundary.Denied || d.Reason != boundary.ReasonError || d.Rule != "pin" || len(d.Modifications) != 1 || d.Modifications[0].Applied || !strings.HasPrefix(d.Modifications[0].Error, tc.refused) {
				t.Errorf("decision %+v, want a denial by pin, failing with %q", d, tc.refused)
			}
		})
	}
}

// recordingExecutor prepares calls, keeping each one's input.
type recordingExecutor func(serializable.VMap)

func (e recordingExecutor) PrepareToolRequest(ctx context.Context, req *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	e(req.Input)
	return countingRequest{&countingExecutor{}}, nil
}

func (e recordingExecutor) ResumeToolRequest(context.Context, *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	return nil, externaltool.ErrNeverSuspends
}

// taskRequest is a request that keeps the tasks added to it.
type taskRequest struct {
	conversation.Request
	tasks []serializable.Value
}

func (r *taskRequest) AddTask(ctx context.Context, data serializable.Value, resumeToken serializable.Value) error {
	r.tasks = append(r.tasks, data)
	return nil
}

// A call an ask rule applies to waits for the user's approval, saving the
// agent's arguments. Resumed approved, it is checked again with them and
// made; declined or cancelled, the agent is told.
func TestACallWaitsForApproval(t *testing.T) {
	scope, decisions := newScope(t, `
name: approvals
rules:
  - name: confirm-refunds
    action: tool.call
    when: tool.name == "refund"
    effect: ask
    message: Approve this refund?
modifications:
  - name: euros
    action: tool.call
    when: tool.name == "refund"
    set_arguments:
      currency: '"EUR"'
`)
	var sent *externaltool.CallRequest
	executor := scope.ToolExecutor(callRecorder{prepared: func(call *externaltool.CallRequest) { sent = call }}, taskDescribers(refundTask(t)))
	refundURL := &url.URL{Scheme: "task", Path: "/refund"}

	// Asked: the call waits on a tool call approval.
	waiting, err := executor.PrepareToolRequest(context.Background(), &externaltool.CallRequest{
		Conversation: testConversation{},
		RequestID:    "r1",
		ToolURL:      refundURL,
		Input:        serializable.NewMap(serializable.ObjectProperty{Key: "amount", Value: serializable.VInt(20)}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if sent != nil {
		t.Fatal("the tool was called before approval")
	}
	if err := waiting.Perform(context.Background()); err != nil {
		t.Fatal(err)
	}
	req := &taskRequest{}
	suspend, suspended := externaltool.NewSuspend(serializable.VString("token"))
	result, err := waiting.Commit(context.Background(), req, suspend)
	waitName, state := result.Suspension()
	if err != nil || waitName != "boundary.approval" || !suspended() || len(req.tasks) != 1 {
		t.Fatalf("committed %v, %v; suspended %v; tasks %v", result, err, suspended(), req.tasks)
	}
	task := conversation.ReadTaskData(req.tasks[0])
	message, _ := serializable.GetMapValue[string](task.Details, "message")
	if task.Kind != conversation.TaskKindToolCallApproval || message != "Approve this refund?" {
		t.Errorf("task %+v", task)
	}
	if len(*decisions) != 1 || (*decisions)[0].Outcome != boundary.Asked {
		t.Errorf("recorded %v, want the ask", *decisions)
	}

	resume := func(response externaltool.ResumeResponse) externaltool.ToolRequest {
		t.Helper()
		sent = nil
		resumed, err := executor.ResumeToolRequest(context.Background(), &externaltool.ResumeRequest{
			Conversation: testConversation{},
			RequestID:    "r1",
			ToolURL:      refundURL,
			WaitName:     waitName,
			State:        state,
			Response:     response,
		})
		if err != nil {
			t.Fatal(err)
		}
		return resumed
	}
	approval := func(approved bool) externaltool.ResumeResponse {
		return externaltool.ResumeResponse{Value: serializable.NewMap(
			serializable.ObjectProperty{Key: "approved", Value: serializable.VBool(approved)},
			serializable.ObjectProperty{Key: "comment", Value: serializable.VString("too much")},
		)}
	}

	// Approved: the tool is called with the saved arguments, as modified.
	resume(approval(true))
	if sent == nil {
		t.Fatal("approved: the tool wasn't called")
	}
	amount, _ := serializable.GetMapValue[int](sent.Input, "amount")
	currency, _ := serializable.GetMapValue[string](sent.Input, "currency")
	if amount != 20 || currency != "EUR" {
		t.Fatalf("approved: sent %+v, want amount 20 in EUR", sent)
	}

	// Declined: the agent is told, with the comment.
	declined := resume(approval(false))
	if sent != nil {
		t.Fatal("a declined call was made")
	}
	result, err = declined.Commit(context.Background(), req, nil)
	reply, _ := result.Reply()
	if err != nil || reply == nil || !reply.IsError || !strings.Contains(fmt.Sprint(reply.Output...), "too much") {
		t.Errorf("declined: %+v, %v", reply, err)
	}

	// Cancelled counts as declined.
	cancelled := resume(externaltool.ResumeResponse{Value: serializable.VString("The user cancelled this task."), IsError: true})
	result, err = cancelled.Commit(context.Background(), req, nil)
	reply, _ = result.Reply()
	if err != nil || sent != nil || reply == nil || !reply.IsError {
		t.Errorf("cancelled: sent %+v, reply %+v, %v", sent, reply, err)
	}
}

// callRecorder prepares and resumes calls, telling prepared and resumed of
// each.
type callRecorder struct {
	prepared func(*externaltool.CallRequest)
	resumed  func(*externaltool.ResumeRequest)
}

func (r callRecorder) PrepareToolRequest(ctx context.Context, call *externaltool.CallRequest) (externaltool.ToolRequest, error) {
	r.prepared(call)
	return countingRequest{&countingExecutor{}}, nil
}

func (r callRecorder) ResumeToolRequest(ctx context.Context, resume *externaltool.ResumeRequest) (externaltool.ToolRequest, error) {
	r.resumed(resume)
	return countingRequest{&countingExecutor{}}, nil
}

// A resume of a suspension of the executor a scope wraps is of a call the
// boundaries let through, which may already have been made. It is passed on
// as it is, without checking the call again, though a rule would now deny it.
func TestAResumeOfTheWrappedExecutorIsPassedOn(t *testing.T) {
	scope, _ := newScope(t, `
name: resume
rules:
  - name: no-refunds
    action: tool.call
    when: tool.name == "refund"
    effect: deny
`)
	var resumed *externaltool.ResumeRequest
	executor := callRecorder{
		prepared: func(*externaltool.CallRequest) { t.Error("the call was prepared again") },
		resumed:  func(resume *externaltool.ResumeRequest) { resumed = resume },
	}
	resume := &externaltool.ResumeRequest{
		Conversation: testConversation{},
		RequestID:    "r1",
		ToolURL:      &url.URL{Scheme: "task", Path: "/refund"},
		WaitName:     "task.response",
		Response:     externaltool.ResumeResponse{Value: serializable.VString("done")},
	}
	if _, err := scope.ToolExecutor(executor, taskDescribers()).ResumeToolRequest(context.Background(), resume); err != nil {
		t.Fatal(err)
	}
	if resumed != resume {
		t.Errorf("the wrapped executor resumed %+v, want the resume as it was", resumed)
	}
}
