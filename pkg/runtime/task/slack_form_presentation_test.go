package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
)

const spendTaskInput = `{"summary": "Q3 is fine", "order_id": "1187"}`

// jsonEqual compares two JSON texts as decoded values. Numbers stay as they are written.
func jsonEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	decode := func(b []byte) any {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		var v any
		if err := d.Decode(&v); err != nil {
			t.Fatalf("%s: %v", b, err)
		}
		return v
	}
	if !reflect.DeepEqual(decode(got), decode([]byte(want))) {
		t.Errorf("got %s, want %s", got, want)
	}
}

// slackPresentations returns the presentations of forms for an input. An empty input is
// a nil task input.
func slackPresentations(forms []UIForm, input string) (serializable.VList, error) {
	return slackPresentationsFor(forms, input, spendOutput)
}

// slackPresentationsFor is slackPresentations with the output type output.
func slackPresentationsFor(forms []UIForm, input string, output serializable.Type) (serializable.VList, error) {
	var v serializable.Value
	if input != "" {
		var err error
		v, err = serializable.ReadRawJSON(strings.NewReader(input))
		if err != nil {
			return nil, err
		}
	}
	return Presentations(forms, v, output)
}

// slackOpen returns content.open of the one presentation of a slack_block_kit form, by key.
func slackOpen(t *testing.T, form string, input string) map[string]json.RawMessage {
	t.Helper()
	list, err := slackPresentations([]UIForm{{Type: UIFormTypeSlackBlockKit, Definition: form}}, input)
	if err != nil {
		t.Fatal(err)
	}
	b, err := serializable.AppendRawJSON(nil, list)
	if err != nil {
		t.Fatal(err)
	}
	var presentations []struct {
		Type    string `json:"type"`
		Content struct {
			Open map[string]json.RawMessage `json:"open"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &presentations); err != nil {
		t.Fatal(err)
	}
	if len(presentations) != 1 || presentations[0].Type != string(UIFormTypeSlackBlockKit) {
		t.Fatalf("presentations = %s, want one of type slack_block_kit", b)
	}
	return presentations[0].Content.Open
}

// slackBlocks returns the blocks of content.open.
func slackBlocks(t *testing.T, open map[string]json.RawMessage) []json.RawMessage {
	t.Helper()
	var blocks []json.RawMessage
	if err := json.Unmarshal(open["blocks"], &blocks); err != nil {
		t.Fatal(err)
	}
	return blocks
}

// slackOutputs returns the outputs of content.open, by action_id.
func slackOutputs(t *testing.T, open map[string]json.RawMessage) map[string]json.RawMessage {
	t.Helper()
	var outputs map[string]json.RawMessage
	if err := json.Unmarshal(open["outputs"], &outputs); err != nil {
		t.Fatal(err)
	}
	return outputs
}

func TestSlackPresentation(t *testing.T) {
	open := slackOpen(t, slackForm, spendTaskInput)
	jsonEqual(t, open["surface"], `"message"`)
	var summary struct {
		Text struct {
			Text json.RawMessage `json:"text"`
		} `json:"text"`
	}
	if err := json.Unmarshal(slackBlocks(t, open)[0], &summary); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, summary.Text.Text, `"Q3 is fine"`)
	outputs := slackOutputs(t, open)
	jsonEqual(t, outputs["approve"], `{"approved": true, "order_id": "1187", "note": {"$action_id": "note"}, "tags": {"$action_id": "tags"}}`)
	jsonEqual(t, outputs["reject"], `{"approved": false}`)
	if _, ok := open["overlays"]; ok {
		t.Errorf("content.open has overlays: %s", open["overlays"])
	}
}

func TestSlackPresentationModal(t *testing.T) {
	open := slackOpen(t, slackModalForm, spendTaskInput)
	jsonEqual(t, open["surface"], `"modal"`)
	jsonEqual(t, open["title"], `"Review"`)
	var submit struct {
		Text   json.RawMessage `json:"text"`
		Output json.RawMessage `json:"output"`
	}
	if err := json.Unmarshal(open["submit"], &submit); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, submit.Text, `"Send"`)
	jsonEqual(t, submit.Output, `{"approved": true, "note": {"$action_id": "note"}}`)
	if _, ok := open["outputs"]; ok {
		t.Errorf("a modal has outputs: %s", open["outputs"])
	}
}

func TestSlackPresentationModalExpression(t *testing.T) {
	form := strings.Replace(slackModalForm, `"output": {"approved": true,`, `"output": {"approved": true, "order_id": {"$cel": "input.order_id"},`, 1)
	open := slackOpen(t, form, spendTaskInput)
	var submit struct {
		Output json.RawMessage `json:"output"`
	}
	if err := json.Unmarshal(open["submit"], &submit); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, submit.Output, `{"approved": true, "order_id": "1187", "note": {"$action_id": "note"}}`)
}

func TestSlackPresentationKeepsNumbers(t *testing.T) {
	const chart = `{"type": "data_visualization", "block_id": "c", "chart": {"series": [{"data": [{"value": 1200}]}]}}`
	open := slackOpen(t, slackFormWith(`"blocks": [`, `"blocks": [`+chart+`,`), spendTaskInput)
	jsonEqual(t, slackBlocks(t, open)[0], chart)
}

func TestSlackPresentationRemovesEmptyOptional(t *testing.T) {
	form := slackFormWith(`"input.summary"`, `"input.?subtitle"`)
	form = strings.Replace(form, `"approved": true, "order_id": {"$cel": "input.order_id"},
               "note": {"$action_id": "note"}, "tags": {"$action_id": "tags"}`,
		`"approved": true, "order_id": {"$cel": "input.?subtitle"}`, 1)
	open := slackOpen(t, form, spendTaskInput)
	jsonEqual(t, slackBlocks(t, open)[0], `{"type": "section", "block_id": "summary", "text": {"type": "mrkdwn"}}`)
	jsonEqual(t, slackOutputs(t, open)["approve"], `{"approved": true}`)
}

func TestSlackPresentationInputErrors(t *testing.T) {
	tests := []struct {
		name    string
		form    string
		input   string
		wantErr string
	}{
		{"the input has no value for an overlay", slackForm, `{"order_id": "1187"}`,
			`overlay "/text/text" of block "summary": no such key: summary`},
		{"the input has no value for a $cel expression", slackForm, `{"summary": "x"}`,
			`output of "approve": property "order_id": "$cel": no such key: order_id`},
		{"nil input", slackForm, "", `overlay "/text/text" of block "summary": no such key: summary`},
		{"an overlay changes the type of an element",
			slackFormWith(`"overlays": {`, `"overlays": {"decide": {"/elements/0/type": "'static_select'"}, `), spendTaskInput,
			`the overlays change the type of the element "approve" from "button" to "static_select"`},
		{"an overlay replaces an element with an object that has no action_id",
			slackFormWith(`"overlays": {`, `"overlays": {"decide": {"/elements/0": "{'type': 'button'}"}, `), spendTaskInput,
			`the overlays remove the element "approve"`},
		{"an overlay adds an element",
			slackFormWith(`"overlays": {`, `"overlays": {"decide": {"/elements": "[{'type': 'button', 'action_id': 'new'}]"}, `), spendTaskInput,
			`the overlays add the element "new"`},
		{"a $cel result does not fit the output type",
			slackFormWith(`"approved": true, "order_id"`, `"approved": {"$cel": "dyn(input.summary)"}, "order_id"`), spendTaskInput,
			`output of "approve": property "approved": "$cel": the result does not match the output`},
		{"a $cel result is a reference",
			slackFormWith(`"approved": true, "order_id"`, `"approved": true, "meta": {"$cel": "input.payload"}, "order_id"`),
			`{"summary": "x", "order_id": "1187", "payload": {"$action_id": "note"}}`,
			`output of "approve": property "meta": "$cel": the result holds a "$action_id" object`},
		{"a $cel result holds an expression one level down",
			slackFormWith(`"approved": true, "order_id"`, `"approved": true, "meta": {"$cel": "{'inner': {'$cel': 'x'}}"}, "order_id"`),
			spendTaskInput,
			`output of "approve": property "meta": "$cel": the result holds a "$cel" object`},
		{"an overlay gives a number that JSON cannot hold",
			slackFormWith(`"input.summary"`, `"input.a / input.b"`), `{"a": 0.0, "b": 0.0, "order_id": "1187"}`,
			"unsupported value: NaN"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := slackPresentationsFor([]UIForm{{Type: UIFormTypeSlackBlockKit, Definition: tt.form}}, tt.input, spendOutputWithMeta)
			if !errors.As(err, new(*UIFormInputError)) {
				t.Fatalf("error = %v, want a UIFormInputError", err)
			}
			checkErr(t, err, tt.wantErr)
		})
	}
}

// A $cel result that holds no reference and no expression goes into the output as it is.
func TestSlackPresentationObjectResult(t *testing.T) {
	form := slackFormWith(`"approved": true, "order_id"`, `"approved": true, "meta": {"$cel": "input.payload"}, "order_id"`)
	list, err := slackPresentationsFor([]UIForm{{Type: UIFormTypeSlackBlockKit, Definition: form}},
		`{"summary": "x", "order_id": "1187", "payload": {"action_id": "note", "list": [{"$cel": 1}, "a"]}}`, spendOutputWithMeta)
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
				Outputs map[string]map[string]json.RawMessage `json:"outputs"`
			} `json:"open"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &presentations); err != nil {
		t.Fatal(err)
	}
	jsonEqual(t, presentations[0].Content.Open.Outputs["approve"]["meta"], `{"action_id": "note", "list": [{"$cel": 1}, "a"]}`)
}

// A CEL uint result, or a result that holds a uint at any depth, fits a number
// property, at save and when the task starts. The output holds a JSON number.
func TestSlackPresentationUintResult(t *testing.T) {
	input := &serializable.TMap{Properties: append(slices.Clone(spendInput.Properties),
		serializable.TProperty{Name: "count", Type: &serializable.TNumber[serializable.VInt]{}, Required: true})}
	output := &serializable.TMap{Properties: append(slices.Clone(spendOutputWithMeta.Properties),
		serializable.TProperty{Name: "count", Type: &serializable.TNumber[serializable.VInt]{}})}
	tests := []struct {
		name       string
		property   string
		expression string
		want       string
	}{
		{"top level", "count", "uint(input.count)", `3`},
		{"in a list", "counts", "[uint(1), uint(2)]", `[1, 2]`},
		{"in a map", "meta", "{'n': uint(input.count), 'list': [uint(4)]}", `{"n": 3, "list": [4]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			form := slackFormWith(`"approved": true, "order_id"`,
				fmt.Sprintf(`"approved": true, %q: {"$cel": %q}, "order_id"`, tt.property, tt.expression))
			f, err := ParseSlackBlockKitForm(form)
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateSlackBlockKitForm(f, input, output); err != nil {
				t.Fatal(err)
			}
			list, err := slackPresentationsFor([]UIForm{{Type: UIFormTypeSlackBlockKit, Definition: form}},
				`{"summary": "x", "order_id": "1187", "count": 3}`, output)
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
						Outputs map[string]map[string]json.RawMessage `json:"outputs"`
					} `json:"open"`
				} `json:"content"`
			}
			if err := json.Unmarshal(b, &presentations); err != nil {
				t.Fatal(err)
			}
			jsonEqual(t, presentations[0].Content.Open.Outputs["approve"][tt.property], tt.want)
		})
	}
}

func TestSlackPresentationWithA2UI(t *testing.T) {
	list, err := Presentations([]UIForm{
		{Type: UIFormTypeA2UI, Definition: confirmForm},
		{Type: UIFormTypeSlackBlockKit, Definition: slackFormForConfirm},
	}, serializable.NewMap(serializable.ObjectProperty{Key: "question", Value: serializable.VString("Ship it?")}), confirmOutput)
	if err != nil {
		t.Fatal(err)
	}
	b, err := serializable.AppendRawJSON(nil, list)
	if err != nil {
		t.Fatal(err)
	}
	var presentations []struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(b, &presentations); err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, p := range presentations {
		types = append(types, p.Type)
	}
	if strings.Join(types, " ") != "a2ui slack_block_kit" {
		t.Errorf("types = %v, want [a2ui slack_block_kit]", types)
	}
}
