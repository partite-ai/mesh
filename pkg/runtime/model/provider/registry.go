package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

var (
	ErrUnknownProviderType  = errors.New("unknown model provider type")
	ErrNoEmbeddingProvider  = errors.New("model provider type serves no embedding model")
	ErrUnsupportedParameter = errors.New("unsupported parameter")
	ErrEmptyProviderConfig  = errors.New("provider config is empty")
)

// A providerEntry erases the config type of one registered provider.
type providerEntry struct {
	supported       []model.Parameter
	secrets         []string
	validateProfile func(*model.ProfileConfig) error
	validateConfig  func(json.RawMessage) error
	newModel        func(context.Context, json.RawMessage, *model.ProfileConfig) (model.Model, error)
	listModels      func(context.Context, json.RawMessage) ([]ModelInfo, error)
}

type embeddingEntry struct {
	newEmbedder         func(context.Context, json.RawMessage, *model.EmbeddingProfileConfig) (model.Embedder, error)
	listEmbeddingModels func(context.Context, json.RawMessage) ([]ModelInfo, error)
}

// A Registry holds the registered providers. Default is the one the binary
// uses; tests make their own.
type Registry struct {
	mu        sync.RWMutex
	providers map[model.ProviderType]*providerEntry
	embedders map[model.ProviderType]*embeddingEntry
}

func NewRegistry() *Registry {
	return &Registry{
		providers: map[model.ProviderType]*providerEntry{},
		embedders: map[model.ProviderType]*embeddingEntry{},
	}
}

var Default = NewRegistry()

// decode reads one provider_config row into PC. PC is a pointer type and
// conf starts nil; json.Unmarshal allocates the struct behind it. JSON null
// would leave it nil, so empty input is rejected first.
func decode[PC ProviderConfig](raw json.RawMessage) (PC, error) {
	var conf PC
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return conf, ErrEmptyProviderConfig
	}
	if err := json.Unmarshal(raw, &conf); err != nil {
		return conf, fmt.Errorf("read provider config: %w", err)
	}
	return conf, nil
}

// RegisterIn adds a provider to a registry. It panics on a duplicate type.
func RegisterIn[PC ProviderConfig](r *Registry, p Provider[PC]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := p.Type()
	if _, registered := r.providers[t]; registered {
		panic(fmt.Sprintf("model provider type %s registered twice", t))
	}
	r.providers[t] = &providerEntry{
		supported:       p.SupportedParameters(),
		secrets:         p.SecretFields(),
		validateProfile: p.ValidateProfile,
		validateConfig: func(raw json.RawMessage) error {
			conf, err := decode[PC](raw)
			if err != nil {
				return err
			}
			return conf.Validate()
		},
		newModel: func(ctx context.Context, raw json.RawMessage, profile *model.ProfileConfig) (model.Model, error) {
			conf, err := decode[PC](raw)
			if err != nil {
				return nil, err
			}
			return p.NewModel(ctx, conf, profile)
		},
		listModels: func(ctx context.Context, raw json.RawMessage) ([]ModelInfo, error) {
			conf, err := decode[PC](raw)
			if err != nil {
				return nil, err
			}
			return p.ListModels(ctx, conf)
		},
	}
}

// RegisterEmbeddingIn adds an embedding provider. The provider of the same
// type must be registered first. It panics on a duplicate.
func RegisterEmbeddingIn[PC ProviderConfig](r *Registry, p EmbeddingProvider[PC]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	t := p.Type()
	if _, registered := r.providers[t]; !registered {
		panic(fmt.Sprintf("embedding provider %s registered before its provider", t))
	}
	if _, registered := r.embedders[t]; registered {
		panic(fmt.Sprintf("embedding provider %s registered twice", t))
	}
	r.embedders[t] = &embeddingEntry{
		newEmbedder: func(ctx context.Context, raw json.RawMessage, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
			conf, err := decode[PC](raw)
			if err != nil {
				return nil, err
			}
			return p.NewEmbedder(ctx, conf, profile)
		},
		listEmbeddingModels: func(ctx context.Context, raw json.RawMessage) ([]ModelInfo, error) {
			conf, err := decode[PC](raw)
			if err != nil {
				return nil, err
			}
			return p.ListEmbeddingModels(ctx, conf)
		},
	}
}

func (r *Registry) entry(t model.ProviderType) (*providerEntry, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.providers[t]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownProviderType, t)
	}
	return entry, nil
}

func (r *Registry) Types() []model.ProviderType {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]model.ProviderType, 0, len(r.providers))
	for t := range r.providers {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}

func (r *Registry) SupportedParameters(t model.ProviderType) ([]model.Parameter, error) {
	entry, err := r.entry(t)
	if err != nil {
		return nil, err
	}
	return entry.supported, nil
}

func (r *Registry) SecretFields(t model.ProviderType) ([]string, error) {
	entry, err := r.entry(t)
	if err != nil {
		return nil, err
	}
	return entry.secrets, nil
}

func (r *Registry) ValidateProviderConfig(t model.ProviderType, raw json.RawMessage) error {
	entry, err := r.entry(t)
	if err != nil {
		return err
	}
	if err := entry.validateConfig(raw); err != nil {
		return fmt.Errorf("provider type %s: %w", t, err)
	}
	return nil
}

// ValidateProfileConfig rejects a parameter the provider does not accept,
// then applies the vendor's own rules.
func (r *Registry) ValidateProfileConfig(t model.ProviderType, profile *model.ProfileConfig) error {
	entry, err := r.entry(t)
	if err != nil {
		return err
	}
	for _, p := range profile.SetParameters() {
		if !slices.Contains(entry.supported, p) {
			return fmt.Errorf("provider type %s does not accept parameter %s%w", t, p, hidden{ErrUnsupportedParameter})
		}
	}
	return entry.validateProfile(profile)
}

// hidden wraps a sentinel so errors.Is matches while the message stays clean.
type hidden struct{ error }

func (h hidden) Error() string { return "" }
func (h hidden) Unwrap() error { return h.error }

// NewModel validates both configs, builds the vendor model, and wraps it so
// every request records its configuration in the trace.
func (r *Registry) NewModel(ctx context.Context, t model.ProviderType, raw json.RawMessage, profile *model.ProfileConfig) (model.Model, error) {
	entry, err := r.entry(t)
	if err != nil {
		return nil, err
	}
	if err := r.ValidateProviderConfig(t, raw); err != nil {
		return nil, err
	}
	if err := r.ValidateProfileConfig(t, profile); err != nil {
		return nil, err
	}
	inner, err := entry.newModel(ctx, raw, profile)
	if err != nil {
		return nil, err
	}
	return &traced{typ: t, profile: profile, inner: inner}, nil
}

func (r *Registry) ListModels(ctx context.Context, t model.ProviderType, raw json.RawMessage) ([]ModelInfo, error) {
	entry, err := r.entry(t)
	if err != nil {
		return nil, err
	}
	return entry.listModels(ctx, raw)
}

func (r *Registry) SupportsEmbeddings(t model.ProviderType) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.embedders[t]
	return ok
}

func (r *Registry) embedding(t model.ProviderType) (*embeddingEntry, error) {
	if _, err := r.entry(t); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.embedders[t]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNoEmbeddingProvider, t)
	}
	return entry, nil
}

func (r *Registry) NewEmbedder(ctx context.Context, t model.ProviderType, raw json.RawMessage, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	entry, err := r.embedding(t)
	if err != nil {
		return nil, err
	}
	if err := r.ValidateProviderConfig(t, raw); err != nil {
		return nil, err
	}
	return entry.newEmbedder(ctx, raw, profile)
}

func (r *Registry) ListEmbeddingModels(ctx context.Context, t model.ProviderType, raw json.RawMessage) ([]ModelInfo, error) {
	entry, err := r.embedding(t)
	if err != nil {
		return nil, err
	}
	return entry.listEmbeddingModels(ctx, raw)
}

// Package-level functions act on Default.

func Register[PC ProviderConfig](p Provider[PC])                   { RegisterIn(Default, p) }
func RegisterEmbedding[PC ProviderConfig](p EmbeddingProvider[PC]) { RegisterEmbeddingIn(Default, p) }
func Types() []model.ProviderType                                  { return Default.Types() }
func SupportedParameters(t model.ProviderType) ([]model.Parameter, error) {
	return Default.SupportedParameters(t)
}
func SecretFields(t model.ProviderType) ([]string, error) { return Default.SecretFields(t) }
func ValidateProviderConfig(t model.ProviderType, raw json.RawMessage) error {
	return Default.ValidateProviderConfig(t, raw)
}
func ValidateProfileConfig(t model.ProviderType, profile *model.ProfileConfig) error {
	return Default.ValidateProfileConfig(t, profile)
}
func NewModel(ctx context.Context, t model.ProviderType, raw json.RawMessage, profile *model.ProfileConfig) (model.Model, error) {
	return Default.NewModel(ctx, t, raw, profile)
}
func ListModels(ctx context.Context, t model.ProviderType, raw json.RawMessage) ([]ModelInfo, error) {
	return Default.ListModels(ctx, t, raw)
}
func SupportsEmbeddings(t model.ProviderType) bool { return Default.SupportsEmbeddings(t) }
func NewEmbedder(ctx context.Context, t model.ProviderType, raw json.RawMessage, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return Default.NewEmbedder(ctx, t, raw, profile)
}
func ListEmbeddingModels(ctx context.Context, t model.ProviderType, raw json.RawMessage) ([]ModelInfo, error) {
	return Default.ListEmbeddingModels(ctx, t, raw)
}
