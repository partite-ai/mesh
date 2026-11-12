package boundary

import (
	"reflect"
	"slices"
	"strings"

	"github.com/google/cel-go/cel"
)

// ExpressionPart is which kind of expression of a boundary: a rule's when or
// message, a modification's when, or what a modification sets. A message is
// text that embeds expressions as ${...}.
type ExpressionPart string

const (
	ExpressionRuleWhen         ExpressionPart = "rule_when"
	ExpressionRuleMessage      ExpressionPart = "rule_message"
	ExpressionModificationWhen ExpressionPart = "modification_when"
	ExpressionModificationSet  ExpressionPart = "modification_set"
)

// variable is a variable rules can read.
type variable struct {
	description string
	// object is the variable's Go type: a struct whose fields rules read by
	// their cel tags, or JSONObject.
	object reflect.Type
}

var jsonObjectType = reflect.TypeFor[JSONObject]()

// celType is the variable's type as CEL declares it.
func (v variable) celType() *cel.Type {
	if v.object == jsonObjectType {
		return cel.MapType(cel.StringType, cel.DynType)
	}
	return cel.ObjectType("boundary." + v.object.Name())
}

// variables are every variable rules can read, by name.
var variables = map[string]variable{
	"mesh":                 {"The mesh version the action is on.", reflect.TypeFor[Mesh]()},
	"route":                {"The route the conversation is being created or called through, or null when the caller names a mesh version directly. Check with route != null.", reflect.TypeFor[Route]()},
	"intent":               {"The intent the request is for.", reflect.TypeFor[Intent]()},
	"skill":                {"The skill an agent could be provided.", reflect.TypeFor[Skill]()},
	"tool":                 {"The tool an agent could be provided, or for tool.call the tool it called.", reflect.TypeFor[Tool]()},
	"memory_search":        {"A memory search whose results an agent could be provided.", reflect.TypeFor[MemorySearch]()},
	"conversation_history": {"The conversation's history an agent could be provided.", reflect.TypeFor[ConversationHistory]()},
	"arguments":            {"The arguments the agent called the tool with. Reading one that isn't there is an error, so check with has(arguments.name) first.", jsonObjectType},
	"conversation":         {"The conversation being created, or the one the action is in.", reflect.TypeFor[Conversation]()},
	"request":              {"The request being created, or the one the agent is answering.", reflect.TypeFor[Request]()},
	"caller":               {"Who is calling.", reflect.TypeFor[CallerAttributes]()},
}

// actionVariables are the variables an action's expressions can read, in
// the order they are listed: what the action is on, the conversation and the
// request, and the caller and route of an action made through the API. What
// an agent is provided, and its tool calls, happen in the background, where
// there is no caller. The route is how a user calls in, so only the actions
// a user calls have it; a webhook or a schedule starts a conversation the way
// the configuration says.
var actionVariables = map[Action][]string{
	ConversationCreate:         {"mesh", "route", "conversation", "caller"},
	RequestCreate:              {"mesh", "route", "intent", "conversation", "request", "caller"},
	SkillProvide:               {"mesh", "skill", "conversation", "request"},
	ToolProvide:                {"mesh", "tool", "conversation", "request"},
	MemorySearchProvide:        {"mesh", "memory_search", "conversation", "request"},
	ConversationHistoryProvide: {"mesh", "conversation_history", "conversation", "request"},
	ToolCall:                   {"mesh", "tool", "arguments", "conversation", "request"},
}

// modificationWhenVariables are the variables a modification's when can read
// for action. A tool's fixed arguments are taken out of it when it is
// offered, before there are any arguments, so whether they apply can't read
// them.
func modificationWhenVariables(action Action) []string {
	return slices.DeleteFunc(slices.Clone(actionVariables[action]), func(name string) bool { return name == "arguments" })
}

// objectTypes are the struct types rules read, nested ones included, for
// CEL to know.
func objectTypes() []any {
	seen := map[reflect.Type]bool{}
	var types []any
	var add func(t reflect.Type)
	add = func(t reflect.Type) {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || t == jsonObjectType || seen[t] {
			return
		}
		seen[t] = true
		types = append(types, t)
		for field := range t.Fields() {
			add(field.Type)
		}
	}
	for _, v := range variables {
		add(v.object)
	}
	return types
}

// ExpressionVariable is a variable, or a field of one, that an expression
// can read.
type ExpressionVariable struct {
	Name        string
	Type        string
	Description string
	// Values are the values a string can take, when it can take only some.
	Values []string
	// Fields are an object's fields, each read as name.field.
	Fields []ExpressionVariable
}

// ExpressionVariables returns the variables an expression of part, for
// action, can read, with their fields. It returns nil for an unknown action
// or part.
func ExpressionVariables(action Action, part ExpressionPart) []ExpressionVariable {
	names, ok := actionVariables[action]
	switch {
	case !ok:
		return nil
	case part == ExpressionModificationWhen:
		names = modificationWhenVariables(action)
	case part != ExpressionRuleWhen && part != ExpressionRuleMessage && part != ExpressionModificationSet:
		return nil
	}
	listed := make([]ExpressionVariable, 0, len(names))
	for _, name := range names {
		v := variables[name]
		listed = append(listed, ExpressionVariable{Name: name, Type: v.celType().String(), Description: v.description, Values: []string{}, Fields: objectFields(v.object)})
	}
	return listed
}

// objectFields are the fields of a struct, by their cel, doc and values tags,
// with the fields of those that are structs too. A JSONObject has none.
func objectFields(object reflect.Type) []ExpressionVariable {
	if object == jsonObjectType {
		return nil
	}
	var fields []ExpressionVariable
	for field := range object.Fields() {
		name := field.Tag.Get("cel")
		if name == "" {
			continue
		}
		fieldType := field.Type
		if fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}
		described := ExpressionVariable{Name: name, Type: celTypeName(fieldType), Description: field.Tag.Get("doc"), Values: []string{}}
		if values := field.Tag.Get("values"); values != "" {
			described.Values = strings.Split(values, ",")
		}
		if fieldType.Kind() == reflect.Struct {
			described.Fields = objectFields(fieldType)
		}
		fields = append(fields, described)
	}
	return fields
}

// celTypeName is the CEL name of a field's Go type.
func celTypeName(t reflect.Type) string {
	switch {
	case t == reflect.TypeFor[Tags]():
		return "map(string, list(string))"
	case t == jsonObjectType:
		return "map(string, dyn)"
	case t.Kind() == reflect.Struct:
		return "boundary." + t.Name()
	case t.Kind() == reflect.String:
		return "string"
	case t.Kind() == reflect.Int:
		return "int"
	case t.Kind() == reflect.Bool:
		return "bool"
	}
	panic("boundary: no CEL name for field type " + t.String())
}
