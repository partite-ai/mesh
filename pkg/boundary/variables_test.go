package boundary

import (
	"maps"
	"slices"
	"testing"
)

// Every variable and field listed for a part of a rule compiles there and is
// described.
func TestListedVariablesCompileWhereTheyAreListed(t *testing.T) {
	for action, parts := range actionVariables {
		for part := range parts {
			env := environments[action].match
			if part == ExpressionWhen {
				env = environments[action].when
			}
			for _, v := range ExpressionVariables(action, part) {
				if v.Description == "" {
					t.Errorf("%s %s: %s has no description", action, part, v.Name)
				}
				for _, field := range v.Fields {
					path := v.Name + "." + field.Name
					if field.Description == "" {
						t.Errorf("%s %s: %s has no description", action, part, path)
					}
					if _, err := compile(env, path+" == "+path); err != nil {
						t.Errorf("%s %s: %s doesn't compile: %v", action, part, path, err)
					}
				}
			}
		}
	}
}

func TestAMatchListsOnlyWhatTheActionIsOn(t *testing.T) {
	var names []string
	for _, v := range ExpressionVariables(RequestCreate, ExpressionMatch) {
		names = append(names, v.Name)
	}
	if !slices.Equal(names, []string{"mesh", "route", "intent"}) {
		t.Errorf("match variables %v", names)
	}
	if ExpressionVariables("nothing.done", ExpressionWhen) != nil {
		t.Error("an unknown action listed variables")
	}
}

// A check binds exactly the variables its action's when declares.
func TestChecksBindTheVariablesTheirWhenDeclares(t *testing.T) {
	input := supportInput(ConversationCreate)
	for _, action := range actions {
		input.Action = action
		bound := slices.Sorted(maps.Keys(input.check(nil).Variables))
		declared := slices.Sorted(slices.Values(actionVariables[action][ExpressionWhen]))
		if !slices.Equal(bound, declared) {
			t.Errorf("%s binds %v, declares %v", action, bound, declared)
		}
	}
}
