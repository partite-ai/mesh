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

// providerResolver returns a Resolver on a test database. Its vendor calls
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

func storedProvider(t *testing.T, txDB *tx.DB, providerType configuration.ModelProviderType, raw string) *configuration.ModelProvider {
	t.Helper()
	created, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProvider, error) {
		return configuration.NewModelProviderQueries(txDB).CreateModelProvider(ctx, &configuration.ModelProviderCreateParams{
			Name:           "stored",
			ProviderType:   providerType,
			ProviderConfig: json.RawMessage(raw),
		})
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

func TestCredentialsForResolvesASavedProvider(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	stored := storedProvider(t, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"saved"}`)
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		providerType, raw, err := credentialsFor(ctx, r.modelProviderQueries, savedCredentials(stored.ID))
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

func TestCredentialsForResolvesUnsavedCredentials(t *testing.T) {
	r, _, _ := providerResolver(t)
	providerType, raw, err := credentialsFor(context.Background(), r.modelProviderQueries,
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")))
	if err != nil {
		t.Fatal(err)
	}
	if providerType != rtmodel.ProviderTypeAnthropic || string(raw) != `{"apiKey":"k"}` {
		t.Fatalf("got %s %s", providerType, raw)
	}
}

func TestCredentialsForRunsProviderValidation(t *testing.T) {
	r, _, _ := providerResolver(t)
	_, _, err := credentialsFor(context.Background(), r.modelProviderQueries,
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("")))
	if err == nil || !strings.Contains(err.Error(), "apiKey") {
		t.Fatalf("got %v", err)
	}
}

func TestCredentialsForNeedsExactlyOneMember(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	stored := storedProvider(t, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"saved"}`)
	for name, in := range map[string]model.ModelProviderCredentials{
		"none": {},
		"both": {
			ProviderID: graphql.OmittableOf(&stored.ID),
			Unsaved:    unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")).Unsaved,
		},
	} {
		_, _, err := credentialsFor(context.Background(), r.modelProviderQueries, in)
		if err == nil || err.Error() != "credentials must set exactly one of providerID and unsaved" {
			t.Fatalf("%s: got %v", name, err)
		}
	}
}

func TestCredentialsForRefusesTwoVendorMembers(t *testing.T) {
	r, _, _ := providerResolver(t)
	conf := anthropicInput("k")
	conf.Cerebras = graphql.OmittableOf(&model.ModelProviderConfigInputCerebras{APIKey: "c"})
	_, _, err := credentialsFor(context.Background(), r.modelProviderQueries,
		unsavedCredentials(model.ModelProviderTypeAnthropic, conf))
	if err == nil || !strings.Contains(err.Error(), "exactly one member") {
		t.Fatalf("got %v", err)
	}
}

func TestCredentialsForRefusesAMemberOfAnotherVendor(t *testing.T) {
	r, _, _ := providerResolver(t)
	_, _, err := credentialsFor(context.Background(), r.modelProviderQueries,
		unsavedCredentials(model.ModelProviderTypeOpenAi, anthropicInput("k")))
	if err == nil || !strings.Contains(err.Error(), "providerConfig.openAI") {
		t.Fatalf("got %v", err)
	}
}

func TestCredentialsForReportsAnUnknownID(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (struct{}, error) {
		_, _, err := credentialsFor(ctx, r.modelProviderQueries, savedCredentials(configuration.ModelProviderID(404)))
		return struct{}{}, err
	})
	if err == nil {
		t.Fatal("an unknown provider resolved")
	}
}
