package policy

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
	// object is the Go type of a variable that is an object, whose fields
	// rules read by their cel tags. It is nil for token.
	object reflect.Type
}

// celType is the variable's type as CEL declares it.
func (v variable) celType() *cel.Type {
	if v.object == nil {
		// Claims can hold any JSON value, which a native type can't, so the
		// token is a map with subject and claims.
		return cel.MapType(cel.StringType, cel.DynType)
	}
	return cel.ObjectType("policy." + v.object.Name())
}

// variables are every variable rules can read, by name.
var variables = map[string]variable{
	"mesh":         {"The mesh version the action is on.", reflect.TypeFor[Mesh]()},
	"route":        {"The route the conversation came through.", reflect.TypeFor[Route]()},
	"intent":       {"The intent the request is for.", reflect.TypeFor[Intent]()},
	"conversation": {"The conversation being created, or the one the request is added to.", reflect.TypeFor[Conversation]()},
	"request":      {"The request being created.", reflect.TypeFor[Request]()},
	"caller":       {"Who is calling.", reflect.TypeFor[CallerAttributes]()},
	"access_point": {"The access point the caller came through.", reflect.TypeFor[AccessPoint]()},
	"token":        {"The caller's verified token. It is empty for an API key.", nil},
}

// tokenFields are the fields of the token variable, which is a map.
var tokenFields = []ExpressionVariable{
	{Name: "subject", Type: "string", Description: "The token's subject, or empty for an API key."},
	{Name: "claims", Type: "map(string, dyn)", Description: "The token's claims. Reading a claim that isn't there is an error, so check with has(token.claims.name) first."},
}

// actionVariables are the variables each part of an action's rules can
// read, in the order they are listed. A match reads only what the action is
// on; a when also reads the caller and the conversation.
var actionVariables = map[Action]map[ExpressionPart][]string{
	ConversationCreate: {
		ExpressionMatch: {"mesh", "route"},
		ExpressionWhen:  {"mesh", "route", "conversation", "caller", "access_point", "token"},
	},
	RequestCreate: {
		ExpressionMatch: {"mesh", "route", "intent"},
		ExpressionWhen:  {"mesh", "route", "intent", "conversation", "request", "caller", "access_point", "token"},
	},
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
		described := ExpressionVariable{Name: name, Type: v.celType().String(), Description: v.description, Fields: tokenFields}
		if v.object != nil {
			described.Fields = objectFields(v.object)
		}
		listed = append(listed, described)
	}
	return listed
}

// objectFields are the fields of an object variable's Go type, by their cel
// and doc tags.
func objectFields(object reflect.Type) []ExpressionVariable {
	var fields []ExpressionVariable
	for field := range object.Fields() {
		name := field.Tag.Get("cel")
		if name == "" {
			continue
		}
		fields = append(fields, ExpressionVariable{Name: name, Type: celTypeName(field.Type), Description: field.Tag.Get("doc")})
	}
	return fields
}

// celTypeName is the CEL name of a field's Go type.
func celTypeName(t reflect.Type) string {
	switch {
	case t == reflect.TypeFor[Tags]():
		return "map(string, list(string))"
	case t.Kind() == reflect.String:
		return "string"
	case t.Kind() == reflect.Int:
		return "int"
	case t.Kind() == reflect.Bool:
		return "bool"
	}
	panic("policy: no CEL name for field type " + t.String())
}
