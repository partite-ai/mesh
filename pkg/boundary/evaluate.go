package boundary

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"
)

// Outcome is what a decision came to.
type Outcome string

const (
	Allowed Outcome = "allow"
	Denied  Outcome = "deny"
	// WouldDeny is an allowed action that report-only rules or boundaries
	// would have refused.
	WouldDeny Outcome = "would_deny"
)

// Reason is why a decision refused, or would have.
type Reason string

const (
	// ReasonRule is a deny rule that applied.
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

// RuleTrace is how one rule evaluated. Match and When are true, false, or
// the error the expression failed with. When is left out when it wasn't
// evaluated.
type RuleTrace struct {
	Boundary   string `json:"boundary"`
	Name       string `json:"name"`
	Effect     Effect `json:"effect"`
	Match      any    `json:"match"`
	When       any    `json:"when,omitempty"`
	ReportOnly bool   `json:"report_only,omitempty"`
}

// ModificationTrace is how one modification evaluated. Match and When are
// as in RuleTrace; Error is the error an operation failed with.
type ModificationTrace struct {
	Boundary string `json:"boundary"`
	Name     string `json:"name"`
	Match    any    `json:"match"`
	When     any    `json:"when,omitempty"`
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

// evaluate checks action against boundaries, with vars. Every rule for the
// action is evaluated, so the trace shows them all.
func evaluate(action Action, boundaries []*Boundary, vars map[string]any) *Decision {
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

			matched, failed := rule.match.eval(vars)
			trace.Match = matched
			if !failed && matched == true {
				var when any
				when, failed = rule.when.eval(vars)
				trace.When = when
				result.refuses = !failed && when == true
			}
			result.failed = failed
			decision.Rules = append(decision.Rules, trace)
			evaluated = append(evaluated, result)
		}
	}

	decideOutcome(decision, evaluated)
	if decision.Refused() {
		return decision
	}

	// The rules judged what the caller asked for. What modifications set is
	// the system's own, so no rule refuses it.
	if failed := modify(decision, ordered, maps.Clone(vars)); failed != nil {
		decision.Outcome = Denied
		decision.Reason = ReasonError
		decision.Message = ""
		decision.Boundary = failed.Boundary
		decision.Rule = failed.Name
	}
	return decision
}

// decideOutcome sets the outcome of decision from the evaluated rules: the
// first enforced rule that refused or failed denies, and otherwise the first
// report-only one would have.
func decideOutcome(decision *Decision, evaluated []evaluatedRule) {
	refusing := func(rule evaluatedRule) bool { return rule.refuses || rule.failed }
	enforcedRefusing := func(rule evaluatedRule) bool { return rule.enforced && refusing(rule) }
	i := slices.IndexFunc(evaluated, enforcedRefusing)
	decision.Outcome = Denied
	if i < 0 {
		i = slices.IndexFunc(evaluated, refusing)
		decision.Outcome = WouldDeny
	}
	if i < 0 {
		decision.Outcome = Allowed
		return
	}
	refused := evaluated[i]
	decision.Boundary = refused.boundary.Name
	decision.Rule = refused.rule.Name
	if refused.failed {
		decision.Reason = ReasonError
	} else {
		decision.Reason = ReasonRule
		decision.Message = refused.rule.Message
	}
}

// modify makes the modifications of action in boundaries to the tags of what
// it creates, in order: by boundary name, then by the modification's place in
// its boundary. Each sees the tags the ones before it
// set. A report-only boundary makes none. It returns the trace of a
// modification that failed, which refuses the action.
func modify(decision *Decision, boundaries []*Boundary, vars map[string]any) *ModificationTrace {
	target, ok := modifiedTags[decision.Action]
	if !ok {
		return nil
	}
	for _, boundary := range boundaries {
		if boundary.ReportOnly {
			continue
		}
		for _, modification := range boundary.Modifications {
			if modification.Action != decision.Action {
				continue
			}
			trace := ModificationTrace{Boundary: boundary.Name, Name: modification.Name}
			matched, failed := modification.match.eval(vars)
			trace.Match = matched
			if !failed && matched == true {
				var when any
				when, failed = modification.when.eval(vars)
				trace.When = when
				if !failed && when == true {
					tags, err := modification.apply(tagsOf(vars[target]), vars)
					if err != nil {
						trace.Error = err.Error()
						failed = true
					} else {
						vars[target] = withTags(vars[target], tags)
						decision.Tags = tags
						trace.Applied = true
					}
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

// apply sets the modification's tags on a copy of tags. Each expression
// reads vars as they were before any was set. A tag set to no values is
// removed.
func (m *Modification) apply(tags Tags, vars map[string]any) (Tags, error) {
	changed := maps.Clone(tags)
	if changed == nil {
		changed = Tags{}
	}
	for _, name := range slices.Sorted(maps.Keys(m.setTags)) {
		values, err := m.setTags[name].tagValues(vars)
		if err != nil {
			return nil, fmt.Errorf("set_tags %s: %w", name, err)
		}
		if len(values) == 0 {
			delete(changed, name)
		} else {
			changed[name] = values
		}
	}
	return changed, nil
}

// tagValues evaluates an expression that gives a string or a list of
// strings.
func (e *expression) tagValues(vars map[string]any) ([]string, error) {
	out, _, err := e.program.Eval(vars)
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

// eval evaluates a boolean expression. A missing expression is true. It
// returns the error message in place of the value when the expression fails.
func (e *expression) eval(vars map[string]any) (any, bool) {
	if e == nil {
		return true, false
	}
	out, _, err := e.program.Eval(vars)
	if err != nil {
		return "error: " + err.Error(), true
	}
	value, ok := out.Value().(bool)
	if !ok {
		return "error: not true or false", true
	}
	return value, false
}
