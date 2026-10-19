package policy

import (
	"cmp"
	"crypto/rand"
	"maps"
	"slices"
	"time"
)

// Set is the policies attached to one thing, such as a mesh or an access
// point. Every set with enforced policies must allow an action, and any rule
// in any set may deny it.
type Set struct {
	SetRef
	Policies []*Policy
}

// SetRef names a set in a trace: the kind of thing its policies are attached
// to, and that thing's ID.
type SetRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Outcome is what a decision came to.
type Outcome string

const (
	Allowed Outcome = "allow"
	Denied  Outcome = "deny"
	// WouldDeny is an allowed action that report-only rules or policies
	// would have refused.
	WouldDeny Outcome = "would_deny"
)

// Reason is why a decision refused, or would have.
type Reason string

const (
	// ReasonRule is a deny rule that held.
	ReasonRule Reason = "rule"
	// ReasonError is an expression that failed, which refuses like a deny.
	ReasonError Reason = "error"
	// ReasonNoAllow is a set with policies where no allow rule held.
	ReasonNoAllow Reason = "no_allow"
)

// Decision is the result of checking an action, with the trace of how it was
// reached.
type Decision struct {
	ID      string  `json:"decision_id"`
	Action  Action  `json:"action"`
	Outcome Outcome `json:"decision"`
	Reason  Reason  `json:"reason,omitempty"`

	// Message, Policy and Rule are the message and names of the first rule
	// that denied, in order: by the set's place among the sets checked, then
	// by policy name, then by the rule's place in its policy.
	Message string `json:"message,omitempty"`
	Policy  string `json:"policy,omitempty"`
	Rule    string `json:"rule,omitempty"`

	// NotAllowedBy are the sets with enforced policies where no allow rule
	// held, whether or not a rule also denied.
	NotAllowedBy []SetRef `json:"not_allowed_by,omitempty"`

	Sets  []SetTrace  `json:"sets"`
	Rules []RuleTrace `json:"rules"`
	// Variables are the values the rules read.
	Variables map[string]any `json:"variables"`
	DecidedAt time.Time      `json:"decided_at"`
}

// SetTrace is how one set decided.
type SetTrace struct {
	SetRef
	Policies []string `json:"policies"`
	// Allowed is whether an enforced allow rule held. A set whose policies
	// are all report-only allows everything.
	Allowed bool `json:"allowed"`
}

// RuleTrace is how one rule evaluated. Match and When are true, false, or
// the error the expression failed with. When is left out when it wasn't
// evaluated.
type RuleTrace struct {
	Set        SetRef `json:"set"`
	Policy     string `json:"policy"`
	Name       string `json:"name"`
	Effect     Effect `json:"effect"`
	Match      any    `json:"match"`
	When       any    `json:"when,omitempty"`
	ReportOnly bool   `json:"report_only,omitempty"`
}

// Refused is whether the action is refused.
func (d *Decision) Refused() bool {
	return d.Outcome == Denied
}

// evaluatedRule is a rule with how it evaluated.
type evaluatedRule struct {
	// set is the place of the rule's set among the sets checked.
	set      int
	policy   *Policy
	rule     *Rule
	applies  bool
	failed   bool
	enforced bool
}

// evaluate checks action against the policies of each set, with vars and
// caller's variables. Every rule for the action is evaluated, so the trace
// shows them all.
func evaluate(action Action, caller Caller, sets []Set, vars map[string]any) *Decision {
	maps.Copy(vars, callerVariables(caller))
	decision := &Decision{
		ID:        "rpdn_" + rand.Text(),
		Action:    action,
		Variables: vars,
		DecidedAt: time.Now(),
		Sets:      []SetTrace{},
		Rules:     []RuleTrace{},
	}

	var evaluated []evaluatedRule
	for i, set := range sets {
		policies := slices.SortedFunc(slices.Values(set.Policies), func(a, b *Policy) int {
			return cmp.Compare(a.Name, b.Name)
		})
		for _, policy := range policies {
			for _, rule := range policy.Rules {
				if rule.Action != action {
					continue
				}
				trace := RuleTrace{
					Set:        set.SetRef,
					Policy:     policy.Name,
					Name:       rule.Name,
					Effect:     rule.Effect,
					ReportOnly: policy.ReportOnly || rule.ReportOnly,
				}
				result := evaluatedRule{set: i, policy: policy, rule: rule, enforced: !trace.ReportOnly}

				matched, failed := rule.match.eval(vars)
				trace.Match = matched
				if !failed && matched == true {
					var when any
					when, failed = rule.when.eval(vars)
					trace.When = when
					result.applies = !failed && when == true
				}
				result.failed = failed
				decision.Rules = append(decision.Rules, trace)
				evaluated = append(evaluated, result)
			}
		}
	}

	enforced := decide(sets, evaluated, true)
	for i, set := range sets {
		names := make([]string, len(set.Policies))
		for j, policy := range set.Policies {
			names[j] = policy.Name
		}
		slices.Sort(names)
		allowed := !slices.Contains(enforced.notAllowedBy, i)
		decision.Sets = append(decision.Sets, SetTrace{SetRef: set.SetRef, Policies: names, Allowed: allowed})
		if !allowed {
			decision.NotAllowedBy = append(decision.NotAllowedBy, set.SetRef)
		}
	}

	result := enforced
	switch {
	case enforced.refused():
		decision.Outcome = Denied
	case decide(sets, evaluated, false).refused():
		decision.Outcome = WouldDeny
		result = decide(sets, evaluated, false)
	default:
		decision.Outcome = Allowed
		return decision
	}
	if result.denied != nil {
		decision.Policy = result.denied.policy.Name
		decision.Rule = result.denied.rule.Name
		if result.denied.failed {
			decision.Reason = ReasonError
		} else {
			decision.Reason = ReasonRule
			decision.Message = result.denied.rule.Message
		}
	} else {
		decision.Reason = ReasonNoAllow
	}
	return decision
}

type setsDecision struct {
	// denied is the first rule that denied or failed.
	denied *evaluatedRule
	// notAllowedBy are the places of the sets that didn't allow.
	notAllowedBy []int
}

func (d setsDecision) refused() bool {
	return d.denied != nil || len(d.notAllowedBy) > 0
}

// decide comes to a decision from the evaluated rules, counting only
// enforced rules and policies when onlyEnforced is set.
func decide(sets []Set, evaluated []evaluatedRule, onlyEnforced bool) setsDecision {
	var result setsDecision
	for i, rule := range evaluated {
		if onlyEnforced && !rule.enforced {
			continue
		}
		if rule.failed || (rule.applies && rule.rule.Effect == Deny) {
			result.denied = &evaluated[i]
			break
		}
	}
	for i, set := range sets {
		counted := slices.ContainsFunc(set.Policies, func(policy *Policy) bool {
			return !onlyEnforced || !policy.ReportOnly
		})
		if !counted {
			continue
		}
		allowed := slices.ContainsFunc(evaluated, func(rule evaluatedRule) bool {
			return rule.set == i && (!onlyEnforced || rule.enforced) &&
				rule.applies && rule.rule.Effect == Allow
		})
		if !allowed {
			result.notAllowedBy = append(result.notAllowedBy, i)
		}
	}
	return result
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
