package boundary

import (
	"fmt"
	"maps"

	"github.com/google/cel-go/cel"
	celast "github.com/google/cel-go/common/ast"
	"github.com/google/cel-go/common/operators"
	"github.com/google/cel-go/common/types"
)

// nullVariables are the variables that are null when what they are is
// missing, each with when.
var nullVariables = map[string]string{
	"route": "the conversation names a mesh version directly",
}

// unsetFields are the fields that are unset when what they are is missing,
// each with when. A field of one that is unset reads as empty.
var unsetFields = map[string]string{
	"caller.access_point": "the caller didn't come through an access point",
	"tool.memory":         `tool.source.kind isn't "memory"`,
}

// kindFields are, for each field that says what kind something is, the field
// set for each kind, so tool.source.kind == "memory" tells tool.memory is set.
var kindFields = map[string]map[string]string{
	"tool.source.kind": {ToolSourceMemory: "tool.memory"},
}

// failingKeys are the maps where reading a key that isn't there fails, each
// with what a missing key is.
var failingKeys = map[string]string{
	"caller.claims": "the caller's token has no %s claim",
	"arguments":     "the call has no %s argument",
}

// expressionWarnings are what an expression reads that is likely to surprise:
// a field of what can be null or unset, or a key that can be missing, that
// the expression doesn't check first. Reading a field of null or a missing key
// fails, and a failing expression refuses the action.
func expressionWarnings(checked *cel.Ast) []string {
	w := warner{seen: map[string]bool{}}
	w.walk(checked.NativeRep().Expr(), map[string]bool{})
	return w.warnings
}

type warner struct {
	warnings []string
	seen     map[string]bool
}

func (w *warner) warn(format string, args ...any) {
	warning := fmt.Sprintf(format, args...)
	if !w.seen[warning] {
		w.seen[warning] = true
		w.warnings = append(w.warnings, warning)
	}
}

// walk looks for unchecked reads in e, where known are the paths checked
// already on the way to it.
func (w *warner) walk(e celast.Expr, known map[string]bool) {
	switch e.Kind() {
	case celast.SelectKind:
		sel := e.AsSelect()
		operand := pathOf(sel.Operand())
		w.checkOperand(operand, known)
		if !sel.IsTestOnly() {
			w.checkRead(operand, sel.FieldName(), known)
		}
		w.walk(sel.Operand(), known)
	case celast.CallKind:
		w.walkCall(e.AsCall(), known)
	case celast.ComprehensionKind:
		c := e.AsComprehension()
		for _, part := range []celast.Expr{c.IterRange(), c.AccuInit(), c.LoopCondition(), c.LoopStep(), c.Result()} {
			w.walk(part, known)
		}
	case celast.ListKind:
		for _, element := range e.AsList().Elements() {
			w.walk(element, known)
		}
	case celast.MapKind:
		for _, entry := range e.AsMap().Entries() {
			w.walk(entry.AsMapEntry().Key(), known)
			w.walk(entry.AsMapEntry().Value(), known)
		}
	case celast.StructKind:
		for _, field := range e.AsStruct().Fields() {
			w.walk(field.AsStructField().Value(), known)
		}
	}
}

func (w *warner) walkCall(call celast.CallExpr, known map[string]bool) {
	args := call.Args()
	switch call.FunctionName() {
	case operators.LogicalAnd:
		w.walk(args[0], known)
		w.walk(args[1], with(known, factsWhen(args[0], true)))
		return
	case operators.LogicalOr:
		w.walk(args[0], known)
		w.walk(args[1], with(known, factsWhen(args[0], false)))
		return
	case operators.Conditional:
		w.walk(args[0], known)
		w.walk(args[1], with(known, factsWhen(args[0], true)))
		w.walk(args[2], with(known, factsWhen(args[0], false)))
		return
	case operators.OptSelect, operators.OptIndex:
		// Reading with .? or [?] is what to do with something that can be
		// missing, from null too, so the read itself isn't checked.
		w.walk(args[0], known)
		return
	case operators.Index:
		operand := pathOf(args[0])
		w.checkOperand(operand, known)
		if key, ok := stringLiteral(args[1]); ok {
			w.checkRead(operand, key, known)
		}
	case operators.Equals, operators.NotEquals:
		for i, arg := range args {
			if isNull(args[1-i]) {
				if path := pathOf(arg); unsetFields[path] != "" {
					w.warn("%s is never null, so comparing it with null always gives the same answer; check has(%s)", path, path)
				}
			}
		}
	}
	if call.IsMemberFunction() {
		w.walk(call.Target(), known)
	}
	for _, arg := range args {
		w.walk(arg, known)
	}
}

// checkOperand warns of reading a field of operand when operand can be null
// or unset and isn't known to be set.
func (w *warner) checkOperand(operand string, known map[string]bool) {
	if known[operand] {
		return
	}
	if when, ok := nullVariables[operand]; ok {
		w.warn("%s is null when %s, and reading a field of null fails; check %s != null first, or read with .?", operand, when, operand)
	}
	if when, ok := unsetFields[operand]; ok {
		w.warn("%s is unset when %s, and its fields then read as empty; check has(%s) first", operand, when, operand)
	}
}

// checkRead warns of reading key from operand when operand is a map where a
// missing key fails, and key isn't known to be there.
func (w *warner) checkRead(operand, key string, known map[string]bool) {
	missing, ok := failingKeys[operand]
	if !ok || known[operand+"."+key] {
		return
	}
	w.warn("reading %s.%s fails when %s; check has(%s.%s) first, or read %s.?%s", operand, key, fmt.Sprintf(missing, key), operand, key, operand, key)
}

// factsWhen are the paths e being holds tells are set: for a null variable,
// that it isn't null, and for a field or key, that it is there.
func factsWhen(e celast.Expr, holds bool) map[string]bool {
	facts := map[string]bool{}
	switch e.Kind() {
	case celast.SelectKind:
		if sel := e.AsSelect(); sel.IsTestOnly() && holds {
			if operand := pathOf(sel.Operand()); operand != "" {
				facts[operand+"."+sel.FieldName()] = true
			}
		}
	case celast.CallKind:
		call := e.AsCall()
		args := call.Args()
		switch call.FunctionName() {
		case operators.LogicalAnd:
			if holds {
				maps.Copy(facts, factsWhen(args[0], true))
				maps.Copy(facts, factsWhen(args[1], true))
			}
		case operators.LogicalOr:
			if !holds {
				maps.Copy(facts, factsWhen(args[0], false))
				maps.Copy(facts, factsWhen(args[1], false))
			}
		case operators.LogicalNot:
			maps.Copy(facts, factsWhen(args[0], !holds))
		case operators.Equals, operators.NotEquals:
			// x != null holding, or x == null not holding, tells x isn't
			// null. tool.source.kind == "memory" holding, or != not holding,
			// tells tool.memory is set.
			equal := (call.FunctionName() == operators.Equals) == holds
			for i, arg := range args {
				path := pathOf(arg)
				if path == "" {
					continue
				}
				if isNull(args[1-i]) && !equal {
					facts[path] = true
				}
				if kind, ok := stringLiteral(args[1-i]); ok && equal {
					if field := kindFields[path][kind]; field != "" {
						facts[field] = true
					}
				}
			}
		case operators.In:
			if key, ok := stringLiteral(args[0]); ok && holds {
				if operand := pathOf(args[1]); operand != "" {
					facts[operand+"."+key] = true
				}
			}
		}
	}
	return facts
}

// pathOf is the path e reads, such as caller.claims.team, or empty when e
// isn't a read of a variable's fields.
func pathOf(e celast.Expr) string {
	switch e.Kind() {
	case celast.IdentKind:
		return e.AsIdent()
	case celast.SelectKind:
		sel := e.AsSelect()
		if sel.IsTestOnly() {
			return ""
		}
		if operand := pathOf(sel.Operand()); operand != "" {
			return operand + "." + sel.FieldName()
		}
	case celast.CallKind:
		call := e.AsCall()
		if call.FunctionName() == operators.Index {
			if key, ok := stringLiteral(call.Args()[1]); ok {
				if operand := pathOf(call.Args()[0]); operand != "" {
					return operand + "." + key
				}
			}
		}
	}
	return ""
}

func stringLiteral(e celast.Expr) (string, bool) {
	if e.Kind() != celast.LiteralKind {
		return "", false
	}
	s, ok := e.AsLiteral().(types.String)
	return string(s), ok
}

func isNull(e celast.Expr) bool {
	return e.Kind() == celast.LiteralKind && e.AsLiteral() == types.NullValue
}

// with is known with facts added.
func with(known, facts map[string]bool) map[string]bool {
	if len(facts) == 0 {
		return known
	}
	combined := maps.Clone(known)
	maps.Copy(combined, facts)
	return combined
}
