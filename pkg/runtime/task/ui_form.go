package task

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// UIFormType names a kind of UI form. A task definition has at most one form
// of each type.
type UIFormType string

const (
	// UIFormTypeA2UI is an A2UI v0.9 surface. Its definition is an
	// [A2UISurface] in JSON.
	UIFormTypeA2UI UIFormType = "a2ui"
)

// UIFormTypes are the UI form types a task definition can have.
var UIFormTypes = []UIFormType{UIFormTypeA2UI}

// UIForm is a UI a client can show to complete a task. Definition is its
// source text, in the shape its type defines.
type UIForm struct {
	Type       UIFormType
	Definition string
}

// A2UIBasicCatalogID is the catalog of the components every A2UI v0.9
// renderer has.
const A2UIBasicCatalogID = "https://a2ui.org/specification/v0_9/basic_catalog.json"

// A2UISurface is the definition of an a2ui form: the components of an A2UI
// v0.9 surface and the catalog they come from. It is a template, not A2UI
// messages: the surface ID and the data model are known only when the task
// starts. The data model starts as the task input, and every event action
// completes the task with its context as the output.
type A2UISurface struct {
	CatalogID  string            `json:"catalogId"`
	Components []json.RawMessage `json:"components"`
}

// ParseA2UISurface reads the definition of an a2ui form. A definition with no
// catalog uses the basic catalog.
func ParseA2UISurface(definition string) (*A2UISurface, error) {
	d := json.NewDecoder(strings.NewReader(definition))
	d.DisallowUnknownFields()
	var s A2UISurface
	if err := d.Decode(&s); err != nil {
		return nil, fmt.Errorf("invalid a2ui definition: %w", err)
	}
	if d.More() {
		return nil, fmt.Errorf("invalid a2ui definition: more than one JSON value")
	}
	if s.CatalogID == "" {
		s.CatalogID = A2UIBasicCatalogID
	}
	return &s, nil
}

// ProcessingInstructions returns a task's UI forms as the processing
// instructions of its task output: a list of {type, content}, where content is
// the parsed form in the shape its type defines. For an a2ui form, that is
// {catalogId, components}, with the catalog filled in.
func ProcessingInstructions(forms []UIForm) (serializable.VList, error) {
	instructions := make([]serializable.Value, 0, len(forms))
	for _, form := range forms {
		var content serializable.Value
		switch form.Type {
		case UIFormTypeA2UI:
			s, err := ParseA2UISurface(form.Definition)
			if err != nil {
				return nil, err
			}
			b, err := json.Marshal(s)
			if err != nil {
				return nil, err
			}
			content, err = serializable.ReadJSON(bytes.NewReader(b))
			if err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("unknown UI form type %q", form.Type)
		}
		instructions = append(instructions, serializable.NewMap(
			serializable.ObjectProperty{Key: "type", Value: serializable.VString(form.Type)},
			serializable.ObjectProperty{Key: "content", Value: content},
		))
	}
	return serializable.NewList(instructions...), nil
}

// ValidateUIForms checks a task definition's UI forms against its input and
// output types: each type is known and appears once, and each definition is
// valid for its type.
func ValidateUIForms(forms []UIForm, input *serializable.TMap, output *serializable.TMap) error {
	seen := make(map[UIFormType]bool, len(forms))
	for _, form := range forms {
		if !slices.Contains(UIFormTypes, form.Type) {
			return fmt.Errorf("unknown UI form type %q", form.Type)
		}
		if seen[form.Type] {
			return fmt.Errorf("more than one UI form of type %q", form.Type)
		}
		seen[form.Type] = true

		switch form.Type {
		case UIFormTypeA2UI:
			s, err := ParseA2UISurface(form.Definition)
			if err != nil {
				return err
			}
			if err := ValidateA2UISurface(s, input, output); err != nil {
				return fmt.Errorf("a2ui form: %w", err)
			}
		}
	}
	return nil
}

// a2uiBasicComponents are the components of the basic catalog, and for the
// input components, the kind of value each writes to the data model.
var a2uiBasicComponents = map[string]valueKind{
	"AudioPlayer":   kindUnknown,
	"Button":        kindUnknown,
	"Card":          kindUnknown,
	"CheckBox":      kindBool,
	"ChoicePicker":  kindList,
	"Column":        kindUnknown,
	"DateTimeInput": kindString,
	"Divider":       kindUnknown,
	"Icon":          kindUnknown,
	"Image":         kindUnknown,
	"List":          kindUnknown,
	"Modal":         kindUnknown,
	"Row":           kindUnknown,
	"Slider":        kindNumber,
	"Tabs":          kindUnknown,
	"Text":          kindUnknown,
	"TextField":     kindString,
	"Video":         kindUnknown,
}

// ValidateA2UISurface checks an a2ui form against the task's input and output
// types.
//
// The components must have unique IDs, a component with ID "root", and
// children that exist. With the basic catalog, each component must be one of
// its components.
//
// Every event action completes the task, so each action's context must match
// the output type. A value bound to a path takes its type from the task input
// when the path is in it, and else from the basic input component that writes
// the path, such as a TextField. A path that neither gives a type is not
// checked; the output is checked again when the task completes.
func ValidateA2UISurface(s *A2UISurface, input *serializable.TMap, output *serializable.TMap) error {
	if len(s.Components) == 0 {
		return fmt.Errorf("no components")
	}
	basic := s.CatalogID == A2UIBasicCatalogID

	components := make([]map[string]any, 0, len(s.Components))
	ids := make(map[string]bool, len(s.Components))
	for i, raw := range s.Components {
		var c map[string]any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&c); err != nil {
			return fmt.Errorf("component %d is not an object", i)
		}
		id, _ := c["id"].(string)
		if id == "" {
			return fmt.Errorf("component %d has no id", i)
		}
		if ids[id] {
			return fmt.Errorf("component id %q is used more than once", id)
		}
		ids[id] = true
		name, _ := c["component"].(string)
		if name == "" {
			return fmt.Errorf("component %q has no component type", id)
		}
		if _, ok := a2uiBasicComponents[name]; basic && !ok {
			return fmt.Errorf("component %q has type %q, which the basic catalog does not have", id, name)
		}
		components = append(components, c)
	}
	if !ids["root"] {
		return fmt.Errorf("no component with id \"root\"")
	}

	// The kinds of value the basic input components write, by path.
	written := map[string]valueKind{}
	if basic {
		for _, c := range components {
			kind := a2uiBasicComponents[c["component"].(string)]
			if path, ok := bindingPath(c["value"]); ok && kind != kindUnknown {
				written[path] = kind
			}
		}
	}

	actions := 0
	for _, c := range components {
		id := c["id"].(string)
		for _, child := range childIDs(c) {
			if !ids[child] {
				return fmt.Errorf("component %q has child %q, which is not a component", id, child)
			}
		}
		action, ok := c["action"].(map[string]any)
		if !ok {
			continue
		}
		event, ok := action["event"].(map[string]any)
		if !ok {
			continue
		}
		actions++
		name, _ := event["name"].(string)
		contextValues, _ := event["context"].(map[string]any)
		if err := checkActionContext(contextValues, input, output, written); err != nil {
			return fmt.Errorf("action %q of component %q: %w", name, id, err)
		}
	}
	if actions == 0 {
		return fmt.Errorf("no component has an event action, so nothing can complete the task")
	}
	return nil
}

// childIDs returns the IDs of the components a component holds: its child,
// its children, and the component of a children template.
func childIDs(c map[string]any) []string {
	var out []string
	if child, ok := c["child"].(string); ok {
		out = append(out, child)
	}
	switch children := c["children"].(type) {
	case []any:
		for _, child := range children {
			if s, ok := child.(string); ok {
				out = append(out, s)
			}
		}
	case map[string]any:
		if s, ok := children["componentId"].(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// checkActionContext checks that an action's context makes a value of the
// output type.
func checkActionContext(contextValues map[string]any, input *serializable.TMap, output *serializable.TMap, written map[string]valueKind) error {
	for _, p := range output.Properties {
		if _, ok := contextValues[p.Name]; p.Required && !ok {
			return fmt.Errorf("context has no %q, which the output requires", p.Name)
		}
	}
	for key, value := range contextValues {
		p := output.Properties.Get(key)
		if p == nil {
			if !output.AdditionalProperties.Value() {
				return fmt.Errorf("context has %q, which the output does not have", key)
			}
			continue
		}
		if err := checkContextValue(value, p.Type, input, written); err != nil {
			return fmt.Errorf("context %q: %w", key, err)
		}
	}
	return nil
}

// checkContextValue checks one value of an action's context against the type
// of the output property it fills.
func checkContextValue(value any, want serializable.Type, input *serializable.TMap, written map[string]valueKind) error {
	if path, ok := bindingPath(value); ok {
		got := kindUnknown
		if t, ok := resolvePointer(input, path); ok {
			got = kindOfType(t)
		} else if kind, ok := written[path]; ok {
			got = kind
		}
		if got != kindUnknown && got != kindOfType(want) {
			return fmt.Errorf("path %q holds a %s, but the output needs a %s", path, got, kindOfType(want))
		}
		return nil
	}
	if m, ok := value.(map[string]any); ok {
		if _, ok := m["call"]; ok {
			returnType, _ := m["returnType"].(string)
			if returnType == "" {
				returnType = "boolean"
			}
			got := kindOfReturnType(returnType)
			if got != kindUnknown && got != kindOfType(want) {
				return fmt.Errorf("function returns a %s, but the output needs a %s", got, kindOfType(want))
			}
			return nil
		}
	}
	literal, err := serializable.ReadDeserializedJSON(value)
	if err != nil {
		return err
	}
	if _, err := want.Validate(literal); err != nil {
		return fmt.Errorf("literal value does not match the output: %w", err)
	}
	return nil
}

// bindingPath returns the path of a data binding, a value of the form
// {"path": "/a/b"}.
func bindingPath(value any) (string, bool) {
	m, ok := value.(map[string]any)
	if !ok || len(m) != 1 {
		return "", false
	}
	path, ok := m["path"].(string)
	return path, ok
}

// resolvePointer returns the type at an absolute JSON pointer in a value of
// type t. A relative path, as a list template uses, does not resolve.
func resolvePointer(t serializable.Type, pointer string) (serializable.Type, bool) {
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	if pointer == "/" {
		return t, t != nil
	}
	for token := range strings.SplitSeq(pointer[1:], "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		switch tt := t.(type) {
		case *serializable.TMap:
			p := tt.Properties.Get(token)
			if p == nil {
				return nil, false
			}
			t = p.Type
		case *serializable.TList:
			if _, err := strconv.Atoi(token); err != nil {
				return nil, false
			}
			t = tt.Items
		default:
			return nil, false
		}
	}
	return t, t != nil
}

type valueKind string

const (
	kindUnknown valueKind = ""
	kindString  valueKind = "string"
	kindNumber  valueKind = "number"
	kindBool    valueKind = "boolean"
	kindList    valueKind = "list"
	kindMap     valueKind = "object"
)

func kindOfType(t serializable.Type) valueKind {
	switch t.(type) {
	case *serializable.TString:
		return kindString
	case *serializable.TNumber[serializable.VInt], *serializable.TNumber[serializable.VFloat]:
		return kindNumber
	case *serializable.TBool:
		return kindBool
	case *serializable.TList:
		return kindList
	case *serializable.TMap:
		return kindMap
	}
	return kindUnknown
}

func kindOfReturnType(returnType string) valueKind {
	switch returnType {
	case "string":
		return kindString
	case "number":
		return kindNumber
	case "boolean":
		return kindBool
	case "array":
		return kindList
	case "object":
		return kindMap
	}
	return kindUnknown
}
