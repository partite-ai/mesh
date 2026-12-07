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
  "open": {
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
  }
}`

func TestParseA2UIFormDefaultsCatalog(t *testing.T) {
	f, err := ParseA2UIForm(confirmForm)
	if err != nil {
		t.Fatal(err)
	}
	if f.CatalogID != A2UIBasicCatalogID {
		t.Errorf("catalog = %q, want the basic catalog", f.CatalogID)
	}
	if len(f.Open.Components) != 8 {
		t.Errorf("components = %d, want 8", len(f.Open.Components))
	}
	if f.Completed != nil {
		t.Errorf("completed = %v, want none", f.Completed)
	}
}

func TestParseA2UIFormRejectsUnknownFields(t *testing.T) {
	if _, err := ParseA2UIForm(`{"open": {"components": []}, "surfaceId": "x"}`); err == nil {
		t.Error("want an error for an unknown field")
	}
	if _, err := ParseA2UIForm(`{"components": []}`); err == nil {
		t.Error("want an error for the components outside a surface")
	}
}

func TestParseA2UIFormRequiresOpen(t *testing.T) {
	_, err := ParseA2UIForm(`{"completed": {"components": []}}`)
	checkErr(t, err, "no open surface")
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
		{"valid slack", []UIForm{{Type: UIFormTypeSlackBlockKit, Definition: slackFormForConfirm}}, ""},
		{"both types", []UIForm{{Type: UIFormTypeA2UI, Definition: confirmForm}, {Type: UIFormTypeSlackBlockKit, Definition: slackFormForConfirm}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateUIForms(tt.forms, confirmInput, confirmOutput)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestValidateA2UIOpenSurface(t *testing.T) {
	tests := []struct {
		name       string
		components string
		wantErr    string
	}{
		{
			name:       "no root",
			components: `[{"id": "main", "component": "Button", "child": "main_label", "action": {"event": {"name": "ok", "context": {"confirmed": true}}}}, {"id": "main_label", "component": "Text", "text": "OK"}]`,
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
			wantErr:    `the catalog has no component "Carousel"`,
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
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "ok", "context": {"reason": "x"}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
			wantErr:    `context has no "confirmed"`,
		},
		{
			name:       "context has a property the output does not",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "ok", "context": {"confirmed": true, "mood": "good"}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
			wantErr:    `context has "mood", which the output does not have`,
		},
		{
			name:       "literal of the wrong type",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "ok", "context": {"confirmed": "yes"}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
			wantErr:    `context "confirmed": literal value does not match the output`,
		},
		{
			name:       "input path of the wrong type",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/question"}}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
			wantErr:    `path "/question" holds a string, but the output needs a boolean`,
		},
		{
			name: "written path of the wrong type",
			components: `[{"id": "root", "component": "Column", "children": ["field", "ok"]},
			  {"id": "field", "component": "TextField", "label": "Answer", "value": {"path": "/answer"}},
			  {"id": "ok", "component": "Button", "child": "ok_label", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/answer"}}}}}, {"id": "ok_label", "component": "Text", "text": "OK"}]`,
			wantErr: `path "/answer" holds a string, but the output needs a boolean`,
		},
		{
			name: "written path of the right type",
			components: `[{"id": "root", "component": "Column", "children": ["box", "ok"]},
			  {"id": "box", "component": "CheckBox", "label": "Confirm", "value": {"path": "/confirmed"}},
			  {"id": "ok", "component": "Button", "child": "ok_label", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/confirmed"}}}}}, {"id": "ok_label", "component": "Text", "text": "OK"}]`,
		},
		{
			name:       "path with no known type",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "ok", "context": {"confirmed": {"path": "/elsewhere"}}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
		},
		{
			name:       "function of the wrong return type",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "ok", "context": {"confirmed": {"call": "formatString", "args": {"value": "${/question}"}, "returnType": "string"}}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
			wantErr:    "function returns a string, but the output needs a boolean",
		},
		{
			name:       "function action does not count",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"functionCall": {"call": "openUrl", "args": {"url": "https://example.com"}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
			wantErr:    "nothing can complete the task",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseA2UIForm(`{"open": {"components": ` + tt.components + `}}`)
			if err != nil {
				t.Fatal(err)
			}
			checkErr(t, ValidateA2UIForm(f, confirmInput, confirmOutput), tt.wantErr)
		})
	}
}

func TestValidateA2UICompletedSurface(t *testing.T) {
	open := `{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "ok", "context": {"confirmed": true}}}}, {"id": "root_label", "component": "Text", "text": "OK"}`
	tests := []struct {
		name       string
		components string
		wantErr    string
	}{
		{
			name: "valid",
			components: `[{"id": "root", "component": "Column", "children": ["question", "reason"]},
			  {"id": "question", "component": "Text", "text": "Question"},
			  {"id": "reason", "component": "Text", "text": {"path": "/reason"}}]`,
		},
		{
			name:       "path not in the output",
			components: `[{"id": "root", "component": "Text", "text": {"path": "/question"}}]`,
			wantErr:    `completed surface: component "root": path "/question" is not in the task output`,
		},
		{
			name:       "event action",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"event": {"name": "again", "context": {}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
			wantErr:    `component "root" has event action "again", but the task is already completed`,
		},
		{
			name:       "function action",
			components: `[{"id": "root", "component": "Button", "child": "root_label", "action": {"functionCall": {"call": "openUrl", "args": {"url": "https://example.com"}}}}, {"id": "root_label", "component": "Text", "text": "OK"}]`,
		},
		{
			name:       "no root",
			components: `[{"id": "main", "component": "Text", "text": "done"}]`,
			wantErr:    `completed surface: no component with id "root"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseA2UIForm(`{"open": {"components": [` + open + `]}, "completed": {"components": ` + tt.components + `}}`)
			if err != nil {
				t.Fatal(err)
			}
			checkErr(t, ValidateA2UIForm(f, confirmInput, confirmOutput), tt.wantErr)
		})
	}
}

// fancyCatalog is a custom catalog with one component, whose action is an
// event.
const fancyCatalog = `{"catalogId": "https://example.com/catalog.json",
  "components": {"FancyConfirm": {"type": "object",
    "properties": {"id": {"type": "string"}, "component": {"const": "FancyConfirm"}, "action": {"$ref": "#/$defs/Event"}},
    "required": ["id", "component", "action"], "additionalProperties": false}},
  "$defs": {"Event": {"type": "object", "properties": {"event": {"type": "object"}}, "required": ["event"]}}}`

func TestValidateA2UIFormCustomCatalog(t *testing.T) {
	tests := []struct {
		name       string
		catalog    string
		components string
		wantErr    string
	}{
		{
			name:       "valid",
			catalog:    fancyCatalog,
			components: `[{"id": "root", "component": "FancyConfirm", "action": {"event": {"name": "ok", "context": {"confirmed": true}}}}]`,
		},
		{
			name:       "property the component does not have",
			catalog:    fancyCatalog,
			components: `[{"id": "root", "component": "FancyConfirm", "label": "OK", "action": {"event": {"name": "ok", "context": {"confirmed": true}}}}]`,
			wantErr:    `component "root": FancyConfirm has no property "label"`,
		},
		{
			name:       "component of the basic catalog",
			catalog:    fancyCatalog,
			components: `[{"id": "root", "component": "Text", "text": "hi"}]`,
			wantErr:    `component "root": the catalog has no component "Text"`,
		},
		{
			name: "catalog that does not stand alone",
			catalog: `{"catalogId": "https://example.com/catalog.json", "components": {"FancyConfirm": {
			  "$ref": "https://a2ui.org/specification/v0_9/common_types.json#/$defs/ComponentCommon"}}}`,
			components: `[{"id": "root", "component": "FancyConfirm"}]`,
			wantErr:    `catalog: the catalog refers to "https://a2ui.org/specification/v0_9/common_types.json#/$defs/ComponentCommon"; a catalog must stand alone`,
		},
		{
			name: "catalog that loops",
			catalog: `{"catalogId": "https://example.com/catalog.json", "components": {"FancyConfirm": {
			  "allOf": [{"$ref": "#/components/FancyConfirm"}]}}}`,
			components: `[{"id": "root", "component": "FancyConfirm"}]`,
			wantErr:    `component "root": FancyConfirm could not be checked against the catalog: validation depth limit exceeded: validating the value goes more than 1000 schemas deep`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseA2UIForm(`{"catalog": ` + tt.catalog + `, "open": {"components": ` + tt.components + `}}`)
			if err != nil {
				t.Fatal(err)
			}
			if f.CatalogID != "https://example.com/catalog.json" {
				t.Errorf("catalog ID = %q, want the catalog's", f.CatalogID)
			}
			checkErr(t, ValidateA2UIForm(f, confirmInput, confirmOutput), tt.wantErr)
		})
	}
}

func TestParseA2UIFormCatalog(t *testing.T) {
	tests := []struct {
		name    string
		form    string
		wantErr string
	}{
		{"catalog with no id", `{"catalog": {"components": {}}, "open": {"components": []}}`, "catalog has no catalogId"},
		{"catalog that is not an object", `{"catalog": "basic", "open": {"components": []}}`, "catalog is not an A2UI catalog"},
		{"catalog id outside a catalog", `{"catalogId": "https://example.com/catalog.json", "open": {"components": []}}`, `unknown field "catalogId"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseA2UIForm(tt.form)
			checkErr(t, err, tt.wantErr)
		})
	}
}

func TestPresentationsSendOnlyTheCatalogID(t *testing.T) {
	form := `{"catalog": ` + fancyCatalog + `, "open": {"components": [{"id": "root", "component": "FancyConfirm"}]}}`
	list, err := Presentations([]UIForm{{Type: UIFormTypeA2UI, Definition: form}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := serializable.AppendRawJSON(nil, list)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"a2ui","content":{"catalogId":"https://example.com/catalog.json","open":{"components":[{"id":"root","component":"FancyConfirm"}]}}}]`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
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

func TestPresentations(t *testing.T) {
	list, err := Presentations([]UIForm{{Type: UIFormTypeA2UI, Definition: `{"open": {"components": [{"id": "root", "component": "Text", "text": "hi"}]}}`}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := serializable.AppendRawJSON(nil, list)
	if err != nil {
		t.Fatal(err)
	}
	want := `[{"type":"a2ui","content":{"catalogId":"https://a2ui.org/specification/v0_9/basic_catalog.json","open":{"components":[{"id":"root","component":"Text","text":"hi"}]}}}]`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}

	empty, err := Presentations(nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := serializable.AppendRawJSON(nil, empty); string(b) != "[]" {
		t.Errorf("no forms = %s, want []", b)
	}
}
