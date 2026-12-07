package task

import "testing"

func TestValidateSlackOverlays(t *testing.T) {
	const chart = `{"type": "data_visualization", "block_id": "chart", "chart": {"series": [{"data": [{"value": 1200}]}]}}`
	tests := []struct {
		name     string
		overlays string
		wantErr  string
	}{
		{"set a string", `{"summary": {"/text/text": "input.summary"}}`, ""},
		{"set an object", `{"summary": {"/text": "{'type': 'mrkdwn', 'text': input.summary}"}}`, ""},
		{"optional text", `{"summary": {"/text/text": "input.?subtitle"}}`, ""},
		{"set a button label", `{"decide": {"/elements/0/text/text": "input.summary"}}`, ""},
		{"set a text object's type", `{"decide": {"/elements/0/text/type": "'plain_text'"}}`, ""},
		{"replace options", `{"tags": {"/element/options": "[{'text': {'type': 'plain_text', 'text': input.summary}, 'value': 'a'}]"}}`, ""},
		{"replace chart series", `{"chart": {"/chart/series": "[{'data': [{'value': 2400}]}]"}}`, ""},
		{"not a block_id", `{"nope": {"/text/text": "input.summary"}}`, `overlays: "nope" is not a block_id`},
		{"not a pointer", `{"summary": {"text": "input.summary"}}`, "not a JSON pointer"},
		{"set type", `{"summary": {"/type": "'x'"}}`, "cannot set the block's type"},
		{"set block_id", `{"summary": {"/block_id": "'x'"}}`, "cannot set the block's block_id"},
		{"set action_id", `{"note": {"/element/action_id": "'x'"}}`, "cannot set an action_id"},
		{"set an input's type", `{"note": {"/element/type": "'plain_text_input'"}}`, "cannot set an element's type"},
		{"change a button's type", `{"decide": {"/elements/0/type": "'static_select'"}}`, "cannot set an element's type"},
		{"no parent", `{"summary": {"/nope/text": "input.summary"}}`, `the block has no "nope"`},
		{"overlap", `{"summary": {"/text": "input.summary", "/text/text": "input.summary"}}`, "is inside"},
		{"bad expression", `{"summary": {"/text/text": "input.nope"}}`, `overlay "/text/text" of block "summary"`},
		{"replace an element", `{"note": {"/element": "{'type': 'plain_text_input', 'action_id': 'note'}"}}`, "cannot replace an element"},
		{"replace an element of a list", `{"decide": {"/elements/0": "{'type': 'button', 'action_id': 'reject'}"}}`, "cannot replace an element"},
		{"swap buttons by replacing their list", `{"decide": {"/elements": "[{'type': 'button', 'action_id': 'reject'}, {'type': 'button', 'action_id': 'approve'}]"}}`, "cannot replace an element"},
		{"remove an element of a list", `{"decide": {"/elements/1": "input.?subtitle"}}`, "cannot replace an element"},
		{"remove a list of elements", `{"decide": {"/elements": "input.?subtitle"}}`, "cannot replace an element"},
		{"remove an element", `{"note": {"/element": "input.?subtitle"}}`, "cannot replace an element"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := ParseSlackBlockKitForm(slackFormWith(`{"summary": {"/text/text": "input.summary"}}`, tt.overlays))
			if err != nil {
				t.Fatal(err)
			}
			f.Open.Blocks = append(f.Open.Blocks, []byte(chart))
			checkErr(t, ValidateSlackBlockKitForm(f, spendInput, spendOutput), tt.wantErr)
		})
	}
}
