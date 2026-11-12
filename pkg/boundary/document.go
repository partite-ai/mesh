package boundary

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
	"github.com/google/cel-go/ext"
)

// costLimit bounds the work one expression may do, so a boundary can't make
// evaluation slow.
const costLimit = 100_000

// checkCostBudget bounds the work of one check across every expression it
// runs, the equal of ten expressions at costLimit.
const checkCostBudget = 10 * costLimit

// programOptions are how every boundary expression is planned. Literals of
// constants are built once, when the program is planned: CEL charges nothing
// for constants, so a large literal inside a loop would otherwise be built
// again on every iteration for free. A loop checks every 100 iterations
// whether the check's context is done.
var programOptions = []cel.ProgramOption{
	cel.CostLimit(costLimit),
	cel.EvalOptions(cel.OptOptimize),
	cel.InterruptCheckFrequency(100),
}

// maxRules and maxModifications bound how many expressions a check runs for
// one boundary, since each may cost up to costLimit.
const (
	maxRules         = 1000
	maxModifications = 1000
)

// maxExpressionBytes bounds the text of a boundary's expressions. A compiled
// expression keeps about 80 times its text in memory, the cache keeps
// compiled boundaries for every check, and a boundary at the limit takes
// about a quarter of a second to compile.
const maxExpressionBytes = 32 << 10

// Effect is what a rule does when it applies. A boundary only takes away: a
// rule refuses an action, or makes a tool call wait for the user to approve
// it.
type Effect string

const (
	Deny Effect = "deny"
	// Ask makes a tool call wait for the user to approve it.
	Ask Effect = "ask"
)

// Definition is a boundary as it is written and stored. Expressions are CEL
// source, compiled by Compile.
type Definition struct {
	Name          string                   `json:"name"`
	Description   string                   `json:"description,omitempty"`
	ReportOnly    bool                     `json:"report_only,omitempty"`
	Rules         []RuleDefinition         `json:"rules,omitempty"`
	Modifications []ModificationDefinition `json:"modifications,omitempty"`
}

// RuleDefinition is a rule as it is written. When is empty when the rule
// leaves it out, and the rule then applies to every action of its kind.
type RuleDefinition struct {
	Name       string `json:"name"`
	Action     Action `json:"action"`
	When       string `json:"when,omitempty"`
	Effect     Effect `json:"effect"`
	Message    string `json:"message,omitempty"`
	ReportOnly bool   `json:"report_only,omitempty"`
}

// ModificationDefinition is a modification as it is written.
type ModificationDefinition struct {
	Name   string `json:"name"`
	Action Action `json:"action"`
	// When is empty when the modification leaves it out, and it then applies
	// to every action of its kind.
	When string `json:"when,omitempty"`
	// SetTags are tag names, each with an expression that gives its values.
	SetTags map[string]string `json:"set_tags,omitempty"`
	// SetTracing is an expression that gives whether a new conversation is
	// traced.
	SetTracing string `json:"set_tracing,omitempty"`
	// SetArguments are argument names of a tool, each with an expression
	// that gives its value.
	SetArguments map[string]string `json:"set_arguments,omitempty"`
}

// Boundary is a compiled boundary.
type Boundary struct {
	ID            string
	Name          string
	Description   string
	ReportOnly    bool
	Rules         []*Rule
	Modifications []*Modification
	// Warnings are what the boundary's expressions read that is likely to
	// surprise, such as a field of a route they don't check is there. A
	// boundary with warnings is valid.
	Warnings []string

	// compiledBytes is about how much memory the compiled boundary holds.
	compiledBytes int
}

// Modification is a compiled modification: what the system sets on an
// action, once the action's rules allowed it. No rule refuses what it sets.
type Modification struct {
	Name   string
	Action Action

	// when is nil when the modification leaves it out.
	when *expression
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
	Name   string
	Action Action
	Effect Effect
	// Message is the message as it is written, with its ${...}.
	Message    string
	ReportOnly bool

	// when is nil when the rule leaves it out.
	when *expression
	// message renders the message with what it embeds, or is nil when the
	// rule has none.
	message *messageTemplate
}

type expression struct {
	source  string
	env     *cel.Env
	checked *cel.Ast
	program cel.Program
}

// warn notes the warnings of a compiled expression of action, saying where it
// is.
func (b *Boundary) warn(_ Action, where string, compiled *expression) {
	for _, warning := range expressionWarnings(compiled.checked) {
		b.Warnings = append(b.Warnings, where+": "+warning)
	}
}

// CheckExpression compiles one expression of part, for action, as a boundary
// would, and returns its warnings. An expression that doesn't compile is an
// error.
func CheckExpression(action Action, part ExpressionPart, source string) ([]string, error) {
	envs, ok := environments[action]
	if !ok {
		return nil, fmt.Errorf("action must be one of %s", actionList())
	}
	if part == ExpressionRuleMessage {
		warnings := []string{}
		_, err := compileMessage(envs.when, source, func(embedded string, compiled *expression) {
			for _, warning := range expressionWarnings(compiled.checked) {
				warnings = append(warnings, "${"+embedded+"}: "+warning)
			}
		})
		if err != nil {
			return nil, err
		}
		return warnings, nil
	}
	var compiled *expression
	var err error
	switch part {
	case ExpressionRuleWhen:
		compiled, err = compile(envs.when, source)
	case ExpressionModificationWhen:
		compiled, err = compile(envs.modificationWhen, source)
	case ExpressionModificationSet:
		compiled, err = compileValue(envs.when, source)
	default:
		return nil, fmt.Errorf("no expression part %q", part)
	}
	if err != nil {
		return nil, err
	}
	warnings := expressionWarnings(compiled.checked)
	if warnings == nil {
		warnings = []string{}
	}
	return warnings, nil
}

// DefinitionError reports what is wrong with a boundary's definition.
type DefinitionError struct {
	Problems []string
}

func (e *DefinitionError) Error() string {
	return strings.Join(e.Problems, "; ")
}

// expressionSize is how many bytes of expressions the definition has, and
// how many expressions: a rule's condition and message, and a
// modification's condition and each value it sets.
func (doc *Definition) expressionSize() (expressionBytes, expressions int) {
	add := func(source string) {
		if source != "" {
			expressionBytes += len(source)
			expressions++
		}
	}
	for _, rule := range doc.Rules {
		add(rule.When)
		add(rule.Message)
	}
	for _, modification := range doc.Modifications {
		add(modification.When)
		add(modification.SetTracing)
		for _, value := range modification.SetTags {
			add(value)
		}
		for _, value := range modification.SetArguments {
			add(value)
		}
	}
	return expressionBytes, expressions
}

// Compile compiles a boundary's definition. One that isn't a valid boundary
// gets a *DefinitionError listing every problem found.
func Compile(id string, doc *Definition) (*Boundary, error) {
	var problems []string
	if doc.Name == "" {
		problems = append(problems, "name is required")
	}
	tooLarge := false
	if len(doc.Rules) > maxRules {
		problems = append(problems, fmt.Sprintf("has %d rules; the limit is %d", len(doc.Rules), maxRules))
		tooLarge = true
	}
	if len(doc.Modifications) > maxModifications {
		problems = append(problems, fmt.Sprintf("has %d modifications; the limit is %d", len(doc.Modifications), maxModifications))
		tooLarge = true
	}
	expressionBytes, expressions := doc.expressionSize()
	if expressionBytes > maxExpressionBytes {
		problems = append(problems, fmt.Sprintf("has %d bytes of expressions; the limit is %d", expressionBytes, maxExpressionBytes))
		tooLarge = true
	}
	// A boundary over the limits isn't compiled, so its size can't make
	// saving it slow either.
	if tooLarge {
		return nil, &DefinitionError{Problems: problems}
	}

	// Measured with cel-go: a compiled expression keeps about 80 bytes for
	// each byte of its text, and about 10 KB however short it is.
	boundary := &Boundary{ID: id, Name: doc.Name, Description: doc.Description, ReportOnly: doc.ReportOnly,
		compiledBytes: 80*expressionBytes + 10_000*expressions}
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

		env, ok := environments[written.Action]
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
		if written.When != "" {
			if rule.when, err = compile(env.when, written.When); err != nil {
				problem("when: %v", err)
			} else {
				boundary.warn(written.Action, label+": when", rule.when)
			}
		}
		if written.Message != "" {
			rule.message, err = compileMessage(env.when, written.Message, func(embedded string, compiled *expression) {
				boundary.warn(written.Action, label+": message ${"+embedded+"}", compiled)
			})
			if err != nil {
				problem("message: %v", err)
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
		if written.When != "" {
			if modification.when, err = compile(envs.modificationWhen, written.When); err != nil {
				problem("when: %v", err)
			} else {
				boundary.warn(written.Action, label+": when", modification.when)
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
			} else {
				boundary.warn(written.Action, label+": set_tags "+name, modification.setTags[name])
			}
		}
		if written.SetTracing != "" {
			if modification.setTracing, err = compile(envs.when, written.SetTracing); err != nil {
				problem("set_tracing: %v", err)
			} else {
				boundary.warn(written.Action, label+": set_tracing", modification.setTracing)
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
			} else {
				boundary.warn(written.Action, label+": set_arguments "+name, modification.setArguments[name])
			}
		}
		boundary.Modifications = append(boundary.Modifications, modification)
	}
	if len(problems) > 0 {
		return nil, &DefinitionError{Problems: problems}
	}
	return boundary, nil
}

func actionList() string {
	names := make([]string, len(actions))
	for i, action := range actions {
		names[i] = string(action)
	}
	return strings.Join(names, ", ")
}

// actionEnvironments are the CEL environments of one action's expressions.
type actionEnvironments struct {
	// when reads every variable of the action. A rule's when and what a
	// modification sets are compiled in it.
	when *cel.Env
	// modificationWhen is when without a tool call's arguments, which a
	// modification's when can't read.
	modificationWhen *cel.Env
}

// onlyFunction is list.only(): the one element of a list. A list of any
// other size fails, so reading one value from a list, such as a tag's values,
// fails when there are none or several.
var onlyFunction = cel.Function("only",
	cel.MemberOverload("list_only", []*cel.Type{cel.ListType(cel.TypeParamType("T"))}, cel.TypeParamType("T"),
		cel.UnaryBinding(func(value ref.Val) ref.Val {
			list, ok := value.(traits.Lister)
			if !ok {
				return types.NoSuchOverloadErr()
			}
			if size := list.Size().(types.Int); size != 1 {
				return types.NewErr("only() takes a list of one element, not %d", size)
			}
			return list.Get(types.IntZero)
		})))

var environments = func() map[Action]actionEnvironments {
	types := ext.NativeTypes(append([]any{ext.ParseStructTags(true)}, objectTypes()...)...)
	env := func(names []string) *cel.Env {
		// Optional types come before the native types, which are registered
		// on the provider they set up.
		opts := []cel.EnvOption{cel.OptionalTypes(), types, ext.Strings(), onlyFunction}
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
	for action, names := range actionVariables {
		environments[action] = actionEnvironments{when: env(names), modificationWhen: env(modificationWhenVariables(action))}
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
	program, err := env.Program(checked, programOptions...)
	if err != nil {
		return nil, err
	}
	return &expression{source: source, env: env, checked: checked, program: program}, nil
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
	program, err := env.Program(checked, programOptions...)
	if err != nil {
		return nil, err
	}
	return &expression{source: source, env: env, checked: checked, program: program}, nil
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
	program, err := env.Program(checked, programOptions...)
	if err != nil {
		return nil, err
	}
	return &expression{source: source, env: env, checked: checked, program: program}, nil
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
