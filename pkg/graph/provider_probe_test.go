package graph

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/openai/openai-go"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/datastore/tx"
	"github.com/partite-ai/mesh/pkg/graph/model"
)

func vendorStatus(code int) error {
	return &openai.Error{
		StatusCode: code,
		Request:    httptest.NewRequest(http.MethodPost, "/v1/x", nil),
		Response:   &http.Response{StatusCode: code},
	}
}

func claude(maxTokens int) model.ModelProfileConfigInput {
	return model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(maxTokens))}
}

func TestARejectedProfileIsAResultNotAnError(t *testing.T) {
	r, _, f := providerResolver(t)
	f.modelErr = vendorStatus(400)
	got, err := (&mutationResolver{r}).ProbeModelProfile(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")), claude(16))
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != model.ProbeOutcomeRejected || got.Message == nil || !strings.Contains(*got.Message, "model claude with maxTokens") {
		t.Fatalf("got %+v", got)
	}
}

func TestAnAcceptedProfileHasNoMessage(t *testing.T) {
	r, _, _ := providerResolver(t)
	got, err := (&mutationResolver{r}).ProbeModelProfile(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")), claude(16))
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != model.ProbeOutcomeAccepted || got.Message != nil {
		t.Fatalf("got %+v", got)
	}
}

func TestAnUnverifiedProfileSaysWhy(t *testing.T) {
	r, _, f := providerResolver(t)
	f.modelErr = vendorStatus(503)
	got, err := (&mutationResolver{r}).ProbeModelProfile(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")), claude(16))
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != model.ProbeOutcomeUnverified || got.Message == nil || !strings.Contains(*got.Message, "503") {
		t.Fatalf("got %+v", got)
	}
}

func TestAProfileThatFailsValidationIsRejectedWithoutAVendorCall(t *testing.T) {
	r, _, f := providerResolver(t)
	got, err := (&mutationResolver{r}).ProbeModelProfile(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")),
		model.ModelProfileConfigInput{Model: "claude", MaxTokens: graphql.OmittableOf(ptr(16)), TopK: graphql.OmittableOf(ptr(3))})
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != model.ProbeOutcomeRejected || got.Message == nil || !strings.Contains(*got.Message, "topK") {
		t.Fatalf("got %+v", got)
	}
	if probes, _, _ := f.count(); probes != 0 {
		t.Fatal("the vendor was called")
	}
}

func TestBadCredentialsInputIsAGraphQLError(t *testing.T) {
	r, _, _ := providerResolver(t)
	_, err := (&mutationResolver{r}).ProbeModelProfile(context.Background(), model.ModelProviderCredentials{}, claude(16))
	if err == nil {
		t.Fatal("no error")
	}
}

func TestAProbeThroughASavedProviderReadsItsStoredKey(t *testing.T) {
	r, txDB, _ := providerResolver(t)
	stored := storedProvider(t, txDB, configuration.ModelProviderTypeAnthropic, `{"apiKey":"saved"}`)
	got, err := tx.DoTx(context.Background(), txDB, nil, func(ctx context.Context) (*model.ProfileProbeResult, error) {
		return (&mutationResolver{r}).ProbeModelProfile(ctx, savedCredentials(stored.ID), claude(16))
	})
	if err != nil || got.Outcome != model.ProbeOutcomeAccepted {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestAWrongDimensionsEmbeddingProfileIsRejected(t *testing.T) {
	r, _, f := providerResolver(t)
	f.vector = []float32{1, 2}
	got, err := (&mutationResolver{r}).ProbeEmbeddingProfile(context.Background(),
		unsavedCredentials(model.ModelProviderTypeOpenAi, &model.ModelProviderConfigInput{OpenAi: graphql.OmittableOf(&model.ModelProviderConfigInputOpenAi{APIKey: "k"})}),
		model.EmbeddingProfileConfigInput{Model: "text-embedding-3-small", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != model.ProbeOutcomeRejected || got.Message == nil || !strings.Contains(*got.Message, "dimensions 3") {
		t.Fatalf("got %+v", got)
	}
}

func TestAnEmbeddingProbeOnAProviderThatDoesNotEmbedIsRejected(t *testing.T) {
	r, _, _ := providerResolver(t)
	got, err := (&mutationResolver{r}).ProbeEmbeddingProfile(context.Background(),
		unsavedCredentials(model.ModelProviderTypeAnthropic, anthropicInput("k")),
		model.EmbeddingProfileConfigInput{Model: "e", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}
	if got.Outcome != model.ProbeOutcomeRejected || got.Message == nil || !strings.Contains(*got.Message, "no embedding model") {
		t.Fatalf("got %+v", got)
	}
}

func TestTheListingQueriesRefuseABadCredentialsInput(t *testing.T) {
	r, _, _ := providerResolver(t)
	if _, err := (&queryResolver{r}).ModelProviderModels(context.Background(), model.ModelProviderCredentials{}); err == nil {
		t.Fatal("an empty credentials input listed models")
	}
	if _, err := (&queryResolver{r}).ModelProviderEmbeddingModels(context.Background(), model.ModelProviderCredentials{}); err == nil {
		t.Fatal("an empty credentials input listed embedding models")
	}
}
