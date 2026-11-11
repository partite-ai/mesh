package bedrock

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/optional"
)

func TestValidateProfile(t *testing.T) {
	cases := []struct {
		name    string
		profile *model.ProfileConfig
		wantErr string
	}{
		{"Claude without maxTokens", &model.ProfileConfig{Model: "us.anthropic.claude-sonnet-4-6"}, "an Anthropic profile needs maxTokens"},
		{"Converse with topK", &model.ProfileConfig{Model: novaID, TopK: optional.Of(5)}, novaID + " on Amazon Bedrock does not accept topK"},
		{"application profile ARN", &model.ProfileConfig{Model: claudeProfileARN}, ""},
		{"provisioned model ARN", &model.ProfileConfig{Model: "arn:aws:bedrock:us-east-2:123456789012:provisioned-model/abc123def456", MaxTokens: optional.Of(16)},
			"arn:aws:bedrock:us-east-2:123456789012:provisioned-model/abc123def456 is not an application inference profile ARN; Amazon Bedrock accepts only application inference profile ARNs"},
		{"embedding model", &model.ProfileConfig{Model: cohereV4ID}, cohereV4ID + " is an embedding model"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := bedrockProvider{}.ValidateProfile(tc.profile)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("got %v, want nil", err)
				}
				return
			}
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestAnApplicationProfileOverAnEmbeddingModelCannotBeAChatModel(t *testing.T) {
	const embedProfileARN = "arn:aws:bedrock:us-east-2:123456789012:application-inference-profile/embedcopy001"
	p, _ := controlPlane(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"inferenceProfileArn":"` + embedProfileARN + `","inferenceProfileId":"embedcopy001","inferenceProfileName":"embed-copy","status":"ACTIVE","type":"APPLICATION","models":[
			{"modelArn":"arn:aws:bedrock:us-east-2::foundation-model/cohere.embed-v4:0"}]}`))
	}, nil)
	profile := &model.ProfileConfig{Model: embedProfileARN, MaxTokens: optional.Of(16)}
	_, err := p.NewModel(context.Background(), apiKeyConfig(), apiKeySecrets, profile, model.ModelOptions{})
	want := embedProfileARN + " is an embedding model"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestCountTokensIsNotSupported(t *testing.T) {
	for _, tc := range []struct{ id, want string }{
		{"us.anthropic.claude-sonnet-4-6", "Amazon Bedrock does not count tokens for Claude models"},
		{novaID, "Amazon Bedrock does not count tokens for " + novaID},
	} {
		t.Run(tc.id, func(t *testing.T) {
			p, _ := controlPlane(t, nil, nil)
			m := newTestModel(t, p, &model.ProfileConfig{Model: tc.id, MaxTokens: optional.Of(16)}, model.ModelOptions{})
			_, err := m.CountTokens(context.Background(), []model.MessagePart{hello()})
			if err == nil || err.Error() != tc.want {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// A model timeout (408) and a model error (424) are failures of the model, not
// answers about the request. The caller can try again, and a probe does not
// call them rejections. A throttle (429) is a rate limit.
func TestAModelFailureIsTransient(t *testing.T) {
	cases := []struct {
		name      string
		model     string
		status    int
		errorType string
		rateLimit bool
	}{
		{"Claude timeout", "us.anthropic.claude-sonnet-4-6", http.StatusRequestTimeout, "ModelTimeoutException", false},
		{"Claude model error", "us.anthropic.claude-sonnet-4-6", http.StatusFailedDependency, "ModelErrorException", false},
		{"Converse timeout", novaID, http.StatusRequestTimeout, "ModelTimeoutException", false},
		{"Converse model error", novaID, http.StatusFailedDependency, "ModelErrorException", false},
		{"Converse throttle", novaID, http.StatusTooManyRequests, "ThrottlingException", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := awsErrorServer(t, tc.status, tc.errorType)
			profile := &model.ProfileConfig{Model: tc.model, MaxTokens: optional.Of(16)}
			m := newTestModel(t, p, profile, model.ModelOptions{})
			_, err := m.HandleRequest(context.Background(), model.NewRequest(hello()))
			var rateLimit *model.RateLimitError
			var providerErr *model.ProviderError
			if tc.rateLimit {
				if !errors.As(err, &rateLimit) {
					t.Errorf("got %v (%T), want a rate limit error", err, err)
				}
				return
			}
			if !errors.As(err, &providerErr) {
				t.Errorf("got %v (%T), want a provider error", err, err)
			}
			err = probeRegistry(p).ProbeModel(context.Background(), model.ProviderTypeBedrock, rawConfig(apiKeyConfig()), apiKeySecrets, profile)
			if !errors.Is(err, provider.ErrProbeUnverified) || errors.Is(err, provider.ErrProbeFailed) {
				t.Errorf("probe got %v, want an unverified probe", err)
			}
		})
	}
}
