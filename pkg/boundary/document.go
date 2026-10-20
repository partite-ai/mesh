package boundary

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/ext"
	"gopkg.in/yaml.v3"
)

// costLimit bounds the work one expression may do, so a boundary can't make
// evaluation slow.
const costLimit = 100_000

// Effect is what a rule does when it applies. A boundary only takes away: a
// rule refuses an action, or makes a tool call wait for the user to approve
// it.
type Effect string

const (
	Deny Effect = "deny"
	// Ask makes a tool call wait for the user to approve it.
	Ask Effect = "ask"
)

// document is a boundary as it is written.
type document struct {
	Name          string                 `yaml:"name"`
	Description   string                 `yaml:"description"`
	ReportOnly    bool                   `yaml:"report_only"`
	Rules         []documentRule         `yaml:"rules"`
	Modifications []documentModification `yaml:"modifications"`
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

type documentModification struct {
	Name   string `yaml:"name"`
	Action Action `yaml:"action"`
	Match  string `yaml:"match"`
	When   string `yaml:"when"`
	// SetTags are tag names, each with an expression that gives its values.
	SetTags map[string]string `yaml:"set_tags"`
	// SetTracing is an expression that gives whether a new conversation is
	// traced.
	SetTracing string `yaml:"set_tracing"`
	// SetArguments are argument names of a tool, each with an expression
	// that gives its value.
	SetArguments map[string]string `yaml:"set_arguments"`
}

// Boundary is a compiled boundary.
type Boundary struct {
	ID            string
	Name          string
	Description   string
	ReportOnly    bool
	Rules         []*Rule
	Modifications []*Modification
}

// Modification is a compiled modification: what the system sets on an
// action, once the action's rules allowed it. No rule refuses what it sets.
type Modification struct {
	Name   string
	Action Action

	// match and when are nil when the modification leaves them out.
	match *expression
	when  *expression
	// setTags are the tag names set, each with an expression that gives a
	// string or a list of strings.
	setTags map[string]*expression
	// setTracing gives whether a new conversation is traced, or is nil.
	setTracing *expression
	// setArguments are the arguments of a tool call set, each with an
	// expression that gives its value.
	setArguments map[string]*expression
}

// modifiedTags are the actions whose tags modifications set, each with the
// variable that holds the tags.
var modifiedTags = map[Action]string{
	ConversationCreate: "conversation",
	RequestCreate:      "request",
}

// modifiedActions are the actions modifications can be made at.
var modifiedActions = []Action{ConversationCreate, RequestCreate, ToolCall}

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

// ParseError reports what is wrong with a boundary document.
type ParseError struct {
	Problems []string
}

func (e *ParseError) Error() string {
	return strings.Join(e.Problems, "; ")
}

// Parse compiles a boundary document. A document that isn't a valid boundary
// gets a *ParseError listing every problem found.
func Parse(id, source string) (*Boundary, error) {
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

	boundary := &Boundary{ID: id, Name: doc.Name, Description: doc.Description, ReportOnly: doc.ReportOnly}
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
		switch {
		case written.Effect == Ask && written.Action != ToolCall:
			problem("effect ask is only for %s", ToolCall)
		case written.Effect != Deny && written.Effect != Ask:
			problem("effect must be deny or ask")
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
		boundary.Rules = append(boundary.Rules, rule)
	}
	for i, written := range doc.Modifications {
		label := fmt.Sprintf("modification %d", i+1)
		if written.Name != "" {
			label = fmt.Sprintf("modification %q", written.Name)
		}
		problem := func(format string, args ...any) {
			problems = append(problems, label+": "+fmt.Sprintf(format, args...))
		}

		if written.Name == "" {
			problem("name is required")
		} else if seen[written.Name] {
			problem("a rule or another modification has this name")
		}
		seen[written.Name] = true

		if !slices.Contains(modifiedActions, written.Action) {
			problem("action must be %s, %s or %s", ConversationCreate, RequestCreate, ToolCall)
			continue
		}
		envs := environments[written.Action]
		modification := &Modification{Name: written.Name, Action: written.Action}
		var err error
		if written.Match != "" {
			if modification.match, err = compile(envs.match, written.Match); err != nil {
				problem("match: %v", err)
			}
		}
		// A tool's fixed arguments are taken out of it when it is offered,
		// before there are any arguments, so whether they apply can't read
		// them.
		if written.When != "" {
			if modification.when, err = compile(envs.modificationWhen, written.When); err != nil {
				problem("when: %v", err)
			}
		}

		_, setsTags := modifiedTags[written.Action]
		switch {
		case len(written.SetTags) > 0 && !setsTags:
			problem("set_tags is for %s and %s", ConversationCreate, RequestCreate)
		case written.SetTracing != "" && written.Action != ConversationCreate:
			problem("set_tracing is for %s", ConversationCreate)
		case len(written.SetArguments) > 0 && written.Action != ToolCall:
			problem("set_arguments is for %s", ToolCall)
		case len(written.SetTags) == 0 && written.SetTracing == "" && len(written.SetArguments) == 0:
			problem("set at least one of set_tags, set_tracing and set_arguments")
		}
		modification.setTags = make(map[string]*expression, len(written.SetTags))
		for _, name := range slices.Sorted(maps.Keys(written.SetTags)) {
			if name == "" {
				problem("set_tags: a tag name is empty")
				continue
			}
			if modification.setTags[name], err = compileTagValue(envs.when, written.SetTags[name]); err != nil {
				problem("set_tags %s: %v", name, err)
			}
		}
		if written.SetTracing != "" {
			if modification.setTracing, err = compile(envs.when, written.SetTracing); err != nil {
				problem("set_tracing: %v", err)
			}
		}
		modification.setArguments = make(map[string]*expression, len(written.SetArguments))
		for _, name := range slices.Sorted(maps.Keys(written.SetArguments)) {
			if name == "" {
				problem("set_arguments: an argument name is empty")
				continue
			}
			if modification.setArguments[name], err = compileValue(envs.when, written.SetArguments[name]); err != nil {
				problem("set_arguments %s: %v", name, err)
			}
		}
		boundary.Modifications = append(boundary.Modifications, modification)
	}
	if len(problems) > 0 {
		return nil, &ParseError{Problems: problems}
	}
	return boundary, nil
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
	// match reads only what the action is on.
	match *cel.Env
	// when also reads the conversation, the request and the caller.
	when *cel.Env
	// modificationWhen is when without a tool call's arguments, which a
	// modification can't read.
	modificationWhen *cel.Env
}

var environments = func() map[Action]actionEnvironments {
	types := ext.NativeTypes(append([]any{ext.ParseStructTags(true)}, objectTypes()...)...)
	env := func(names []string) *cel.Env {
		opts := []cel.EnvOption{types, ext.Strings()}
		for _, name := range names {
			opts = append(opts, cel.Variable(name, variables[name].celType()))
		}
		e, err := cel.NewEnv(opts...)
		if err != nil {
			panic(err)
		}
		return e
	}
	environments := map[Action]actionEnvironments{}
	for action, parts := range actionVariables {
		withoutArguments := slices.DeleteFunc(slices.Clone(parts[ExpressionWhen]), func(name string) bool { return name == "arguments" })
		environments[action] = actionEnvironments{match: env(parts[ExpressionMatch]), when: env(parts[ExpressionWhen]), modificationWhen: env(withoutArguments)}
	}
	return environments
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

// compileTagValue type-checks an expression that gives a tag's values: a
// string, or a list of strings.
func compileTagValue(env *cel.Env, source string) (*expression, error) {
	if source == "" {
		return nil, errors.New("is required")
	}
	checked, issues := env.Compile(source)
	if issues != nil && issues.Err() != nil {
		return nil, errors.New(oneLine(issues.String()))
	}
	switch checked.OutputType().String() {
	case cel.StringType.String(), cel.ListType(cel.StringType).String(), cel.DynType.String(), cel.ListType(cel.DynType).String():
	default:
		return nil, fmt.Errorf("must be a string or a list of strings, not %s", checked.OutputType())
	}
	program, err := env.Program(checked, cel.CostLimit(costLimit))
	if err != nil {
		return nil, err
	}
	return &expression{source: source, program: program}, nil
}

// compileValue type-checks an expression that gives any JSON value and plans
// it.
func compileValue(env *cel.Env, source string) (*expression, error) {
	if source == "" {
		return nil, errors.New("is required")
	}
	checked, issues := env.Compile(source)
	if issues != nil && issues.Err() != nil {
		return nil, errors.New(oneLine(issues.String()))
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
