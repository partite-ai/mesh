package graph

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/partite-ai/mesh/pkg/graph/model"
	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/bedrock"
	"github.com/partite-ai/mesh/pkg/runtime/model/cerebras"
	"github.com/partite-ai/mesh/pkg/runtime/model/fireworks"
	"github.com/partite-ai/mesh/pkg/runtime/model/google"
	"github.com/partite-ai/mesh/pkg/runtime/model/openai"
	"github.com/partite-ai/mesh/pkg/runtime/model/openaicompatible"
)

// A providerAdapter maps one provider type's config between the GraphQL
// shapes and the stored JSON. It does no validation; the registry does.
type providerAdapter interface {
	providerType() rtmodel.ProviderType
	graphQLType() model.ModelProviderType

	// hasInput reports whether this provider type's member of the input is
	// set.
	hasInput(in *model.ModelProviderConfigInput) bool
	// providerConfigFromInput reads this provider type's member of the
	// input.
	// It returns an error when the member is absent.
	providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error)
	// providerConfigToGraphQL describes a stored config. Its secrets are stored
	// apart; secretSet says which of them are set.
	providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error)
}

var providerAdapters = []providerAdapter{
	anthropicAdapter{},
	openAIAdapter{},
	googleAdapter{},
	openAICompatibleAdapter{},
	fireworksAdapter{},
	cerebrasAdapter{},
	bedrockAdapter{},
}

func adapterFor(t rtmodel.ProviderType) (providerAdapter, error) {
	for _, a := range providerAdapters {
		if a.providerType() == t {
			return a, nil
		}
	}
	return nil, fmt.Errorf("no GraphQL adapter for model provider type %s", t)
}

// graphQLProviderType maps a stored type to the API enum.
func graphQLProviderType(t rtmodel.ProviderType) (model.ModelProviderType, error) {
	a, err := adapterFor(t)
	if err != nil {
		return "", err
	}
	return a.graphQLType(), nil
}

func adapterForGraphQL(t model.ModelProviderType) (providerAdapter, error) {
	for _, a := range providerAdapters {
		if a.graphQLType() == t {
			return a, nil
		}
	}
	return nil, fmt.Errorf("unknown model provider type %s", t)
}

// setProviderConfigMembers counts the members of the input that are set,
// one per registered adapter. gqlgen generates the providerConfig field as
// *ModelProviderConfigInput, so callers pass the field itself; a nil input
// counts as no members.
func setProviderConfigMembers(in *model.ModelProviderConfigInput) int {
	if in == nil {
		return 0
	}
	n := 0
	for _, a := range providerAdapters {
		if a.hasInput(in) {
			n++
		}
	}
	return n
}

func encodeProviderConfig(conf any) (json.RawMessage, error) {
	out, err := json.Marshal(conf)
	if err != nil {
		return nil, fmt.Errorf("write provider config: %w", err)
	}
	return out, nil
}

func decodeProviderConfig[T any](raw json.RawMessage, what string) (*T, error) {
	var conf T
	if err := json.Unmarshal(raw, &conf); err != nil {
		return nil, fmt.Errorf("read %s provider config: %w", what, err)
	}
	return &conf, nil
}

type anthropicAdapter struct{}

func (anthropicAdapter) providerType() rtmodel.ProviderType { return rtmodel.ProviderTypeAnthropic }
func (anthropicAdapter) graphQLType() model.ModelProviderType {
	return model.ModelProviderTypeAnthropic
}

func (anthropicAdapter) hasInput(in *model.ModelProviderConfigInput) bool {
	return in.Anthropic.IsSet() && in.Anthropic.Value() != nil
}

func (a anthropicAdapter) providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error) {
	if !a.hasInput(in) {
		return nil, errors.New("an Anthropic provider needs providerConfig.anthropic")
	}
	return encodeProviderConfig(&anthropic.ModelProviderConfig{ApiKey: in.Anthropic.Value().APIKey})
}

func (anthropicAdapter) providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error) {
	if _, err := decodeProviderConfig[anthropic.ModelProviderConfig](raw, "anthropic"); err != nil {
		return nil, err
	}
	return &model.ModelProviderConfigAnthropic{APIKeySet: secretSet("apiKey")}, nil
}

type openAIAdapter struct{}

func (openAIAdapter) providerType() rtmodel.ProviderType   { return rtmodel.ProviderTypeOpenAI }
func (openAIAdapter) graphQLType() model.ModelProviderType { return model.ModelProviderTypeOpenAi }

func (openAIAdapter) hasInput(in *model.ModelProviderConfigInput) bool {
	return in.OpenAi.IsSet() && in.OpenAi.Value() != nil
}

func (a openAIAdapter) providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error) {
	if !a.hasInput(in) {
		return nil, errors.New("an OpenAI provider needs providerConfig.openAI")
	}
	return encodeProviderConfig(&openai.ModelProviderConfig{ApiKey: in.OpenAi.Value().APIKey})
}

func (openAIAdapter) providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error) {
	if _, err := decodeProviderConfig[openai.ModelProviderConfig](raw, "openai"); err != nil {
		return nil, err
	}
	return &model.ModelProviderConfigOpenAi{APIKeySet: secretSet("apiKey")}, nil
}

type googleAdapter struct{}

func (googleAdapter) providerType() rtmodel.ProviderType { return rtmodel.ProviderTypeGoogleGenAI }
func (googleAdapter) graphQLType() model.ModelProviderType {
	return model.ModelProviderTypeGoogleGenAi
}

// providerConfigFromInput maps both members. Which of them is set, and that
// exactly one is, is checked by google.ModelProviderConfig.Validate.
func (googleAdapter) hasInput(in *model.ModelProviderConfigInput) bool {
	return in.GoogleGenAi.IsSet() && in.GoogleGenAi.Value() != nil
}

func (a googleAdapter) providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error) {
	if !a.hasInput(in) {
		return nil, errors.New("a Google provider needs providerConfig.googleGenAI")
	}
	googleInput := in.GoogleGenAi.Value()
	conf := &google.ModelProviderConfig{}
	if g := googleInput.Gemini.Value(); g != nil {
		conf.Gemini = &google.GeminiApiConfig{ApiKey: g.APIKey}
	}
	if v := googleInput.Vertex.Value(); v != nil {
		conf.Vertex = &google.VertexConfig{
			ProjectID:         v.ProjectID,
			Location:          v.Location,
			ServiceAccountKey: v.ServiceAccountKey,
		}
	}
	return encodeProviderConfig(conf)
}

func (googleAdapter) providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error) {
	conf, err := decodeProviderConfig[google.ModelProviderConfig](raw, "google")
	if err != nil {
		return nil, err
	}
	out := &model.ModelProviderConfigGoogleGenAi{}
	if conf.Gemini != nil {
		out.Gemini = &model.ModelProviderConfigGoogleGenAIGeminiAPI{APIKeySet: secretSet("gemini.apiKey")}
	}
	if conf.Vertex != nil {
		out.Vertex = &model.ModelProviderConfigGoogleGenAIVertex{
			ProjectID:            conf.Vertex.ProjectID,
			Location:             conf.Vertex.Location,
			ServiceAccountKeySet: secretSet("vertex.serviceAccountKey"),
		}
	}
	return out, nil
}

type openAICompatibleAdapter struct{}

func (openAICompatibleAdapter) providerType() rtmodel.ProviderType {
	return rtmodel.ProviderTypeOpenAICompatible
}
func (openAICompatibleAdapter) graphQLType() model.ModelProviderType {
	return model.ModelProviderTypeOpenAiCompatible
}

func (openAICompatibleAdapter) hasInput(in *model.ModelProviderConfigInput) bool {
	return in.OpenAICompatible.IsSet() && in.OpenAICompatible.Value() != nil
}

func (a openAICompatibleAdapter) providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error) {
	if !a.hasInput(in) {
		return nil, errors.New("an OpenAI Compatible provider needs providerConfig.openAICompatible")
	}
	compatibleInput := in.OpenAICompatible.Value()
	return encodeProviderConfig(&openaicompatible.ModelProviderConfig{
		URL:      compatibleInput.URL,
		ApiToken: OptOfOmittable(compatibleInput.APIToken),
	})
}

func (openAICompatibleAdapter) providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error) {
	conf, err := decodeProviderConfig[openaicompatible.ModelProviderConfig](raw, "openai compatible")
	if err != nil {
		return nil, err
	}
	return &model.ModelProviderConfigOpenAICompatible{
		URL:         conf.URL,
		APITokenSet: secretSet("apiToken"),
	}, nil
}

type fireworksAdapter struct{}

func (fireworksAdapter) providerType() rtmodel.ProviderType { return rtmodel.ProviderTypeFireworks }
func (fireworksAdapter) graphQLType() model.ModelProviderType {
	return model.ModelProviderTypeFireworks
}

func (fireworksAdapter) hasInput(in *model.ModelProviderConfigInput) bool {
	return in.Fireworks.IsSet() && in.Fireworks.Value() != nil
}

func (a fireworksAdapter) providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error) {
	if !a.hasInput(in) {
		return nil, errors.New("a Fireworks provider needs providerConfig.fireworks")
	}
	fireworksInput := in.Fireworks.Value()
	conf := &fireworks.ModelProviderConfig{ApiKey: fireworksInput.APIKey}
	if fireworksInput.AccountID.IsSet() && fireworksInput.AccountID.Value() != nil {
		conf.AccountID = *fireworksInput.AccountID.Value()
	}
	return encodeProviderConfig(conf)
}

func (fireworksAdapter) providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error) {
	conf, err := decodeProviderConfig[fireworks.ModelProviderConfig](raw, "fireworks")
	if err != nil {
		return nil, err
	}
	out := &model.ModelProviderConfigFireworks{APIKeySet: secretSet("apiKey")}
	if conf.AccountID != "" {
		out.AccountID = &conf.AccountID
	}
	return out, nil
}

type cerebrasAdapter struct{}

func (cerebrasAdapter) providerType() rtmodel.ProviderType   { return rtmodel.ProviderTypeCerebras }
func (cerebrasAdapter) graphQLType() model.ModelProviderType { return model.ModelProviderTypeCerebras }

func (cerebrasAdapter) hasInput(in *model.ModelProviderConfigInput) bool {
	return in.Cerebras.IsSet() && in.Cerebras.Value() != nil
}

func (a cerebrasAdapter) providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error) {
	if !a.hasInput(in) {
		return nil, errors.New("a Cerebras provider needs providerConfig.cerebras")
	}
	return encodeProviderConfig(&cerebras.ModelProviderConfig{ApiKey: in.Cerebras.Value().APIKey})
}

func (cerebrasAdapter) providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error) {
	if _, err := decodeProviderConfig[cerebras.ModelProviderConfig](raw, "cerebras"); err != nil {
		return nil, err
	}
	return &model.ModelProviderConfigCerebras{APIKeySet: secretSet("apiKey")}, nil
}

type bedrockAdapter struct{}

func (bedrockAdapter) providerType() rtmodel.ProviderType   { return rtmodel.ProviderTypeBedrock }
func (bedrockAdapter) graphQLType() model.ModelProviderType { return model.ModelProviderTypeBedrock }

func (bedrockAdapter) hasInput(in *model.ModelProviderConfigInput) bool {
	return in.Bedrock.IsSet() && in.Bedrock.Value() != nil
}

// providerConfigFromInput maps both credential members. Which of them is set,
// and that exactly one is, is checked by bedrock.ModelProviderConfig.Validate.
func (a bedrockAdapter) providerConfigFromInput(in *model.ModelProviderConfigInput) (json.RawMessage, error) {
	if !a.hasInput(in) {
		return nil, errors.New("an Amazon Bedrock provider needs providerConfig.bedrock")
	}
	bedrockInput := in.Bedrock.Value()
	conf := &bedrock.ModelProviderConfig{Region: bedrockInput.Region}
	if k := bedrockInput.APIKey.Value(); k != nil {
		conf.APIKey = k.APIKey
	}
	if s := bedrockInput.StaticKeys.Value(); s != nil {
		conf.StaticKeys = &bedrock.StaticKeysConfig{AccessKeyID: s.AccessKeyID, SecretAccessKey: s.SecretAccessKey}
	}
	return encodeProviderConfig(conf)
}

// A stored config holds no secrets, so a config without staticKeys uses an
// API key.
func (bedrockAdapter) providerConfigToGraphQL(raw json.RawMessage, secretSet func(field string) bool) (model.ModelProviderConfig, error) {
	conf, err := decodeProviderConfig[bedrock.ModelProviderConfig](raw, "bedrock")
	if err != nil {
		return nil, err
	}
	out := &model.ModelProviderConfigBedrock{Region: conf.Region}
	if conf.StaticKeys != nil {
		out.StaticKeys = &model.ModelProviderConfigBedrockStaticKeys{
			AccessKeyID:        conf.StaticKeys.AccessKeyID,
			SecretAccessKeySet: secretSet("staticKeys.secretAccessKey"),
		}
	} else {
		out.APIKey = &model.ModelProviderConfigBedrockAPIKey{APIKeySet: secretSet("apiKey")}
	}
	return out, nil
}
