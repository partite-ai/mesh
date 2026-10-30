package bedrock

import (
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"

	"github.com/partite-ai/mesh/pkg/log"
)

// GeoPrefixes lists the prefixes of system inference profile IDs.
var GeoPrefixes = []string{"us.", "global.", "eu.", "apac.", "jp.", "au.", "us-gov."}

var (
	claudePattern  = regexp.MustCompile(`(^|\.)anthropic\.claude`)
	versionPattern = regexp.MustCompile(`-v\d+(:\d+)?$`)
)

// IsClaude reports whether a foundation model ID or a system profile ID names
// a Claude model. It accepts any geo prefix, also one not in GeoPrefixes.
func IsClaude(id string) bool {
	return claudePattern.MatchString(id)
}

type family int

const (
	familyConverse family = iota
	familyClaude
	familyTitanEmbedV2
	familyCohereEmbedV3
	familyCohereEmbedV4
)

// familyOf finds the API family of a foundation model ID or a system profile ID.
func familyOf(id string) family {
	if IsClaude(id) {
		return familyClaude
	}
	base := withoutGeoPrefix(id)
	switch {
	case strings.HasPrefix(base, "amazon.titan-embed-text-v2"):
		return familyTitanEmbedV2
	case strings.HasPrefix(base, "cohere.embed-english-v3"), strings.HasPrefix(base, "cohere.embed-multilingual-v3"):
		return familyCohereEmbedV3
	case strings.HasPrefix(base, "cohere.embed-v4"):
		return familyCohereEmbedV4
	}
	return familyConverse
}

func (f family) embeds() bool {
	return f == familyTitanEmbedV2 || f == familyCohereEmbedV3 || f == familyCohereEmbedV4
}

// anthropicModelID turns a Claude model ID of Amazon Bedrock into the model ID
// of the Anthropic API. It removes the vendor prefix, with any geo prefix, and
// the version suffix.
func anthropicModelID(id string) string {
	if _, rest, ok := strings.Cut(id, "anthropic."); ok {
		id = rest
	}
	return versionPattern.ReplaceAllString(id, "")
}

// withoutGeoPrefix removes one leading entry of GeoPrefixes.
func withoutGeoPrefix(id string) string {
	for _, prefix := range GeoPrefixes {
		if rest, ok := strings.CutPrefix(id, prefix); ok {
			return rest
		}
	}
	return id
}

func isApplicationProfileARN(id string) bool {
	return strings.HasPrefix(id, "arn:aws") && strings.Contains(id, ":application-inference-profile/")
}

func isARN(id string) bool {
	return strings.HasPrefix(id, "arn:")
}

func foundationModelID(modelARN string) string {
	_, id, _ := strings.Cut(modelARN, "foundation-model/")
	return id
}

// baseModelIDFor finds the base model ID of an application profile from the
// model ARNs it copies. One ARN names a foundation model. Many ARNs name the system
// profile that has the same set of ARNs. If no system profile has this set,
// the ID of the first foundation model is the answer, and baseModelIDFor logs
// a warning.
func baseModelIDFor(ctx context.Context, profileARN string, arns []string, system []types.InferenceProfileSummary) string {
	if len(arns) == 1 {
		return foundationModelID(arns[0])
	}
	want := sortedUnique(arns)
	for _, profile := range system {
		if slices.Equal(want, sortedUnique(modelARNs(profile.Models))) && profile.InferenceProfileId != nil {
			return *profile.InferenceProfileId
		}
	}
	log.Warn(ctx, "no system inference profile has the models of the application inference profile; the base model ID is the foundation model ID",
		"profileArn", profileARN, "modelArns", len(arns))
	return foundationModelID(arns[0])
}

func modelARNs(models []types.InferenceProfileModel) []string {
	var arns []string
	for _, model := range models {
		if model.ModelArn != nil {
			arns = append(arns, *model.ModelArn)
		}
	}
	return arns
}

func sortedUnique(values []string) []string {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return slices.Compact(sorted)
}
