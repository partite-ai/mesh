package boundary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
)

// parsed counts the boundaries tests compile, so each gets its own ID.
var parsed int

func mustCompile(t *testing.T, source string) *Boundary {
	t.Helper()
	parsed++
	boundary, err := CompileYAML(fmt.Sprintf("b%d", parsed), source)
	if err != nil {
		t.Fatal(err)
	}
	return boundary
}

const supportPortal = `
name: support-portal
rules:
  - name: support-meshes-only
    action: conversation.create
    effect: deny
    when: '!("support" in mesh.tags["team"])'
    message: Only support meshes can be used here.
  - name: no-internal-tags
    action: conversation.create
    effect: deny
    when: conversation.tags.exists(t, t.startsWith("internal."))
    message: Tags starting with internal. are reserved.
  - name: admin-report-admins-only
    action: request.create
    effect: deny
    when: '(intent.name == "admin_report") && (!("admin" in caller.claims.roles))'
    message: Only admins can run the admin report.
`

func TestCompileReportsEveryProblem(t *testing.T) {
	_, err := CompileYAML("b", `
rules:
  - name: a
    action: nothing.done
    effect: deny
  - name: a
    action: conversation.create
    effect: deny
    when: mesh.nmae == "x"
  - name: b
    action: conversation.create
    effect: deny
    when: conversation.tags
modifications:
  - name: m
`)
	var parseErr *DefinitionError
	if !errors.As(err, &parseErr) {
		t.Fatalf("err = %v, want a DefinitionError", err)
	}
	for _, want := range []string{
		"name is required",
		`modification "m": action must be conversation.create, request.create or tool.call`,
		`rule "a": action must be one of conversation.create, request.create, skill.provide, tool.provide, memory_search.provide, conversation_history.provide, tool.call`,
		`rule "a": another rule has this name`,
		`rule "a": when: 1:5: undefined field 'nmae'`,
		`rule "b": when: must be true or false`,
	} {
		if !slices.ContainsFunc(parseErr.Problems, func(p string) bool { return strings.HasPrefix(p, want) }) {
			t.Errorf("problems %q lack %q", parseErr.Problems, want)
		}
	}
}

func TestEffectMustBeDeny(t *testing.T) {
	for _, effect := range []string{"allow", ""} {
		source := "name: x\nrules:\n  - name: a\n    action: request.create\n"
		if effect != "" {
			source += "    effect: " + effect + "\n"
		}
		_, err := CompileYAML("b", source)
		if err == nil || !strings.Contains(err.Error(), "effect must be deny") {
			t.Errorf("effect %q: err = %v, want effect must be deny", effect, err)
		}
	}
}

// An action made through the API can be checked against its caller.
func TestAWhenCanReadTheCaller(t *testing.T) {
	for _, action := range []string{"conversation.create", "request.create"} {
		if _, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: "+action+"\n    effect: deny\n    when: caller.kind == 'api_key'\n"); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
}

// What an agent is provided, and its tool calls, happen in the background,
// where there is no caller.
func TestBackgroundActionsCannotReadTheCaller(t *testing.T) {
	for _, action := range []string{"skill.provide", "tool.provide", "memory_search.provide", "conversation_history.provide", "tool.call"} {
		_, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: "+action+"\n    effect: deny\n    when: caller.kind == 'api_key'\n")
		if err == nil || !strings.Contains(err.Error(), "undeclared reference to 'caller'") {
			t.Errorf("%s: err = %v, want caller undeclared", action, err)
		}
	}
}

// The route is how a user calls in, so only the actions a user calls can read
// it.
func TestOnlyActionsAUserCallsCanReadTheRoute(t *testing.T) {
	for _, action := range []string{"conversation.create", "request.create"} {
		if _, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: "+action+"\n    effect: deny\n    when: route == null\n"); err != nil {
			t.Errorf("%s: %v", action, err)
		}
	}
	for _, action := range []string{"skill.provide", "tool.provide", "memory_search.provide", "conversation_history.provide", "tool.call"} {
		_, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: "+action+"\n    effect: deny\n    when: route == null\n")
		if err == nil || !strings.Contains(err.Error(), "undeclared reference to 'route'") {
			t.Errorf("%s: err = %v, want route undeclared", action, err)
		}
	}
}

// scenario is an action and what its check is given.
type scenario struct {
	Action       Action
	Mesh         Mesh
	Intent       Intent
	Conversation Conversation
	Request      Request
	Caller       Caller
	Provided     Provided
	Tool         Tool
	Arguments    map[string]any
}

// check runs the typed check for the scenario's action.
func (s *scenario) check(boundaries []*Boundary) *Decision {
	caller := NewCallerAttributes(s.Caller, "", nil)
	switch s.Action {
	case ConversationCreate:
		return CheckConversationCreate(context.Background(), boundaries, caller, s.Mesh, nil, s.Conversation)
	case RequestCreate:
		return CheckRequestCreate(context.Background(), boundaries, caller, s.Mesh, nil, s.Conversation, s.Intent.Name, s.Request)
	case ToolCall:
		return CheckToolCall(context.Background(), boundaries, s.Mesh, s.Conversation, s.Request, s.Tool, NewJSONObject(s.Arguments))
	}
	return CheckProvide(context.Background(), boundaries, s.Mesh, s.Conversation, s.Request, s.Provided)
}

func supportInput(action Action) *scenario {
	return &scenario{
		Action:       action,
		Mesh:         Mesh{ID: "m1", Name: "support", Tags: Tags{"team": {"support"}}},
		Intent:       Intent{Name: "chat"},
		Conversation: Conversation{Tags: Tags{}},
		Request:      Request{Tags: Tags{}},
		Caller:       Caller{Kind: CallerAccessPoint, AccessPointID: "ap1", Subject: "u1", Claims: map[string]any{"roles": []any{"agent"}}},
	}
}

func TestEvaluate(t *testing.T) {
	boundaries := []*Boundary{mustCompile(t, supportPortal)}

	for name, tc := range map[string]struct {
		change  func(*scenario)
		action  Action
		outcome Outcome
		reason  Reason
		message string
	}{
		"allowed": {
			action: ConversationCreate, outcome: Allowed,
		},
		"another team's mesh": {
			action:  ConversationCreate,
			change:  func(in *scenario) { in.Mesh.Tags["team"] = []string{"sales"} },
			outcome: Denied, reason: ReasonRule, message: "Only support meshes can be used here.",
		},
		"reserved tag": {
			action:  ConversationCreate,
			change:  func(in *scenario) { in.Conversation.Tags["internal.x"] = []string{"1"} },
			outcome: Denied, reason: ReasonRule, message: "Tags starting with internal. are reserved.",
		},
		"admin report by an agent": {
			action:  RequestCreate,
			change:  func(in *scenario) { in.Intent.Name = "admin_report" },
			outcome: Denied, reason: ReasonRule, message: "Only admins can run the admin report.",
		},
		"admin report by an admin": {
			action: RequestCreate,
			change: func(in *scenario) {
				in.Intent.Name = "admin_report"
				in.Caller.Claims["roles"] = []any{"admin"}
			},
			outcome: Allowed,
		},
		"admin report with no roles claim": {
			action: RequestCreate,
			change: func(in *scenario) {
				in.Intent.Name = "admin_report"
				delete(in.Caller.Claims, "roles")
			},
			outcome: Denied, reason: ReasonError,
		},
	} {
		t.Run(name, func(t *testing.T) {
			input := supportInput(tc.action)
			if tc.change != nil {
				tc.change(input)
			}
			decision := input.check(boundaries)
			if decision.Outcome != tc.outcome || decision.Reason != tc.reason || decision.Message != tc.message {
				t.Errorf("decision = %s %s %q, want %s %s %q; rules %+v",
					decision.Outcome, decision.Reason, decision.Message, tc.outcome, tc.reason, tc.message, decision.Rules)
			}
		})
	}
}

func TestAnyEnforcedRuleRefuses(t *testing.T) {
	intentX := mustCompile(t, "name: guard\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    when: intent.name == 'x'\n")
	intentChat := mustCompile(t, "name: chat\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    when: intent.name == 'chat'\n")
	input := supportInput(RequestCreate)

	if d := input.check(nil); d.Outcome != Allowed {
		t.Errorf("no boundaries: %s, want allow", d.Outcome)
	}
	if d := input.check([]*Boundary{intentX}); d.Outcome != Allowed {
		t.Errorf("a rule that doesn't apply: %s, want allow", d.Outcome)
	}
	if d := input.check([]*Boundary{intentX, intentChat}); d.Outcome != Denied || d.Boundary != "chat" {
		t.Errorf("a rule in another boundary: %s by %q, want deny by chat", d.Outcome, d.Boundary)
	}
}

func TestReportOnly(t *testing.T) {
	reportOnlyRule := mustCompile(t, "name: guard\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    message: no\n    report_only: true\n")
	reportOnlyBoundary := mustCompile(t, "name: narrow\nreport_only: true\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    when: intent.name == 'chat'\n")
	enforced := mustCompile(t, "name: enforced\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    message: enforced\n")
	input := supportInput(RequestCreate)

	d := input.check([]*Boundary{reportOnlyRule})
	if d.Outcome != WouldDeny || d.Message != "no" || d.Refused() {
		t.Errorf("report-only rule: %s %q, want would_deny with its message", d.Outcome, d.Message)
	}
	d = input.check([]*Boundary{reportOnlyBoundary})
	if d.Outcome != WouldDeny || d.Boundary != "narrow" {
		t.Errorf("report-only boundary: %s by %q, want would_deny by narrow", d.Outcome, d.Boundary)
	}
	// An enforced rule wins over a report-only one that comes first.
	d = input.check([]*Boundary{reportOnlyRule, enforced})
	if d.Outcome != Denied || d.Message != "enforced" {
		t.Errorf("report-only beside enforced: %s %q, want deny with the enforced message", d.Outcome, d.Message)
	}
}

func TestFirstRefusalMessageWins(t *testing.T) {
	b := mustCompile(t, "name: b\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from b\n")
	a := mustCompile(t, "name: a\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from a\n")
	c := mustCompile(t, "name: c\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from c\n")
	if d := supportInput(RequestCreate).check([]*Boundary{c, b, a}); d.Message != "from a" || d.Boundary != "a" {
		t.Errorf("message = %q from %s, want the first boundary by name's", d.Message, d.Boundary)
	}
}

// A boundary attached to both a mesh and an access point is checked once.
func TestABoundaryGivenTwiceIsCheckedOnce(t *testing.T) {
	a, err := CompileYAML("bnd1", "name: a\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n")
	if err != nil {
		t.Fatal(err)
	}
	d := supportInput(RequestCreate).check([]*Boundary{a, a})
	if len(d.Boundaries) != 1 || len(d.Rules) != 1 {
		t.Errorf("checked %v with rules %+v, want a once", d.Boundaries, d.Rules)
	}
}

func TestListedIntentsChecksTheRequestThatWouldBeMade(t *testing.T) {
	boundary := mustCompile(t, `
name: tagged
rules:
  - name: tagged-requests-only
    action: request.create
    effect: deny
    when: request.tags["ticket"].size() == 0
  - name: no-test-tags
    action: request.create
    effect: deny
    when: '"test" in request.tags'
`)
	boundaries := []*Boundary{boundary}
	input := supportInput(RequestCreate)
	list := func(request Request) []string {
		return ListedIntents(t.Context(), boundaries, NewCallerAttributes(input.Caller, "", nil), input.Mesh, nil, input.Conversation, request, []string{"chat"})
	}
	if listed := list(Request{Tags: Tags{"ticket": {"T-1"}}}); !slices.Equal(listed, []string{"chat"}) {
		t.Errorf("with a ticket: listed %v, want chat", listed)
	}
	if listed := list(Request{Tags: Tags{}}); len(listed) != 0 {
		t.Errorf("without a ticket: listed %v, want nothing", listed)
	}
	if listed := list(Request{Tags: Tags{"ticket": {"T-1"}, "test": {"1"}}}); len(listed) != 0 {
		t.Errorf("with a test tag: listed %v, want nothing", listed)
	}
}

func TestAPIKeyCallersHaveEmptyClaimsAndAccessPoint(t *testing.T) {
	boundary := mustCompile(t, `
name: keys
rules:
  - name: keys-or-agents
    action: request.create
    effect: deny
    when: caller.kind != "api_key" && !(has(caller.claims.roles) && "agent" in caller.claims.roles)
  - name: not-from-access-point-x
    action: request.create
    effect: deny
    when: caller.access_point.id == "x" || caller.subject != ""
`)
	boundaries := []*Boundary{boundary}
	input := supportInput(RequestCreate)
	input.Caller = Caller{Kind: CallerAPIKey}
	if d := input.check(boundaries); d.Outcome != Allowed {
		t.Errorf("API key: %s, want allow; rules %+v", d.Outcome, d.Rules)
	}
}

func TestATagReadsAsItsValues(t *testing.T) {
	boundary := mustCompile(t, `
name: tags
rules:
  - name: support-only
    action: conversation.create
    effect: deny
    when: '!("support" in mesh.tags["team"])'
  - name: needs-a-ticket
    action: conversation.create
    effect: deny
    when: '!("ticket" in conversation.tags)'
`)
	boundaries := []*Boundary{boundary}
	input := supportInput(ConversationCreate)
	input.Mesh.Tags = Tags{}
	if d := input.check(boundaries); d.Rules[0].When != true || d.Rule != "support-only" {
		t.Errorf("untagged mesh: when %v, refused by %q; want true and support-only", d.Rules[0].When, d.Rule)
	}
	input.Mesh.Tags = Tags{"team": {"sales", "support"}}
	if d := input.check(boundaries); d.Rule != "needs-a-ticket" {
		t.Errorf("no ticket tag: refused by %q, want needs-a-ticket", d.Rule)
	}
	input.Conversation.Tags = Tags{"ticket": {"T-1"}}
	if d := input.check(boundaries); d.Outcome != Allowed {
		t.Errorf("with a ticket: %s, want allow; rules %+v", d.Outcome, d.Rules)
	}
}

func TestListedIntents(t *testing.T) {
	boundaries := []*Boundary{mustCompile(t, supportPortal)}
	input := supportInput(RequestCreate)
	listed := ListedIntents(t.Context(), boundaries, NewCallerAttributes(input.Caller, "", nil), input.Mesh, nil, input.Conversation, Request{Tags: Tags{}}, []string{"chat", "admin_report"})
	if !slices.Equal(listed, []string{"chat"}) {
		t.Errorf("listed %v, want only chat for an agent", listed)
	}
}

// What an agent could be provided is checked by the action of its kind, which
// reads it by its variable.
func TestProvideRulesReadWhatIsProvided(t *testing.T) {
	boundary := mustCompile(t, `
name: provided
rules:
  - name: no-internal-tools
    action: tool.provide
    when: tool.name.startsWith("internal_")
    effect: deny
  - name: no-refund-skill-in-the-portal
    action: skill.provide
    when: skill.name == "refunds" && "portal" in conversation.tags["source"]
    effect: deny
  - name: no-billing-memory
    action: memory_search.provide
    when: memory_search.profile.name == "billing"
    effect: deny
  - name: no-history-from-billing
    action: conversation_history.provide
    when: conversation_history.profile.name == "billing"
    effect: deny
  - name: no-crm-connection
    action: tool.provide
    when: tool.source.kind == "mcp" && tool.source.name == "crm"
    effect: deny
  - name: no-memory-writes
    action: tool.provide
    when: tool.source.kind == "memory" && tool.memory.operation == "write"
    effect: deny
`)
	if len(boundary.Warnings) != 0 {
		t.Errorf("warnings = %q", boundary.Warnings)
	}
	boundaries := []*Boundary{boundary}
	input := supportInput(ToolProvide)
	input.Conversation.Tags = Tags{"source": {"portal"}}
	billing := MemoryProfile{ID: "p1", Name: "billing"}
	for name, tc := range map[string]struct {
		provided Provided
		refused  bool
	}{
		"an internal MCP tool":      {MCPTool("c1", "docs", "internal_lookup"), true},
		"an internal particle tool": {ParticleTool("p1", "audit", "internal_audit"), true},
		"a tool of the crm":         {MCPTool("c2", "crm", "lookup"), true},
		"a tool of the docs":        {MCPTool("c1", "docs", "lookup"), false},
		"the refunds skill":         {Skill{ID: "s2", Name: "refunds"}, true},
		"another skill":             {Skill{ID: "s3", Name: "billing"}, false},
		"a billing memory search":   {MemorySearch{Name: "recent", Profile: billing}, true},
		"another memory search":     {MemorySearch{Name: "recent", Profile: MemoryProfile{ID: "p2", Name: "support"}}, false},
		"the history from billing":  {ConversationHistory{Profile: billing}, true},
		"a memory query tool":       {MemoryTool(&billing, MemoryOperationQuery, "recall"), false},
		"a memory write tool":       {MemoryTool(&billing, MemoryOperationWrite, "remember"), true},
		"a client task":             {ClientTaskTool("refunds"), false},
		"read_resource":             {ResourceReaderTool(), false},
	} {
		t.Run(name, func(t *testing.T) {
			input.Provided = tc.provided
			if d := input.check(boundaries); d.Refused() != tc.refused {
				t.Errorf("refused = %v, want %v; rules %+v", d.Refused(), tc.refused, d.Rules)
			}
		})
	}
}

func TestToolCallRulesReadTheArguments(t *testing.T) {
	boundary := mustCompile(t, `
name: refunds
rules:
  - name: small-refunds-only
    action: tool.call
    when: tool.source.kind == "mcp" && tool.source.id == "c1" && tool.name == "refund" && (!has(arguments.amount) || arguments.amount > 100)
    effect: deny
    message: Refunds over 100 need a person.
`)
	boundaries := []*Boundary{boundary}
	input := supportInput(ToolCall)
	input.Tool = MCPTool("c1", "billing", "refund")
	for name, tc := range map[string]struct {
		arguments map[string]any
		refused   bool
	}{
		"a small refund":    {map[string]any{"amount": 20.0}, false},
		"a large refund":    {map[string]any{"amount": 500.0}, true},
		"with no amount":    {map[string]any{}, true},
		"with no arguments": {nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			input.Arguments = tc.arguments
			d := input.check(boundaries)
			if d.Refused() != tc.refused {
				t.Errorf("refused = %v, want %v; rules %+v", d.Refused(), tc.refused, d.Rules)
			}
			if _, err := json.Marshal(d); err != nil {
				t.Errorf("the decision doesn't encode: %v", err)
			}
		})
	}
}

// Every tool has its source set, and only a memory tool has memory set.
func TestEveryToolHasASource(t *testing.T) {
	profile := MemoryProfile{ID: "m1", Name: "billing"}
	for _, tc := range []struct {
		tool   Tool
		source ToolSource
		memory *MemoryToolDetails
	}{
		{MCPTool("c1", "docs", "search"), ToolSource{Kind: ToolSourceMCP, ID: "c1", Name: "docs"}, nil},
		{ParticleTool("p1", "audit", "search"), ToolSource{Kind: ToolSourceParticle, ID: "p1", Name: "audit"}, nil},
		{ClientTaskTool("search"), ToolSource{Kind: ToolSourceClientTask}, nil},
		{SkillTool("search"), ToolSource{Kind: ToolSourceSkill}, nil},
		{MemoryTool(&profile, MemoryOperationQuery, "search"), ToolSource{Kind: ToolSourceMemory, ID: "m1", Name: "billing"}, &MemoryToolDetails{Operation: "query"}},
		{MemoryTool(nil, MemoryOperationExpand, "search"), ToolSource{Kind: ToolSourceMemory}, &MemoryToolDetails{Operation: "expand"}},
	} {
		if tc.tool.Name != "search" || tc.tool.Source != tc.source || (tc.tool.Memory == nil) != (tc.memory == nil) || (tc.memory != nil && *tc.tool.Memory != *tc.memory) {
			t.Errorf("%+v, want the name search, source %+v and memory %+v", tc.tool, tc.source, tc.memory)
		}
	}
	if r := ResourceReaderTool(); r.Source.Kind != ToolSourceResourceReader || r.Name != "read_resource" {
		t.Errorf("%+v", r)
	}
}

func TestCallerReadsTheAccessPointTagsGiven(t *testing.T) {
	boundary := mustCompile(t, `
name: tiers
rules:
  - name: free-tier
    action: request.create
    when: '"free" in caller.access_point.tags["tier"]'
    effect: deny
`)
	boundaries := []*Boundary{boundary}
	caller := Caller{Kind: CallerAccessPoint, AccessPointID: "ap1"}
	check := func(tags []*common.Tag) *Decision {
		return CheckRequestCreate(context.Background(), boundaries, NewCallerAttributes(caller, caller.AccessPointID, tags), Mesh{}, nil, Conversation{}, "chat", Request{})
	}
	if d := check([]*common.Tag{{Name: "tier", Value: "free"}}); !d.Refused() {
		t.Errorf("free tier: %s, want deny", d.Outcome)
	}
	if d := check(nil); d.Refused() {
		t.Errorf("no tags: %s, want allow", d.Outcome)
	}
}

const portalTags = `
name: portal
modifications:
  - name: stamp-team
    action: conversation.create
    when: has(caller.claims.team)
    set_tags:
      team: caller.claims.team
      source: 'conversation.tags["source"] + ["portal"]'
      internal.via: '"portal"'
      debug: '[]'
  - name: stamp-roles
    action: request.create
    set_tags:
      role: 'has(caller.claims.roles) ? caller.claims.roles : []'
rules:
  - name: no-internal-tags
    action: conversation.create
    when: conversation.tags.exists(t, t.startsWith("internal."))
    effect: deny
`

// Modifications set the tags of what is created once the rules allowed it.
// The rules judge what the caller gave, so a tag the system boundaries is never
// refused.
func TestModificationsSetTagsAfterTheRules(t *testing.T) {
	boundaries := []*Boundary{mustCompile(t, portalTags)}
	input := supportInput(ConversationCreate)
	input.Conversation.Tags = Tags{"team": {"support"}, "source": {"web"}, "debug": {"1"}}
	input.Caller.Claims["team"] = "sales"

	d := input.check(boundaries)
	if d.Outcome != Allowed {
		t.Fatalf("decision %s by %q, want allow", d.Outcome, d.Rule)
	}
	if want := (Tags{"team": {"sales"}, "source": {"web", "portal"}, "internal.via": {"portal"}}); !reflect.DeepEqual(d.Tags, want) {
		t.Errorf("tags = %v, want %v", d.Tags, want)
	}
	if !slices.Equal(d.Variables["conversation"].(Conversation).Tags["team"], []string{"support"}) {
		t.Error("the rules didn't read the tags the caller gave")
	}
	if len(d.Modifications) != 1 || !d.Modifications[0].Applied {
		t.Errorf("modifications = %+v", d.Modifications)
	}

	// The caller may not give an internal tag, and nothing is set.
	input.Conversation.Tags["internal.x"] = []string{"1"}
	if d := input.check(boundaries); d.Outcome != Denied || d.Tags != nil {
		t.Errorf("an internal tag: %s with %v, want deny and no tags set", d.Outcome, d.Tags)
	}

	// With no team claim the modification doesn't apply, and the tags are
	// the caller's.
	delete(input.Conversation.Tags, "internal.x")
	delete(input.Caller.Claims, "team")
	if d := input.check(boundaries); d.Tags != nil || d.Outcome != Allowed {
		t.Errorf("no team claim: %s with %v, want allow and no tags set", d.Outcome, d.Tags)
	}
}

func TestAModificationSetsAListOfValues(t *testing.T) {
	boundaries := []*Boundary{mustCompile(t, portalTags)}
	input := supportInput(RequestCreate)
	input.Request.Tags = Tags{"role": {"admin", "owner"}}
	if d := input.check(boundaries); !slices.Equal(d.Tags["role"], []string{"agent"}) {
		t.Errorf("role = %v, want the token's agent alone", d.Tags["role"])
	}
	delete(input.Caller.Claims, "roles")
	if d := input.check(boundaries); d.Tags == nil || d.Tags["role"] != nil {
		t.Errorf("tags = %v, want role removed", d.Tags)
	}
}

func TestAModificationThatFailsRefuses(t *testing.T) {
	boundary := mustCompile(t, `
name: strict
modifications:
  - name: stamp-team
    action: conversation.create
    set_tags:
      team: caller.claims.team
`)
	d := supportInput(ConversationCreate).check([]*Boundary{boundary})
	if d.Outcome != Denied || d.Reason != ReasonError || d.Rule != "stamp-team" || d.Modifications[0].Error == "" {
		t.Errorf("decision %s %s by %q; modifications %+v", d.Outcome, d.Reason, d.Rule, d.Modifications)
	}
}

func TestAReportOnlyBoundaryModifiesNothing(t *testing.T) {
	boundary := mustCompile(t, `
name: trial
report_only: true
modifications:
  - name: stamp
    action: conversation.create
    set_tags:
      trial: '"yes"'
`)
	if d := supportInput(ConversationCreate).check([]*Boundary{boundary}); d.Tags != nil {
		t.Errorf("tags = %v, want none set", d.Tags)
	}
}

func TestParseChecksModifications(t *testing.T) {
	_, err := CompileYAML("b", `
name: x
rules:
  - name: same
    action: request.create
    effect: deny
modifications:
  - name: same
    action: tool.provide
    set_tags: {a: '"x"'}
  - name: empty
    action: request.create
  - name: values
    action: request.create
    set_tags:
      a: '1'
      "": '"x"'
      b: ''
`)
	var parseErr *DefinitionError
	if !errors.As(err, &parseErr) {
		t.Fatalf("err = %v, want a DefinitionError", err)
	}
	for _, want := range []string{
		`modification "same": a rule or another modification has this name`,
		`modification "same": action must be conversation.create, request.create or tool.call`,
		`modification "empty": set at least one of set_tags, set_tracing and set_arguments`,
		`modification "values": set_tags a: must be a string or a list of strings, not int`,
		`modification "values": set_tags: a tag name is empty`,
		`modification "values": set_tags b: is required`,
	} {
		if !slices.Contains(parseErr.Problems, want) {
			t.Errorf("problems %q lack %q", parseErr.Problems, want)
		}
	}
}

// A modification sets whether a new conversation is traced. Rules judge what
// the caller asked for.
func TestAModificationSetsTracing(t *testing.T) {
	boundary := mustCompile(t, `
name: tracing
modifications:
  - name: trace-the-portal
    action: conversation.create
    set_tracing: caller.kind == "access_point"
rules:
  - name: no-untraced
    action: conversation.create
    when: '!conversation.tracing'
    effect: deny
`)
	input := supportInput(ConversationCreate)
	input.Conversation.Tracing = true
	d := input.check([]*Boundary{boundary})
	if d.Outcome != Allowed || d.Tracing == nil || !*d.Tracing {
		t.Errorf("through an access point: %s, tracing %v; want allow, traced", d.Outcome, d.Tracing)
	}
	input.Caller = Caller{Kind: CallerAPIKey}
	if d := input.check([]*Boundary{boundary}); d.Tracing == nil || *d.Tracing {
		t.Errorf("with an API key: tracing %v, want untraced", d.Tracing)
	}
}

// Rules judge the arguments the agent gave, and a modification's fixed ones
// are set after.
func TestToolCallRulesReadTheAgentsArguments(t *testing.T) {
	boundary := mustCompile(t, `
name: currency
modifications:
  - name: euros
    action: tool.call
    when: tool.name == "refund"
    set_arguments:
      currency: '"EUR"'
rules:
  - name: no-dollars
    action: tool.call
    when: has(arguments.currency) && arguments.currency == "USD"
    effect: deny
`)
	input := supportInput(ToolCall)
	input.Tool = ClientTaskTool("refund")
	input.Arguments = map[string]any{"amount": 5.0}
	d := input.check([]*Boundary{boundary})
	if d.Outcome != Allowed || d.Arguments["currency"] != "EUR" || d.Arguments["amount"] != 5.0 {
		t.Errorf("decision %s with %v", d.Outcome, d.Arguments)
	}
	if fixed := FixedArguments(t.Context(), []*Boundary{boundary}, Mesh{}, Conversation{}, Request{}, input.Tool); !slices.Equal(fixed, []string{"currency"}) {
		t.Errorf("fixed %v, want currency", fixed)
	}
	if fixed := FixedArguments(t.Context(), []*Boundary{boundary}, Mesh{}, Conversation{}, Request{}, ClientTaskTool("lookup")); len(fixed) != 0 {
		t.Errorf("another tool has fixed %v", fixed)
	}
}

func TestParseChecksWhatEachModificationSets(t *testing.T) {
	_, err := CompileYAML("b", `
name: x
modifications:
  - name: tags-on-a-call
    action: tool.call
    set_tags: {a: '"x"'}
  - name: tracing-on-a-request
    action: request.create
    set_tracing: 'true'
  - name: arguments-on-a-conversation
    action: conversation.create
    set_arguments: {a: '1'}
  - name: reads-arguments
    action: tool.call
    when: has(arguments.a)
    set_arguments: {b: '1'}
  - name: tracing-not-bool
    action: conversation.create
    set_tracing: '"yes"'
`)
	var parseErr *DefinitionError
	if !errors.As(err, &parseErr) {
		t.Fatalf("err = %v, want a DefinitionError", err)
	}
	for _, want := range []string{
		`modification "tags-on-a-call": set_tags is for conversation.create and request.create`,
		`modification "tracing-on-a-request": set_tracing is for conversation.create`,
		`modification "arguments-on-a-conversation": set_arguments is for tool.call`,
		`modification "reads-arguments": when: 1:5: undeclared reference to 'arguments'`,
		`modification "tracing-not-bool": set_tracing: must be true or false`,
	} {
		if !slices.ContainsFunc(parseErr.Problems, func(p string) bool { return strings.HasPrefix(p, want) }) {
			t.Errorf("problems %q lack %q", parseErr.Problems, want)
		}
	}
}

// A fixed argument can be any JSON value, and only a JSON value.
func TestFixedArgumentsAreJSON(t *testing.T) {
	boundary := mustCompile(t, `
name: values
modifications:
  - name: every-kind
    action: tool.call
    set_arguments:
      text: '"x"'
      whole: '2'
      fraction: '1.5'
      flag: 'true'
      nothing: 'null'
      list: '[1, "two", [3]]'
      empty: '[]'
      object: '{"a": {"b": false}}'
`)
	input := supportInput(ToolCall)
	input.Tool = ClientTaskTool("t")
	d := input.check([]*Boundary{boundary})
	encoded, err := json.Marshal(d.Arguments)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"empty":[],"flag":true,"fraction":1.5,"list":[1,"two",[3]],"nothing":null,"object":{"a":{"b":false}},"text":"x","whole":2}`; string(encoded) != want {
		t.Errorf("arguments %s\nwant %s", encoded, want)
	}

	notJSON := mustCompile(t, "name: keys\nmodifications:\n  - name: int-keys\n    action: tool.call\n    set_arguments:\n      m: '{1: 2}'\n")
	if d := input.check([]*Boundary{notJSON}); d.Outcome != Denied || !strings.Contains(d.Modifications[0].Error, "must be a string") {
		t.Errorf("a map with an int key: %s, %+v", d.Outcome, d.Modifications)
	}
}

// A deny beats an ask, an ask beats report-only rules, and an ask is only
// for tool calls.
func TestAskRules(t *testing.T) {
	ask := mustCompile(t, "name: a\nrules:\n  - name: confirm\n    action: tool.call\n    effect: ask\n    message: Sure?\n")
	deny := mustCompile(t, "name: b\nrules:\n  - name: never\n    action: tool.call\n    effect: deny\n")
	reportOnlyDeny := mustCompile(t, "name: c\nreport_only: true\nrules:\n  - name: maybe\n    action: tool.call\n    effect: deny\n")
	reportOnlyAsk := mustCompile(t, "name: d\nreport_only: true\nrules:\n  - name: perhaps\n    action: tool.call\n    effect: ask\n")
	input := supportInput(ToolCall)
	input.Tool = ClientTaskTool("t")
	for name, tc := range map[string]struct {
		boundaries []*Boundary
		outcome    Outcome
	}{
		"ask":                   {[]*Boundary{ask}, Asked},
		"deny beats ask":        {[]*Boundary{ask, deny}, Denied},
		"ask beats report-only": {[]*Boundary{ask, reportOnlyDeny}, Asked},
		"report-only deny":      {[]*Boundary{reportOnlyDeny, reportOnlyAsk}, WouldDeny},
		"report-only ask":       {[]*Boundary{reportOnlyAsk}, WouldAsk},
	} {
		if d := input.check(tc.boundaries); d.Outcome != tc.outcome || d.Refused() != (tc.outcome == Denied) {
			t.Errorf("%s: %s, want %s", name, d.Outcome, tc.outcome)
		}
	}
	if d := input.check([]*Boundary{ask}); d.Message != "Sure?" || d.Rule != "confirm" {
		t.Errorf("ask decision %+v", d)
	}
	if _, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: request.create\n    effect: ask\n"); err == nil || !strings.Contains(err.Error(), "effect ask is only for tool.call") {
		t.Errorf("ask on request.create: %v", err)
	}
}

// What can be missing reads as missing: a route a conversation doesn't have is
// null, a part of an injection or tool not of its kind and an access point a
// caller didn't come through are unset, and a tag name no tag holds is unset
// though it reads as an empty list. Optional syntax reads past what's missing.
func TestMissingValuesReadAsMissing(t *testing.T) {
	conversationVars := func(route *Route, accessPoint *AccessPoint, tags Tags) map[string]any {
		return map[string]any{
			"mesh":         Mesh{Tags: tags},
			"route":        route,
			"conversation": Conversation{},
			"caller":       CallerAttributes{Kind: string(CallerAPIKey), AccessPoint: accessPoint, Claims: NewJSONObject(map[string]any{"team": "ops"})},
		}
	}
	noRoute := conversationVars(nil, nil, Tags{})
	withRoute := conversationVars(&Route{ID: "r1", Name: "beta"}, &AccessPoint{ID: "ap1"}, Tags{"team": {"support"}})
	toolVars := func(tool Tool) map[string]any {
		return map[string]any{"mesh": Mesh{}, "route": (*Route)(nil), "tool": tool, "conversation": Conversation{}, "request": Request{}}
	}

	for _, tc := range []struct {
		action Action
		source string
		vars   map[string]any
		want   any
	}{
		{ConversationCreate, `route != null`, noRoute, false},
		{ConversationCreate, `route != null`, withRoute, true},
		{ConversationCreate, `route != null && route.name == "beta"`, noRoute, false},
		{ConversationCreate, `route != null && route.name == "beta"`, withRoute, true},
		{ConversationCreate, `route.?name.orValue("") == "beta"`, noRoute, false},
		{ConversationCreate, `route.?name.orValue("") == "beta"`, withRoute, true},
		{ConversationCreate, `has(caller.access_point)`, noRoute, false},
		{ConversationCreate, `has(caller.access_point)`, withRoute, true},
		{ConversationCreate, `has(mesh.tags.team)`, noRoute, false},
		{ConversationCreate, `has(mesh.tags.team)`, withRoute, true},
		{ConversationCreate, `"team" in mesh.tags`, noRoute, false},
		{ConversationCreate, `"support" in mesh.tags["team"]`, noRoute, false},
		{ConversationCreate, `"support" in mesh.tags["team"]`, withRoute, true},
		{ConversationCreate, `mesh.tags.exists(name, name == "team")`, withRoute, true},
		{ConversationCreate, `size(mesh.tags) == 1`, withRoute, true},
		{ConversationCreate, `caller.claims.?team.orValue("") == "ops"`, noRoute, true},
		{ConversationCreate, `caller.claims.?region.orValue("eu") == "eu"`, noRoute, true},
		{ToolProvide, `has(tool.memory)`, toolVars(ClientTaskTool("approve")), false},
		{ToolProvide, `has(tool.memory)`, toolVars(MemoryTool(nil, MemoryOperationExpand, "expand")), true},
		{ToolProvide, `tool.memory.operation == "write"`, toolVars(ClientTaskTool("approve")), false},
		{ToolProvide, `tool.source.name == ""`, toolVars(ClientTaskTool("approve")), true},
	} {
		compiled, err := compile(environments[tc.action].when, tc.source)
		if err != nil {
			t.Errorf("%s: %v", tc.source, err)
			continue
		}
		if got, _ := compiled.eval(newCheck(t.Context()), tc.vars); got != tc.want {
			t.Errorf("%s with route %v: %v, want %v", tc.source, tc.vars["route"], got, tc.want)
		}
	}

	// An unguarded read of a missing route fails, so a rule that makes it
	// refuses rather than lets the action through.
	compiled, err := compile(environments[ConversationCreate].when, `route.name == "beta"`)
	if err != nil {
		t.Fatal(err)
	}
	if _, failed := compiled.eval(newCheck(t.Context()), noRoute); !failed {
		t.Error("reading the name of a missing route didn't fail")
	}
}

// only() reads the one value of a list, and fails on a list of any other size.
func TestOnlyReadsTheOneValueOfAList(t *testing.T) {
	compiled, err := compileValue(environments[ConversationCreate].when, `conversation.tags.tenant.only()`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tenants []string
		want    any
	}{
		{[]string{"acme"}, "acme"},
		{nil, nil},
		{[]string{"acme", "globex"}, nil},
	} {
		vars := map[string]any{"mesh": Mesh{}, "route": (*Route)(nil), "caller": CallerAttributes{}, "conversation": Conversation{Tags: Tags{"tenant": tc.tenants}}}
		got, err := compiled.jsonValue(newCheck(t.Context()), vars)
		if tc.want == nil {
			if err == nil {
				t.Errorf("%v: got %v, want a failure", tc.tenants, got)
			}
		} else if err != nil || got != tc.want {
			t.Errorf("%v: got %v, %v; want %v", tc.tenants, got, err, tc.want)
		}
	}
}
