package task

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// The multi_select task: the agent gives a question and options, and the user
// picks some of them.
var (
	multiSelectInput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "question", Type: &serializable.TString{}, Required: true},
		{Name: "options", Type: &serializable.TList{Items: &serializable.TString{}}, Required: true},
		{Name: "subtitle", Type: &serializable.TString{}},
		{Name: "label", Type: &serializable.TString{}},
	}}
	multiSelectOutput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "selected", Type: &serializable.TList{Items: &serializable.TString{}}, Required: true},
	}}
)

const multiSelectForm = `{
  "open": {
    "components": [
      {"id": "root", "component": "Column", "children": ["question", "subtitle", "choices", "submit"]},
      {"id": "question", "component": "Text", "text": {"path": "/question"}},
      {"id": "subtitle", "component": "Text", "text": ""},
      {"id": "choices", "component": "ChoicePicker", "variant": "multipleSelection",
       "label": "", "options": [], "value": {"path": "/selected"}},
      {"id": "submit", "component": "Button", "variant": "primary", "child": "submit_label",
       "action": {"event": {"name": "submit", "context": {"selected": {"path": "/selected"}}}}},
      {"id": "submit_label", "component": "Text", "text": "Submit"}
    ],
    "overlays": {
      "choices": {"/options": "input.options.map(o, {'label': o, 'value': o})", "/label": "input.?label"},
      "subtitle": {"/text": "input.?subtitle.orValue('')"},
      "root": {"/children/1": "has(input.subtitle) ? optional.of('subtitle') : optional.none()"}
    }
  },
  "completed": {
    "components": [
      {"id": "root", "component": "Column", "children": ["question", "selected"]},
      {"id": "question", "component": "Text", "text": ""},
      {"id": "selected", "component": "List", "children": {"componentId": "item", "path": "/selected"}},
      {"id": "item", "component": "Text", "text": {"path": "."}}
    ],
    "overlays": {"question": {"/text": "input.question"}}
  }
}`

// withOverlay returns the multi_select form with one overlay of the open
// surface changed.
func withOverlay(t *testing.T, id, pointer, expr string) string {
	t.Helper()
	var f map[string]any
	if err := json.Unmarshal([]byte(multiSelectForm), &f); err != nil {
		t.Fatal(err)
	}
	overlays := f["open"].(map[string]any)["overlays"].(map[string]any)
	values, ok := overlays[id].(map[string]any)
	if !ok {
		values = map[string]any{}
		overlays[id] = values
	}
	values[pointer] = expr
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestValidateOverlays(t *testing.T) {
	tests := []struct {
		name    string
		form    string
		wantErr string
	}{
		{"multi select", multiSelectForm, ""},
		{
			name:    "not a component",
			form:    withOverlay(t, "picker", "/options", "[]"),
			wantErr: `overlays: "picker" is not a component`,
		},
		{
			name:    "parent not in the component",
			form:    withOverlay(t, "choices", "/style/color", "'red'"),
			wantErr: `overlay "/style/color" of component "choices": the component has no "style"`,
		},
		{
			name:    "index not in a list",
			form:    withOverlay(t, "root", "/children/9", "'question'"),
			wantErr: `"9" is not an index of the list`,
		},
		{
			name:    "overlapping overlays",
			form:    withOverlay(t, "choices", "/options/0", "{'label': 'a', 'value': 'a'}"),
			wantErr: `"/options/0" is inside "/options"`,
		},
		{
			name:    "component id",
			form:    withOverlay(t, "choices", "/id", "'other'"),
			wantErr: "an overlay cannot set the component's id",
		},
		{
			name:    "field not in the input",
			form:    withOverlay(t, "choices", "/options", "input.choices"),
			wantErr: "undefined field 'choices'",
		},
		{
			name:    "macro on a string",
			form:    withOverlay(t, "choices", "/options", "input.question.map(o, o)"),
			wantErr: `overlay "/options" of component "choices"`,
		},
		{
			name:    "kind the catalog does not allow",
			form:    withOverlay(t, "choices", "/variant", "input.options"),
			wantErr: `overlay "/variant" of component "choices": the expression makes a list, but ChoicePicker allows a string there`,
		},
		{
			name:    "optional of a value the catalog requires",
			form:    withOverlay(t, "subtitle", "/text", "input.?subtitle"),
			wantErr: "the expression can make an empty optional, which removes a value Text requires",
		},
		{
			name:    "context overlay of the wrong type",
			form:    withOverlay(t, "submit", "/action/event/context/selected", "input.question"),
			wantErr: `context "selected": the overlay makes a string, but the output needs a list`,
		},
		{
			name:    "context overlay of the right type",
			form:    withOverlay(t, "submit", "/action/event/context/selected", "input.options"),
			wantErr: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateUIForms([]UIForm{{Type: UIFormTypeA2UI, Definition: tt.form}}, multiSelectInput, multiSelectOutput)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestValidateOverlaysCompleted(t *testing.T) {
	form := strings.Replace(multiSelectForm, `"overlays": {"question": {"/text": "input.question"}}`,
		`"overlays": {"question": {"/text": "input.title"}}`, 1)
	err := ValidateUIForms([]UIForm{{Type: UIFormTypeA2UI, Definition: form}}, multiSelectInput, multiSelectOutput)
	checkErr(t, err, `completed surface: overlay "/text" of component "question"`)
}

// presentationComponents returns the components of the a2ui presentation of a
// form, filled in for an input.
func presentationComponents(t *testing.T, form string, input string) (open []string, completed []string) {
	t.Helper()
	v, err := serializable.ReadRawJSON(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	list, err := Presentations([]UIForm{{Type: UIFormTypeA2UI, Definition: form}}, v, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := serializable.AppendRawJSON(nil, list)
	if err != nil {
		t.Fatal(err)
	}
	var presentations []struct {
		Content struct {
			Open struct {
				Components []json.RawMessage `json:"components"`
				Overlays   any               `json:"overlays"`
			} `json:"open"`
			Completed struct {
				Components []json.RawMessage `json:"components"`
			} `json:"completed"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &presentations); err != nil {
		t.Fatal(err)
	}
	if presentations[0].Content.Open.Overlays != nil {
		t.Errorf("the presentation has overlays: %s", b)
	}
	for _, c := range presentations[0].Content.Open.Components {
		open = append(open, string(c))
	}
	for _, c := range presentations[0].Content.Completed.Components {
		completed = append(completed, string(c))
	}
	return open, completed
}

func TestPresentationsApplyOverlays(t *testing.T) {
	open, completed := presentationComponents(t, multiSelectForm,
		`{"question": "Which colors?", "options": ["red", "blue"], "subtitle": "Pick two"}`)
	want := []string{
		`"children":["question","subtitle","choices","submit"]`,
		`"text":"Pick two"`,
		`"options":[{"label":"red","value":"red"},{"label":"blue","value":"blue"}]`,
	}
	got := strings.Join(open, "\n")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("open components lack %s:\n%s", w, got)
		}
	}
	if !strings.Contains(strings.Join(completed, "\n"), `"text":"Which colors?"`) {
		t.Errorf("completed components lack the question:\n%s", strings.Join(completed, "\n"))
	}
}

func TestPresentationsRemoveEmptyOptionals(t *testing.T) {
	open, _ := presentationComponents(t, multiSelectForm, `{"question": "Which colors?", "options": ["red"]}`)
	if open[0] != `{"children":["question","choices","submit"],"component":"Column","id":"root"}` {
		t.Errorf("root = %s, want the subtitle left out of its children", open[0])
	}
	if open[3] != `{"component":"ChoicePicker","id":"choices","options":[{"label":"red","value":"red"}],"value":{"path":"/selected"},"variant":"multipleSelection"}` {
		t.Errorf("choices = %s, want its label removed", open[3])
	}
}

func TestPresentationsPassInputValues(t *testing.T) {
	form := withOverlay(t, "choices", "/options", "input.options")
	open, _ := presentationComponents(t, form, `{"question": "Which?", "options": [{"label": "Red", "value": "r"}]}`)
	if !strings.Contains(open[3], `"options":[{"label":"Red","value":"r"}]`) {
		t.Errorf("choices = %s, want the input's options as they are", open[3])
	}
}

func TestPresentationsCheckOverlaidComponents(t *testing.T) {
	form := withOverlay(t, "choices", "/options", "input.options")
	v, err := serializable.ReadRawJSON(strings.NewReader(`{"question": "Which?", "options": ["red"]}`))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Presentations([]UIForm{{Type: UIFormTypeA2UI, Definition: form}}, v, nil)
	var inputErr *UIFormInputError
	if !errors.As(err, &inputErr) {
		t.Fatalf("error = %v, want a UIFormInputError", err)
	}
	checkErr(t, err, `component "choices": at /options/*: type: red has type "string", want "object"`)
}
