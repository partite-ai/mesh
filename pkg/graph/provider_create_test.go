package graph

import (
	"context"
	"errors"
	"testing"

	"github.com/99designs/gqlgen/graphql"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/generated"
	"github.com/partite-ai/mesh/pkg/graph/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

func newAnthropicProvider(key string, profiles ...*model.NewModelProfile) model.NewModelProvider {
	in := model.NewModelProvider{Name: "a", ProviderType: model.ModelProviderTypeAnthropic, ProviderConfig: anthropicInput(key), Probe: true}
	if len(profiles) > 0 {
		in.Profiles = graphql.OmittableOf(profiles)
	}
	return in
}

func providerCount(t *testing.T, txDB *tx.DB) int {
	t.Helper()
	n, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (int, error) {
		return configuration.NewModelProviderQueries(txDB).FindAllModelProvidersCount(ctx, optional.Uninitialized[string]())
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreateProbesTheCredentialsFirstAndWritesNothingWhenRefused(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.listErr = statusError(401)
	_, err := (&mutationResolver{r}).CreateModelProvider(context.Background(),
		newAnthropicProvider("bad", anthropicProfileInput("p")))
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("got %v", err)
	}
	if profiles, credentials, _ := f.count(); credentials != 1 || profiles != 0 {
		t.Fatalf("credential probes %d, profile probes %d", credentials, profiles)
	}
	if providerCount(t, txDB) != 0 {
		t.Fatal("a provider was written")
	}
}

func TestCreateWithProbeFalseWritesCredentialsTheProviderRefuses(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.listErr = statusError(401)
	in := newAnthropicProvider("unchecked")
	in.Probe = false
	if _, err := (&mutationResolver{r}).CreateModelProvider(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if _, credentials, _ := f.count(); credentials != 0 {
		t.Fatalf("%d credential probes ran", credentials)
	}
	if providerCount(t, txDB) != 1 {
		t.Fatal("the provider was not written")
	}
}

func TestCreateProbesEveryNestedProfileAndWritesNothingWhenOneFails(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.modelErr = statusError(404)
	_, err := (&mutationResolver{r}).CreateModelProvider(context.Background(),
		newAnthropicProvider("k", anthropicProfileInput("p"), anthropicProfileInput("q")))
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("got %v", err)
	}
	if providerCount(t, txDB) != 0 {
		t.Fatal("a provider was written")
	}
}

func TestCreateWritesTheProviderAndProfilesWhenEveryProbeAnswers(t *testing.T) {
	r, txDB, f := providerResolver(t)
	created, err := (&mutationResolver{r}).CreateModelProvider(context.Background(),
		newAnthropicProvider("k", anthropicProfileInput("p"), anthropicProfileInput("q")))
	if err != nil {
		t.Fatal(err)
	}
	if profiles, credentials, _ := f.count(); credentials != 1 || profiles != 2 {
		t.Fatalf("credential probes %d, profile probes %d", credentials, profiles)
	}
	held, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) ([]*configuration.ModelProfile, error) {
		return r.modelProfileQueries.GetModelProfilesByProvider(ctx, created.ID)
	})
	if err != nil || len(held) != 2 {
		t.Fatalf("got %d profiles, %v", len(held), err)
	}
}

func TestCreateModelProfileProbesTheProfile(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.modelErr = statusError(400)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"k"}`)
	_, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return (&mutationResolver{r}).CreateModelProfile(ctx, stored.ID, *anthropicProfileInput("p"))
	})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("got %v", err)
	}
}

func TestUpdateModelProfileProbesOnlyAChangedConfiguration(t *testing.T) {
	r, txDB, f := providerResolver(t)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"k"}`)
	profile, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return (&mutationResolver{r}).CreateModelProfile(ctx, stored.ID, *anthropicProfileInput("p"))
	})
	if err != nil {
		t.Fatal(err)
	}
	f.modelErr = statusError(400)
	_, err = tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return (&mutationResolver{r}).UpdateModelProfile(ctx, profile.ID, model.UpdateModelProfile{Probe: true, Name: omit("renamed")})
	})
	if err != nil {
		t.Fatalf("a rename was probed: %v", err)
	}
	_, err = tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return (&mutationResolver{r}).UpdateModelProfile(ctx, profile.ID, model.UpdateModelProfile{
			Probe:         true,
			Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(2048))}),
		})
	})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("got %v", err)
	}
}

func TestEmbeddingProfileMutationsProbeTheProfile(t *testing.T) {
	r, txDB, f := providerResolver(t)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeOpenAI, `{"apiKey":"k"}`)
	small := model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536}
	profile, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		return (&mutationResolver{r}).CreateEmbeddingProfile(ctx, stored.ID, model.NewEmbeddingProfile{Probe: true, Name: "e", Configuration: &small})
	})
	if err != nil {
		t.Fatal(err)
	}
	f.vector = []float32{1, 2}
	_, err = tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		return (&mutationResolver{r}).UpdateEmbeddingProfile(ctx, profile.ID, model.UpdateEmbeddingProfile{
			Probe:         true,
			Configuration: graphql.OmittableOf(&model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 512}),
		})
	})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("got %v", err)
	}
	_, err = tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		return (&mutationResolver{r}).CreateEmbeddingProfile(ctx, stored.ID, model.NewEmbeddingProfile{Probe: true, Name: "f", Configuration: &small})
	})
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("got %v", err)
	}
}

func TestCreateWritesANestedProfileWithProbeFalseWithoutAProbe(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.modelErr = statusError(404)
	unprobed := anthropicProfileInput("p")
	unprobed.Probe = false
	created, err := (&mutationResolver{r}).CreateModelProvider(context.Background(),
		newAnthropicProvider("k", unprobed))
	if err != nil {
		t.Fatal(err)
	}
	if profiles, credentials, _ := f.count(); credentials != 1 || profiles != 0 {
		t.Fatalf("credential probes %d, profile probes %d", credentials, profiles)
	}
	held, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) ([]*configuration.ModelProfile, error) {
		return r.modelProfileQueries.GetModelProfilesByProvider(ctx, created.ID)
	})
	if err != nil || len(held) != 1 {
		t.Fatalf("got %d profiles, %v", len(held), err)
	}
}

func TestModelProfileMutationsWithProbeFalseWriteWithoutAProbe(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.modelErr = statusError(404)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"k"}`)
	unprobed := anthropicProfileInput("p")
	unprobed.Probe = false
	profile, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return (&mutationResolver{r}).CreateModelProfile(ctx, stored.ID, *unprobed)
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.ModelProfile, error) {
		return (&mutationResolver{r}).UpdateModelProfile(ctx, profile.ID, model.UpdateModelProfile{
			Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(2048))}),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if profiles, _, _ := f.count(); profiles != 0 {
		t.Fatalf("%d profile probes ran", profiles)
	}
}

func TestEmbeddingProfileMutationsWithProbeFalseWriteWithoutAProbe(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.vector = []float32{1, 2}
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeOpenAI, `{"apiKey":"k"}`)
	small := model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536}
	profile, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		return (&mutationResolver{r}).CreateEmbeddingProfile(ctx, stored.ID, model.NewEmbeddingProfile{Name: "e", Configuration: &small})
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*configuration.EmbeddingProfile, error) {
		return (&mutationResolver{r}).UpdateEmbeddingProfile(ctx, profile.ID, model.UpdateEmbeddingProfile{
			Configuration: graphql.OmittableOf(&model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 512}),
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if profiles, _, _ := f.count(); profiles != 0 {
		t.Fatalf("%d profile probes ran", profiles)
	}
}

// A client that leaves probe out writes without a probe.
func TestProbeIsOffByDefault(t *testing.T) {
	schema := generated.NewExecutableSchema(generated.Config{}).Schema()
	for _, input := range []string{
		"NewModelProvider", "UpdateModelProvider",
		"NewModelProfile", "UpdateModelProfile",
		"NewEmbeddingProfile", "UpdateEmbeddingProfile",
	} {
		field := schema.Types[input].Fields.ForName("probe")
		if field == nil || field.DefaultValue == nil || field.DefaultValue.Raw != "false" {
			t.Errorf("%s.probe = %v, want a default of false", input, field)
		}
	}
}
