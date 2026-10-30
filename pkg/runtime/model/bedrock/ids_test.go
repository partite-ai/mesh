package bedrock

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	"github.com/partite-ai/mesh/pkg/log"
)

func TestIsClaude(t *testing.T) {
	cases := map[string]bool{
		"anthropic.claude-haiku-4-5-20251001-v1:0":                                true,
		"us.anthropic.claude-sonnet-4-6":                                          true,
		"global.anthropic.claude-opus-5-5":                                        true,
		"ca.anthropic.claude-sonnet-4-6":                                          true,
		"amazon.nova-2-lite-v1:0":                                                 false,
		"us.meta.llama3-3-70b-instruct-v1:0":                                      false,
		"cohere.embed-v4:0":                                                       false,
		"arn:aws:bedrock:us-east-2::foundation-model/anthropic.claude-sonnet-4-6": false,
	}
	for id, want := range cases {
		if got := IsClaude(id); got != want {
			t.Errorf("IsClaude(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestTheAnthropicModelIDDropsThePrefixAndTheVersion(t *testing.T) {
	cases := map[string]string{
		"us.anthropic.claude-sonnet-4-6":           "claude-sonnet-4-6",
		"anthropic.claude-haiku-4-5-20251001-v1:0": "claude-haiku-4-5-20251001",
		"anthropic.claude-opus-4-6-v1":             "claude-opus-4-6",
		"ca.anthropic.claude-sonnet-4-6":           "claude-sonnet-4-6",
		"global.anthropic.claude-opus-4-6-v1":      "claude-opus-4-6",
	}
	for id, want := range cases {
		if got := anthropicModelID(id); got != want {
			t.Errorf("anthropicModelID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestEmbeddingFamiliesAreFoundWithAndWithoutAGeoPrefix(t *testing.T) {
	cases := map[string]family{
		"amazon.titan-embed-text-v2:0":   familyTitanEmbedV2,
		"us.cohere.embed-v4:0":           familyCohereEmbedV4,
		"global.cohere.embed-v4:0":       familyCohereEmbedV4,
		"cohere.embed-english-v3":        familyCohereEmbedV3,
		"cohere.embed-multilingual-v3":   familyCohereEmbedV3,
		"amazon.titan-embed-text-v1":     familyConverse,
		"ca.anthropic.claude-sonnet-4-6": familyClaude,
		"anthropic.claude-opus-4-6-v1":   familyClaude,
		"amazon.nova-2-lite-v1:0":        familyConverse,
	}
	for id, want := range cases {
		if got := familyOf(id); got != want {
			t.Errorf("familyOf(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestOnlyApplicationProfileARNsAreApplicationProfiles(t *testing.T) {
	cases := map[string]bool{
		"arn:aws:bedrock:us-east-2:123456789012:application-inference-profile/abc123": true,
		"arn:aws:bedrock:us-east-2:123456789012:provisioned-model/abc":                false,
		"us.anthropic.claude-sonnet-4-6":                                              false,
	}
	for id, want := range cases {
		if got := isApplicationProfileARN(id); got != want {
			t.Errorf("isApplicationProfileARN(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestAGeoPrefixIsRemovedOnce(t *testing.T) {
	cases := map[string]string{
		"us.amazon.nova-2-lite-v1:0": "amazon.nova-2-lite-v1:0",
		"us-gov.anthropic.claude-x":  "anthropic.claude-x",
		"amazon.nova-2-lite-v1:0":    "amazon.nova-2-lite-v1:0",
	}
	for id, want := range cases {
		if got := withoutGeoPrefix(id); got != want {
			t.Errorf("withoutGeoPrefix(%q) = %q, want %q", id, got, want)
		}
	}
}

func profile(id string, arns ...string) types.InferenceProfileSummary {
	models := make([]types.InferenceProfileModel, len(arns))
	for i, a := range arns {
		models[i] = types.InferenceProfileModel{ModelArn: aws.String(a)}
	}
	return types.InferenceProfileSummary{InferenceProfileId: aws.String(id), Models: models}
}

func TestBaseModelIDFor(t *testing.T) {
	const (
		novaUSEast1 = "arn:aws:bedrock:us-east-1::foundation-model/amazon.nova-2-lite-v1:0"
		novaUSEast2 = "arn:aws:bedrock:us-east-2::foundation-model/amazon.nova-2-lite-v1:0"
		novaUSWest2 = "arn:aws:bedrock:us-west-2::foundation-model/amazon.nova-2-lite-v1:0"

		opusNoRegion = "arn:aws:bedrock:::foundation-model/anthropic.claude-opus-4-6-v1"
		opusUSEast2  = "arn:aws:bedrock:us-east-2::foundation-model/anthropic.claude-opus-4-6-v1"
		opusUSEast1  = "arn:aws:bedrock:us-east-1::foundation-model/anthropic.claude-opus-4-6-v1"
		opusUSWest2  = "arn:aws:bedrock:us-west-2::foundation-model/anthropic.claude-opus-4-6-v1"
	)
	novaSystem := profile("us.amazon.nova-2-lite-v1:0", novaUSEast1, novaUSEast2, novaUSWest2)
	cases := []struct {
		name   string
		arns   []string
		system []types.InferenceProfileSummary
		want   string
		warns  bool
	}{
		{"one region is the foundation model", []string{novaUSEast1}, []types.InferenceProfileSummary{novaSystem}, "amazon.nova-2-lite-v1:0", false},
		{"many regions are the matching system profile", []string{novaUSWest2, novaUSEast1, novaUSEast2}, []types.InferenceProfileSummary{
			profile("eu.amazon.nova-2-lite-v1:0", "arn:aws:bedrock:eu-west-1::foundation-model/amazon.nova-2-lite-v1:0"),
			novaSystem,
		}, "us.amazon.nova-2-lite-v1:0", false},
		{"a global profile is not the geo profile", []string{opusNoRegion, opusUSEast2}, []types.InferenceProfileSummary{
			profile("us.anthropic.claude-opus-4-6-v1", opusUSEast1, opusUSEast2, opusUSWest2),
			profile("global.anthropic.claude-opus-4-6-v1", opusNoRegion, opusUSEast2),
		}, "global.anthropic.claude-opus-4-6-v1", false},
		{"no matching system profile falls back to the foundation model", []string{novaUSEast1, novaUSEast2}, []types.InferenceProfileSummary{novaSystem}, "amazon.nova-2-lite-v1:0", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			ctx := log.WithLogger(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
			if got := baseModelIDFor(ctx, "arn", tc.arns, tc.system); got != tc.want {
				t.Errorf("baseModelIDFor = %q, want %q", got, tc.want)
			}
			if got := strings.Contains(logs.String(), "no system inference profile"); got != tc.warns {
				t.Errorf("warning logged = %v, want %v", got, tc.warns)
			}
		})
	}
}
