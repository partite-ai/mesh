package boundary

import (
	"strings"
	"testing"
)

// A deny or ask message puts the values of the expressions it embeds in
// their place.
func TestAMessageEmbedsValues(t *testing.T) {
	boundary := mustCompile(t, `
name: refunds
rules:
  - name: big-refunds
    action: tool.call
    effect: ask
    when: tool.name == "refund" && has(arguments.amount) && arguments.amount > 100
    message: 'Refund ${arguments.amount} ${has(arguments.currency) ? arguments.currency : "USD"} for ${tool.name}, tags ${conversation.tags["source"]}, reason ${arguments.reason}, literal $${kept}, map ${ {"a": 1}["a"] }.'
`)
	decision := CheckToolCall(t.Context(), []*Boundary{boundary}, Mesh{}, Conversation{Tags: Tags{"source": {"portal"}}}, Request{},
		ClientTaskTool("refund"), NewJSONObject(map[string]any{"amount": 250}))
	want := `Refund 250 USD for refund, tags ["portal"], reason ?, literal ${kept}, map 1.`
	if decision.Outcome != Asked || decision.Message != want {
		t.Errorf("decision %s with message %q, want ask with %q", decision.Outcome, decision.Message, want)
	}
}

// What a message embeds is compiled with the rule, and warned about like its
// when.
func TestAMessagesExpressionsAreChecked(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    string
	}{
		{`Over ${arguments.amonut + }`, `message: ${arguments.amonut +}`},
		{`Over ${arguments.amount`, "message: a ${ has no closing }"},
		{`Over ${ }`, "message: ${} embeds no expression"},
	} {
		_, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: tool.call\n    effect: deny\n    message: '"+tc.message+"'\n")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want one about %q", tc.message, err, tc.want)
		}
	}

	warned := mustCompile(t, "name: x\nrules:\n  - name: a\n    action: tool.call\n    effect: deny\n    message: 'Over ${arguments.amount}'\n")
	if len(warned.Warnings) != 1 || !strings.HasPrefix(warned.Warnings[0], `rule "a": message ${arguments.amount}: reading arguments.amount fails`) {
		t.Errorf("warnings = %q", warned.Warnings)
	}
}
