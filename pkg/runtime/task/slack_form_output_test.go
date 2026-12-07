package task

import (
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

func TestValidateSlackOutputs(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		wantErr string
	}{
		{"literal", `{"approved": true}`, ""},
		{"expression", `{"approved": true, "order_id": {"$cel": "input.order_id"}}`, ""},
		{"optional expression", `{"approved": true, "order_id": {"$cel": "input.?subtitle"}}`, ""},
		{"list reference", `{"approved": true, "tags": {"$action_id": "tags"}}`, ""},
		{"missing required", `{}`, `has no "approved", which the output requires`},
		{"unknown property", `{"approved": true, "extra": 1}`, `has "extra", which the output does not have`},
		{"wrong literal", `{"approved": "yes"}`, "literal value does not match the output"},
		{"reference to no element", `{"approved": true, "note": {"$action_id": "nope"}}`, `"nope" is not an element`},
		{"reference to a button", `{"approved": true, "note": {"$action_id": "reject"}}`, "a button gives no value"},
		{"reference of wrong kind", `{"approved": {"$action_id": "note"}}`, "gives a string, but the output needs a boolean"},
		{"list of numbers", `{"approved": true, "counts": {"$action_id": "tags"}}`, "needs a list of strings"},
		{"expression of wrong kind", `{"approved": {"$cel": "input.summary"}}`, "makes a string, but the output needs a boolean"},
		{"expression that does not compile", `{"approved": {"$cel": "input.nope"}}`, `"$cel"`},
		{"empty reference", `{"approved": true, "note": {"$action_id": ""}}`, `"$action_id" needs an action_id`},
		{"empty expression", `{"approved": true, "note": {"$cel": ""}}`, `"$cel" needs an expression`},
		{"nested reference", `{"approved": true, "note": {"deep": {"$action_id": "note"}}}`, `"$action_id" is permitted only at the top level`},
		{"nested expression", `{"approved": true, "note": {"deep": [{"$cel": "input.summary"}]}}`, `"$cel" is permitted only at the top level`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(slackFormWith(`"approve": {"approved": true, "order_id": {"$cel": "input.order_id"},
               "note": {"$action_id": "note"}, "tags": {"$action_id": "tags"}}`, `"approve": `+tt.output))
			if err != nil {
				t.Fatal(err)
			}
			err = ValidateSlackBlockKitForm(f, spendInput, spendOutput)
			checkErr(t, err, tt.wantErr)
			if tt.wantErr != "" {
				checkErr(t, err, `output of "approve"`)
			}
		})
	}
}

func TestValidateSlackOutputsRequiredCanBeEmpty(t *testing.T) {
	output := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "approved", Type: &serializable.TBool{}, Required: true},
		{Name: "note", Type: &serializable.TString{}, Required: true},
	}}
	tests := []struct {
		name string
		note string
	}{
		{"optional input", `{"$action_id": "note"}`},
		{"empty optional", `{"$cel": "input.?subtitle"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(slackForm)
			if err != nil {
				t.Fatal(err)
			}
			f.Open.Outputs["reject"] = []byte(`{"approved": false, "note": ` + tt.note + `}`)
			f.Open.Outputs["approve"] = f.Open.Outputs["reject"]
			checkErr(t, ValidateSlackBlockKitForm(f, spendInput, output), "")
		})
	}
}

func TestValidateSlackOutputsCompletingElement(t *testing.T) {
	form := `{"open": {"surface": "message", "blocks": [
  {"type": "actions", "block_id": "decide", "elements": [
    {"type": "static_select", "action_id": "pick",
     "options": [{"text": {"type": "plain_text", "text": "A"}, "value": "a"}]}]}],
 "outputs": {"pick": {"choice": {"$action_id": "pick"}}}}}`
	output := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "choice", Type: &serializable.TString{}, Required: true},
	}}
	f, err := ParseSlackBlockKitForm(form)
	if err != nil {
		t.Fatal(err)
	}
	checkErr(t, ValidateSlackBlockKitForm(f, spendInput, output), "")
}

func TestValidateSlackOutputsUnknownKind(t *testing.T) {
	output := &serializable.TMap{Properties: serializable.TProperties{
		{Name: "approved", Type: &serializable.TBool{}, Required: true},
		{Name: "note", Type: &serializable.TReference{ReferenceType: "Note"}},
	}}
	for _, note := range []string{`{"$action_id": "note"}`, `{"$cel": "input.summary"}`} {
		t.Run(note, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(slackForm)
			if err != nil {
				t.Fatal(err)
			}
			f.Open.Outputs["approve"] = []byte(`{"approved": true, "note": ` + note + `}`)
			checkErr(t, ValidateSlackBlockKitForm(f, spendInput, output), "")
		})
	}
}

func TestValidateSlackOutputsModal(t *testing.T) {
	f, err := ParseSlackBlockKitForm(slackModalForm)
	if err != nil {
		t.Fatal(err)
	}
	checkErr(t, ValidateSlackBlockKitForm(f, spendInput, spendOutput), "")

	f, err = ParseSlackBlockKitForm(strings.Replace(slackModalForm, `"output": {"approved": true, "note": {"$action_id": "note"}}`, `"output": {}`, 1))
	if err != nil {
		t.Fatal(err)
	}
	checkErr(t, ValidateSlackBlockKitForm(f, spendInput, spendOutput), `output of submit has no "approved"`)
}

func TestValidateSlackOutputsAdditionalProperties(t *testing.T) {
	output := &serializable.TMap{
		Properties:           serializable.TProperties{{Name: "approved", Type: &serializable.TBool{}, Required: true}},
		AdditionalProperties: optional.Of(true),
	}
	tests := []struct {
		name    string
		extra   string
		wantErr string
	}{
		{"literal", `1`, ""},
		{"reference", `{"$action_id": "note"}`, ""},
		{"expression", `{"$cel": "input.summary"}`, ""},
		{"bad reference", `{"$action_id": "nope"}`, `"nope" is not an element`},
		{"bad expression", `{"$cel": "input.nope"}`, `"$cel"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(slackForm)
			if err != nil {
				t.Fatal(err)
			}
			f.Open.Outputs["approve"] = []byte(`{"approved": true, "x": ` + tt.extra + `}`)
			checkErr(t, ValidateSlackBlockKitForm(f, spendInput, output), tt.wantErr)
		})
	}
}
