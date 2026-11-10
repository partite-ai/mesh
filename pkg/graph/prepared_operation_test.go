package graph

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/99designs/gqlgen/client"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/partite-ai/optional"
	"golang.org/x/oauth2"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/graph/generated"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/mcp"
	"github.com/partite-ai/mesh/pkg/oauth"
)

// graphQLClient calls the GraphQL server the mesh runs over r: the same
// schema, directive and transaction hook.
func graphQLClient(r *Resolver) *client.Client {
	srv := handler.New(generated.NewExecutableSchema(generated.Config{
		Resolvers:  r,
		Directives: generated.DirectiveRoot{PreparedOperation: PreparedOperationDirective(r.db, r.PrepareOperation)},
	}))
	srv.AddTransport(transport.POST{})
	srv.AroundRootFields(RootFieldTransactions(r.db))
	return client.New(srv)
}

// variablesOf is an input as a client sends it: what it sets, and nothing for
// what it leaves unset.
func variablesOf(t *testing.T, input any) any {
	t.Helper()
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	var dropNulls func(v any) any
	dropNulls = func(v any) any {
		switch v := v.(type) {
		case map[string]any:
			for key, field := range v {
				if field == nil {
					delete(v, key)
				} else {
					v[key] = dropNulls(field)
				}
			}
		case []any:
			for i := range v {
				v[i] = dropNulls(v[i])
			}
		}
		return v
	}
	return dropNulls(decoded)
}

type createdProvider struct {
	CreateModelProvider struct {
		ID       string
		Profiles []struct{ Name string }
	}
}

func createProvider(t *testing.T, c *client.Client, input model.NewModelProvider) (createdProvider, error) {
	t.Helper()
	var out createdProvider
	err := c.Post(`mutation($input: NewModelProvider!) { createModelProvider(input: $input) { id profiles { name } } }`,
		&out, client.Var("input", variablesOf(t, input)))
	return out, err
}

// probeTransactions records, for each probe of a model or embedder, whether
// a transaction was open while it waited.
type probeTransactions struct {
	mu              sync.Mutex
	probed          int
	withTransaction []error
}

func watchProbeTransactions(r *Resolver, f *fakeProbes) *probeTransactions {
	watched := &probeTransactions{}
	f.whileProbing = func(ctx context.Context) {
		_, err := r.modelProviderQueries.FindAllModelProvidersCount(ctx, optional.Uninitialized[string]())
		watched.mu.Lock()
		defer watched.mu.Unlock()
		watched.probed++
		if err == nil || !strings.Contains(err.Error(), "no transaction") {
			watched.withTransaction = append(watched.withTransaction, err)
		}
	}
	return watched
}

func (p *probeTransactions) check(t *testing.T, probes int) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.probed != probes || len(p.withTransaction) != 0 {
		t.Errorf("%d probes, want %d; %d of them with a transaction open: %v", p.probed, probes, len(p.withTransaction), p.withTransaction)
	}
}

// A prepared operation's prepare method runs with no transaction open, so
// the probes it sends a provider hold none while they wait. The write and
// the child fields then share the field's transaction, so the profiles it
// wrote come back.
func TestCreatingAProviderProbesWithNoTransactionOpen(t *testing.T) {
	r, txDB, f := providerResolver(t)
	watched := watchProbeTransactions(r, f)

	created, err := createProvider(t, graphQLClient(r), newAnthropicProvider("k", anthropicProfileInput("p"), anthropicProfileInput("q")))
	if err != nil {
		t.Fatal(err)
	}
	watched.check(t, 2)
	if got := created.CreateModelProvider.Profiles; len(got) != 2 || got[0].Name != "p" || got[1].Name != "q" {
		t.Errorf("profiles = %+v, want p and q", got)
	}
	if providerCount(t, txDB) != 1 {
		t.Error("the provider was not written")
	}
}

// An update reads the provider and its profiles in a transaction of its own,
// and probes the profiles it adds with none open.
func TestUpdatingAProviderProbesWithNoTransactionOpen(t *testing.T) {
	r, _, f := providerResolver(t)
	c := graphQLClient(r)
	created, err := createProvider(t, c, newAnthropicProvider("k", anthropicProfileInput("p")))
	if err != nil {
		t.Fatal(err)
	}
	watched := watchProbeTransactions(r, f)

	var out struct {
		UpdateModelProvider struct{ Profiles []struct{ Name string } }
	}
	err = c.Post(`mutation($id: ModelProviderID!, $input: UpdateModelProvider!) { updateModelProvider(id: $id, input: $input) { profiles { name } } }`,
		&out, client.Var("id", created.CreateModelProvider.ID), client.Var("input", variablesOf(t, model.UpdateModelProvider{
			CreateProfiles: graphql.OmittableOf([]*model.NewModelProfile{anthropicProfileInput("q")}),
		})))
	if err != nil {
		t.Fatal(err)
	}
	watched.check(t, 1)
	if got := out.UpdateModelProvider.Profiles; len(got) != 2 {
		t.Errorf("profiles = %+v, want p and q", got)
	}
}

// Creating a profile reads its provider in a transaction of its own, and
// probes the profile with none open.
func TestCreatingAProfileProbesWithNoTransactionOpen(t *testing.T) {
	r, txDB, f := providerResolver(t)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"k"}`)
	watched := watchProbeTransactions(r, f)
	if _, err := createModelProfile(t, graphQLClient(r), stored.ID, *anthropicProfileInput("p")); err != nil {
		t.Fatal(err)
	}
	watched.check(t, 1)
}

// Creating a connection with a completed authorization reads the exchange
// while it prepares, and consumes it only when it stores the credential.
func TestCreatingAConnectionConsumesItsExchangeWhenItStoresTheCredential(t *testing.T) {
	ctx := context.Background()
	r, _ := configTestResolver(t)
	exchanges := oauth.NewMemExchangeStore()
	defer exchanges.Close()
	r.oauthClient = mcp.NewOAuthClient(&http.Client{}, exchanges, nil)

	exchangeID, err := exchanges.Store(ctx, &oauth.Exchange{ClientID: "client", TokenURL: "https://auth.example/token"})
	if err != nil {
		t.Fatal(err)
	}
	if err := exchanges.Complete(ctx, exchangeID, &oauth2.Token{AccessToken: "exchanged", TokenType: "Bearer"}); err != nil {
		t.Fatal(err)
	}

	var out struct{ CreateMcpConnection struct{ ID string } }
	err = graphQLClient(r).Post(`mutation($input: NewMcpConnection!) { createMcpConnection(input: $input) { id } }`,
		&out, client.Var("input", variablesOf(t, model.NewMcpConnection{
			Name:      "authorized",
			Transport: model.McpTransportHTTP,
			HTTPTransport: graphql.OmittableOf(&model.McpConnectionHTTPTransportSettings{
				URL: "https://mcp.example/mcp", AuthFlow: model.McpAuthFlowOauth2AuthorizationCode,
			}),
			OauthAuthorizationCodeCredentials: graphql.OmittableOf(&model.McpConnectionOauthAuthorizationCodeCredentials{ExchangeID: exchangeID}),
		})))
	if err != nil {
		t.Fatal(err)
	}

	stored, err := r.credentials.AccessToken(ctx, mcp.ConnectionCredentialKey(out.CreateMcpConnection.ID))
	if err != nil || stored.AccessToken != "exchanged" {
		t.Errorf("stored token = %+v, %v", stored, err)
	}
	if _, _, err := exchanges.Peek(ctx, exchangeID); err == nil {
		t.Error("the exchange is still there after the connection stored its token")
	}
}
