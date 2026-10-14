package graph

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
)

// providerResolver returns a Resolver on a test database. Its provider calls
// go to the fakes in the returned fakeProbes.
func providerResolver(t *testing.T) (*Resolver, *tx.DB, *fakeProbes) {
	t.Helper()
	r, txDB := subscriptionResolver(t)
	r.modelProviderQueries = configuration.NewModelProviderQueries(txDB)
	r.modelProfileQueries = configuration.NewModelProfileQueries(txDB)
	r.embeddingProfileQueries = configuration.NewEmbeddingProfileQueries(txDB)
	f := newFakeProbes()
	r.providers = f.registry
	return r, txDB, f
}

// storedProvider stores a provider the way the resolver does: its secrets
// apart from its config.
func storedProvider(t *testing.T, r *Resolver, txDB *tx.DB, providerType configuration.ModelProviderType, raw string) *configuration.ModelProvider {
	t.Helper()
	created, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProvider, error) {
		public, secrets, err := r.splitModelProviderSecrets(providerType, json.RawMessage(raw))
		if err != nil {
			return nil, err
		}
		created, err := configuration.NewModelProviderQueries(txDB).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           "stored",
			ProviderType:   providerType,
			ProviderConfig: public,
		})
		if err != nil {
			return nil, err
		}
		return created, r.storeModelProviderSecrets(ctx, created.ID, secrets)
	})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func savedCredentials(id configuration.ModelProviderID) model.ModelProviderCredentials {
	return model.ModelProviderCredentials{ProviderID: graphql.OmittableOf(&id)}
}

func unsavedCredentials(providerType model.ModelProviderType, conf *model.ModelProviderConfigInput) model.ModelProviderCredentials {
	return model.ModelProviderCredentials{Unsaved: graphql.OmittableOf(&model.UnsavedModelProviderCredentials{
		ProviderType:   providerType,
		ProviderConfig: conf,
	})}
}

func anthropicInput(key string) *model.ModelProviderConfigInput {
	return &model.ModelProviderConfigInput{Anthropic: graphql.OmittableOf(&model.ModelProviderConfigInputAnthropic{APIKey: key})}
}

func TestResolveCredentialsResolvesASavedProvider(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"saved"}`)
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		providerType, raw, err := r.resolveCredentials(ctx, savedCredentials(stored.ID))
		if err != nil {
			return struct{}{}, err
		}
		if providerType != rtmodel.ProviderTypeAnthropic || string(raw) != `{"apiKey":"saved"}` {
			t.Fatalf("got %s %s", providerType, raw)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestResolveCredentialsResolvesUnsavedCredentials(t *testing.T) {
	r, _, _ := providerResolver(t)
	providerType, raw, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")))
	if err != nil {
		t.Fatal(err)
	}
	if providerType != rtmodel.ProviderTypeAnthropic || string(raw) != `{"apiKey":"k"}` {
		t.Fatalf("got %s %s", providerType, raw)
	}
}

func TestResolveCredentialsRunsProviderValidation(t *testing.T) {
	r, _, _ := providerResolver(t)
	_, _, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("")))
	if err == nil || !strings.Contains(err.Error(), "apiKey") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveCredentialsNeedsExactlyOneMember(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"saved"}`)
	for name, in := range map[string]model.ModelProviderCredentials{
		"none": {},
		"both": {
			ProviderID: graphql.OmittableOf(&stored.ID),
			Unsaved:    unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")).Unsaved,
		},
	} {
		_, _, err := r.resolveCredentials(context.Background(), in)
		if err == nil || err.Error() != "credentials must set exactly one of providerID and unsaved" {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func TestResolveCredentialsRefusesTwoProviderMembers(t *testing.T) {
	r, _, _ := providerResolver(t)
	conf := anthropicInput("k")
	conf.Cerebras = graphql.OmittableOf(&model.ModelProviderConfigInputCerebras{APIKey: "c"})
	_, _, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, conf))
	if err == nil || !strings.Contains(err.Error(), "exactly one member") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveCredentialsRefusesAMemberOfAnotherProvider(t *testing.T) {
	r, _, _ := providerResolver(t)
	_, _, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeOpenAi, anthropicInput("k")))
	if err == nil || !strings.Contains(err.Error(), "providerConfig.openAI") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveCredentialsReportsAnUnknownID(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, _, err := r.resolveCredentials(ctx, savedCredentials(configuration.ModelProviderID(404)))
		return struct{}{}, err
	})
	if err == nil {
		t.Fatal("an unknown provider resolved")
	}
}
