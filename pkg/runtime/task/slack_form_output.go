package task

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/google/cel-go/cel"
	"github.com/partite-ai/mesh/pkg/serializable"
)

const (
	slackRefKey = "$action_id"
	slackCELKey = "$cel"
)

// slackOutputValue is one top-level property of an output.
type slackOutputValue struct {
	Literal  any    // set when the value is a literal
	ActionID string // set when the value is {"$action_id": "..."}
	CEL      string // set when the value is {"$cel": "..."}
}

// parseSlackOutput reads an output object. It returns an error for a reference or an
// expression below the top level.
func parseSlackOutput(raw json.RawMessage) (map[string]slackOutputValue, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var props map[string]any
	if err := d.Decode(&props); err != nil || props == nil {
		return nil, fmt.Errorf("the output is not a JSON object")
	}
	out := make(map[string]slackOutputValue, len(props))
	for _, name := range sortedKeys(props) {
		value := props[name]
		if key, s, ok := slackOutputMarker(value); ok {
			if s == "" {
				if key == slackRefKey {
					return nil, fmt.Errorf("property %q: %q needs an action_id", name, key)
				}
				return nil, fmt.Errorf("property %q: %q needs an expression", name, key)
			}
			if key == slackRefKey {
				out[name] = slackOutputValue{ActionID: s}
			} else {
				out[name] = slackOutputValue{CEL: s}
			}
			continue
		}
		if key, ok := findSlackOutputMarker(value); ok {
			return nil, fmt.Errorf("property %q: %q is permitted only at the top level", name, key)
		}
		out[name] = slackOutputValue{Literal: value}
	}
	return out, nil
}

// slackOutputMarker reports whether a value is a reference or an expression: an
// object with the one key "$action_id" or "$cel", and a string.
func slackOutputMarker(v any) (key, value string, ok bool) {
	m, isMap := v.(map[string]any)
	if !isMap || len(m) != 1 {
		return "", "", false
	}
	for _, k := range []string{slackRefKey, slackCELKey} {
		if s, isString := m[k].(string); isString {
			return k, s, true
		}
	}
	return "", "", false
}

// findSlackOutputMarker returns the key of the first reference or expression
// that a value holds, at any depth.
func findSlackOutputMarker(v any) (string, bool) {
	if key, _, ok := slackOutputMarker(v); ok {
		return key, true
	}
	switch v := v.(type) {
	case map[string]any:
		for _, k := range sortedKeys(v) {
			if key, ok := findSlackOutputMarker(v[k]); ok {
				return key, true
			}
		}
	case []any:
		for _, item := range v {
			if key, ok := findSlackOutputMarker(item); ok {
				return key, true
			}
		}
	}
	return "", false
}

// checkSlackOutput checks one output against the output type. name is for the error text:
// the action_id of the element that completes the task with this output, in quotes, or
// submit.
func checkSlackOutput(out map[string]slackOutputValue, name string, elements []slackElement,
	input *serializable.TMap, output *serializable.TMap) error {
	for _, p := range output.Properties {
		if _, ok := out[p.Name]; p.Required && !ok {
			return fmt.Errorf("output of %s has no %q, which the output requires", name, p.Name)
		}
	}
	byActionID := make(map[string]slackElement, len(elements))
	for _, e := range elements {
		byActionID[e.ActionID] = e
	}
	for _, key := range sortedKeys(out) {
		p := output.Properties.Get(key)
		var want serializable.Type
		if p == nil {
			if !output.AdditionalProperties.Value() {
				return fmt.Errorf("output of %s has %q, which the output does not have", name, key)
			}
		} else {
			want = p.Type
		}
		value := out[key]
		var err error
		switch {
		case value.ActionID != "":
			err = checkSlackReference(value.ActionID, want, byActionID)
		case value.CEL != "":
			err = checkSlackExpression(value.CEL, want, input)
		case want != nil:
			err = checkSlackLiteral(value.Literal, want)
		}
		if err != nil {
			return fmt.Errorf("output of %s: property %q: %w", name, key, err)
		}
	}
	return nil
}

func checkSlackLiteral(literal any, want serializable.Type) error {
	v, err := serializable.ReadRawDeserializedJSON(literal)
	if err != nil {
		return err
	}
	if _, err := want.Validate(v); err != nil {
		return fmt.Errorf("literal value does not match the output: %w", err)
	}
	return nil
}

func checkSlackReference(actionID string, want serializable.Type, byActionID map[string]slackElement) error {
	e, ok := byActionID[actionID]
	if !ok {
		return fmt.Errorf("%q: %q is not an element", slackRefKey, actionID)
	}
	got, ok := slackElementKinds[e.Type]
	if !ok {
		if e.Type == "button" {
			return fmt.Errorf("%q: %q is a button, and a button gives no value", slackRefKey, actionID)
		}
		return fmt.Errorf("%q: %q is an element of type %q, which gives no value to a reference", slackRefKey, actionID, e.Type)
	}
	wantKind := kindOfType(want)
	if wantKind != kindUnknown && got != wantKind {
		return fmt.Errorf("%q: %q gives a %s, but the output needs a %s", slackRefKey, actionID, got, wantKind)
	}
	if list, ok := want.(*serializable.TList); ok && got == kindList {
		if items := kindOfType(list.Items); items != kindUnknown && items != kindString {
			return fmt.Errorf("%q: %q gives strings, so the output needs a list of strings", slackRefKey, actionID)
		}
	}
	return nil
}

func checkSlackExpression(expression string, want serializable.Type, input *serializable.TMap) error {
	env, err := overlayCheckEnv(input)
	if err != nil {
		return err
	}
	ast, issues := env.Compile(expression)
	if issues != nil && issues.Err() != nil {
		return fmt.Errorf("%q: %w", slackCELKey, issues.Err())
	}
	got := kindOfCELType(ast.OutputType())
	if wantKind := kindOfType(want); got != kindUnknown && wantKind != kindUnknown && got != wantKind {
		return fmt.Errorf("%q: the expression makes a %s, but the output needs a %s", slackCELKey, got, wantKind)
	}
	return nil
}

// checkSlackRawOutput parses and checks the output of one way to complete the task.
func checkSlackRawOutput(raw json.RawMessage, name string, elements []slackElement,
	input *serializable.TMap, output *serializable.TMap) error {
	out, err := parseSlackOutput(raw)
	if err != nil {
		return fmt.Errorf("output of %s: %w", name, err)
	}
	return checkSlackOutput(out, name, elements, input, output)
}

// evalSlackOutput returns an output as the client gets it. Each expression is replaced
// by its result, and each reference stays. An expression that gives an empty optional
// removes its property. A result must not hold a reference or an expression. If output
// is a *serializable.TMap that has the property, the result must fit the type of the
// property.
func evalSlackOutput(out map[string]slackOutputValue, env *cel.Env, vars map[string]any,
	output serializable.Type) (map[string]any, error) {
	outputMap, _ := output.(*serializable.TMap)
	result := make(map[string]any, len(out))
	for _, key := range sortedKeys(out) {
		value := out[key]
		switch {
		case value.ActionID != "":
			result[key] = map[string]any{slackRefKey: value.ActionID}
		case value.CEL != "":
			v, present, err := evalOverlay(env, value.CEL, vars)
			if err != nil {
				return nil, fmt.Errorf("property %q: %q: %w", key, slackCELKey, err)
			}
			if !present {
				continue
			}
			v = slackJSONNumbers(v)
			if marker, ok := findSlackOutputMarker(v); ok {
				return nil, fmt.Errorf("property %q: %q: the result holds a %q object, which only the form can hold", key, slackCELKey, marker)
			}
			if outputMap != nil {
				if p := outputMap.Properties.Get(key); p != nil {
					if err := checkSlackResult(v, p.Type); err != nil {
						return nil, fmt.Errorf("property %q: %q: %w", key, slackCELKey, err)
					}
				}
			}
			result[key] = v
		default:
			result[key] = value.Literal
		}
	}
	return result, nil
}

// slackJSONNumbers returns the result of an expression with each CEL uint, at any
// depth, as a JSON number. It changes lists and maps in place.
func slackJSONNumbers(v any) any {
	switch v := v.(type) {
	case uint64:
		return json.Number(strconv.FormatUint(v, 10))
	case []any:
		for i, item := range v {
			v[i] = slackJSONNumbers(item)
		}
	case map[string]any:
		for k, item := range v {
			v[k] = slackJSONNumbers(item)
		}
	}
	return v
}

// checkSlackResult checks the result of an expression against the type of its property.
func checkSlackResult(result any, want serializable.Type) error {
	v, err := serializable.ReadRawDeserializedJSON(result)
	if err != nil {
		return err
	}
	if _, err := want.Validate(v); err != nil {
		return fmt.Errorf("the result does not match the output: %w", err)
	}
	return nil
}
