package boundary

import (
	"fmt"
	"strings"
	"testing"
)

// whenRule is a boundary of one conversation.create rule.
func whenRule(t *testing.T, when string) []*Boundary {
	t.Helper()
	return []*Boundary{mustCompile(t, fmt.Sprintf("name: cost\nrules:\n  - name: r\n    action: conversation.create\n    effect: deny\n    when: %q\n", when))}
}

// ruleError returns the error the rule failed with, or "" when it evaluated.
func ruleError(t *testing.T, d *Decision) string {
	t.Helper()
	if len(d.Rules) != 1 {
		t.Fatalf("rules = %+v, want one", d.Rules)
	}
	if s, ok := d.Rules[0].When.(string); ok {
		return s
	}
	return ""
}

// Each replace multiplies its input by itself. The second would build a
// string of about eight billion characters before CEL's cost limit sees it.
func TestAReplaceThatWouldBuildAHugeStringIsRefusedBeforeItRuns(t *testing.T) {
	a := strings.Repeat("a", 300)
	boundaries := whenRule(t, fmt.Sprintf(`["%s"].map(s, s.replace("a", s)).map(t, t.replace("a", t)).exists(x, x == "")`, a))
	d := supportInput(ConversationCreate).check(boundaries)
	if !d.Refused() || !strings.Contains(ruleError(t, d), "could cost up to") {
		t.Fatalf("decision %s, rules %+v; want a refusal over the cost limit", d.Outcome, d.Rules)
	}
}

func TestAJoinWithALongSeparatorIsRefusedBeforeItRuns(t *testing.T) {
	boundaries := whenRule(t, `conversation.tags["items"].join(conversation.tags["separator"][0]).size() > 0`)

	input := supportInput(ConversationCreate)
	input.Conversation.Tags["items"] = make([]string, 1000)
	input.Conversation.Tags["separator"] = []string{strings.Repeat("x", 1000)}
	if d := input.check(boundaries); !strings.Contains(ruleError(t, d), "could cost up to") {
		t.Errorf("a million-character join: rules %+v; want a refusal over the cost limit", d.Rules)
	}

	input.Conversation.Tags["items"] = []string{"a", "b"}
	input.Conversation.Tags["separator"] = []string{","}
	if d := input.check(boundaries); ruleError(t, d) != "" || !d.Refused() {
		t.Errorf("a small join: rules %+v; want it to run and refuse", d.Rules)
	}
}

// CEL charges format only by its format string, but each clause can write
// the same long element again.
func TestAFormatThatRepeatsALongValueIsRefusedBeforeItRuns(t *testing.T) {
	clauses := strings.Repeat("%s", 100)
	elements := strings.TrimSuffix(strings.Repeat("caller.claims.name, ", 100), ", ")
	boundaries := whenRule(t, fmt.Sprintf(`"%s".format([%s]).size() > 0`, clauses, elements))

	input := supportInput(ConversationCreate)
	input.Caller.Claims["name"] = strings.Repeat("n", 10_000)
	if d := input.check(boundaries); !strings.Contains(ruleError(t, d), "could cost up to") {
		t.Errorf("a long claim: rules %+v; want a refusal over the cost limit", d.Rules)
	}

	input.Caller.Claims["name"] = "Ada"
	if d := input.check(boundaries); ruleError(t, d) != "" || !d.Refused() {
		t.Errorf("a short claim: rules %+v; want it to run and refuse", d.Rules)
	}
}

// The estimate uses the sizes of the values given, so an expression over
// long values still runs when what it does with them is cheap.
func TestAnExpressionOverLongValuesRuns(t *testing.T) {
	boundaries := whenRule(t, `caller.claims.path.replace("/", "_").startsWith("_srv") && conversation.tags["ids"].exists(i, i == "x")`)
	input := supportInput(ConversationCreate)
	input.Caller.Claims["path"] = "/srv/" + strings.Repeat("d/", 5000)
	input.Conversation.Tags["ids"] = append(make([]string, 2000), "x")
	if d := input.check(boundaries); ruleError(t, d) != "" || !d.Refused() {
		t.Errorf("rules %+v; want it to run and refuse", d.Rules)
	}
}

// A format whose list is built by the expression can't be bounded, since CEL
// doesn't say how long the list's elements are.
func TestAFormatOfABuiltListIsRefused(t *testing.T) {
	boundaries := whenRule(t, `"%s".format([conversation.tags["a"].map(v, v + v)]).size() > 0`)
	input := supportInput(ConversationCreate)
	input.Conversation.Tags["a"] = []string{"x"}
	if d := input.check(boundaries); !strings.Contains(ruleError(t, d), "could cost up to") {
		t.Errorf("rules %+v; want a refusal over the cost limit", d.Rules)
	}
}

func TestABoundaryHasAtMost1000RulesAndModifications(t *testing.T) {
	rule := RuleDefinition{Action: ConversationCreate, Effect: Deny}
	modification := ModificationDefinition{Action: ConversationCreate, SetTags: map[string]string{"a": `"b"`}}
	for name, tc := range map[string]struct {
		rules, modifications int
		problem              string
	}{
		"at the limits":          {1000, 1000, ""},
		"too many rules":         {1001, 0, "has 1001 rules; the limit is 1000"},
		"too many modifications": {0, 1001, "has 1001 modifications; the limit is 1000"},
	} {
		t.Run(name, func(t *testing.T) {
			doc := &Definition{Name: "big"}
			for i := range tc.rules {
				r := rule
				r.Name = fmt.Sprintf("r%d", i)
				doc.Rules = append(doc.Rules, r)
			}
			for i := range tc.modifications {
				m := modification
				m.Name = fmt.Sprintf("m%d", i)
				doc.Modifications = append(doc.Modifications, m)
			}
			_, err := Compile("b", doc)
			if tc.problem == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || err.Error() != tc.problem {
				t.Fatalf("err = %v, want %q", err, tc.problem)
			}
		})
	}
}
