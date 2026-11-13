package task

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/google/cel-go/cel"
	"github.com/google/cel-go/common/types"
	"github.com/google/cel-go/common/types/ref"
	"github.com/google/cel-go/common/types/traits"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// Overlays fill in values of a surface's components from the task input when
// the task starts, so the components themselves stay plain A2UI. A surface's
// overlays map a component ID to the values to set in that component: a JSON
// pointer into the component, and a CEL expression whose value is set there.
// The expression sees the task input as input:
//
//	"overlays": {"choices": {"/options": "input.options.map(o, {'label': o, 'value': o})"}}
//
// An expression whose value is an empty optional, such as input.?subtitle when
// the input has no subtitle, removes the value at its pointer instead.

// overlayCostLimit bounds the work of one overlay expression.
const overlayCostLimit = 100_000

// overlayCheckEnv returns the CEL environment to check overlay expressions
// in: input has the task's input type.
func overlayCheckEnv(input *serializable.TMap) (*cel.Env, error) {
	return newCELEnv(&serializable.TMap{Properties: serializable.TProperties{
		{Name: "input", Type: input, Required: true},
	}}, cel.OptionalTypes())
}

// overlayRunEnv is the CEL environment to evaluate overlay expressions in.
// The expressions were checked against the input type when the form was
// saved, so input is dyn here.
var overlayRunEnv = sync.OnceValues(func() (*cel.Env, error) {
	return newCELEnv(&serializable.TMap{Properties: serializable.TProperties{
		{Name: "input", Required: true},
	}}, cel.OptionalTypes())
})

// checkOverlays checks a surface's overlays against its components, the
// catalog and the task's input type: each names a component, a place in the
// component whose parent exists, and an expression that compiles to a kind of
// value the catalog allows there. An expression that can make an empty
// optional must not set a value the catalog requires. The places of a
// component must not overlap. It returns the type of each expression, by
// component ID and pointer.
func checkOverlays(s *A2UISurface, components []map[string]any, catalog *a2uiCatalog, input *serializable.TMap) (map[string]map[string]*cel.Type, error) {
	byID := make(map[string]map[string]any, len(components))
	for _, c := range components {
		byID[c["id"].(string)] = c
	}
	env, err := overlayCheckEnv(input)
	if err != nil {
		return nil, err
	}

	out := make(map[string]map[string]*cel.Type, len(s.Overlays))
	for id, values := range s.Overlays {
		c, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("overlays: %q is not a component", id)
		}
		pointers := make([]string, 0, len(values))
		for pointer := range values {
			pointers = append(pointers, pointer)
		}
		slices.Sort(pointers)
		out[id] = make(map[string]*cel.Type, len(values))
		for _, pointer := range pointers {
			for _, other := range pointers {
				if strings.HasPrefix(pointer, other+"/") {
					return nil, fmt.Errorf("overlays of component %q: %q is inside %q", id, pointer, other)
				}
			}
			if err := checkOverlayPointer(c, pointer); err != nil {
				return nil, fmt.Errorf("overlay %q of component %q: %w", pointer, id, err)
			}
			ast, issues := env.Compile(values[pointer])
			if issues != nil && issues.Err() != nil {
				return nil, fmt.Errorf("overlay %q of component %q: %w", pointer, id, issues.Err())
			}
			t := ast.OutputType()
			if err := checkOverlayType(catalog, c["component"].(string), pointer, t); err != nil {
				return nil, fmt.Errorf("overlay %q of component %q: %w", pointer, id, err)
			}
			out[id][pointer] = t
		}
	}
	return out, nil
}

// checkOverlayPointer checks that a pointer names a place in a component that
// an overlay can set: its parent exists, and it is not the component's id or
// type.
func checkOverlayPointer(c map[string]any, pointer string) error {
	tokens, ok := pointerTokens(pointer)
	if !ok {
		return fmt.Errorf("not a JSON pointer")
	}
	if len(tokens) == 1 && (tokens[0] == "id" || tokens[0] == "component") {
		return fmt.Errorf("an overlay cannot set the component's %s", tokens[0])
	}
	var parent any = c
	for _, token := range tokens[:len(tokens)-1] {
		next, ok := pointerChild(parent, token)
		if !ok {
			return fmt.Errorf("the component has no %q", token)
		}
		parent = next
	}
	switch p := parent.(type) {
	case map[string]any:
		return nil
	case []any:
		if i, err := strconv.Atoi(tokens[len(tokens)-1]); err != nil || i < 0 || i >= len(p) {
			return fmt.Errorf("%q is not an index of the list", tokens[len(tokens)-1])
		}
		return nil
	}
	return fmt.Errorf("its parent is not an object or a list")
}

// checkOverlayType checks the type of an overlay expression against what the
// catalog allows at the overlay's place in a component. The CEL type gives only
// the kind of value, so the value itself is checked when the task starts.
func checkOverlayType(catalog *a2uiCatalog, component string, pointer string, t *cel.Type) error {
	tokens, _ := pointerTokens(pointer)
	if t.TypeName() == "optional_type" && catalog.overlayRequired(component, tokens) {
		return fmt.Errorf("the expression can make an empty optional, which removes a value %s requires", component)
	}
	got := kindOfCELType(t)
	if got == kindUnknown {
		return nil
	}
	allowed, ok := catalog.overlayKinds(component, tokens)
	if !ok || allowed[got] {
		return nil
	}
	var names []string
	for kind := range allowed {
		names = append(names, string(kind))
	}
	slices.Sort(names)
	return fmt.Errorf("the expression makes a %s, but %s allows a %s there", got, component, strings.Join(names, " or a "))
}

// applyOverlays returns a surface's components with the values of its
// overlays set from the task input.
func applyOverlays(s *A2UISurface, input serializable.Value) ([]json.RawMessage, error) {
	if len(s.Overlays) == 0 {
		return s.Components, nil
	}
	env, err := overlayRunEnv()
	if err != nil {
		return nil, err
	}
	if input == nil {
		input = serializable.NewMap()
	}
	vars := map[string]any{"input": input}

	out := make([]json.RawMessage, 0, len(s.Components))
	for _, raw := range s.Components {
		var c map[string]any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&c); err != nil {
			return nil, err
		}
		id, _ := c["id"].(string)
		values, ok := s.Overlays[id]
		if !ok {
			out = append(out, raw)
			continue
		}
		for pointer, expr := range values {
			v, present, err := evalOverlay(env, expr, vars)
			if err != nil {
				return nil, fmt.Errorf("overlay %q of component %q: %w", pointer, id, err)
			}
			setAtPointer(c, pointer, v, present)
		}
		b, err := json.Marshal(dropRemoved(c))
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// evalOverlay evaluates an overlay expression to a JSON value. It reports
// false when the value is an empty optional.
func evalOverlay(env *cel.Env, expr string, vars map[string]any) (any, bool, error) {
	ast, issues := env.Compile(expr)
	if issues != nil && issues.Err() != nil {
		return nil, false, issues.Err()
	}
	// OptOptimize builds a literal of constants once, when the program is
	// planned. CEL charges nothing for constants, so a large literal inside a
	// loop would otherwise be built again on every iteration for free.
	prg, err := env.Program(ast, cel.CostLimit(overlayCostLimit), cel.EvalOptions(cel.OptOptimize))
	if err != nil {
		return nil, false, err
	}
	val, _, err := prg.Eval(vars)
	if err != nil {
		return nil, false, err
	}
	if opt, ok := val.(*types.Optional); ok {
		if !opt.HasValue() {
			return nil, false, nil
		}
		val = opt.GetValue()
	}
	v, err := celToJSON(val)
	return v, true, err
}

// celToJSON returns a CEL value as a decoded JSON value.
func celToJSON(val ref.Val) (any, error) {
	if v, ok := val.Value().(serializable.Value); ok {
		b, err := serializable.AppendRawJSON(nil, v)
		if err != nil {
			return nil, err
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		var out any
		err = d.Decode(&out)
		return out, err
	}
	switch v := val.(type) {
	case types.Null:
		return nil, nil
	case types.String:
		return string(v), nil
	case types.Bool:
		return bool(v), nil
	case types.Int:
		return int64(v), nil
	case types.Uint:
		return uint64(v), nil
	case types.Double:
		return float64(v), nil
	case traits.Lister:
		var out []any
		for it := v.Iterator(); it.HasNext() == types.True; {
			item, err := celToJSON(it.Next())
			if err != nil {
				return nil, err
			}
			out = append(out, item)
		}
		if out == nil {
			out = []any{}
		}
		return out, nil
	case traits.Mapper:
		out := map[string]any{}
		for it := v.Iterator(); it.HasNext() == types.True; {
			key := it.Next()
			k, ok := key.(types.String)
			if !ok {
				return nil, fmt.Errorf("map key %v is not a string", key)
			}
			item, err := celToJSON(v.Get(key))
			if err != nil {
				return nil, err
			}
			out[string(k)] = item
		}
		return out, nil
	}
	return nil, fmt.Errorf("a %s value is not JSON", val.Type().TypeName())
}

// removed marks a list item an overlay removed, until dropRemoved takes it out.
type removed struct{}

// setAtPointer sets the value at a JSON pointer in a component, or removes it
// when present is false. The pointer's parent exists: the form was checked
// when it was saved.
func setAtPointer(c map[string]any, pointer string, v any, present bool) {
	tokens, _ := pointerTokens(pointer)
	var parent any = c
	for _, token := range tokens[:len(tokens)-1] {
		next, ok := pointerChild(parent, token)
		if !ok {
			return
		}
		parent = next
	}
	last := tokens[len(tokens)-1]
	switch p := parent.(type) {
	case map[string]any:
		if present {
			p[last] = v
		} else {
			delete(p, last)
		}
	case []any:
		i, err := strconv.Atoi(last)
		if err != nil || i < 0 || i >= len(p) {
			return
		}
		if present {
			p[i] = v
		} else {
			p[i] = removed{}
		}
	}
}

// dropRemoved takes the list items overlays removed out of a value.
func dropRemoved(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for k, child := range v {
			v[k] = dropRemoved(child)
		}
	case []any:
		out := v[:0]
		for _, child := range v {
			if _, ok := child.(removed); !ok {
				out = append(out, dropRemoved(child))
			}
		}
		return out
	}
	return value
}

// pointerTokens splits a JSON pointer into its unescaped tokens.
func pointerTokens(pointer string) ([]string, bool) {
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	tokens := strings.Split(pointer[1:], "/")
	for i, token := range tokens {
		tokens[i] = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
	}
	return tokens, true
}

// pointerChild returns the child of a decoded JSON value named by one pointer
// token.
func pointerChild(parent any, token string) (any, bool) {
	switch p := parent.(type) {
	case map[string]any:
		v, ok := p[token]
		return v, ok
	case []any:
		i, err := strconv.Atoi(token)
		if err != nil || i < 0 || i >= len(p) {
			return nil, false
		}
		return p[i], true
	}
	return nil, false
}

// kindOfCELType returns the kind of JSON value a CEL type holds.
func kindOfCELType(t *cel.Type) valueKind {
	switch t.Kind() {
	case types.StringKind:
		return kindString
	case types.IntKind, types.UintKind, types.DoubleKind:
		return kindNumber
	case types.BoolKind:
		return kindBool
	case types.ListKind:
		return kindList
	case types.MapKind, types.StructKind:
		return kindMap
	case types.OpaqueKind:
		if t.TypeName() == "optional_type" && len(t.Parameters()) == 1 {
			return kindOfCELType(t.Parameters()[0])
		}
	}
	return kindUnknown
}
