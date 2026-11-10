package graph

import (
	"reflect"
	"slices"
	"testing"

	"github.com/vektah/gqlparser/v2/ast"

	"github.com/partite-ai/mesh/pkg/graph/generated"
)

// A field marked @noTransaction runs with no transaction open, so nothing in
// what it returns may have a resolver of its own: such a resolver would read
// the database with none.
func TestFieldsWithNoTransactionReturnNothingWithResolvers(t *testing.T) {
	schema := generated.NewExecutableSchema(generated.Config{}).Schema()

	// The types gqlgen generated resolvers for are the methods of ResolverRoot,
	// apart from the roots.
	withResolvers := map[string]bool{}
	root := reflect.TypeFor[generated.ResolverRoot]()
	for i := range root.NumMethod() {
		withResolvers[root.Method(i).Name] = true
	}
	delete(withResolvers, "Query")
	delete(withResolvers, "Mutation")

	var marked []string
	for _, rootType := range []*ast.Definition{schema.Query, schema.Mutation} {
		for _, field := range rootType.Fields {
			if field.Directives.ForName("noTransaction") == nil {
				continue
			}
			marked = append(marked, field.Name)
			seen := map[string]bool{}
			var visit func(name string, path []string)
			visit = func(name string, path []string) {
				if seen[name] {
					return
				}
				seen[name] = true
				if withResolvers[name] {
					t.Errorf("%s returns %v, and %s has resolvers", field.Name, path, name)
				}
				def := schema.Types[name]
				if def == nil {
					return
				}
				for _, sub := range def.Fields {
					visit(sub.Type.Name(), append(slices.Clone(path), sub.Name))
				}
				for _, possible := range schema.GetPossibleTypes(def) {
					visit(possible.Name, path)
				}
			}
			visit(field.Type.Name(), []string{field.Type.Name()})
		}
	}
	if len(marked) == 0 {
		t.Fatal("no field is marked @noTransaction")
	}
}
