// Package provider holds the interface a model provider implements and the
// registry that the datastore, remote store, and GraphQL layers call.
package provider

import (
	"context"
	"net/http"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
)

// ProviderConfig is the credentials and endpoint settings of one provider,
// as the provider_config row holds them.
type ProviderConfig interface {
	// Validate rejects a configuration that cannot reach the provider's API.
	Validate() error
}

// EndpointConfig is a provider config that names the endpoint its provider
// calls, such as an OpenAI-compatible URL. The registry gives it the client
// that UseEndpointClient set, to make every request to that endpoint.
type EndpointConfig interface {
	ProviderConfig
	UseHTTPClient(client *http.Client)
}

// ProviderModel is one model a provider serves, as the provider's API lists
// it. Provider.ListModels and EmbeddingProvider.ListEmbeddingModels return
// it; the registry applies the catalog to it and returns a ListedModel.
type ProviderModel struct {
	// ID is what ProfileConfig.Model holds for this model.
	ID string

	// CatalogID is the ID that the catalog row is looked up by. Empty means ID.
	CatalogID string

	// DisplayName is the prefill for a profile name.
	DisplayName string

	// SupportedParameters is the subset the API reports for this model.
	// Nil when the API reports nothing; the provider list then applies.
	SupportedParameters []model.Parameter

	// Bounds are limits the API reports. Nil when it reports none.
	Bounds map[model.Parameter]catalog.Bounds

	// ThinkingTypes are the values thinkingType accepts on this model, by
	// the API and the provider's own rules. They win over the catalog row.
	// Nil when the provider does not say; the catalog row then applies.
	ThinkingTypes []model.ThinkingType
	// ThinkingDisplays are the values thinkingDisplay accepts on this
	// model. Nil when the provider does not say.
	ThinkingDisplays []model.ThinkingDisplay

	// Defaults are values the API documents as the default it applies
	// when a request omits the parameter. Only temperature, topP, and
	// topK are read. Model is left empty.
	Defaults model.ProfileConfig
}

// ListedModel is one model of a listing with the catalog applied. The
// registry builds it from a ProviderModel and the model's catalog row, and
// the GraphQL ListedModel type is its picture. A model with no catalog row
// has the row's zero values.
type ListedModel struct {
	ID          string
	DisplayName string
	// Role is the role of the listing: chat or embedding.
	Role catalog.Role

	// SupportedParameters is the API list or the provider list, less the
	// parameters the catalog row drops. Nil for an embedding model.
	SupportedParameters []model.Parameter
	// RequiredParameters are parameters a profile on this model must set.
	RequiredParameters []model.Parameter
	// Bounds hold the catalog bounds with the API bounds applied over
	// them, for the supported parameters only. Nil when no bound is known.
	Bounds map[model.Parameter]catalog.Bounds
	// ReasoningEfforts are the values reasoningEffort accepts. Nil says
	// nothing is known; an empty non-nil slice says none.
	ReasoningEfforts []model.ReasoningEffort
	// ThinkingTypes are the values thinkingType accepts. Nil says nothing
	// is known; an empty non-nil slice says none.
	ThinkingTypes []model.ThinkingType
	// ThinkingDisplays are the values thinkingDisplay accepts. Nil says
	// nothing is known; an empty non-nil slice says none.
	ThinkingDisplays []model.ThinkingDisplay
	// Defaults are the API's documented default values; see ProviderModel.
	Defaults model.ProfileConfig

	Flagship bool
	// Dimensions is the vector size an embedding model produces when the
	// request names none. Zero when unknown or for a chat model.
	Dimensions int
}

// Provider is what one provider package implements. PC is the pointer to
// its provider config struct, for example *anthropic.ModelProviderConfig.
// Validate is declared on that pointer, so PC satisfies ProviderConfig.
type Provider[PC ProviderConfig] interface {
	Type() model.ProviderType

	// SupportedParameters lists the parameters a profile of this provider
	// may set. The registry rejects any other.
	SupportedParameters() []model.Parameter

	// SecretFields lists the JSON paths in PC that hold secrets, such as
	// "apiKey" or "gemini.apiKey".
	SecretFields() []string

	// ValidateProfile applies the provider's rules beyond the
	// supported-parameter check: required parameters and accepted
	// ReasoningEffort values.
	ValidateProfile(profile *model.ProfileConfig) error

	NewModel(ctx context.Context, conf PC, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error)
	ListModels(ctx context.Context, conf PC) ([]ProviderModel, error)
}

// EmbeddingProvider is what a provider package that serves embedding models
// implements, in addition to Provider.
type EmbeddingProvider[PC ProviderConfig] interface {
	Type() model.ProviderType

	// SupportedEmbeddingParameters are the optional embedding parameters
	// every model of this provider accepts. dimensions and sendDimensions
	// are accepted by every provider and are not listed.
	SupportedEmbeddingParameters() []model.EmbeddingParameter

	// NewEmbedder validates the profile and returns an embedder over it.
	NewEmbedder(ctx context.Context, conf PC, profile *model.EmbeddingProfileConfig) (model.Embedder, error)
	ListEmbeddingModels(ctx context.Context, conf PC) ([]ProviderModel, error)
}
