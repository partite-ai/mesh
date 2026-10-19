package boundary_test

import (
	"context"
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

func mustParse(t *testing.T, document string) *boundary.Boundary {
	t.Helper()
	parsed, err := boundary.Parse("b", document)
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
	return boundary.NewConversationScope([]*boundary.Boundary{mustParse(t, document)}, boundary.Mesh{ID: "m1"}, nil, conversation, decisions), decisions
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
    action: context.inject
    match: injection.name == "refunds"
    when: '"portal" in conversation.tags["source"]'
    effect: deny
  - name: no-internal-tasks
    action: context.inject
    match: injection.kind == "task" && injection.task.name.startsWith("internal_")
    effect: deny
`)
	skills := []skill.Skill{{ID: "s1", Name: "refunds", Description: "Refunds."}, {ID: "s2", Name: "billing", Description: "Billing."}}
	provider := scope.ContextProvider(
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
	c, err := (&boundary.ConversationScope{}).ContextProvider(lookup).PrepareAgentContext(context.Background(), testConversation{}, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if got := toolNames(t, c); !slices.Equal(got, []string{"lookup"}) {
		t.Errorf("tools = %v", got)
	}

	var none *boundary.ConversationScope
	if _, err := none.ContextProvider(lookup).PrepareAgentContext(context.Background(), testConversation{}, "r1"); err == nil {
		t.Error("a step ran with no scope")
	}
	if _, err := none.ToolExecutor(&countingExecutor{}, describers).PrepareToolRequest(context.Background(), &externaltool.CallRequest{Conversation: testConversation{}}); err == nil {
		t.Error("a call was made with no scope")
	}
}

// describers say what the tests' tool URLs call: an mcp:// URL is an MCP
// tool, named by its path.
var describers = map[string]boundary.ToolDescriber{
	"mcp": func(toolURL *url.URL) (boundary.Tool, error) {
		return boundary.MCPTool{ConnectionID: toolURL.Host, Name: strings.TrimPrefix(toolURL.Path, "/")}.Tool(), nil
	},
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
    match: tool.name == "refund"
    when: arguments.amount > 100
    effect: deny
    message: Refunds over 100 need a person.
  - name: watch-refunds
    action: tool.call
    match: tool.name == "refund"
    when: arguments.amount > 50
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
