package task

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/optional"
)

var (
	spendInput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "summary", Type: &serializable.TString{}, Required: true},
		{Name: "order_id", Type: &serializable.TString{}, Required: true},
		{Name: "subtitle", Type: &serializable.TString{}},
	}}
	spendOutput = &serializable.TMap{Properties: serializable.TProperties{
		{Name: "approved", Type: &serializable.TBool{}, Required: true},
		{Name: "order_id", Type: &serializable.TString{}},
		{Name: "note", Type: &serializable.TString{}},
		{Name: "tags", Type: &serializable.TList{Items: &serializable.TString{}}},
		{Name: "counts", Type: &serializable.TList{Items: &serializable.TNumber[serializable.VInt]{}}},
	}}
	// spendOutputWithMeta is spendOutput with an object property meta that
	// allows each property.
	spendOutputWithMeta = &serializable.TMap{Properties: append(slices.Clone(spendOutput.Properties),
		serializable.TProperty{Name: "meta", Type: &serializable.TMap{AdditionalProperties: optional.Of(true)}})}
)

const slackForm = `{"open": {"surface": "message", "blocks": [
  {"type": "section", "block_id": "summary", "text": {"type": "mrkdwn", "text": "Summary"}},
  {"type": "input", "block_id": "note", "optional": true, "label": {"type": "plain_text", "text": "Note"},
   "element": {"type": "plain_text_input", "action_id": "note"}},
  {"type": "input", "block_id": "tags", "label": {"type": "plain_text", "text": "Tags"},
   "element": {"type": "checkboxes", "action_id": "tags",
     "options": [{"text": {"type": "plain_text", "text": "A"}, "value": "a"}]}},
  {"type": "actions", "block_id": "decide", "elements": [
    {"type": "button", "action_id": "approve", "text": {"type": "plain_text", "text": "Approve"}},
    {"type": "button", "action_id": "reject", "text": {"type": "plain_text", "text": "Reject"}}]}
 ],
 "overlays": {"summary": {"/text/text": "input.summary"}},
 "outputs": {
   "approve": {"approved": true, "order_id": {"$cel": "input.order_id"},
               "note": {"$action_id": "note"}, "tags": {"$action_id": "tags"}},
   "reject": {"approved": false}}}}`

const slackModalForm = `{"open": {"surface": "modal", "title": "Review", "blocks": [
  {"type": "input", "block_id": "note", "label": {"type": "plain_text", "text": "Note"},
   "element": {"type": "plain_text_input", "action_id": "note"}}],
 "submit": {"text": "Send", "output": {"approved": true, "note": {"$action_id": "note"}}}}}`

// slackFormForConfirm fits confirmInput and confirmOutput.
const slackFormForConfirm = `{"open": {"surface": "message", "blocks": [
  {"type": "section", "block_id": "question", "text": {"type": "mrkdwn", "text": "Question"}},
  {"type": "actions", "block_id": "decide", "elements": [
    {"type": "button", "action_id": "yes", "text": {"type": "plain_text", "text": "Yes"}},
    {"type": "button", "action_id": "no", "text": {"type": "plain_text", "text": "No"}}]}],
 "outputs": {"yes": {"confirmed": true}, "no": {"confirmed": false}}}}`

// slackFormWith returns slackForm with the first old replaced by new.
func slackFormWith(old, new string) string { return strings.Replace(slackForm, old, new, 1) }

// dividers returns n divider blocks as JSON, with a trailing comma.
func dividers(n int) string {
	return strings.Repeat(`{"type": "divider"},`, n)
}

func TestParseSlackBlockKitForm(t *testing.T) {
	tests := []struct {
		name    string
		form    string
		wantErr string
	}{
		{"message", slackForm, ""},
		{"modal", slackModalForm, ""},
		{"unknown key", `{"open": {"surface": "message", "blocks": [], "colour": 1}}`, "invalid slack_block_kit definition"},
		{"two values", slackForm + slackForm, "invalid slack_block_kit definition"},
		{"no open", `{}`, "invalid slack_block_kit definition"},
		{"not JSON", `{`, "invalid slack_block_kit definition"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(tt.form)
			checkErr(t, err, tt.wantErr)
			if tt.wantErr == "" && f.Open == nil {
				t.Error("no open surface")
			}
		})
	}
}

func TestValidateSlackBlockKitFormStructure(t *testing.T) {
	tests := []struct {
		name    string
		form    string
		wantErr string
	}{
		{"valid message", slackForm, ""},
		{"valid modal", slackModalForm, ""},
		{"bad surface", slackFormWith(`"surface": "message"`, `"surface": "home"`), `surface must be "message" or "modal"`},
		{"no blocks", `{"open": {"surface": "modal", "title": "T", "blocks": [], "submit": {"text": "Send", "output": {"approved": true}}}}`, "no blocks"},
		{"51 blocks in a message", slackFormWith(`"blocks": [`, `"blocks": [`+dividers(51)), "more than 50 blocks"},
		{"101 blocks in a modal", strings.Replace(slackModalForm, `"blocks": [`, `"blocks": [`+dividers(100), 1), "more than 100 blocks"},
		{"block with no type", slackFormWith(`"blocks": [`, `"blocks": [{"block_id": "x"},`), "has no type"},
		{"duplicate block_id", slackFormWith(`"block_id": "tags"`, `"block_id": "note"`), `block_id "note" is used more than once`},
		{"duplicate action_id", slackFormWith(`"action_id": "tags"`, `"action_id": "note"`), `action_id "note" is used more than once`},
		{"file_input in a message", slackFormWith(`"blocks": [`, `"blocks": [{"type": "input", "block_id": "f", "label": {"type": "plain_text", "text": "F"}, "element": {"type": "file_input", "action_id": "f"}},`), `"file_input" cannot be in a message`},
		{"rich_text_input in a message", slackFormWith(`"blocks": [`, `"blocks": [{"type": "input", "block_id": "r", "label": {"type": "plain_text", "text": "R"}, "element": {"type": "rich_text_input", "action_id": "r"}},`), `"rich_text_input" cannot be in a message`},
		{"table in a modal", strings.Replace(slackModalForm, `"blocks": [`, `"blocks": [{"type": "table", "block_id": "t", "rows": []},`, 1), `a "table" block cannot be in a modal`},
		{"data_visualization in a modal", strings.Replace(slackModalForm, `"blocks": [`, `"blocks": [{"type": "data_visualization", "block_id": "d"},`, 1), `a "data_visualization" block cannot be in a modal`},
		{"markdown in a modal", strings.Replace(slackModalForm, `"blocks": [`, `"blocks": [{"type": "markdown", "text": "x"},`, 1), `a "markdown" block cannot be in a modal`},
		{"unknown block type", slackFormWith(`"blocks": [`, `"blocks": [{"type": "future_block", "block_id": "f"},`), ""},
		{"message with title", slackFormWith(`"surface": "message"`, `"surface": "message", "title": "T"`), `a message form has no "title"`},
		{"message with submit", slackFormWith(`"surface": "message"`, `"surface": "message", "submit": {"text": "Send", "output": {}}`), `a message form has no "submit"`},
		{"modal with outputs", strings.Replace(slackModalForm, `"surface": "modal"`, `"surface": "modal", "outputs": {}`, 1), `a modal form has no "outputs"`},
		{"modal with no title", strings.Replace(slackModalForm, `"title": "Review", `, "", 1), `a modal form needs "title"`},
		{"modal with no submit", `{"open": {"surface": "modal", "title": "T", "blocks": [{"type": "divider"}]}}`, `a modal form needs "submit"`},
		{"modal with an empty submit text", strings.Replace(slackModalForm, `"text": "Send"`, `"text": ""`, 1), `a modal form needs "submit.text"`},
		{"empty outputs", `{"open": {"surface": "message", "blocks": [{"type": "divider"}], "outputs": {}}}`, "nothing can complete the task"},
		{"no outputs", `{"open": {"surface": "message", "blocks": [{"type": "divider"}]}}`, "nothing can complete the task"},
		{"outputs key is not an element", slackFormWith(`"reject": {"approved": false}`, `"nope": {"approved": false}`), `outputs: "nope" is not an element`},
		{"outputs key in an input block", slackFormWith(`"reject": {"approved": false}`, `"note": {"approved": false}`), `outputs: "note" is in an input block`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(tt.form)
			if err != nil {
				t.Fatal(err)
			}
			checkErr(t, ValidateSlackBlockKitForm(f, spendInput, spendOutput), tt.wantErr)
		})
	}
}

func TestSlackElements(t *testing.T) {
	f, err := ParseSlackBlockKitForm(slackForm)
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := decodeSlackBlocks(f.Open.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range slackElements(blocks) {
		got = append(got, fmt.Sprintf("%s/%s/%s/%t", e.BlockID, e.ActionID, e.Type, e.InInputBlock))
	}
	want := "note/note/plain_text_input/true tags/tags/checkboxes/true decide/approve/button/false decide/reject/button/false"
	if strings.Join(got, " ") != want {
		t.Errorf("elements = %v, want %s", got, want)
	}
}

func TestSlackValidateParam(t *testing.T) {
	tests := []struct {
		name      string
		form      string
		wantName  string
		wantValue string
	}{
		{"message", slackForm, "blocks", `[
  {"type": "section", "block_id": "summary", "text": {"type": "mrkdwn", "text": "Summary"}},
  {"type": "input", "block_id": "note", "optional": true, "label": {"type": "plain_text", "text": "Note"},
   "element": {"type": "plain_text_input", "action_id": "note"}},
  {"type": "input", "block_id": "tags", "label": {"type": "plain_text", "text": "Tags"},
   "element": {"type": "checkboxes", "action_id": "tags",
     "options": [{"text": {"type": "plain_text", "text": "A"}, "value": "a"}]}},
  {"type": "actions", "block_id": "decide", "elements": [
    {"type": "button", "action_id": "approve", "text": {"type": "plain_text", "text": "Approve"}},
    {"type": "button", "action_id": "reject", "text": {"type": "plain_text", "text": "Reject"}}]}]`},
		{"modal", slackModalForm, "view", `{"type": "modal",
  "title": {"type": "plain_text", "text": "Review"},
  "submit": {"type": "plain_text", "text": "Send"},
  "blocks": [{"type": "input", "block_id": "note", "label": {"type": "plain_text", "text": "Note"},
   "element": {"type": "plain_text_input", "action_id": "note"}}]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(tt.form)
			if err != nil {
				t.Fatal(err)
			}
			name, value, err := f.SlackValidateParam()
			if err != nil {
				t.Fatal(err)
			}
			if name != tt.wantName {
				t.Errorf("name = %q, want %q", name, tt.wantName)
			}
			jsonEqual(t, []byte(value), tt.wantValue)
		})
	}
}

func TestSlackValidateParamErrors(t *testing.T) {
	tests := []struct {
		name    string
		form    string
		wantErr string
	}{
		{"modal with no title", strings.Replace(slackModalForm, `"title": "Review", `, "", 1), `a modal form needs "title"`},
		{"modal with no submit", `{"open": {"surface": "modal", "title": "T", "blocks": [{"type": "divider"}]}}`, `a modal form needs "submit"`},
		{"modal with an empty submit text", strings.Replace(slackModalForm, `"text": "Send"`, `"text": ""`, 1), `a modal form needs "submit.text"`},
		{"bad surface", slackFormWith(`"surface": "message"`, `"surface": "home"`), `surface must be "message" or "modal"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(tt.form)
			if err != nil {
				t.Fatal(err)
			}
			_, _, err = f.SlackValidateParam()
			checkErr(t, err, tt.wantErr)
		})
	}
}
