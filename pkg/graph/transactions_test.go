package graph

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/partite-ai/modelg"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/partite-ai/mesh/pkg/datastore/tx"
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

// noTransactions is a database no transaction can be opened on.
type noTransactions struct{}

func (noTransactions) BeginTx(context.Context, *modelg.TxOpts) (modelg.Tx, error) {
	return nil, errors.New("no transactions here")
}

func (noTransactions) CreateVariablesScope() modelg.QueryVariablesScope { return nil }

// Introspection opens no transaction, so it works for a caller no transaction
// could be opened for, such as one with no organization. Other fields still
// open one.
func TestIntrospectionOpensNoTransaction(t *testing.T) {
	srv := handler.New(generated.NewExecutableSchema(generated.Config{Resolvers: &Resolver{}}))
	srv.AddTransport(transport.POST{})
	srv.Use(extension.Introspection{})
	srv.AroundRootFields(RootFieldTransactions(tx.NewDB(noTransactions{})))
	c := client.New(srv)

	var schema struct {
		Schema struct{ QueryType struct{ Name string } } `json:"__schema"`
	}
	if err := c.Post(`{ __schema { queryType { name } } }`, &schema); err != nil || schema.Schema.QueryType.Name != "Query" {
		t.Fatalf("introspection = %+v, %v; want the query type", schema, err)
	}
	var meshes map[string]any
	if err := c.Post(`{ meshes(first: 1) { edges { node { id } } } }`, &meshes); err == nil || !strings.Contains(err.Error(), "no transactions here") {
		t.Errorf("a query of meshes = %v; want it to fail opening its transaction", err)
	}
}
