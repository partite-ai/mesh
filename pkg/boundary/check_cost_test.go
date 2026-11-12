package boundary

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// constantList is a CEL list literal of n ones.
func constantList(n int) string {
	return "[" + strings.TrimSuffix(strings.Repeat("1,", n), ",") + "]"
}

// nestedArguments is a tool call's arguments holding about n values, at
// some depth.
func nestedArguments(n int) map[string]any {
	items := make([]any, 0, n/2)
	for i := range n / 2 {
		items = append(items, map[string]any{"id": i})
	}
	return map[string]any{"payload": map[string]any{"items": items}}
}

func toolCallRule(t *testing.T, when string) []*Boundary {
	t.Helper()
	b, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: tool.call\n    effect: deny\n    when: '"+when+"'\n")
	if err != nil {
		t.Fatal(err)
	}
	return []*Boundary{b}
}

// Comparing values reads everything they hold, so a rule that compares large
// arguments many times costs that much, and is refused before it runs.
func TestComparingArgumentsIsChargedForAllTheyHold(t *testing.T) {
	arguments := NewJSONObject(nestedArguments(20_000))
	for _, when := range []string{
		constantList(50) + ".all(a, arguments == arguments)",
		constantList(50) + ".all(a, arguments in [arguments])",
	} {
		decision := CheckToolCall(t.Context(), toolCallRule(t, when), Mesh{}, Conversation{}, Request{}, ClientTaskTool("x"), arguments)
		if decision.Outcome != Denied || decision.Reason != ReasonError || !strings.Contains(fmt.Sprint(decision.Rules[0].When), "could cost up to") {
			t.Errorf("%s: decision %s %s %v, want refused before it runs", when, decision.Outcome, decision.Reason, decision.Rules[0].When)
		}
	}

	// Reading one small value of large arguments costs little.
	decision := CheckToolCall(t.Context(), toolCallRule(t, `arguments.payload.items[0].id == 1`), Mesh{}, Conversation{}, Request{}, ClientTaskTool("x"), arguments)
	if decision.Outcome != Allowed {
		t.Errorf("a small comparison: decision %s %v, want allowed", decision.Outcome, decision.Rules[0].When)
	}
}

// A literal of constants is built once, so one inside a loop is not built
// again on every iteration.
func TestALiteralOfConstantsIsBuiltOnce(t *testing.T) {
	b, err := CompileYAML("b", "name: x\nrules:\n  - name: a\n    action: tool.call\n    effect: deny\n    when: '"+constantList(2000)+".map(a, "+constantList(5000)+").size() == 0'\n")
	if err != nil {
		t.Fatal(err)
	}
	c := newCheck(t.Context())
	if when, failed := b.Rules[0].when.eval(c, map[string]any{}); failed || when != false {
		t.Fatalf("when = %v, want false", when)
	}
	if spent := checkCostBudget - c.remaining; spent > 10_000 {
		t.Errorf("the rule cost %d, want the inner literal built once", spent)
	}
}

// What one check's expressions cost together is bounded: once the check's
// budget is spent, the rules left fail, which refuses.
func TestACheckStopsWhenItsBudgetIsSpent(t *testing.T) {
	var rules strings.Builder
	// Each rule could cost about 75,000, so the budget runs out before the last.
	for i := range 30 {
		fmt.Fprintf(&rules, "  - name: r%d\n    action: tool.call\n    effect: deny\n    when: '%s.exists(a, %s.exists(b, b == 2))'\n", i, constantList(100), constantList(150))
	}
	b, err := CompileYAML("b", "name: x\nrules:\n"+rules.String())
	if err != nil {
		t.Fatal(err)
	}
	decision := CheckToolCall(t.Context(), []*Boundary{b}, Mesh{}, Conversation{}, Request{}, ClientTaskTool("x"), NewJSONObject(nil))
	if decision.Outcome != Denied || decision.Reason != ReasonError {
		t.Fatalf("decision %s %s, want refused once the budget is spent", decision.Outcome, decision.Reason)
	}
	last := fmt.Sprint(decision.Rules[len(decision.Rules)-1].When)
	if !strings.Contains(last, "left of the check's budget") {
		t.Errorf("the last rule gave %q, want the budget spent", last)
	}
	if first := decision.Rules[0].When; first != false {
		t.Errorf("the first rule gave %v, want false", first)
	}
}

// A check whose context is done stops, and its expressions fail.
func TestACheckStopsWhenItsContextIsDone(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	when := constantList(100) + ".exists(a, " + constantList(150) + ".exists(b, b == 2))"
	decision := CheckToolCall(ctx, toolCallRule(t, when), Mesh{}, Conversation{}, Request{}, ClientTaskTool("x"), NewJSONObject(nil))
	if decision.Outcome != Denied || decision.Reason != ReasonError {
		t.Errorf("decision %s %s %v, want refused when the context is done", decision.Outcome, decision.Reason, decision.Rules[0].When)
	}
}
