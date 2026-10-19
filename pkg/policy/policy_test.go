package policy

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func mustParse(t *testing.T, source string) *Policy {
	t.Helper()
	policy, err := Parse("p", source)
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

const supportPortal = `
name: support-portal
rules:
  - name: support-meshes
    action: conversation.create
    match: '"support" in mesh.tags["team"]'
    effect: allow
  - name: no-internal-tags
    action: conversation.create
    when: conversation.tags.exists(t, t.startsWith("internal."))
    effect: deny
    message: Tags starting with internal. are reserved.
  - name: requests
    action: request.create
    effect: allow
  - name: admin-report-admins-only
    action: request.create
    match: intent.name == "admin_report"
    when: '!("admin" in token.claims.roles)'
    effect: deny
    message: Only admins can run the admin report.
`

func TestParseReportsEveryProblem(t *testing.T) {
	_, err := Parse("p", `
rules:
  - name: a
    action: tool.call
    effect: allow
  - name: a
    action: conversation.create
    match: mesh.nmae == "x"
    when: conversation.tags
    effect: maybe
modifications:
  - name: m
`)
	var parseErr *ParseError
	if !errors.As(err, &parseErr) {
		t.Fatalf("err = %v, want a ParseError", err)
	}
	for _, want := range []string{
		"name is required",
		"modifications are not supported yet",
		`rule "a": action must be one of conversation.create, request.create`,
		`rule "a": another rule has this name`,
		`rule "a": effect must be allow or deny`,
		`rule "a": match: 1:5: undefined field 'nmae'`,
		`rule "a": when: must be true or false`,
	} {
		if !slices.ContainsFunc(parseErr.Problems, func(p string) bool { return strings.HasPrefix(p, want) }) {
			t.Errorf("problems %q lack %q", parseErr.Problems, want)
		}
	}
}

func TestParseRefusesUnknownFields(t *testing.T) {
	_, err := Parse("p", "name: x\nrules:\n  - name: a\n    action: request.create\n    effect: allow\n    efect: deny\n")
	if err == nil || !strings.Contains(err.Error(), "efect") {
		t.Fatalf("err = %v, want one naming efect", err)
	}
}

func TestMatchCannotReadTheCaller(t *testing.T) {
	_, err := Parse("p", "name: x\nrules:\n  - name: a\n    action: conversation.create\n    match: caller.kind == 'api_key'\n    effect: allow\n")
	if err == nil || !strings.Contains(err.Error(), "undeclared reference to 'caller'") {
		t.Fatalf("err = %v, want caller undeclared in match", err)
	}
}

func TestWarnsAboutAPolicyWithNoAllow(t *testing.T) {
	policy := mustParse(t, "name: x\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n")
	if len(policy.Warnings()) != 1 {
		t.Errorf("warnings = %q, want one", policy.Warnings())
	}
	if warnings := mustParse(t, supportPortal).Warnings(); len(warnings) != 0 {
		t.Errorf("warnings = %q, want none", warnings)
	}
}

var (
	meshSet        = SetRef{Kind: "mesh", ID: "m1"}
	accessPointSet = SetRef{Kind: "access_point", ID: "ap1"}
)

// scenario is an action and what its check is given.
type scenario struct {
	Action       Action
	Mesh         Mesh
	Intent       Intent
	Conversation Conversation
	Request      Request
	Caller       Caller
}

// check runs the typed check for the scenario's action.
func (s *scenario) check(sets []Set) *Decision {
	if s.Action == ConversationCreate {
		return CheckConversationCreate(sets, s.Caller, s.Mesh, nil, s.Conversation)
	}
	return CheckRequestCreate(sets, s.Caller, s.Mesh, nil, s.Conversation, s.Intent.Name, s.Request)
}

func supportInput(action Action) *scenario {
	return &scenario{
		Action:       action,
		Mesh:         Mesh{ID: "m1", Name: "support", Tags: Tags{"team": {"support"}}},
		Intent:       Intent{Name: "chat"},
		Conversation: Conversation{Tags: Tags{}},
		Caller:       Caller{Kind: CallerAccessPoint, AccessPointID: "ap1", Subject: "u1", Claims: map[string]any{"roles": []any{"agent"}}},
	}
}

func TestEvaluate(t *testing.T) {
	policy := mustParse(t, supportPortal)
	sets := []Set{{SetRef: accessPointSet, Policies: []*Policy{policy}}}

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
			outcome: Denied, reason: ReasonNoAllow,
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
			decision := input.check(sets)
			if decision.Outcome != tc.outcome || decision.Reason != tc.reason || decision.Message != tc.message {
				t.Errorf("decision = %s %s %q, want %s %s %q; rules %+v",
					decision.Outcome, decision.Reason, decision.Message, tc.outcome, tc.reason, tc.message, decision.Rules)
			}
		})
	}
}

func TestASetWithoutPoliciesSaysNothing(t *testing.T) {
	denyOnly := mustParse(t, "name: guard\nrules:\n  - name: a\n    action: request.create\n    match: intent.name == 'x'\n    effect: deny\n")
	allowAll := mustParse(t, "name: all\nrules:\n  - name: a\n    action: request.create\n    effect: allow\n")
	input := supportInput(RequestCreate)

	if d := input.check(nil); d.Outcome != Allowed {
		t.Errorf("no policies: %s, want allow", d.Outcome)
	}
	if d := input.check([]Set{{SetRef: meshSet, Policies: []*Policy{denyOnly}}}); d.Outcome != Denied || !slices.Equal(d.NotAllowedBy, []SetRef{meshSet}) {
		t.Errorf("deny-only mesh policy: %s %v, want deny by mesh", d.Outcome, d.NotAllowedBy)
	}
	// An access point can only narrow: its allow doesn't make up for the
	// mesh's missing one.
	sets := []Set{
		{SetRef: meshSet, Policies: []*Policy{denyOnly}},
		{SetRef: accessPointSet, Policies: []*Policy{allowAll}},
	}
	if d := input.check(sets); d.Outcome != Denied || !slices.Equal(d.NotAllowedBy, []SetRef{meshSet}) {
		t.Errorf("allow at access point only: %s %v, want deny by mesh", d.Outcome, d.NotAllowedBy)
	}
	sets[0].Policies = append(sets[0].Policies, allowAll)
	if d := input.check(sets); d.Outcome != Allowed {
		t.Errorf("allowed at both: %s, want allow", d.Outcome)
	}
}

func TestReportOnly(t *testing.T) {
	allowAll := mustParse(t, "name: all\nrules:\n  - name: a\n    action: request.create\n    effect: allow\n")
	reportOnlyRule := mustParse(t, "name: guard\nrules:\n  - name: a\n    action: request.create\n    effect: deny\n    message: no\n    report_only: true\n  - name: b\n    action: request.create\n    effect: allow\n")
	reportOnlyPolicy := mustParse(t, "name: narrow\nreport_only: true\nrules:\n  - name: a\n    action: request.create\n    match: intent.name == 'other'\n    effect: allow\n")
	input := supportInput(RequestCreate)

	d := input.check([]Set{{SetRef: meshSet, Policies: []*Policy{reportOnlyRule}}})
	if d.Outcome != WouldDeny || d.Message != "no" || d.Refused() {
		t.Errorf("report-only deny: %s %q, want would_deny with its message", d.Outcome, d.Message)
	}
	// A report-only policy doesn't count toward its set, so it doesn't
	// refuse for lack of an allow, but reports that it would.
	d = input.check([]Set{{SetRef: accessPointSet, Policies: []*Policy{reportOnlyPolicy}}})
	if d.Outcome != WouldDeny || d.Reason != ReasonNoAllow {
		t.Errorf("report-only policy: %s %s, want would_deny no_allow", d.Outcome, d.Reason)
	}
	d = input.check([]Set{{SetRef: accessPointSet, Policies: []*Policy{reportOnlyPolicy, allowAll}}})
	if d.Outcome != Allowed {
		t.Errorf("report-only policy beside an allow: %s, want allow", d.Outcome)
	}
}

func TestFirstDenyMessageWins(t *testing.T) {
	b := mustParse(t, "name: b\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from b\n")
	a := mustParse(t, "name: a\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from a\n")
	c := mustParse(t, "name: c\nrules:\n  - name: x\n    action: request.create\n    effect: deny\n    message: from c\n")
	sets := []Set{
		{SetRef: meshSet, Policies: []*Policy{c}},
		{SetRef: accessPointSet, Policies: []*Policy{b, a}},
	}
	if d := supportInput(RequestCreate).check(sets); d.Message != "from c" || d.Policy != "c" {
		t.Errorf("message = %q from %s, want the mesh's", d.Message, d.Policy)
	}
	sets[0].Policies = nil
	if d := supportInput(RequestCreate).check(sets); d.Message != "from a" {
		t.Errorf("message = %q, want the first policy by name's", d.Message)
	}
}

func TestListedIntentsChecksTheRequestTheCallerWouldMake(t *testing.T) {
	policy := mustParse(t, `
name: tagged
rules:
  - name: tagged-requests
    action: request.create
    when: request.tags["ticket"].size() > 0
    effect: allow
  - name: no-test-tags
    action: request.create
    when: '"test" in request.tags'
    effect: deny
`)
	sets := []Set{{SetRef: meshSet, Policies: []*Policy{policy}}}
	input := supportInput(RequestCreate)
	list := func(request Request) []string {
		return ListedIntents(sets, input.Caller, input.Mesh, nil, input.Conversation, request, []string{"chat"})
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

func TestAPIKeyCallersHaveEmptyTokenAndAccessPoint(t *testing.T) {
	policy := mustParse(t, `
name: keys
rules:
  - name: keys-or-agents
    action: request.create
    when: caller.kind == "api_key" || (has(token.claims.roles) && "agent" in token.claims.roles)
    effect: allow
  - name: not-from-access-point-x
    action: request.create
    when: access_point.id == "x"
    effect: deny
`)
	sets := []Set{{SetRef: meshSet, Policies: []*Policy{policy}}}
	input := supportInput(RequestCreate)
	input.Caller = Caller{Kind: CallerAPIKey}
	if d := input.check(sets); d.Outcome != Allowed {
		t.Errorf("API key: %s, want allow; rules %+v", d.Outcome, d.Rules)
	}
}

func TestATagReadsAsItsValues(t *testing.T) {
	policy := mustParse(t, `
name: tags
rules:
  - name: support
    action: conversation.create
    match: '"support" in mesh.tags["team"]'
    effect: allow
  - name: needs-a-ticket
    action: conversation.create
    when: '!("ticket" in conversation.tags)'
    effect: deny
`)
	sets := []Set{{SetRef: meshSet, Policies: []*Policy{policy}}}
	input := supportInput(ConversationCreate)
	input.Mesh.Tags = Tags{}
	if d := input.check(sets); d.Rules[0].Match != false || !slices.Equal(d.NotAllowedBy, []SetRef{meshSet}) {
		t.Errorf("untagged mesh: match %v, not allowed by %v; want false and the mesh", d.Rules[0].Match, d.NotAllowedBy)
	}
	input.Mesh.Tags = Tags{"team": {"sales", "support"}}
	if d := input.check(sets); d.Rule != "needs-a-ticket" {
		t.Errorf("no ticket tag: refused by %q, want needs-a-ticket", d.Rule)
	}
	input.Conversation.Tags = Tags{"ticket": {"T-1"}}
	if d := input.check(sets); d.Outcome != Allowed {
		t.Errorf("with a ticket: %s, want allow; rules %+v", d.Outcome, d.Rules)
	}
}

func TestListedIntents(t *testing.T) {
	policy := mustParse(t, supportPortal)
	sets := []Set{{SetRef: accessPointSet, Policies: []*Policy{policy}}}
	input := supportInput(RequestCreate)
	listed := ListedIntents(sets, input.Caller, input.Mesh, nil, input.Conversation, Request{Tags: Tags{}}, []string{"chat", "admin_report"})
	if !slices.Equal(listed, []string{"chat"}) {
		t.Errorf("listed %v, want only chat for an agent", listed)
	}
}
