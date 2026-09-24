// Package provider holds the interface a model vendor implements and the
// registry that the datastore, remote store, and GraphQL layers call.
package provider

import (
	"context"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

// ProviderConfig is the credentials and endpoint settings of one provider,
// as the provider_config row holds them.
type ProviderConfig interface {
	// Validate rejects a configuration that cannot reach the vendor.
	Validate() error
}

// ModelInfo is one model a provider serves, as the vendor lists it.
type ModelInfo struct {
	// ID is what ProfileConfig.Model holds for this model.
	ID string

	// DisplayName is the prefill for a profile name.
	DisplayName string

	// SupportedParameters is the subset this model accepts. Nil means the
	// same as the provider. It is informational; validation uses the
	// provider list.
	SupportedParameters []model.Parameter

	// Defaults are vendor-suggested prefill values. Model is left empty.
	Defaults model.ProfileConfig
}

// Provider is what one vendor implements. PC is the pointer to its provider
// config struct, for example *anthropic.ModelProviderConfig. Validate is
// declared on that pointer, so PC satisfies ProviderConfig.
type Provider[PC ProviderConfig] interface {
	Type() model.ProviderType

	// SupportedParameters lists the parameters a profile of this provider
	// may set. The registry rejects any other.
	SupportedParameters() []model.Parameter

	// SecretFields lists the JSON paths in PC that hold secrets, such as
	// "apiKey" or "vertex.serviceAccountKey".
	SecretFields() []string

	// ValidateProfile applies vendor rules beyond the supported-parameter
	// check: required parameters and accepted ReasoningEffort values.
	ValidateProfile(profile *model.ProfileConfig) error

	NewModel(ctx context.Context, provider PC, profile *model.ProfileConfig) (model.Model, error)
	ListModels(ctx context.Context, provider PC) ([]ModelInfo, error)
}

// EmbeddingProvider is what a vendor that serves embedding models implements,
// in addition to Provider.
type EmbeddingProvider[PC ProviderConfig] interface {
	Type() model.ProviderType

	// NewEmbedder validates the profile and returns an embedder over it.
	NewEmbedder(ctx context.Context, provider PC, profile *model.EmbeddingProfileConfig) (model.Embedder, error)
	ListEmbeddingModels(ctx context.Context, provider PC) ([]ModelInfo, error)
}
