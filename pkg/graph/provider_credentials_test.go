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
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// providerResolver returns a Resolver on a test database. Its provider calls
// are made to the fakes in the returned fakeProbes.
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

// storedProvider stores a provider that needs only an API key the way the
// resolver does: its key apart from its config.
func storedProvider(t *testing.T, r *Resolver, txDB *tx.DB, providerType configuration.ModelProviderType, apiKey string) *configuration.ModelProvider {
	t.Helper()
	created, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProvider, error) {
		created, err := configuration.NewModelProviderQueries(txDB).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           "stored",
			ProviderType:   providerType,
			ProviderConfig: json.RawMessage(`{}`),
		})
		if err != nil {
			return nil, err
		}
		return created, r.storeModelProviderSecrets(ctx, created.ID, provider.GivenSecrets{"apiKey": []byte(apiKey)})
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
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, "saved")
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		providerType, raw, secrets, err := r.resolveCredentials(ctx, savedCredentials(stored.ID))
		if err != nil {
			return struct{}{}, err
		}
		key, err := provider.ReadSecret(ctx, secrets, "apiKey")
		if providerType != rtmodel.ProviderTypeAnthropic || string(raw) != `{}` || key != "saved" {
			t.Fatalf("got %s %s with key %q, %v", providerType, raw, key, err)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestResolveCredentialsResolvesUnsavedCredentials(t *testing.T) {
	r, _, _ := providerResolver(t)
	providerType, raw, secrets, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")))
	if err != nil {
		t.Fatal(err)
	}
	key, err := provider.ReadSecret(context.Background(), secrets, "apiKey")
	if providerType != rtmodel.ProviderTypeAnthropic || string(raw) != `{}` || key != "k" {
		t.Fatalf("got %s %s with key %q, %v", providerType, raw, key, err)
	}
}

func TestResolveCredentialsRunsProviderValidation(t *testing.T) {
	r, _, _ := providerResolver(t)
	_, _, _, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("")))
	if err == nil || !strings.Contains(err.Error(), "apiKey") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveCredentialsNeedsExactlyOneMember(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, "saved")
	for name, in := range map[string]model.ModelProviderCredentials{
		"none": {},
		"both": {
			ProviderID: graphql.OmittableOf(&stored.ID),
			Unsaved:    unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")).Unsaved,
		},
	} {
		_, _, _, err := r.resolveCredentials(context.Background(), in)
		if err == nil || err.Error() != "credentials must set exactly one of providerID and unsaved" {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func TestResolveCredentialsRefusesTwoProviderMembers(t *testing.T) {
	r, _, _ := providerResolver(t)
	conf := anthropicInput("k")
	conf.Cerebras = graphql.OmittableOf(&model.ModelProviderConfigInputCerebras{APIKey: "c"})
	_, _, _, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, conf))
	if err == nil || !strings.Contains(err.Error(), "exactly one member") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveCredentialsRefusesAMemberOfAnotherProvider(t *testing.T) {
	r, _, _ := providerResolver(t)
	_, _, _, err := r.resolveCredentials(context.Background(),
		unsavedCredentials(model.ModelProviderTypeOpenAi, anthropicInput("k")))
	if err == nil || !strings.Contains(err.Error(), "providerConfig.openAI") {
		t.Fatalf("got %v", err)
	}
}

func TestResolveCredentialsReportsAnUnknownID(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, _, _, err := r.resolveCredentials(ctx, savedCredentials(configuration.ModelProviderID(404)))
		return struct{}{}, err
	})
	if err == nil {
		t.Fatal("an unknown provider resolved")
	}
}

// A delete of several providers that is refused for one in use keeps the API
// keys of the others, whose rows come back when the delete rolls back.
func TestARefusedDeleteOfSeveralProvidersKeepsTheirKeys(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	unused := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, "unused-key")
	inUse, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProvider, error) {
		created, err := r.modelProviderQueries.CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name: "in-use", ProviderType: configuration.ModelProviderTypeAnthropic, ProviderConfig: json.RawMessage(`{}`),
		})
		if err != nil {
			return nil, err
		}
		profile, err := r.modelProfileQueries.CreateModelProfile(ctx, &configuration.ModelProfileCreateParams{
			Name: "uses-it", ProviderID: created.ID, ProfileConfig: []byte(`{"model":"claude"}`),
		})
		if err != nil {
			return nil, err
		}
		// A model set's default profile keeps its provider from being deleted.
		_, err = configuration.NewModelSetQueries(txDB).CreateModelSet(ctx, &configuration.ModelSetCreateParams{
			Name: "uses-it", DefaultModelProfileID: profile.ID,
		})
		return created, err
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*model.DeleteResults, error) {
		return (&mutationResolver{r}).DeleteModelProviders(ctx, []configuration.ModelProviderID{unused.ID, inUse.ID})
	}); err == nil {
		t.Fatal("DeleteModelProviders of a provider in use returned no error")
	}

	key, err := r.credentials.Secret(context.Background(), provider.CredentialKey(unused.ID.ExternalRepresentation()), "apiKey")
	if err != nil || string(key) != "unused-key" {
		t.Errorf("the unused provider's API key = %q, %v; want it kept", key, err)
	}
}
