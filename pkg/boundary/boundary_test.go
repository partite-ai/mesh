package boundary

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/common"
)

// parsed counts the boundaries tests parse, so each gets its own ID.
var parsed int

func mustParse(t *testing.T, source string) *Boundary {
	t.Helper()
	parsed++
	boundary, err := Parse(fmt.Sprintf("b%d", parsed), source)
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
    match: '!("support" in mesh.tags["team"])'
    message: Only support meshes can be used here.
  - name: no-internal-tags
    action: conversation.create
    effect: deny
    when: conversation.tags.exists(t, t.startsWith("internal."))
    message: Tags starting with internal. are reserved.
  - name: admin-report-admins-only
    action: request.create
    effect: deny
    match: intent.name == "admin_report"
    when: '!("admin" in caller.claims.roles)'
    message: Only admins can run the admin report.
`

func TestParseReportsEveryProblem(t *testing.T) {
	_, err := Parse("b", `
rules:
  - name: a
    action: nothing.done
    effect: deny
  - name: a
    action: conversation.create
    effect: deny
    match: mesh.nmae == "x"
    when: conversation.tags
modifications:
  - name: m
`)
	var parseErr *ParseError
	if !errors.As(err, &parseErr) {
		t.Fatalf("err = %v, want a ParseError", err)
	}
	for _, want := range []string{
		"name is required",
		`modification "m": action must be conversation.create, request.create or tool.call`,
		`rule "a": action must be one of conversation.create, request.create, context.inject, tool.call`,
		`rule "a": another rule has this name`,
		`rule "a": match: 1:5: undefined field 'nmae'`,
		`rule "a": when: must be true or false`,
	} {
		if !slices.ContainsFunc(parseErr.Problems, func(p string) bool { return strings.HasPrefix(p, want) }) {
			t.Errorf("problems %q lack %q", parseErr.Problems, want)
		}
	}
}

func TestParseRefusesUnknownFields(t *testing.T) {
	_, err := Parse("b", "name: x\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    efect: deny\n")
	if err == nil || !strings.Contains(err.Error(), "efect") {
		t.Fatalf("err = %v, want one naming efect", err)
	}
}

func TestEffectMustBeDeny(t *testing.T) {
	for _, effect := range []string{"allow", ""} {
		source := "name: x\nrules:\n  - name: a\n    action: request.create\n"
		if effect != "" {
			source += "    effect: " + effect + "\n"
		}
		_, err := Parse("b", source)
		if err == nil || !strings.Contains(err.Error(), "effect must be deny") {
			t.Errorf("effect %q: err = %v, want effect must be deny", effect, err)
		}
	}
}

func TestMatchCannotReadTheCaller(t *testing.T) {
	_, err := Parse("b", "name: x\nrules:\n  - name: a\n    action: conversation.create\n    effect: deny\n    match: caller.kind == 'api_key'\n")
	if err == nil || !strings.Contains(err.Error(), "undeclared reference to 'caller'") {
		t.Fatalf("err = %v, want caller undeclared in match", err)
	}
}

// A tool is injected and called in the background, where there is no caller.
func TestBackgroundActionsCannotReadTheCaller(t *testing.T) {
	for _, action := range []string{"context.inject", "tool.call"} {
		_, err := Parse("b", "name: x\nrules:\n  - name: a\n    action: "+action+"\n    effect: deny\n    when: caller.kind == 'api_key'\n")
		if err == nil || !strings.Contains(err.Error(), "undeclared reference to 'caller'") {
			t.Errorf("%s: err = %v, want caller undeclared", action, err)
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
	Injection    Injection
	Tool         Tool
	Arguments    map[string]any
}

// check runs the typed check for the scenario's action.
func (s *scenario) check(boundaries []*Boundary) *Decision {
	caller := NewCallerAttributes(s.Caller, "", nil)
	switch s.Action {
	case ConversationCreate:
		return CheckConversationCreate(boundaries, caller, s.Mesh, nil, s.Conversation)
	case ContextInject:
		return CheckContextInject(boundaries, s.Mesh, nil, s.Conversation, s.Request, s.Injection)
	case ToolCall:
		return CheckToolCall(boundaries, s.Mesh, nil, s.Conversation, s.Request, s.Tool, NewJSONObject(s.Arguments))
	}
	return CheckRequestCreate(boundaries, caller, s.Mesh, nil, s.Conversation, s.Intent.Name, s.Request)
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
	boundaries := []*Boundary{mustParse(t, supportPortal)}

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
	intentX := mustParse(t, "name: guard\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    match: intent.name == 'x'\n")
	intentChat := mustParse(t, "name: chat\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    match: intent.name == 'chat'\n")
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
	reportOnlyRule := mustParse(t, "name: guard\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    message: no\n    report_only: true\n")
	reportOnlyBoundary := mustParse(t, "name: narrow\nreport_only: true\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    match: intent.name == 'chat'\n")
	enforced := mustParse(t, "name: enforced\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    message: enforced\n")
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
	b := mustParse(t, "name: b\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from b\n")
	a := mustParse(t, "name: a\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from a\n")
	c := mustParse(t, "name: c\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from c\n")
	if d := supportInput(RequestCreate).check([]*Boundary{c, b, a}); d.Message != "from a" || d.Boundary != "a" {
		t.Errorf("message = %q from %s, want the first boundary by name's", d.Message, d.Boundary)
	}
}

// A boundary attached to both a mesh and an access point is checked once.
func TestABoundaryGivenTwiceIsCheckedOnce(t *testing.T) {
	a, err := Parse("bnd1", "name: a\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n")
	if err != nil {
		t.Fatal(err)
	}
	d := supportInput(RequestCreate).check([]*Boundary{a, a})
	if len(d.Boundaries) != 1 || len(d.Rules) != 1 {
		t.Errorf("checked %v with rules %+v, want a once", d.Boundaries, d.Rules)
	}
}

func TestListedIntentsChecksTheRequestThatWouldBeMade(t *testing.T) {
	boundary := mustParse(t, `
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
		return ListedIntents(boundaries, NewCallerAttributes(input.Caller, "", nil), input.Mesh, nil, input.Conversation, request, []string{"chat"})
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
	boundary := mustParse(t, `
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
	boundary := mustParse(t, `
name: tags
rules:
  - name: support-only
    action: conversation.create
    effect: deny
    match: '!("support" in mesh.tags["team"])'
  - name: needs-a-ticket
    action: conversation.create
    effect: deny
    when: '!("ticket" in conversation.tags)'
`)
	boundaries := []*Boundary{boundary}
	input := supportInput(ConversationCreate)
	input.Mesh.Tags = Tags{}
	if d := input.check(boundaries); d.Rules[0].Match != true || d.Rule != "support-only" {
		t.Errorf("untagged mesh: match %v, refused by %q; want true and support-only", d.Rules[0].Match, d.Rule)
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
	boundaries := []*Boundary{mustParse(t, supportPortal)}
	input := supportInput(RequestCreate)
	listed := ListedIntents(boundaries, NewCallerAttributes(input.Caller, "", nil), input.Mesh, nil, input.Conversation, Request{Tags: Tags{}}, []string{"chat", "admin_report"})
	if !slices.Equal(listed, []string{"chat"}) {
		t.Errorf("listed %v, want only chat for an agent", listed)
	}
}

func TestContextInjectRulesWorkAcrossKinds(t *testing.T) {
	boundary := mustParse(t, `
name: injections
rules:
  - name: nothing-internal
    action: context.inject
    match: injection.name.startsWith("internal_")
    effect: deny
  - name: no-refund-skill-in-the-portal
    action: context.inject
    match: injection.skill.name == "refunds"
    when: '"portal" in conversation.tags["source"]'
    effect: deny
`)
	boundaries := []*Boundary{boundary}
	input := supportInput(ContextInject)
	input.Conversation.Tags = Tags{"source": {"portal"}}
	for name, tc := range map[string]struct {
		injection Injection
		refused   bool
	}{
		"an internal skill":         {Skill{ID: "s1", Name: "internal_notes"}.Injection(), true},
		"an internal MCP tool":      {MCPTool{ConnectionID: "c1", Name: "internal_lookup"}.Injection(), true},
		"an internal particle tool": {ParticleTool{InstalledParticleID: "p1", Name: "internal_audit"}.Injection(), true},
		"the refunds skill":         {Skill{ID: "s2", Name: "refunds"}.Injection(), true},
		"a memory profile":          {MemoryProfile{ID: "p1", Name: "refunds"}.Injection(), false},
		"a task named refunds":      {Task{Name: "refunds"}.Injection(), false},
		"read_resource":             {ResourceReader{}.Injection(), false},
		"another skill":             {Skill{ID: "s3", Name: "billing"}.Injection(), false},
	} {
		t.Run(name, func(t *testing.T) {
			input.Injection = tc.injection
			if d := input.check(boundaries); d.Refused() != tc.refused {
				t.Errorf("refused = %v, want %v; rules %+v", d.Refused(), tc.refused, d.Rules)
			}
		})
	}
}

func TestToolCallRulesReadTheArguments(t *testing.T) {
	boundary := mustParse(t, `
name: refunds
rules:
  - name: small-refunds-only
    action: tool.call
    match: tool.kind == "mcp_tool" && tool.mcp_tool.connection_id == "c1" && tool.name == "refund"
    when: '!has(arguments.amount) || arguments.amount > 100'
    effect: deny
    message: Refunds over 100 need a person.
`)
	boundaries := []*Boundary{boundary}
	input := supportInput(ToolCall)
	input.Tool = MCPTool{ConnectionID: "c1", Name: "refund"}.Tool()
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

// Every kind of tool is told apart by its kind, and reads alike by its name.
func TestToolsOfEveryKindShareKindAndName(t *testing.T) {
	for _, tc := range []struct {
		injection Injection
		kind, id  string
	}{
		{MCPTool{ConnectionID: "c1", Name: "search"}.Injection(), KindMCPTool, "c1/search"},
		{ParticleTool{InstalledParticleID: "p1", Name: "search"}.Injection(), KindParticleTool, "p1/search"},
		{Task{Name: "search"}.Injection(), KindTask, "search"},
	} {
		if tc.injection.Kind != tc.kind || tc.injection.ID != tc.id || tc.injection.Name != "search" {
			t.Errorf("%+v, want %s %s search", tc.injection, tc.kind, tc.id)
		}
	}
	for _, tool := range []Tool{
		MCPTool{ConnectionID: "c1", Name: "search"}.Tool(),
		ParticleTool{InstalledParticleID: "p1", Name: "search"}.Tool(),
		Task{Name: "search"}.Tool(),
		SkillTool{Name: "search"}.Tool(),
		MemoryTool{ProfileID: "m1", Operation: "query", Name: "search"}.Tool(),
	} {
		if tool.Name != "search" || tool.Kind == "" {
			t.Errorf("%+v, want a kind and the name search", tool)
		}
	}
	if r := (ResourceReader{}).Tool(); r.Kind != KindResourceReader || r.Name != "read_resource" {
		t.Errorf("%+v", r)
	}
}

func TestCallerReadsTheAccessPointTagsGiven(t *testing.T) {
	boundary := mustParse(t, `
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
		return CheckRequestCreate(boundaries, NewCallerAttributes(caller, caller.AccessPointID, tags), Mesh{}, nil, Conversation{}, "chat", Request{})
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
	boundaries := []*Boundary{mustParse(t, portalTags)}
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
	boundaries := []*Boundary{mustParse(t, portalTags)}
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
	boundary := mustParse(t, `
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
	boundary := mustParse(t, `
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
	_, err := Parse("b", `
name: x
rules:
  - name: same
    action: request.create
    effect: deny
modifications:
  - name: same
    action: context.inject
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
	var parseErr *ParseError
	if !errors.As(err, &parseErr) {
		t.Fatalf("err = %v, want a ParseError", err)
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
	boundary := mustParse(t, `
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
	boundary := mustParse(t, `
name: currency
modifications:
  - name: euros
    action: tool.call
    match: tool.name == "refund"
    set_arguments:
      currency: '"EUR"'
rules:
  - name: no-dollars
    action: tool.call
    when: has(arguments.currency) && arguments.currency == "USD"
    effect: deny
`)
	input := supportInput(ToolCall)
	input.Tool = Task{Name: "refund"}.Tool()
	input.Arguments = map[string]any{"amount": 5.0}
	d := input.check([]*Boundary{boundary})
	if d.Outcome != Allowed || d.Arguments["currency"] != "EUR" || d.Arguments["amount"] != 5.0 {
		t.Errorf("decision %s with %v", d.Outcome, d.Arguments)
	}
	if fixed := FixedArguments([]*Boundary{boundary}, Mesh{}, nil, Conversation{}, Request{}, input.Tool); !slices.Equal(fixed, []string{"currency"}) {
		t.Errorf("fixed %v, want currency", fixed)
	}
	if fixed := FixedArguments([]*Boundary{boundary}, Mesh{}, nil, Conversation{}, Request{}, Task{Name: "lookup"}.Tool()); len(fixed) != 0 {
		t.Errorf("another tool has fixed %v", fixed)
	}
}

func TestParseChecksWhatEachModificationSets(t *testing.T) {
	_, err := Parse("b", `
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
	var parseErr *ParseError
	if !errors.As(err, &parseErr) {
		t.Fatalf("err = %v, want a ParseError", err)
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
	boundary := mustParse(t, `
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
	input.Tool = Task{Name: "t"}.Tool()
	d := input.check([]*Boundary{boundary})
	encoded, err := json.Marshal(d.Arguments)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"empty":[],"flag":true,"fraction":1.5,"list":[1,"two",[3]],"nothing":null,"object":{"a":{"b":false}},"text":"x","whole":2}`; string(encoded) != want {
		t.Errorf("arguments %s\nwant %s", encoded, want)
	}

	notJSON := mustParse(t, "name: keys\nmodifications:\n  - name: int-keys\n    action: tool.call\n    set_arguments:\n      m: '{1: 2}'\n")
	if d := input.check([]*Boundary{notJSON}); d.Outcome != Denied || !strings.Contains(d.Modifications[0].Error, "must be a string") {
		t.Errorf("a map with an int key: %s, %+v", d.Outcome, d.Modifications)
	}
}

// A deny beats an ask, an ask beats report-only rules, and an ask is only
// for tool calls.
func TestAskRules(t *testing.T) {
	ask := mustParse(t, "name: a\nrules:\n  - name: confirm\n    action: tool.call\n    effect: ask\n    message: Sure?\n")
	deny := mustParse(t, "name: b\nrules:\n  - name: never\n    action: tool.call\n    effect: deny\n")
	reportOnlyDeny := mustParse(t, "name: c\nreport_only: true\nrules:\n  - name: maybe\n    action: tool.call\n    effect: deny\n")
	reportOnlyAsk := mustParse(t, "name: d\nreport_only: true\nrules:\n  - name: perhaps\n    action: tool.call\n    effect: ask\n")
	input := supportInput(ToolCall)
	input.Tool = Task{Name: "t"}.Tool()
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
	if _, err := Parse("b", "name: x\nrules:\n  - name: a\n    action: request.create\n    effect: ask\n"); err == nil || !strings.Contains(err.Error(), "effect ask is only for tool.call") {
		t.Errorf("ask on request.create: %v", err)
	}
}
