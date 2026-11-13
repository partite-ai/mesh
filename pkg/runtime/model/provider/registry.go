package provider

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
	"github.com/partite-ai/mesh/pkg/serializable"
)

var (
	ErrUnknownProviderType  = errors.New("unknown model provider type")
	ErrNoEmbeddingProvider  = errors.New("model provider type serves no embedding model")
	ErrUnsupportedParameter = errors.New("unsupported parameter")
	ErrEmptyProviderConfig  = errors.New("provider config is empty")

	// ErrNoModelListing marks a 404 from a server that has no models route,
	// when the protocol makes that route optional. The provider keeps the
	// API's text but not the HTTP status, so ProbeCredentials returns
	// ErrProbeUnverified and not ErrCredentialsRejected.
	ErrNoModelListing = errors.New("the server serves no model listing")

	ErrProbeFailed = errors.New("the provider rejected the profile")

	// ErrProbeUnverified wraps the cause when the provider's API gave no answer
	// about the profile or the credentials. For a profile, that is no HTTP
	// status, a 408, a 429, a 5xx, or the end of probeTimeout. For
	// credentials, it is any error that is not a rejection.
	ErrProbeUnverified = errors.New("the probe could not verify the profile")

	ErrCredentialsRejected = errors.New("the provider refused the credentials")
)

// probeTimeout is how long ProbeModel, ProbeEmbedder, and ProbeCredentials
// wait for a rejection, not for a full answer. A rejection arrives in the
// first seconds. The bound leaves time for a queued request and for the SDK
// retries of a 429 or a 5xx. A reasoning profile can generate for minutes,
// and the probe does not wait for it. A test can shorten the variable.
var probeTimeout = 30 * time.Second

// listTimeout is how long ListModels and ListEmbeddingModels wait for a
// provider to list its models. A test can shorten the variable.
var listTimeout = 30 * time.Second

const probePrompt = "Reply with the word OK."

// A registeredProvider erases the config type of one registered provider.
type registeredProvider struct {
	supported       []model.Parameter
	validateProfile func(*model.ProfileConfig) error
	validateConfig  func(json.RawMessage) error
	newModel        func(context.Context, json.RawMessage, Secrets, *model.ProfileConfig, model.ModelOptions) (model.Model, error)
	listModels      func(context.Context, json.RawMessage, Secrets) ([]ProviderModel, error)
}

type registeredEmbedder struct {
	parameters          []model.EmbeddingParameter
	newEmbedder         func(context.Context, json.RawMessage, Secrets, *model.EmbeddingProfileConfig) (model.Embedder, error)
	listEmbeddingModels func(context.Context, json.RawMessage, Secrets) ([]ProviderModel, error)
}

// A Registry holds the registered providers. Default is the one the binary
// uses; tests make their own.
type Registry struct {
	mu        sync.RWMutex
	providers map[model.ProviderType]*registeredProvider
	embedders map[model.ProviderType]*registeredEmbedder

	// catalog is what UseCatalog set. The zero Table changes nothing.
	catalog        catalog.Table
	costProvider   model.CostProvider
	endpointClient *http.Client
}

func NewRegistry() *Registry {
	return &Registry{
		providers: map[model.ProviderType]*registeredProvider{},
		embedders: map[model.ProviderType]*registeredEmbedder{},
	}
}

var Default = NewRegistry()

// UseCatalog sets the catalog that listings and validation merge. Call
// it before the registry serves its first request. The zero Table is
// the default, and with it the merge changes nothing.
func (r *Registry) UseCatalog(t catalog.Table) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.catalog = t
}

// UseCostProvider changes the dependency for future models only.
// A nil interface disables pricing. The provider must be safe for concurrent use.
func (r *Registry) UseCostProvider(p model.CostProvider) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.costProvider = p
}

// UseEndpointClient sets the client for providers whose config names the
// endpoint they call. Whoever configures the provider chooses that endpoint,
// so a deployment shared by several users passes one that keeps requests
// away from internal addresses. Nil, the default, leaves each provider its
// own client. Call it before the registry serves its first request.
func (r *Registry) UseEndpointClient(client *http.Client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.endpointClient = client
}

func (r *Registry) table() catalog.Table {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.catalog
}

// ProviderRow returns the catalog's provider default row for t.
// It is the zero Entry when the catalog has no row for t, as in
// self-hosted mesh. Only the default row matches the empty id, so no
// prefix or exact row reaches the result.
func (r *Registry) ProviderRow(t model.ProviderType) (catalog.Entry, error) {
	if _, err := r.lookup(t); err != nil {
		return catalog.Entry{}, err
	}
	return r.table().Lookup(t, ""), nil
}

// decode reads one provider_config row into PC. PC is a pointer type and
// conf starts nil; json.Unmarshal allocates the struct behind it. JSON null
// would leave it nil, so empty input is rejected first. A config that names
// its endpoint gets r's endpoint client.
func decode[PC ProviderConfig](r *Registry, raw json.RawMessage) (PC, error) {
	var conf PC
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return conf, ErrEmptyProviderConfig
	}
	if err := json.Unmarshal(raw, &conf); err != nil {
		return conf, fmt.Errorf("read provider config: %w", err)
	}
	if endpoint, ok := any(conf).(EndpointConfig); ok {
		r.mu.RLock()
		client := r.endpointClient
		r.mu.RUnlock()
		if client != nil {
			endpoint.UseHTTPClient(client)
		}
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
	r.providers[t] = &registeredProvider{
		supported:       p.SupportedParameters(),
		validateProfile: p.ValidateProfile,
		validateConfig: func(raw json.RawMessage) error {
			conf, err := decode[PC](r, raw)
			if err != nil {
				return err
			}
			return conf.Validate()
		},
		newModel: func(ctx context.Context, raw json.RawMessage, secrets Secrets, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
			conf, err := decode[PC](r, raw)
			if err != nil {
				return nil, err
			}
			return p.NewModel(ctx, conf, secrets, profile, options)
		},
		listModels: func(ctx context.Context, raw json.RawMessage, secrets Secrets) ([]ProviderModel, error) {
			conf, err := decode[PC](r, raw)
			if err != nil {
				return nil, err
			}
			return p.ListModels(ctx, conf, secrets)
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
	r.embedders[t] = &registeredEmbedder{
		parameters: p.SupportedEmbeddingParameters(),
		newEmbedder: func(ctx context.Context, raw json.RawMessage, secrets Secrets, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
			conf, err := decode[PC](r, raw)
			if err != nil {
				return nil, err
			}
			return p.NewEmbedder(ctx, conf, secrets, profile)
		},
		listEmbeddingModels: func(ctx context.Context, raw json.RawMessage, secrets Secrets) ([]ProviderModel, error) {
			conf, err := decode[PC](r, raw)
			if err != nil {
				return nil, err
			}
			return p.ListEmbeddingModels(ctx, conf, secrets)
		},
	}
}

func (r *Registry) lookup(t model.ProviderType) (*registeredProvider, error) {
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
	entry, err := r.lookup(t)
	if err != nil {
		return nil, err
	}
	return entry.supported, nil
}

func (r *Registry) ValidateProviderConfig(t model.ProviderType, raw json.RawMessage) error {
	entry, err := r.lookup(t)
	if err != nil {
		return err
	}
	if err := entry.validateConfig(raw); err != nil {
		return fmt.Errorf("provider type %s: %w", t, err)
	}
	return nil
}

// ValidateProfileConfig rejects a parameter the provider does not accept,
// then applies the provider's own rules. The catalog takes no part: its
// rows shape the card, and the probe at save time and the provider at run
// time are the checks for what a row says about a model.
func (r *Registry) ValidateProfileConfig(t model.ProviderType, profile *model.ProfileConfig) error {
	entry, err := r.lookup(t)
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

// NewModel validates both configs, builds the provider's model, and wraps it so
// every request records its configuration in the trace.
func (r *Registry) NewModel(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.ProfileConfig) (model.Model, error) {
	entry, err := r.lookup(t)
	if err != nil {
		return nil, err
	}
	if err := r.ValidateProviderConfig(t, raw); err != nil {
		return nil, err
	}
	if err := r.ValidateProfileConfig(t, profile); err != nil {
		return nil, err
	}
	r.mu.RLock()
	options := model.ModelOptions{ProviderType: t, CostProvider: r.costProvider}
	r.mu.RUnlock()
	inner, err := entry.newModel(ctx, raw, secrets, profile, options)
	if err != nil {
		return nil, err
	}
	return &traced{typ: t, profile: profile, inner: inner}, nil
}

// ListModels returns the provider's chat models with the catalog applied.
func (r *Registry) ListModels(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets) ([]ListedModel, error) {
	entry, err := r.lookup(t)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	infos, err := entry.listModels(ctx, raw, secrets)
	if err != nil {
		return nil, err
	}
	return r.mergeListing(t, infos, catalog.RoleChat, entry.supported), nil
}

func (r *Registry) SupportsEmbeddings(t model.ProviderType) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.embedders[t]
	return ok
}

func (r *Registry) embedding(t model.ProviderType) (*registeredEmbedder, error) {
	if _, err := r.lookup(t); err != nil {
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

func (r *Registry) NewEmbedder(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	entry, err := r.embedding(t)
	if err != nil {
		return nil, err
	}
	if err := r.ValidateProviderConfig(t, raw); err != nil {
		return nil, err
	}
	return entry.newEmbedder(ctx, raw, secrets, profile)
}

// ListEmbeddingModels returns the provider's embedding models with the
// catalog applied.
func (r *Registry) ListEmbeddingModels(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets) ([]ListedModel, error) {
	entry, err := r.embedding(t)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	infos, err := entry.listEmbeddingModels(ctx, raw, secrets)
	if err != nil {
		return nil, err
	}
	return r.mergeListing(t, infos, catalog.RoleEmbedding, nil), nil
}

// SupportedEmbeddingParameters returns the optional embedding
// parameters that the embedding provider for t accepts.
func (r *Registry) SupportedEmbeddingParameters(t model.ProviderType) ([]model.EmbeddingParameter, error) {
	entry, err := r.embedding(t)
	if err != nil {
		return nil, err
	}
	return entry.parameters, nil
}

// mergeListing applies the catalog to every model a provider listing
// returned. role is the role of the listing. A model whose row names
// another role is left out.
func (r *Registry) mergeListing(t model.ProviderType, infos []ProviderModel, role catalog.Role, providerList []model.Parameter) []ListedModel {
	table := r.table()
	out := make([]ListedModel, 0, len(infos))
	for _, info := range infos {
		row := table.Lookup(t, cmp.Or(info.CatalogID, info.ID))
		if row.Role != "" && row.Role != role {
			continue
		}
		out = append(out, merge(info, row, role, providerList))
	}
	return out
}

// merge builds one ListedModel from what the provider's API reported and
// the model's catalog row.
func merge(info ProviderModel, row catalog.Entry, role catalog.Role, providerList []model.Parameter) ListedModel {
	out := ListedModel{
		ID:          info.ID,
		DisplayName: info.DisplayName,
		Role:        role,
		Defaults:    info.Defaults,
		Flagship:    row.Flagship,
		Dimensions:  row.Dimensions,
	}
	// An embedding model takes no model profile parameter, so the row's
	// required parameters and reasoning efforts apply to a chat model only.
	if role == catalog.RoleChat {
		out.RequiredParameters = row.RequiredParameters
		out.ReasoningEfforts = row.ReasoningEfforts
		// Every model matches its provider default row, so the provider's
		// per-model list wins over the row, as an API bound does.
		out.ThinkingTypes = firstNonNil(info.ThinkingTypes, row.ThinkingTypes)
		out.ThinkingDisplays = firstNonNil(info.ThinkingDisplays, row.ThinkingDisplays)
		supported := info.SupportedParameters
		if supported == nil {
			supported = providerList
		}
		out.SupportedParameters = slices.DeleteFunc(slices.Clone(supported), func(p model.Parameter) bool {
			return slices.Contains(row.DropsParameters, p)
		})
	}
	// An API bound replaces the row's bound for its parameter. A parameter
	// the model does not accept keeps no bound.
	bounds := make(map[model.Parameter]catalog.Bounds)
	maps.Copy(bounds, row.Bounds)
	maps.Copy(bounds, info.Bounds)
	maps.DeleteFunc(bounds, func(p model.Parameter, _ catalog.Bounds) bool {
		return !slices.Contains(out.SupportedParameters, p)
	})
	if len(bounds) > 0 {
		out.Bounds = bounds
	}
	return out
}

// firstNonNil returns a, or b when a is nil. An empty non-nil a is
// returned: it says none.
func firstNonNil[S ~[]E, E any](a, b S) S {
	if a != nil {
		return a
	}
	return b
}

// ProbeModel builds the profile's model with NewModel and sends one
// request. It returns nil when the provider answers, even when the answer
// stops at the output token limit, ErrProbeFailed
// wrapping the cause when the provider rejects the request, and
// ErrProbeUnverified wrapping the cause otherwise. A validation error from
// NewModel is returned as is. It cancels the request when probeTimeout
// passes; the caller's own cancellation is returned as is.
func (r *Registry) ProbeModel(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.ProfileConfig) error {
	m, err := r.NewModel(ctx, t, raw, secrets, profile)
	if err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	_, err = m.HandleRequest(probeCtx, model.NewRequest(model.NewUserMessagePart(serializable.VString(probePrompt))))
	if errors.Is(err, model.ErrOutputTokenLimit) {
		return nil
	}
	return probeResult(ctx, err, profile.Model, describeParameters(profile))
}

// ProbeEmbedder builds the profile's embedder with NewEmbedder and embeds
// one text. The embedder checks the vector size against the profile, so a
// wrong dimensions value fails here with model.ErrDimensionMismatch, which
// counts as a rejection.
func (r *Registry) ProbeEmbedder(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.EmbeddingProfileConfig) error {
	e, err := r.NewEmbedder(ctx, t, raw, secrets, profile)
	if err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	_, err = e.Embed(probeCtx, []string{probePrompt})
	return probeResult(ctx, err, profile.Model, describeEmbeddingParameters(profile))
}

// ProbeCredentials lists the provider's models with the configuration. It
// returns nil when the provider answers, ErrCredentialsRejected wrapping
// the cause when isRejection holds, and ErrProbeUnverified wrapping the
// cause on any other error. A provider-config validation error is
// returned as is. The function does not test for ErrNoModelListing: that
// error carries no status, so it is unverified already, and a test on the
// whole error would hide a refusal joined beside it.
func (r *Registry) ProbeCredentials(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets) error {
	if err := r.ValidateProviderConfig(t, raw); err != nil {
		return err
	}
	probeCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	_, err := r.ListModels(probeCtx, t, raw, secrets)
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if isRejection(err) {
		return fmt.Errorf("%w: %w", ErrCredentialsRejected, err)
	}
	return fmt.Errorf("%w: %w", ErrProbeUnverified, err)
}

// probeResult classifies the error from ProbeModel or ProbeEmbedder. ctx is
// the caller's context, not the one that probeTimeout limits. If ctx is
// done, the caller cancelled, and probeResult returns its error unchanged.
func probeResult(ctx context.Context, err error, modelID, parameters string) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	sentinel := ErrProbeUnverified
	if isRejection(err) || errors.Is(err, model.ErrDimensionMismatch) {
		sentinel = ErrProbeFailed
	}
	return fmt.Errorf("%w: model %s with %s: %w", sentinel, modelID, parameters, err)
}

func describeParameters(profile *model.ProfileConfig) string {
	set := profile.SetParameters()
	if len(set) == 0 {
		return "no parameters"
	}
	names := make([]string, len(set))
	for i, p := range set {
		names[i] = string(p)
	}
	return strings.Join(names, ", ")
}

func describeEmbeddingParameters(profile *model.EmbeddingProfileConfig) string {
	out := fmt.Sprintf("dimensions %d", profile.Dimensions)
	if profile.SendDimensions {
		out += ", sendDimensions"
	}
	if profile.TaskType != "" {
		out += ", taskType " + profile.TaskType
	}
	return out
}

// Package-level functions act on Default.

func Register[PC ProviderConfig](p Provider[PC])                   { RegisterIn(Default, p) }
func RegisterEmbedding[PC ProviderConfig](p EmbeddingProvider[PC]) { RegisterEmbeddingIn(Default, p) }
func Types() []model.ProviderType                                  { return Default.Types() }
func SupportedParameters(t model.ProviderType) ([]model.Parameter, error) {
	return Default.SupportedParameters(t)
}
func ValidateProviderConfig(t model.ProviderType, raw json.RawMessage) error {
	return Default.ValidateProviderConfig(t, raw)
}
func ValidateProfileConfig(t model.ProviderType, profile *model.ProfileConfig) error {
	return Default.ValidateProfileConfig(t, profile)
}
func NewModel(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.ProfileConfig) (model.Model, error) {
	return Default.NewModel(ctx, t, raw, secrets, profile)
}
func ListModels(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets) ([]ListedModel, error) {
	return Default.ListModels(ctx, t, raw, secrets)
}
func SupportsEmbeddings(t model.ProviderType) bool { return Default.SupportsEmbeddings(t) }
func NewEmbedder(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return Default.NewEmbedder(ctx, t, raw, secrets, profile)
}
func ListEmbeddingModels(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets) ([]ListedModel, error) {
	return Default.ListEmbeddingModels(ctx, t, raw, secrets)
}
func ProbeModel(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.ProfileConfig) error {
	return Default.ProbeModel(ctx, t, raw, secrets, profile)
}
func ProbeEmbedder(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets, profile *model.EmbeddingProfileConfig) error {
	return Default.ProbeEmbedder(ctx, t, raw, secrets, profile)
}
func ProbeCredentials(ctx context.Context, t model.ProviderType, raw json.RawMessage, secrets Secrets) error {
	return Default.ProbeCredentials(ctx, t, raw, secrets)
}
