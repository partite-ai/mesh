package task

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/cel-go/cel"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// UIFormType names a kind of UI form. A task definition has at most one form
// of each type.
type UIFormType string

const (
	// UIFormTypeA2UI is an A2UI v0.9 surface. Its definition is an
	// [A2UIForm] in JSON.
	UIFormTypeA2UI UIFormType = "a2ui"

	// UIFormTypeSlackBlockKit is a set of Slack Block Kit blocks. Its
	// definition is a [SlackBlockKitForm] in JSON.
	UIFormTypeSlackBlockKit UIFormType = "slack_block_kit"
)

// UIFormTypes are the UI form types a task definition can have.
var UIFormTypes = []UIFormType{UIFormTypeA2UI, UIFormTypeSlackBlockKit}

// UIForm is a UI a client can show to complete a task. Definition is its
// source text, in the shape its type defines.
type UIForm struct {
	Type       UIFormType
	Definition string
}

// A2UIBasicCatalogID is the catalog of the components every A2UI v0.9
// renderer has.
const A2UIBasicCatalogID = "https://a2ui.org/specification/v0_9/basic_catalog.json"

// A2UIForm is the definition of an a2ui form: an A2UI v0.9 surface for each
// state of the task, and the catalog their components come from. It is a
// template, not A2UI messages: the surface ID and the data model are known
// only when the task starts.
//
// Catalog, if set, is a full A2UI catalog definition, which names its catalog
// in its catalogId. Without it, the components come from the basic catalog.
//
// Open is the surface shown while the task is open. Its data model is the task
// input, and every event action completes the task with its context as the
// output. Completed, if set, replaces it once the task is completed, with the
// output as its data model. Without it, the surface is deleted once the task is
// completed, as is a cancelled task's surface.
type A2UIForm struct {
	Catalog   json.RawMessage `json:"catalog,omitempty"`
	Open      *A2UISurface    `json:"open"`
	Completed *A2UISurface    `json:"completed,omitempty"`

	// CatalogID is the catalogId of Catalog, or the basic catalog's.
	CatalogID string `json:"-"`
}

// A2UISurface is the components of an a2ui form in one state of its task, and
// the overlays that fill in values of them from the task input. Overlays is
// keyed by component ID, then by a JSON pointer into the component, and holds
// CEL expressions.
type A2UISurface struct {
	Components []json.RawMessage            `json:"components"`
	Overlays   map[string]map[string]string `json:"overlays,omitempty"`
}

// ParseA2UIForm reads the definition of an a2ui form. A definition with no
// catalog uses the basic catalog.
func ParseA2UIForm(definition string) (*A2UIForm, error) {
	d := json.NewDecoder(strings.NewReader(definition))
	d.DisallowUnknownFields()
	var f A2UIForm
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("invalid a2ui definition: %w", err)
	}
	if d.More() {
		return nil, fmt.Errorf("invalid a2ui definition: more than one JSON value")
	}
	if f.Open == nil {
		return nil, fmt.Errorf("invalid a2ui definition: no open surface")
	}
	f.CatalogID = A2UIBasicCatalogID
	if len(f.Catalog) > 0 {
		var catalog struct {
			CatalogID string `json:"catalogId"`
		}
		if err := json.Unmarshal(f.Catalog, &catalog); err != nil {
			return nil, fmt.Errorf("invalid a2ui definition: catalog is not an A2UI catalog: %w", err)
		}
		if catalog.CatalogID == "" {
			return nil, fmt.Errorf("invalid a2ui definition: catalog has no catalogId")
		}
		f.CatalogID = catalog.CatalogID
	}
	return &f, nil
}

// a2uiPresentation is the content of an a2ui presentation: the
// catalog's ID and the surfaces, with their overlays applied. A client already
// has the catalog itself.
type a2uiPresentation struct {
	CatalogID string       `json:"catalogId"`
	Open      *A2UISurface `json:"open"`
	Completed *A2UISurface `json:"completed,omitempty"`
}

// UIFormInputError is an error of a task input that does not fit a UI form of
// the task: an overlay fails on it, or makes a component the catalog does not
// allow. For a slack_block_kit form, an overlay or an expression fails on it,
// an overlay changes an element, or the result of an expression does not fit
// the output.
type UIFormInputError struct {
	Err error
}

func (e *UIFormInputError) Error() string { return e.Err.Error() }

func (e *UIFormInputError) Unwrap() error { return e.Err }

// Presentations returns a task's UI forms as the presentations of its task
// output: a list of {type, content}, where content is the parsed form in the
// shape its type defines. For an a2ui form, that is
// {catalogId, open, completed}, with the overlays applied to the components.
// The components of a surface with overlays are checked against the catalog
// again; one that does not fit it is a [UIFormInputError]. For a
// slack_block_kit form, content is {open}, with the overlays applied to the
// blocks and the expressions of the outputs evaluated. output is the output
// type of the task. A nil output type skips the check of expression results
// against the output type.
func Presentations(forms []UIForm, input serializable.Value, output serializable.Type) (serializable.VList, error) {
	presentations := make([]serializable.Value, 0, len(forms))
	for _, form := range forms {
		var content serializable.Value
		switch form.Type {
		case UIFormTypeA2UI:
			f, err := ParseA2UIForm(form.Definition)
			if err != nil {
				return nil, err
			}
			catalog, err := f.catalog()
			if err != nil {
				return nil, err
			}
			for _, s := range []*A2UISurface{f.Open, f.Completed} {
				if s == nil || len(s.Overlays) == 0 {
					continue
				}
				s.Components, err = applyOverlays(s, input)
				if err != nil {
					return nil, &UIFormInputError{Err: err}
				}
				s.Overlays = nil
				for _, raw := range s.Components {
					if err := validateRawComponent(catalog, raw); err != nil {
						return nil, &UIFormInputError{Err: err}
					}
				}
			}
			b, err := json.Marshal(a2uiPresentation{CatalogID: f.CatalogID, Open: f.Open, Completed: f.Completed})
			if err != nil {
				return nil, err
			}
			content, err = serializable.ReadRawJSON(bytes.NewReader(b))
			if err != nil {
				return nil, err
			}
		case UIFormTypeSlackBlockKit:
			f, err := ParseSlackBlockKitForm(form.Definition)
			if err != nil {
				return nil, err
			}
			content, err = slackPresentation(f, input, output)
			if err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("unknown UI form type %q", form.Type)
		}
		presentations = append(presentations, serializable.NewMap(
			serializable.ObjectProperty{Key: "type", Value: serializable.VString(form.Type)},
			serializable.ObjectProperty{Key: "content", Value: content},
		))
	}
	return serializable.NewList(presentations...), nil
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
			f, err := ParseA2UIForm(form.Definition)
			if err != nil {
				return err
			}
			if err := ValidateA2UIForm(f, input, output); err != nil {
				return fmt.Errorf("a2ui form: %w", err)
			}
		case UIFormTypeSlackBlockKit:
			f, err := ParseSlackBlockKitForm(form.Definition)
			if err != nil {
				return err
			}
			if err := ValidateSlackBlockKitForm(f, input, output); err != nil {
				return fmt.Errorf("slack_block_kit form: %w", err)
			}
		}
	}
	return nil
}

// a2uiBasicInputKinds are the input components of the basic catalog, and the
// kind of value each writes to the data model.
var a2uiBasicInputKinds = map[string]valueKind{
	"CheckBox":      kindBool,
	"ChoicePicker":  kindList,
	"DateTimeInput": kindString,
	"Slider":        kindNumber,
	"TextField":     kindString,
}

// ValidateA2UIForm checks an a2ui form against the task's input and output
// types.
//
// The components of each surface must have unique IDs, a component with ID
// "root", and children that exist, and each must fit its schema in the
// catalog as written. Each overlay must name a place in a component, and its
// expression must compile against the task's input type and make a kind of
// value the catalog allows there. An expression that can make an empty
// optional must not set a value the catalog requires.
//
// Every event action of the open surface completes the task, so each action's
// context must match the output type. A value bound to a path takes its type
// from the task input when the path is in it, and else from the basic input
// component that writes the path, such as a TextField. A value an overlay sets
// takes the type of its expression. A value whose type is not known is not
// checked; the output is checked again when the task completes.
//
// The completed surface shows the output, so its paths must be in the output
// type, and it has no event actions, since there is no task left to complete.
func ValidateA2UIForm(f *A2UIForm, input *serializable.TMap, output *serializable.TMap) error {
	catalog, err := f.catalog()
	if err != nil {
		return err
	}
	basic := len(f.Catalog) == 0
	if err := validateA2UIOpenSurface(f.Open, catalog, basic, input, output); err != nil {
		return fmt.Errorf("open surface: %w", err)
	}
	if f.Completed != nil {
		if err := validateA2UICompletedSurface(f.Completed, catalog, input, output); err != nil {
			return fmt.Errorf("completed surface: %w", err)
		}
	}
	return nil
}

func validateA2UIOpenSurface(s *A2UISurface, catalog *a2uiCatalog, basic bool, input *serializable.TMap, output *serializable.TMap) error {
	components, err := checkA2UIComponents(s, catalog)
	if err != nil {
		return err
	}
	overlayTypes, err := checkOverlays(s, components, catalog, input)
	if err != nil {
		return err
	}

	// The kinds of value the basic input components write, by path.
	written := map[string]valueKind{}
	if basic {
		for _, c := range components {
			kind, ok := a2uiBasicInputKinds[c["component"].(string)]
			if path, isPath := bindingPath(c["value"]); ok && isPath {
				written[path] = kind
			}
		}
	}

	actions := 0
	for _, c := range components {
		name, contextValues, ok := eventAction(c)
		if !ok {
			continue
		}
		actions++
		// The types of the context values that overlays set, by key.
		overlaid := map[string]*cel.Type{}
		for pointer, t := range overlayTypes[c["id"].(string)] {
			tokens, _ := pointerTokens(pointer)
			if len(tokens) == 4 && tokens[0] == "action" && tokens[1] == "event" && tokens[2] == "context" {
				overlaid[tokens[3]] = t
			}
		}
		if err := checkActionContext(contextValues, overlaid, input, output, written); err != nil {
			return fmt.Errorf("action %q of component %q: %w", name, c["id"], err)
		}
	}
	if actions == 0 {
		return fmt.Errorf("no component has an event action, so nothing can complete the task")
	}
	return nil
}

func validateA2UICompletedSurface(s *A2UISurface, catalog *a2uiCatalog, input *serializable.TMap, output *serializable.TMap) error {
	components, err := checkA2UIComponents(s, catalog)
	if err != nil {
		return err
	}
	if _, err := checkOverlays(s, components, catalog, input); err != nil {
		return err
	}
	for _, c := range components {
		if name, _, ok := eventAction(c); ok {
			return fmt.Errorf("component %q has event action %q, but the task is already completed", c["id"], name)
		}
		if err := checkOutputPaths(c, output); err != nil {
			return fmt.Errorf("component %q: %w", c["id"], err)
		}
	}
	return nil
}

// checkA2UIComponents parses the components of a surface and checks their IDs,
// their children, and each against the catalog.
func checkA2UIComponents(s *A2UISurface, catalog *a2uiCatalog) ([]map[string]any, error) {
	if len(s.Components) == 0 {
		return nil, fmt.Errorf("no components")
	}
	components := make([]map[string]any, 0, len(s.Components))
	ids := make(map[string]bool, len(s.Components))
	for i, raw := range s.Components {
		var c map[string]any
		d := json.NewDecoder(bytes.NewReader(raw))
		d.UseNumber()
		if err := d.Decode(&c); err != nil {
			return nil, fmt.Errorf("component %d is not an object", i)
		}
		id, _ := c["id"].(string)
		if id == "" {
			return nil, fmt.Errorf("component %d has no id", i)
		}
		if ids[id] {
			return nil, fmt.Errorf("component id %q is used more than once", id)
		}
		ids[id] = true
		name, _ := c["component"].(string)
		if name == "" {
			return nil, fmt.Errorf("component %q has no component type", id)
		}
		if err := catalog.validateComponent(c); err != nil {
			return nil, fmt.Errorf("component %q: %w", id, err)
		}
		components = append(components, c)
	}
	if !ids["root"] {
		return nil, fmt.Errorf("no component with id \"root\"")
	}
	for _, c := range components {
		for _, child := range childIDs(c) {
			if !ids[child] {
				return nil, fmt.Errorf("component %q has child %q, which is not a component", c["id"], child)
			}
		}
	}
	return components, nil
}

// eventAction returns the name and context of a component's event action.
func eventAction(c map[string]any) (string, map[string]any, bool) {
	action, ok := c["action"].(map[string]any)
	if !ok {
		return "", nil, false
	}
	event, ok := action["event"].(map[string]any)
	if !ok {
		return "", nil, false
	}
	name, _ := event["name"].(string)
	contextValues, _ := event["context"].(map[string]any)
	return name, contextValues, true
}

// checkOutputPaths checks that each absolute path a component binds to is in
// the output type. A relative path, as a list template uses, is not checked.
func checkOutputPaths(value any, output *serializable.TMap) error {
	if path, ok := bindingPath(value); ok {
		if !strings.HasPrefix(path, "/") {
			return nil
		}
		if _, ok := resolvePointer(output, path); !ok && !output.AdditionalProperties.Value() {
			return fmt.Errorf("path %q is not in the task output", path)
		}
		return nil
	}
	switch v := value.(type) {
	case map[string]any:
		for _, item := range v {
			if err := checkOutputPaths(item, output); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if err := checkOutputPaths(item, output); err != nil {
				return err
			}
		}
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
// output type. overlaid holds the types of the context values overlays set.
func checkActionContext(contextValues map[string]any, overlaid map[string]*cel.Type, input *serializable.TMap, output *serializable.TMap, written map[string]valueKind) error {
	for _, p := range output.Properties {
		_, inContext := contextValues[p.Name]
		_, inOverlay := overlaid[p.Name]
		if p.Required && !inContext && !inOverlay {
			return fmt.Errorf("context has no %q, which the output requires", p.Name)
		}
	}
	for key, t := range overlaid {
		p := output.Properties.Get(key)
		if p == nil {
			if !output.AdditionalProperties.Value() {
				return fmt.Errorf("an overlay sets context %q, which the output does not have", key)
			}
			continue
		}
		if got := kindOfCELType(t); got != kindUnknown && got != kindOfType(p.Type) {
			return fmt.Errorf("context %q: the overlay makes a %s, but the output needs a %s", key, got, kindOfType(p.Type))
		}
	}
	for key, value := range contextValues {
		if _, ok := overlaid[key]; ok {
			continue
		}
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
	literal, err := serializable.ReadRawDeserializedJSON(value)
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
