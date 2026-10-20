package boundary

import (
	"strings"
	"testing"
)

// An expression is warned about when it reads something that can be missing
// without checking first, and not when it checks, in any of the ways there
// are.
func TestExpressionWarnings(t *testing.T) {
	for _, tc := range []struct {
		action Action
		part   ExpressionPart
		source string
		want   string // part of the one warning, or empty for none
	}{
		{ConversationCreate, ExpressionRuleWhen, `route.name == "beta"`, "route is null when the conversation names a mesh version directly"},
		{ConversationCreate, ExpressionRuleWhen, `has(route.name)`, "route is null"},
		{ConversationCreate, ExpressionRuleWhen, `route != null && route.name == "beta"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `null != route && route.name == "beta"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `route == null || route.name == "beta"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `!(route == null) && route.name == "beta"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `route != null ? route.name == "beta" : false`, ""},
		{ConversationCreate, ExpressionRuleWhen, `route.?name.orValue("") == "beta"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `caller.claims.team == "ops"`, "reading caller.claims.team fails when the caller's token has no team claim"},
		{ConversationCreate, ExpressionRuleWhen, `caller.claims["team"] == "ops"`, "caller.claims.team"},
		{ConversationCreate, ExpressionRuleWhen, `has(caller.claims.team) && caller.claims.team == "ops"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `"team" in caller.claims && caller.claims["team"] == "ops"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `caller.claims.?team.orValue("") == "ops"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `caller.access_point.id == "ap1"`, "caller.access_point is unset when the caller didn't come through an access point"},
		{ConversationCreate, ExpressionRuleWhen, `has(caller.access_point) && caller.access_point.id == "ap1"`, ""},
		{ConversationCreate, ExpressionRuleWhen, `caller.access_point != null`, "comparing it with null always gives the same answer"},
		{ConversationCreate, ExpressionRuleWhen, `"support" in mesh.tags["team"]`, ""},
		{SkillProvide, ExpressionRuleWhen, `skill.name == "refunds"`, ""},
		{ToolProvide, ExpressionRuleWhen, `tool.source.kind == "mcp" && tool.source.name == "crm"`, ""},
		{ToolCall, ExpressionRuleWhen, `tool.name == "lookup"`, ""},
		{ToolCall, ExpressionRuleWhen, `tool.memory.operation != "query"`, `tool.memory is unset when tool.source.kind isn't "memory"`},
		{ToolCall, ExpressionRuleWhen, `tool.source.kind == "memory" && tool.memory.operation != "query"`, ""},
		{ToolCall, ExpressionRuleWhen, `tool.source.kind != "memory" || tool.memory.operation != "query"`, ""},
		{ToolCall, ExpressionRuleWhen, `has(tool.memory) && tool.memory.operation != "query"`, ""},
		{ToolCall, ExpressionRuleWhen, `tool.source.kind == "mcp" && tool.memory.operation == "write"`, "tool.memory is unset"},
		{MemorySearchProvide, ExpressionRuleWhen, `memory_search.profile.name == "billing"`, ""},
		{ConversationHistoryProvide, ExpressionRuleWhen, `conversation_history.profile.name == "billing"`, ""},
		{ToolCall, ExpressionRuleWhen, `arguments.amount > 100`, "reading arguments.amount fails when the call has no amount argument"},
		{ToolCall, ExpressionRuleWhen, `has(arguments.amount) && arguments.amount > 100`, ""},
		{ToolCall, ExpressionModificationSet, `arguments.amount * 2`, "arguments.amount"},
		{ConversationCreate, ExpressionModificationSet, `[caller.claims.team]`, "caller.claims.team"},
		{ConversationCreate, ExpressionRuleWhen, `caller.claims.roles.exists(r, r == "admin")`, "caller.claims.roles"},
		{ToolCall, ExpressionRuleMessage, `Adding ${arguments.a} needs approval.`, "${arguments.a}: reading arguments.a fails"},
		{ToolCall, ExpressionRuleMessage, `${tool.name} from ${tool.source.name} needs approval.`, ""},
		{ToolCall, ExpressionRuleMessage, `No expressions here.`, ""},
	} {
		warnings, err := CheckExpression(tc.action, tc.part, tc.source)
		if err != nil {
			t.Errorf("%s: %v", tc.source, err)
			continue
		}
		switch {
		case tc.want == "" && len(warnings) != 0:
			t.Errorf("%s: warned %q, want none", tc.source, warnings)
		case tc.want != "" && (len(warnings) != 1 || !strings.Contains(warnings[0], tc.want)):
			t.Errorf("%s: warned %q, want one about %q", tc.source, warnings, tc.want)
		}
	}
}

// A boundary with warnings is valid, and says where each one is.
func TestABoundaryKeepsItsWarnings(t *testing.T) {
	boundary := mustCompile(t, `
name: beta
rules:
  - name: beta-only
    action: conversation.create
    effect: deny
    when: route.name != "beta"
`)
	if len(boundary.Warnings) != 1 || !strings.HasPrefix(boundary.Warnings[0], `rule "beta-only": when: route is null`) {
		t.Errorf("warnings = %q", boundary.Warnings)
	}
}

func TestCheckExpressionRefusesWhatDoesntCompile(t *testing.T) {
	if _, err := CheckExpression(ConversationCreate, ExpressionRuleWhen, `mesh.nmae == "x"`); err == nil {
		t.Error("an expression that doesn't compile was checked")
	}
	if _, err := CheckExpression(ToolCall, ExpressionModificationWhen, `arguments.a > 1`); err == nil {
		t.Error("a modification's when read the arguments")
	}
	if _, err := CheckExpression(ToolCall, ExpressionRuleMessage, `Adding ${tool.nmae}.`); err == nil {
		t.Error("a message embedding an expression that doesn't compile was checked")
	}
}
