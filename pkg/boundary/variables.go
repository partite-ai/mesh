package boundary

import (
	"reflect"

	"github.com/google/cel-go/cel"
)

// ExpressionPart is which expression of a rule: match or when.
type ExpressionPart string

const (
	ExpressionMatch ExpressionPart = "match"
	ExpressionWhen  ExpressionPart = "when"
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
	"mesh":         {"The mesh version the action is on.", reflect.TypeFor[Mesh]()},
	"route":        {"The route the conversation came through.", reflect.TypeFor[Route]()},
	"intent":       {"The intent the request is for.", reflect.TypeFor[Intent]()},
	"injection":    {"The skill, memory profile or tool an agent could be given.", reflect.TypeFor[Injection]()},
	"tool":         {"The tool the agent called.", reflect.TypeFor[Tool]()},
	"arguments":    {"The arguments the agent called the tool with. Reading one that isn't there is an error, so check with has(arguments.name) first.", jsonObjectType},
	"conversation": {"The conversation being created, or the one the action is in.", reflect.TypeFor[Conversation]()},
	"request":      {"The request being created, or the one the agent is answering.", reflect.TypeFor[Request]()},
	"caller":       {"Who is calling.", reflect.TypeFor[CallerAttributes]()},
}

// actionVariables are the variables each part of an action's rules can
// read, in the order they are listed. A match reads only what the action is
// on; a when also reads the conversation and the request, and the caller of
// an action made through the API. A tool's injection and call happen in the
// background, where there is no caller.
var actionVariables = map[Action]map[ExpressionPart][]string{
	ConversationCreate: {
		ExpressionMatch: {"mesh", "route"},
		ExpressionWhen:  {"mesh", "route", "conversation", "caller"},
	},
	RequestCreate: {
		ExpressionMatch: {"mesh", "route", "intent"},
		ExpressionWhen:  {"mesh", "route", "intent", "conversation", "request", "caller"},
	},
	ContextInject: {
		ExpressionMatch: {"mesh", "route", "injection"},
		ExpressionWhen:  {"mesh", "route", "injection", "conversation", "request"},
	},
	ToolCall: {
		ExpressionMatch: {"mesh", "route", "tool"},
		ExpressionWhen:  {"mesh", "route", "tool", "arguments", "conversation", "request"},
	},
}

// objectTypes are the struct types rules read, nested ones included, for
// CEL to know.
func objectTypes() []any {
	seen := map[reflect.Type]bool{}
	var types []any
	var add func(t reflect.Type)
	add = func(t reflect.Type) {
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
	// Fields are an object's fields, each read as name.field.
	Fields []ExpressionVariable
}

// ExpressionVariables returns the variables part of a rule for action can
// read, with their fields. It returns nil for an unknown action or part.
func ExpressionVariables(action Action, part ExpressionPart) []ExpressionVariable {
	names, ok := actionVariables[action][part]
	if !ok {
		return nil
	}
	listed := make([]ExpressionVariable, 0, len(names))
	for _, name := range names {
		v := variables[name]
		listed = append(listed, ExpressionVariable{Name: name, Type: v.celType().String(), Description: v.description, Fields: objectFields(v.object)})
	}
	return listed
}

// objectFields are the fields of a struct, by their cel and doc tags, with
// the fields of those that are structs too. A JSONObject has none.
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
		described := ExpressionVariable{Name: name, Type: celTypeName(field.Type), Description: field.Tag.Get("doc")}
		if field.Type.Kind() == reflect.Struct {
			described.Fields = objectFields(field.Type)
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
