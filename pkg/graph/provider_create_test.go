package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/client"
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
	_, err := createProvider(t, graphQLClient(r), newAnthropicProvider("bad", anthropicProfileInput("p")))
	if err == nil || !strings.Contains(err.Error(), provider.ErrCredentialsRejected.Error()) {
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
	if _, err := createProvider(t, graphQLClient(r), in); err != nil {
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
	_, err := createProvider(t, graphQLClient(r), newAnthropicProvider("k", anthropicProfileInput("p"), anthropicProfileInput("q")))
	if err == nil || !strings.Contains(err.Error(), provider.ErrProbeFailed.Error()) {
		t.Fatalf("got %v", err)
	}
	if providerCount(t, txDB) != 0 {
		t.Fatal("a provider was written")
	}
}

func TestCreateWritesTheProviderAndProfilesWhenEveryProbeAnswers(t *testing.T) {
	r, txDB, f := providerResolver(t)
	created, err := createProvider(t, graphQLClient(r), newAnthropicProvider("k", anthropicProfileInput("p"), anthropicProfileInput("q")))
	if err != nil {
		t.Fatal(err)
	}
	if profiles, credentials, _ := f.count(); credentials != 1 || profiles != 2 {
		t.Fatalf("credential probes %d, profile probes %d", credentials, profiles)
	}
	if len(created.CreateModelProvider.Profiles) != 2 || providerCount(t, txDB) != 1 {
		t.Fatalf("got %d profiles, %d providers", len(created.CreateModelProvider.Profiles), providerCount(t, txDB))
	}
}

// The profile mutations, through the server: each returns the id of the
// profile it wrote.
func createModelProfile(t *testing.T, c *client.Client, providerID configuration.ModelProviderID, input model.NewModelProfile) (string, error) {
	t.Helper()
	var out struct{ CreateModelProfile struct{ ID string } }
	err := c.Post(`mutation($providerID: ModelProviderID!, $input: NewModelProfile!) { createModelProfile(providerID: $providerID, input: $input) { id } }`,
		&out, client.Var("providerID", providerID.ExternalRepresentation()), client.Var("input", variablesOf(t, input)))
	return out.CreateModelProfile.ID, err
}

func updateModelProfile(t *testing.T, c *client.Client, id string, input model.UpdateModelProfile) error {
	t.Helper()
	var out struct{ UpdateModelProfile struct{ ID string } }
	return c.Post(`mutation($id: ModelProfileID!, $input: UpdateModelProfile!) { updateModelProfile(id: $id, input: $input) { id } }`,
		&out, client.Var("id", id), client.Var("input", variablesOf(t, input)))
}

func createEmbeddingProfile(t *testing.T, c *client.Client, providerID configuration.ModelProviderID, input model.NewEmbeddingProfile) (string, error) {
	t.Helper()
	var out struct{ CreateEmbeddingProfile struct{ ID string } }
	err := c.Post(`mutation($providerID: ModelProviderID!, $input: NewEmbeddingProfile!) { createEmbeddingProfile(providerID: $providerID, input: $input) { id } }`,
		&out, client.Var("providerID", providerID.ExternalRepresentation()), client.Var("input", variablesOf(t, input)))
	return out.CreateEmbeddingProfile.ID, err
}

func updateEmbeddingProfile(t *testing.T, c *client.Client, id string, input model.UpdateEmbeddingProfile) error {
	t.Helper()
	var out struct{ UpdateEmbeddingProfile struct{ ID string } }
	return c.Post(`mutation($id: EmbeddingProfileID!, $input: UpdateEmbeddingProfile!) { updateEmbeddingProfile(id: $id, input: $input) { id } }`,
		&out, client.Var("id", id), client.Var("input", variablesOf(t, input)))
}

// failedProbe reports whether err, from the server, says a probe failed.
func failedProbe(err error) bool {
	return err != nil && strings.Contains(err.Error(), provider.ErrProbeFailed.Error())
}

func TestCreateModelProfileProbesTheProfile(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.modelErr = statusError(400)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"k"}`)
	_, err := createModelProfile(t, graphQLClient(r), stored.ID, *anthropicProfileInput("p"))
	if !failedProbe(err) {
		t.Fatalf("got %v", err)
	}
}

func TestUpdateModelProfileProbesOnlyAChangedConfiguration(t *testing.T) {
	r, txDB, f := providerResolver(t)
	c := graphQLClient(r)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"k"}`)
	profileID, err := createModelProfile(t, c, stored.ID, *anthropicProfileInput("p"))
	if err != nil {
		t.Fatal(err)
	}
	f.modelErr = statusError(400)
	if err := updateModelProfile(t, c, profileID, model.UpdateModelProfile{Probe: true, Name: omit("renamed")}); err != nil {
		t.Fatalf("a rename was probed: %v", err)
	}
	err = updateModelProfile(t, c, profileID, model.UpdateModelProfile{
		Probe:         true,
		Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(2048))}),
	})
	if !failedProbe(err) {
		t.Fatalf("got %v", err)
	}
}

func TestEmbeddingProfileMutationsProbeTheProfile(t *testing.T) {
	r, txDB, f := providerResolver(t)
	c := graphQLClient(r)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeOpenAI, `{"apiKey":"k"}`)
	small := model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536}
	profileID, err := createEmbeddingProfile(t, c, stored.ID, model.NewEmbeddingProfile{Probe: true, Name: "e", Configuration: &small})
	if err != nil {
		t.Fatal(err)
	}
	f.vector = []float32{1, 2}
	err = updateEmbeddingProfile(t, c, profileID, model.UpdateEmbeddingProfile{
		Probe:         true,
		Configuration: graphql.OmittableOf(&model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 512}),
	})
	if !failedProbe(err) {
		t.Fatalf("got %v", err)
	}
	_, err = createEmbeddingProfile(t, c, stored.ID, model.NewEmbeddingProfile{Probe: true, Name: "f", Configuration: &small})
	if !failedProbe(err) {
		t.Fatalf("got %v", err)
	}
}

func TestCreateWritesANestedProfileWithProbeFalseWithoutAProbe(t *testing.T) {
	r, txDB, f := providerResolver(t)
	f.modelErr = statusError(404)
	unprobed := anthropicProfileInput("p")
	unprobed.Probe = false
	created, err := createProvider(t, graphQLClient(r), newAnthropicProvider("k", unprobed))
	if err != nil {
		t.Fatal(err)
	}
	if profiles, credentials, _ := f.count(); credentials != 1 || profiles != 0 {
		t.Fatalf("credential probes %d, profile probes %d", credentials, profiles)
	}
	if len(created.CreateModelProvider.Profiles) != 1 || providerCount(t, txDB) != 1 {
		t.Fatalf("got %d profiles, %d providers", len(created.CreateModelProvider.Profiles), providerCount(t, txDB))
	}
}

func TestModelProfileMutationsWithProbeFalseWriteWithoutAProbe(t *testing.T) {
	r, txDB, f := providerResolver(t)
	c := graphQLClient(r)
	f.modelErr = statusError(404)
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"k"}`)
	unprobed := anthropicProfileInput("p")
	unprobed.Probe = false
	profileID, err := createModelProfile(t, c, stored.ID, *unprobed)
	if err != nil {
		t.Fatal(err)
	}
	err = updateModelProfile(t, c, profileID, model.UpdateModelProfile{
		Configuration: graphql.OmittableOf(&model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(2048))}),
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
	c := graphQLClient(r)
	f.vector = []float32{1, 2}
	stored := storedProvider(t, r, txDB, configuration.ModelProviderTypeOpenAI, `{"apiKey":"k"}`)
	small := model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 1536}
	profileID, err := createEmbeddingProfile(t, c, stored.ID, model.NewEmbeddingProfile{Name: "e", Configuration: &small})
	if err != nil {
		t.Fatal(err)
	}
	err = updateEmbeddingProfile(t, c, profileID, model.UpdateEmbeddingProfile{
		Configuration: graphql.OmittableOf(&model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 512}),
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
