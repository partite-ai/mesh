package task

import (
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

// The confirmation task: the input has a question, and the output says
// whether the user confirmed and why.
var (
	confirmInput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "question", Type: &serializable.TString{}, Required: true},
	}}
	confirmOutput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "confirmed", Type: &serializable.TBool{}, Required: true},
		{Name: "reason", Type: &serializable.TString{}},
	}}
)

const confirmForm = `{
  "components": [
    {"id": "root", "component": "Column", "children": ["question", "reason", "buttons"]},
    {"id": "question", "component": "Text", "text": {"path": "/question"}},
    {"id": "reason", "component": "TextField", "label": "Reason", "value": {"path": "/reason"}},
    {"id": "buttons", "component": "Row", "children": ["yes", "no"]},
    {"id": "yes", "component": "Button", "child": "yes_label",
     "action": {"event": {"name": "confirm", "context": {"confirmed": true, "reason": {"path": "/reason"}}}}},
    {"id": "yes_label", "component": "Text", "text": "Yes"},
    {"id": "no", "component": "Button", "child": "no_label",
     "action": {"event": {"name": "reject", "context": {"confirmed": false}}}},
    {"id": "no_label", "component": "Text", "text": "No"}
  ]
}`

func TestParseA2UISurfaceDefaultsCatalog(t *testing.T) {
	s, err := ParseA2UISurface(confirmForm)
	if err != nil {
		t.Fatal(err)
	}
	if s.CatalogID != A2UIBasicCatalogID {
		t.Errorf("catalog = %q, want the basic catalog", s.CatalogID)
	}
	if len(s.Components) != 8 {
		t.Errorf("components = %d, want 8", len(s.Components))
	}
}

func TestParseA2UISurfaceRejectsUnknownFields(t *testing.T) {
	if _, err := ParseA2UISurface(`{"components": [], "surfaceId": "x"}`); err == nil {
		t.Error("want an error for an unknown field")
	}
}

func TestValidateUIForms(t *testing.T) {
	tests := []struct {
		name    string
		forms   []UIForm
		wantErr string
	}{
		{"valid", []UIForm{{Type: UIFormTypeA2UI, Definition: confirmForm}}, ""},
		{"no forms", nil, ""},
		{"unknown type", []UIForm{{Type: "html", Definition: "<p>"}}, `unknown UI form type "html"`},
		{"two of a type", []UIForm{{Type: UIFormTypeA2UI, Definition: confirmForm}, {Type: UIFormTypeA2UI, Definition: confirmForm}}, "more than one UI form"},
		{"not JSON", []UIForm{{Type: UIFormTypeA2UI, Definition: "{"}}, "invalid a2ui definition"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateUIForms(tt.forms, confirmInput, confirmOutput)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestValidateA2UISurface(t *testing.T) {
	tests := []struct {
		name       string
		components string
		wantErr    string
	}{
		{
			name:       "no root",
			components: `[{"id": "main", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": true}}}}]`,
			wantErr:    `no component with id "root"`,
		},
		{
			name:       "duplicate id",
			components: `[{"id": "root", "component": "Text", "text": "a"}, {"id": "root", "component": "Text", "text": "b"}]`,
			wantErr:    `component id "root" is used more than once`,
		},
		{
			name:       "unknown component in the basic catalog",
			components: `[{"id": "root", "component": "Carousel"}]`,
			wantErr:    `which the basic catalog does not have`,
		},
		{
			name:       "missing child",
			components: `[{"id": "root", "component": "Column", "children": ["gone"]}]`,
			wantErr:    `has child "gone", which is not a component`,
		},
		{
			name:       "no event action",
			components: `[{"id": "root", "component": "Text", "text": "hi"}]`,
			wantErr:    "nothing can complete the task",
		},
		{
			name:       "context misses a required output",
			components: `[{"id": "root", "component": "Button", "action": {"event": {"name": "ok", "context": {"reason": "x"}}}}]`,
			wantErr:    `context has no "confirmed"`,
		},
		{
			name:       "context has a property the output does not",
			components: `[{"id": "root", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": true, "mood": "good"}}}}]`,
			wantErr:    `context has "mood", which the output does not have`,
		},
		{
			name:       "literal of the wrong type",
			components: `[{"id": "root", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": "yes"}}}}]`,
			wantErr:    `context "confirmed": literal value does not match the output`,
		},
		{
			name:       "input path of the wrong type",
			components: `[{"id": "root", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/question"}}}}}]`,
			wantErr:    `path "/question" holds a string, but the output needs a boolean`,
		},
		{
			name: "written path of the wrong type",
			components: `[{"id": "root", "component": "Column", "children": ["field", "ok"]},
			  {"id": "field", "component": "TextField", "value": {"path": "/answer"}},
			  {"id": "ok", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/answer"}}}}}]`,
			wantErr: `path "/answer" holds a string, but the output needs a boolean`,
		},
		{
			name: "written path of the right type",
			components: `[{"id": "root", "component": "Column", "children": ["box", "ok"]},
			  {"id": "box", "component": "CheckBox", "label": "Confirm", "value": {"path": "/confirmed"}},
			  {"id": "ok", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/confirmed"}}}}}]`,
		},
		{
			name:       "path with no known type",
			components: `[{"id": "root", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/elsewhere"}}}}}]`,
		},
		{
			name:       "function of the wrong return type",
			components: `[{"id": "root", "component": "Button", "action": {"event": {"name": "ok", "context": {"confirmed": {"call": "now", "args": {}, "returnType": "string"}}}}}]`,
			wantErr:    "function returns a string, but the output needs a boolean",
		},
		{
			name:       "function action does not count",
			components: `[{"id": "root", "component": "Button", "action": {"functionCall": {"call": "openUrl", "args": {}}}}]`,
			wantErr:    "nothing can complete the task",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := ParseA2UISurface(`{"components": ` + tt.components + `}`)
			if err != nil {
				t.Fatal(err)
			}
			checkErr(t, ValidateA2UISurface(s, confirmInput, confirmOutput), tt.wantErr)
		})
	}
}

func TestValidateA2UISurfaceCustomCatalog(t *testing.T) {
	s, err := ParseA2UISurface(`{"catalogId": "https://example.com/catalog.json", "components": [
	  {"id": "root", "component": "FancyConfirm", "action": {"event": {"name": "ok", "context": {"confirmed": true}}}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateA2UISurface(s, confirmInput, confirmOutput); err != nil {
		t.Errorf("a custom catalog's components are not checked: %v", err)
	}
}

func TestResolvePointer(t *testing.T) {
	input := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "options", Type: &serializable.TList{Items: &serializable.TString{}}},
		{Name: "a/b", Type: &serializable.TBool{}},
	}}
	tests := []struct {
		pointer string
		want    valueKind
		ok      bool
	}{
		{"/options", kindList, true},
		{"/options/0", kindString, true},
		{"/options/x", kindUnknown, false},
		{"/a~1b", kindBool, true},
		{"/missing", kindUnknown, false},
		{"options", kindUnknown, false},
		{"/", kindMap, true},
	}
	for _, tt := range tests {
		got, ok := resolvePointer(input, tt.pointer)
		if ok != tt.ok || (ok && kindOfType(got) != tt.want) {
			t.Errorf("resolvePointer(%q) = %v, %v; want %v, %v", tt.pointer, kindOfType(got), ok, tt.want, tt.ok)
		}
	}
}

func checkErr(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want one containing %q", err, want)
	}
}

func TestProcessingInstructions(t *testing.T) {
	list, err := ProcessingInstructions([]UIForm{{Type: UIFormTypeA2UI, Definition: `{"components": [{"id": "root", "component": "Text", "text": "hi"}]}`}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := serializable.AppendJSON(nil, list)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"a2ui","content":{"catalogId":"https://a2ui.org/specification/v0_9/basic_catalog.json","components":[{"id":"root","component":"Text","text":"hi"}]}}]`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}

	empty, err := ProcessingInstructions(nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := serializable.AppendJSON(nil, empty); string(b) != "[]" {
		t.Errorf("no forms = %s, want []", b)
	}
}
