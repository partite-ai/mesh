package boundary

import (
	"maps"
	"slices"
	"testing"

	"github.com/google/cel-go/cel"
)

// Every variable and field listed for a kind of expression compiles there and
// is described.
func TestListedVariablesCompileWhereTheyAreListed(t *testing.T) {
	for action, envs := range environments {
		for part, env := range map[ExpressionPart]*cel.Env{
			ExpressionRuleWhen:         envs.when,
			ExpressionRuleMessage:      envs.when,
			ExpressionModificationWhen: envs.modificationWhen,
			ExpressionModificationSet:  envs.when,
		} {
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

// The fields that take only some strings list the values the code gives them.
func TestFieldsListTheValuesTheyTake(t *testing.T) {
	want := map[string][]string{
		"caller.kind":           {string(CallerAPIKey), string(CallerUser), string(CallerAccessPoint)},
		"tool.source.kind":      {ToolSourceMCP, ToolSourceParticle, ToolSourceClientTask, ToolSourceResourceReader, ToolSourceSkill, ToolSourceMemory},
		"tool.memory.operation": {MemoryOperationQuery, MemoryOperationWrite, MemoryOperationExpand},
	}
	got := map[string][]string{}
	var collect func(path string, v ExpressionVariable)
	collect = func(path string, v ExpressionVariable) {
		if len(v.Values) > 0 {
			got[path] = v.Values
		}
		for _, field := range v.Fields {
			collect(path+"."+field.Name, field)
		}
	}
	for _, action := range []Action{ConversationCreate, ToolCall} {
		for _, v := range ExpressionVariables(action, ExpressionRuleWhen) {
			collect(v.Name, v)
		}
	}
	if !maps.EqualFunc(got, want, slices.Equal) {
		t.Errorf("values %v, want %v", got, want)
	}
}

// A modification's when can't read a tool call's arguments; a rule's when and
// what a modification sets can.
func TestOnlyAModificationsWhenLeavesOutTheArguments(t *testing.T) {
	names := func(part ExpressionPart) []string {
		var listed []string
		for _, v := range ExpressionVariables(ToolCall, part) {
			listed = append(listed, v.Name)
		}
		return listed
	}
	if got := names(ExpressionModificationWhen); slices.Contains(got, "arguments") {
		t.Errorf("a modification's when lists %v", got)
	}
	for _, part := range []ExpressionPart{ExpressionRuleWhen, ExpressionModificationSet} {
		if got := names(part); !slices.Contains(got, "arguments") {
			t.Errorf("%s lists %v, want arguments", part, got)
		}
	}
	if ExpressionVariables("nothing.done", ExpressionRuleWhen) != nil {
		t.Error("an unknown action listed variables")
	}
}

// A check binds exactly the variables its action declares.
func TestChecksBindTheVariablesTheirActionDeclares(t *testing.T) {
	input := supportInput(ConversationCreate)
	provided := map[Action]Provided{
		SkillProvide:               Skill{},
		ToolProvide:                Tool{},
		MemorySearchProvide:        MemorySearch{},
		ConversationHistoryProvide: ConversationHistory{},
	}
	for _, action := range actions {
		input.Action = action
		input.Provided = provided[action]
		bound := slices.Sorted(maps.Keys(input.check(nil).Variables))
		declared := slices.Sorted(slices.Values(actionVariables[action]))
		if !slices.Equal(bound, declared) {
			t.Errorf("%s binds %v, declares %v", action, bound, declared)
		}
	}
}
