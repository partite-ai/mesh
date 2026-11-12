package boundary

import (
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
)

// Outcome is what a decision came to.
type Outcome string

const (
	Allowed Outcome = "allow"
	Denied  Outcome = "deny"
	// WouldDeny is an allowed action that report-only rules or boundaries
	// would have refused.
	WouldDeny Outcome = "would_deny"
	// Asked is a tool call that waits for the user to approve it.
	Asked Outcome = "ask"
	// WouldAsk is an allowed tool call that report-only rules would have
	// made wait for approval.
	WouldAsk Outcome = "would_ask"
)

// Reason is why a decision refused, or would have.
type Reason string

const (
	// ReasonRule is a rule that applied.
	ReasonRule Reason = "rule"
	// ReasonError is an expression that failed, which refuses like a rule
	// that applies.
	ReasonError Reason = "error"
)

// Decision is the result of checking an action, with the trace of how it was
// reached.
type Decision struct {
	ID      string  `json:"decision_id"`
	Action  Action  `json:"action"`
	Outcome Outcome `json:"decision"`
	Reason  Reason  `json:"reason,omitempty"`

	// Message, Boundary and Rule are the message and names of the first rule
	// that refused, in order: by boundary name, then by the rule's place in
	// its boundary.
	Message  string `json:"message,omitempty"`
	Boundary string `json:"boundary,omitempty"`
	Rule     string `json:"rule,omitempty"`

	// Tags are the tags of what the action creates once modifications set
	// theirs. They are set only when a modification applied. Rules read the
	// tags the caller gave, not these.
	Tags Tags `json:"tags,omitempty"`
	// Tracing is whether a new conversation is traced, when a modification
	// set it. Rules read what the caller asked for.
	Tracing *bool `json:"tracing,omitempty"`
	// Arguments are the arguments of a tool call once modifications set
	// theirs. They are set only when a modification applied. Rules read the
	// arguments the agent gave.
	Arguments map[string]any `json:"arguments,omitempty"`
	// argumentSetters are, for each argument a modification set, the index in
	// Modifications of the last one that set it.
	argumentSetters map[string]int

	Boundaries    []BoundaryRef       `json:"boundaries"`
	Modifications []ModificationTrace `json:"modifications,omitempty"`
	Rules         []RuleTrace         `json:"rules"`
	// Variables are the values the rules read.
	Variables map[string]any `json:"variables"`
	DecidedAt time.Time      `json:"decided_at"`
}

// BoundaryRef names a boundary that was checked.
type BoundaryRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// RuleTrace is how one rule evaluated. When is true, false, or the error the
// expression failed with.
type RuleTrace struct {
	Boundary   string `json:"boundary"`
	Name       string `json:"name"`
	Effect     Effect `json:"effect"`
	When       any    `json:"when"`
	ReportOnly bool   `json:"report_only,omitempty"`
}

// ModificationTrace is how one modification evaluated. When is as in
// RuleTrace; Error is the error an operation failed with.
type ModificationTrace struct {
	Boundary string `json:"boundary"`
	Name     string `json:"name"`
	When     any    `json:"when"`
	Applied  bool   `json:"applied"`
	Error    string `json:"error,omitempty"`
}

// Refused is whether the action is refused.
func (d *Decision) Refused() bool {
	return d.Outcome == Denied
}

// evaluatedRule is a rule with how it evaluated.
type evaluatedRule struct {
	boundary *Boundary
	rule     *Rule
	refuses  bool
	failed   bool
	enforced bool
}

// A check is one check of an action against boundaries: the context that
// stops it, and how much of checkCostBudget its expressions have left.
type check struct {
	ctx       context.Context
	remaining uint64
	// nestedSizes are the nested sizes of the values its expressions
	// compare, so each is measured once.
	nestedSizes map[nestedValue]uint64
}

func newCheck(ctx context.Context) *check {
	return &check{ctx: ctx, remaining: checkCostBudget, nestedSizes: map[nestedValue]uint64{}}
}

// evaluate checks action against boundaries, with vars. Every rule for the
// action is evaluated, so the trace shows them all.
func evaluate(ctx context.Context, action Action, boundaries []*Boundary, vars map[string]any) *Decision {
	c := newCheck(ctx)
	decision := &Decision{
		ID:         "rbpd_" + rand.Text(),
		Action:     action,
		Variables:  vars,
		DecidedAt:  time.Now(),
		Boundaries: []BoundaryRef{},
		Rules:      []RuleTrace{},
	}

	// A boundary attached to both a mesh and an access point is checked
	// once.
	ordered := slices.SortedFunc(slices.Values(boundaries), func(a, b *Boundary) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	ordered = slices.CompactFunc(ordered, func(a, b *Boundary) bool { return a.ID != "" && a.ID == b.ID })
	for _, boundary := range ordered {
		decision.Boundaries = append(decision.Boundaries, BoundaryRef{ID: boundary.ID, Name: boundary.Name})
	}

	var evaluated []evaluatedRule
	for _, boundary := range ordered {
		for _, rule := range boundary.Rules {
			if rule.Action != action {
				continue
			}
			trace := RuleTrace{
				Boundary:   boundary.Name,
				Name:       rule.Name,
				Effect:     rule.Effect,
				ReportOnly: boundary.ReportOnly || rule.ReportOnly,
			}
			result := evaluatedRule{boundary: boundary, rule: rule, enforced: !trace.ReportOnly}

			when, failed := rule.when.eval(c, vars)
			trace.When = when
			result.refuses = !failed && when == true
			result.failed = failed
			decision.Rules = append(decision.Rules, trace)
			evaluated = append(evaluated, result)
		}
	}

	decideOutcome(c, decision, evaluated, vars)
	if decision.Refused() {
		return decision
	}

	// The rules judged what the caller asked for. What modifications set is
	// the system's own, so no rule refuses it.
	if failed := modify(c, decision, ordered, maps.Clone(vars)); failed != nil {
		decision.Outcome = Denied
		decision.Reason = ReasonError
		decision.Message = ""
		decision.Boundary = failed.Boundary
		decision.Rule = failed.Name
	}
	return decision
}

// decideOutcome sets the outcome of decision from the evaluated rules: the
// first enforced rule that denies or fails denies; otherwise the first
// enforced one that asks makes the call wait for approval; otherwise the
// first report-only one says what would have happened.
func decideOutcome(c *check, decision *Decision, evaluated []evaluatedRule, vars map[string]any) {
	// An expression that fails refuses, whatever the rule's effect.
	denies := func(rule evaluatedRule) bool { return rule.failed || (rule.refuses && rule.rule.Effect == Deny) }
	asks := func(rule evaluatedRule) bool { return !rule.failed && rule.refuses && rule.rule.Effect == Ask }
	enforced := func(applies func(evaluatedRule) bool) func(evaluatedRule) bool {
		return func(rule evaluatedRule) bool { return rule.enforced && applies(rule) }
	}
	decision.Outcome = Allowed
	i := -1
	for _, candidate := range []struct {
		applies func(evaluatedRule) bool
		outcome Outcome
	}{
		{enforced(denies), Denied},
		{enforced(asks), Asked},
		{denies, WouldDeny},
		{asks, WouldAsk},
	} {
		if i = slices.IndexFunc(evaluated, candidate.applies); i >= 0 {
			decision.Outcome = candidate.outcome
			break
		}
	}
	if i < 0 {
		return
	}
	refused := evaluated[i]
	decision.Boundary = refused.boundary.Name
	decision.Rule = refused.rule.Name
	if refused.failed {
		decision.Reason = ReasonError
	} else {
		decision.Reason = ReasonRule
		decision.Message = refused.rule.message.render(c, vars)
	}
}

// modify makes the modifications of action in boundaries to the tags of what
// it creates, in order: by boundary name, then by the modification's place in
// its boundary. Each sees the tags the ones before it
// set. A report-only boundary makes none. It returns the trace of a
// modification that failed, which refuses the action.
func modify(c *check, decision *Decision, boundaries []*Boundary, vars map[string]any) *ModificationTrace {
	for _, boundary := range boundaries {
		if boundary.ReportOnly {
			continue
		}
		for _, modification := range boundary.Modifications {
			if modification.Action != decision.Action {
				continue
			}
			trace := ModificationTrace{Boundary: boundary.Name, Name: modification.Name}
			when, failed := modification.when.eval(c, vars)
			trace.When = when
			if !failed && when == true {
				if err := modification.apply(c, decision, vars); err != nil {
					trace.Error = err.Error()
					failed = true
				} else {
					trace.Applied = true
				}
			}
			decision.Modifications = append(decision.Modifications, trace)
			if failed {
				return &decision.Modifications[len(decision.Modifications)-1]
			}
		}
	}
	return nil
}

// apply makes the modification's changes to decision and to vars, which the
// next modification reads. Each expression reads vars as they were before
// any change. A tag set to no values is removed.
func (m *Modification) apply(c *check, decision *Decision, vars map[string]any) error {
	target, setsTags := modifiedTags[m.Action]
	var tags Tags
	if setsTags && len(m.setTags) > 0 {
		tags = maps.Clone(tagsOf(vars[target]))
		if tags == nil {
			tags = Tags{}
		}
		for _, name := range slices.Sorted(maps.Keys(m.setTags)) {
			values, err := m.setTags[name].tagValues(c, vars)
			if err != nil {
				return fmt.Errorf("set_tags %s: %w", name, err)
			}
			if len(values) == 0 {
				delete(tags, name)
			} else {
				tags[name] = values
			}
		}
	}
	var tracing any
	if m.setTracing != nil {
		value, failed := m.setTracing.eval(c, vars)
		if failed {
			return fmt.Errorf("set_tracing: %v", value)
		}
		tracing = value
	}
	var arguments map[string]any
	if len(m.setArguments) > 0 {
		given, _ := vars["arguments"].(JSONObject)
		arguments = maps.Clone(given.values)
		if arguments == nil {
			arguments = map[string]any{}
		}
		for _, name := range slices.Sorted(maps.Keys(m.setArguments)) {
			value, err := m.setArguments[name].jsonValue(c, vars)
			if err != nil {
				return fmt.Errorf("set_arguments %s: %w", name, err)
			}
			arguments[name] = value
		}
	}

	if tags != nil {
		vars[target] = withTags(vars[target], tags)
		decision.Tags = tags
	}
	if traced, ok := tracing.(bool); ok {
		conversation := vars["conversation"].(Conversation)
		conversation.Tracing = traced
		vars["conversation"] = conversation
		decision.Tracing = &traced
	}
	if arguments != nil {
		vars["arguments"] = NewJSONObject(arguments)
		decision.Arguments = arguments
		if decision.argumentSetters == nil {
			decision.argumentSetters = map[string]int{}
		}
		for name := range m.setArguments {
			decision.argumentSetters[name] = len(decision.Modifications)
		}
	}
	return nil
}

// jsonValue evaluates an expression that gives any JSON value.
func (e *expression) jsonValue(c *check, vars map[string]any) (any, error) {
	out, err := e.run(c, vars)
	if err != nil {
		return nil, err
	}
	return jsonOf(out)
}

// jsonOf is a CEL value as the Go value encoding/json writes the same JSON
// for: a string, a number, a bool, nil, a list or an object with string keys.
func jsonOf(value ref.Val) (any, error) {
	switch v := value.(type) {
	case types.String:
		return string(v), nil
	case types.Int:
		return int64(v), nil
	case types.Uint:
		return uint64(v), nil
	case types.Double:
		return float64(v), nil
	case types.Bool:
		return bool(v), nil
	case types.Null:
		return nil, nil
	case traits.Lister:
		var list []any
		for it := v.Iterator(); it.HasNext() == types.True; {
			item, err := jsonOf(it.Next())
			if err != nil {
				return nil, err
			}
			list = append(list, item)
		}
		if list == nil {
			list = []any{}
		}
		return list, nil
	case traits.Mapper:
		object := map[string]any{}
		for it := v.Iterator(); it.HasNext() == types.True; {
			key := it.Next()
			name, ok := key.(types.String)
			if !ok {
				return nil, fmt.Errorf("an object key must be a string, not %s", key.Type().TypeName())
			}
			item, err := jsonOf(v.Get(key))
			if err != nil {
				return nil, err
			}
			object[string(name)] = item
		}
		return object, nil
	}
	return nil, fmt.Errorf("%s is not a JSON value", value.Type().TypeName())
}

// FixedArguments are the names of the arguments that tool.call
// modifications set on tool, in conversation answering request on mesh.
// They are taken out of the tool when it is offered, and set when it is
// called.
func FixedArguments(ctx context.Context, boundaries []*Boundary, mesh Mesh, conversation Conversation, request Request, tool Tool) []string {
	c := newCheck(ctx)
	vars := map[string]any{
		"mesh":         mesh,
		"tool":         tool,
		"conversation": conversation,
		"request":      request,
	}
	fixed := map[string]bool{}
	for _, boundary := range boundaries {
		if boundary.ReportOnly {
			continue
		}
		for _, modification := range boundary.Modifications {
			if modification.Action != ToolCall {
				continue
			}
			if when, failed := modification.when.eval(c, vars); failed || when != true {
				continue
			}
			for name := range modification.setArguments {
				fixed[name] = true
			}
		}
	}
	return slices.Sorted(maps.Keys(fixed))
}

// tagValues evaluates an expression that gives a string or a list of
// strings.
func (e *expression) tagValues(c *check, vars map[string]any) ([]string, error) {
	out, err := e.run(c, vars)
	if err != nil {
		return nil, err
	}
	switch value := out.Value().(type) {
	case string:
		return []string{value}, nil
	}
	list, err := out.ConvertToNative(reflect.TypeFor[[]string]())
	if err != nil {
		return nil, errors.New("not a string or a list of strings")
	}
	return list.([]string), nil
}

// tagsOf is the tags of the conversation or request a variable holds.
func tagsOf(v any) Tags {
	switch created := v.(type) {
	case Conversation:
		return created.Tags
	case Request:
		return created.Tags
	}
	return nil
}

// withTags is a variable's conversation or request with tags.
func withTags(v any, tags Tags) any {
	switch created := v.(type) {
	case Conversation:
		created.Tags = tags
		return created
	case Request:
		created.Tags = tags
		return created
	}
	return v
}

// run evaluates the expression with vars, as part of check c. A variable that
// is a nil pointer, such as the route of a caller that names a mesh version
// directly, is null.
//
// It first estimates the most the expression can cost with these variables,
// and refuses one over the limit, or over what is left of the check's
// budget, without running it. CEL checks its cost limit after each function
// returns, so a function such as replace could otherwise build a result far
// over the limit first.
func (e *expression) run(c *check, vars map[string]any) (ref.Val, error) {
	bound := make(map[string]any, len(vars))
	for name, value := range vars {
		if v := reflect.ValueOf(value); v.Kind() == reflect.Pointer && v.IsNil() {
			value = types.NullValue
		}
		bound[name] = value
	}
	estimate, err := e.env.EstimateCost(e.checked, inputCost{vars: bound, nestedSizes: c.nestedSizes})
	if err != nil {
		return nil, err
	}
	if estimate.Max > costLimit {
		return nil, fmt.Errorf("could cost up to %d with these values, more than the limit of %d", estimate.Max, costLimit)
	}
	if estimate.Max > c.remaining {
		return nil, fmt.Errorf("could cost up to %d with these values, more than the %d left of the check's budget of %d", estimate.Max, c.remaining, checkCostBudget)
	}
	out, details, err := e.program.ContextEval(c.ctx, bound)
	if details != nil && details.ActualCost() != nil {
		c.remaining -= min(*details.ActualCost(), c.remaining)
	}
	return out, err
}

// eval evaluates a boolean expression. A missing expression is true. It
// returns the error message in place of the value when the expression fails.
func (e *expression) eval(c *check, vars map[string]any) (any, bool) {
	if e == nil {
		return true, false
	}
	out, err := e.run(c, vars)
	if err != nil {
		return "error: " + err.Error(), true
	}
	value, ok := out.Value().(bool)
	if !ok {
		return "error: not true or false", true
	}
	return value, false
}
