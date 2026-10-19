package policy

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/ext"
	"gopkg.in/yaml.v3"
)

// costLimit bounds the work one expression may do, so a policy can't make
// evaluation slow.
const costLimit = 100_000

// Effect is what a rule does when it applies.
type Effect string

const (
	Allow Effect = "allow"
	Deny  Effect = "deny"
)

// document is a policy as it is written.
type document struct {
	Name          string         `yaml:"name"`
	Description   string         `yaml:"description"`
	ReportOnly    bool           `yaml:"report_only"`
	Rules         []documentRule `yaml:"rules"`
	Modifications yaml.Node      `yaml:"modifications"`
}

type documentRule struct {
	Name       string `yaml:"name"`
	Action     Action `yaml:"action"`
	Match      string `yaml:"match"`
	When       string `yaml:"when"`
	Effect     Effect `yaml:"effect"`
	Message    string `yaml:"message"`
	ReportOnly bool   `yaml:"report_only"`
}

// Policy is a compiled policy.
type Policy struct {
	ID          string
	Name        string
	Description string
	ReportOnly  bool
	Rules       []*Rule
}

// Rule is a compiled rule.
type Rule struct {
	Name       string
	Action     Action
	Effect     Effect
	Message    string
	ReportOnly bool

	// match and when are nil when the rule leaves them out.
	match *expression
	when  *expression
}

type expression struct {
	source  string
	program cel.Program
}

// ParseError reports what is wrong with a policy document.
type ParseError struct {
	Problems []string
}

func (e *ParseError) Error() string {
	return strings.Join(e.Problems, "; ")
}

// Parse compiles a policy document. A document that isn't a valid policy
// gets a *ParseError listing every problem found.
func Parse(id, source string) (*Policy, error) {
	var doc document
	decoder := yaml.NewDecoder(strings.NewReader(source))
	decoder.KnownFields(true)
	if err := decoder.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, &ParseError{Problems: []string{yamlProblem(err)}}
	}

	var problems []string
	if doc.Name == "" {
		problems = append(problems, "name is required")
	}
	if !doc.Modifications.IsZero() {
		problems = append(problems, "modifications are not supported yet")
	}

	policy := &Policy{ID: id, Name: doc.Name, Description: doc.Description, ReportOnly: doc.ReportOnly}
	seen := map[string]bool{}
	for i, written := range doc.Rules {
		label := fmt.Sprintf("rule %d", i+1)
		if written.Name != "" {
			label = fmt.Sprintf("rule %q", written.Name)
		}
		problem := func(format string, args ...any) {
			problems = append(problems, label+": "+fmt.Sprintf(format, args...))
		}

		if written.Name == "" {
			problem("name is required")
		} else if seen[written.Name] {
			problem("another rule has this name")
		}
		seen[written.Name] = true

		envs, ok := environments[written.Action]
		if !ok {
			problem("action must be one of %s", actionList())
			continue
		}
		if written.Effect != Allow && written.Effect != Deny {
			problem("effect must be allow or deny")
		}
		if written.Message != "" && written.Effect == Allow {
			problem("message is only for deny rules")
		}

		rule := &Rule{
			Name:       written.Name,
			Action:     written.Action,
			Effect:     written.Effect,
			Message:    written.Message,
			ReportOnly: written.ReportOnly,
		}
		var err error
		if written.Match != "" {
			if rule.match, err = compile(envs.match, written.Match); err != nil {
				problem("match: %v", err)
			}
		}
		if written.When != "" {
			if rule.when, err = compile(envs.when, written.When); err != nil {
				problem("when: %v", err)
			}
		}
		policy.Rules = append(policy.Rules, rule)
	}
	if len(problems) > 0 {
		return nil, &ParseError{Problems: problems}
	}
	return policy, nil
}

// Warnings returns what is likely wrong with a policy that parsed.
func (p *Policy) Warnings() []string {
	if !slices.ContainsFunc(p.Rules, func(rule *Rule) bool { return rule.Effect == Allow }) {
		return []string{"the policy has no allow rule, so wherever it is attached every action is refused unless another policy allows it"}
	}
	return nil
}

// yamlProblem is a YAML error without the library's prefix.
func yamlProblem(err error) string {
	return strings.TrimPrefix(err.Error(), "yaml: ")
}

func actionList() string {
	names := make([]string, len(actions))
	for i, action := range actions {
		names[i] = string(action)
	}
	return strings.Join(names, ", ")
}

// actionEnvironments are the CEL environments of one action's rules.
type actionEnvironments struct {
	// match reads only the target.
	match *cel.Env
	// when reads the target, the caller, the conversation and the request.
	when *cel.Env
}

var environments = func() map[Action]actionEnvironments {
	types := ext.NativeTypes(
		ext.ParseStructTags(true),
		reflect.TypeFor[Mesh](),
		reflect.TypeFor[Route](),
		reflect.TypeFor[Intent](),
		reflect.TypeFor[Conversation](),
		reflect.TypeFor[Request](),
		reflect.TypeFor[CallerAttributes](),
		reflect.TypeFor[AccessPoint](),
	)
	variable := map[string]cel.EnvOption{
		"mesh":         cel.Variable("mesh", cel.ObjectType("policy.Mesh")),
		"route":        cel.Variable("route", cel.ObjectType("policy.Route")),
		"intent":       cel.Variable("intent", cel.ObjectType("policy.Intent")),
		"conversation": cel.Variable("conversation", cel.ObjectType("policy.Conversation")),
		"request":      cel.Variable("request", cel.ObjectType("policy.Request")),
		"caller":       cel.Variable("caller", cel.ObjectType("policy.CallerAttributes")),
		"access_point": cel.Variable("access_point", cel.ObjectType("policy.AccessPoint")),
		// Claims can hold any JSON value, which a native type can't, so the
		// token is a map with subject and claims.
		"token": cel.Variable("token", cel.MapType(cel.StringType, cel.DynType)),
	}
	env := func(names ...string) *cel.Env {
		opts := []cel.EnvOption{types, ext.Strings()}
		for _, name := range names {
			opts = append(opts, variable[name])
		}
		e, err := cel.NewEnv(opts...)
		if err != nil {
			panic(err)
		}
		return e
	}
	caller := []string{"caller", "access_point", "token"}
	return map[Action]actionEnvironments{
		ConversationCreate: {
			match: env("mesh", "route"),
			when:  env(append([]string{"mesh", "route", "conversation"}, caller...)...),
		},
		RequestCreate: {
			match: env("mesh", "route", "intent"),
			when:  env(append([]string{"mesh", "route", "intent", "conversation", "request"}, caller...)...),
		},
	}
}()

// compile type-checks a boolean expression and plans it.
func compile(env *cel.Env, source string) (*expression, error) {
	checked, issues := env.Compile(source)
	if issues != nil && issues.Err() != nil {
		return nil, errors.New(oneLine(issues.String()))
	}
	if checked.OutputType() != cel.BoolType {
		return nil, fmt.Errorf("must be true or false, not %s", checked.OutputType())
	}
	program, err := env.Program(checked, cel.CostLimit(costLimit))
	if err != nil {
		return nil, err
	}
	return &expression{source: source, program: program}, nil
}

// oneLine keeps the errors of CEL's issue report, which also quotes the
// expression with a caret under the problem.
func oneLine(report string) string {
	var errs []string
	for line := range strings.Lines(report) {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "ERROR: <input>:"); ok {
			errs = append(errs, rest)
		}
	}
	if len(errs) == 0 {
		return strings.TrimSpace(report)
	}
	return strings.Join(errs, "; ")
}
