package graph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/partite-ai/optional"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/partite-ai/mesh/pkg/datastore/common"
	"github.com/partite-ai/mesh/pkg/graph/generated"
	"github.com/partite-ai/mesh/pkg/graph/model"
	runtimemodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// valueLimitedClient calls the GraphQL server the mesh runs over r, with
// operations limited to limit values.
func valueLimitedClient(r *Resolver, limit int64) *client.Client {
	srv := handler.New(generated.NewExecutableSchema(generated.Config{
		Resolvers:  r,
		Directives: generated.DirectiveRoot{PreparedOperation: PreparedOperationDirective(r.db, r.PrepareOperation)},
	}))
	srv.AddTransport(transport.POST{})
	srv.Use(OperationValueLimit{Limit: limit})
	srv.AroundRootFields(RootFieldTransactions(r.db))
	return client.New(srv)
}

func createLimitTestAgents(t *testing.T, r *Resolver, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := inTx(t, r.db, func(ctx context.Context) (any, error) {
			return (&mutationResolver{r}).CreateAgent(ctx, model.NewAgent{
				Name:             name,
				TaskInstructions: "Do it.",
				ModelComplexity:  runtimemodel.ComplexityMedium,
				InputMessageType: &serializable.TMap{},
				Tags:             graphql.OmittableOf([]*common.Tag{{Name: "team", Value: "a"}, {Name: "team", Value: "b"}, {Name: "env", Value: "prod"}}),
			})
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// An operation counts each field it outputs, and is stopped with one error,
// and no data, once it outputs more than its limit.
func TestAnOperationOverItsValueLimitIsStopped(t *testing.T) {
	r, _ := configTestResolver(t)
	createLimitTestAgents(t, r, "a", "b", "c")
	// agents, edges, and a node and a name for each of 3 agents.
	const query = `{ agents(first: 100) { edges { node { name } } } }`

	var out struct {
		Agents struct {
			Edges []struct{ Node struct{ Name string } }
		}
	}
	if err := valueLimitedClient(r, 8).Post(query, &out); err != nil || len(out.Agents.Edges) != 3 {
		t.Fatalf("at the limit: %v, %d agents; want all 3", err, len(out.Agents.Edges))
	}

	response, err := valueLimitedClient(r, 7).RawPost(query)
	if err != nil {
		t.Fatal(err)
	}
	if response.Data != nil {
		t.Errorf("over the limit the response has data %v, want none", response.Data)
	}
	if !strings.Contains(string(response.Errors), "outputs more than 7 values") || strings.Count(string(response.Errors), `"message"`) != 1 {
		t.Errorf("over the limit the errors are %s, want the limit's error alone", response.Errors)
	}
}

// A list of scalars has no fields of its own, so it counts its items too.
func TestAListOfScalarsCountsItsItems(t *testing.T) {
	r, _ := configTestResolver(t)
	createLimitTestAgents(t, r, "a")
	// agents, edges, node, latestVersion, tags, and its 3 tags.
	const query = `{ agents(first: 100) { edges { node { latestVersion { tags } } } } }`

	if response, err := valueLimitedClient(r, 8).RawPost(query); err != nil || len(response.Errors) != 0 {
		t.Fatalf("at the limit: %v %s, want no error", err, response.Errors)
	}
	if response, err := valueLimitedClient(r, 7).RawPost(query); err != nil || !strings.Contains(string(response.Errors), "outputs more than 7 values") {
		t.Errorf("one item over the limit: %v %s, want the limit's error", err, response.Errors)
	}
}

// A mutation stopped by the limit, even once its write is done, commits
// nothing.
func TestAMutationOverItsValueLimitCommitsNothing(t *testing.T) {
	r, _ := configTestResolver(t)
	response, err := valueLimitedClient(r, 2).RawPost(`mutation($input: NewAgent!) { createAgent(input: $input) { id taskInstructions } }`,
		client.Var("input", map[string]any{"name": "a", "taskInstructions": "Do it.", "modelComplexity": "MEDIUM", "inputMessageType": map[string]any{"type": "object", "properties": map[string]any{}}}))
	if err != nil || !strings.Contains(string(response.Errors), "outputs more than 2 values") {
		t.Fatalf("createAgent: %v %s, want the limit's error", err, response.Errors)
	}
	count, err := inTx(t, r.db, func(ctx context.Context) (int, error) {
		return r.agentQueries.FindAllAgentsCount(ctx, optional.Uninitialized[string]())
	})
	if err != nil || count != 0 {
		t.Errorf("%d agents stored, %v; want none", count, err)
	}
}

// A field marked @cost counts as its weight.
func TestAFieldCountsAsItsCostWeight(t *testing.T) {
	weighted := &graphql.FieldContext{Field: graphql.CollectedField{Field: &ast.Field{Definition: &ast.FieldDefinition{
		Directives: ast.DirectiveList{{Name: "cost", Arguments: ast.ArgumentList{{Name: "weight", Value: &ast.Value{Raw: "100", Kind: ast.IntValue}}}}},
	}}}}
	if weight := fieldWeight(weighted); weight != 100 {
		t.Errorf("a field of weight 100 counts as %d", weight)
	}
	plain := &graphql.FieldContext{Field: graphql.CollectedField{Field: &ast.Field{Definition: &ast.FieldDefinition{}}}}
	if weight := fieldWeight(plain); weight != 1 {
		t.Errorf("a field with no weight counts as %d, want 1", weight)
	}
}

// Every paged list checks its page size, including those ordered only by
// when they were made.
func TestAgentVersionsRefusesAPageOverTheLimit(t *testing.T) {
	r, _ := configTestResolver(t)
	createLimitTestAgents(t, r, "a")
	response, err := valueLimitedClient(r, MaxOperationValues).RawPost(`{ agents(first: 1) { edges { node { versions(first: 1001) { totalCount } } } } }`)
	if err != nil || !strings.Contains(string(response.Errors), "first must be between 0 and 1000") {
		t.Errorf("versions(first: 1001): %v %s, want refused", err, response.Errors)
	}
}

// A request's context ends MaxRequestDuration after it starts.
func TestLimitRequestDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var deadline time.Time
		var ok bool
		LimitRequestDuration(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			deadline, ok = r.Context().Deadline()
		})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/graphql", nil))
		if !ok || !deadline.Equal(time.Now().Add(MaxRequestDuration)) {
			t.Errorf("deadline %v, %v; want %s from now", deadline, ok, MaxRequestDuration)
		}
	})
}
