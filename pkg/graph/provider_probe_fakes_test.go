package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	rtmodel "github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

// fakeProbeConfig is the config of the fake Anthropic and OpenAI providers,
// which, like the real ones, hold nothing besides their API key.
type fakeProbeConfig struct{}

func (c *fakeProbeConfig) Validate() error { return nil }

// fakeProbeKey reads the API key of a fake provider, as the real one does.
func fakeProbeKey(ctx context.Context, secrets provider.Secrets) error {
	_, err := provider.ReadSecret(ctx, secrets, "apiKey")
	return err
}

// fakeProbes sets what the fake Anthropic and OpenAI providers in registry
// answer, and counts the calls they get.
type fakeProbes struct {
	registry *provider.Registry

	mu sync.Mutex

	modelErr error
	embedErr error
	listErr  error
	// vector is what the fake embedder returns; nil means a vector of the
	// profile's own size.
	vector []float32
	// block, when set, holds every model and embedder call until it is
	// closed.
	block chan struct{}
	// whileProbing, when set, runs inside every model and embedder call, with
	// the call's context.
	whileProbing func(ctx context.Context)
	// answers, when it names a model, is what the fake model or embedder
	// returns for that model instead of modelErr or embedErr.
	answers map[string]error
	// hold names models whose call never answers. Such a call ends only
	// when its context is cancelled, and the fake counts the cancellation.
	hold map[string]bool

	profileProbes    int
	credentialProbes int
	inFlight         int
	maxInFlight      int
	cancelledProbes  int
	probedModels     []string
}

func (f *fakeProbes) enter() func() {
	f.mu.Lock()
	f.profileProbes++
	f.inFlight++
	if f.inFlight > f.maxInFlight {
		f.maxInFlight = f.inFlight
	}
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}
}

// Tests set answers and hold before the plan starts, so wait and answer
// read the maps without the lock.
func (f *fakeProbes) wait(ctx context.Context, modelID string) error {
	f.mu.Lock()
	block, whileProbing := f.block, f.whileProbing
	f.mu.Unlock()
	if whileProbing != nil {
		whileProbing(ctx)
	}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if f.hold[modelID] {
		<-ctx.Done()
		f.mu.Lock()
		f.cancelledProbes++
		f.mu.Unlock()
		return ctx.Err()
	}
	return nil
}

func (f *fakeProbes) answer(modelID string, fallback error) error {
	if err, ok := f.answers[modelID]; ok {
		return err
	}
	return fallback
}

func (f *fakeProbes) count() (profiles, credentials, maxInFlight int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.profileProbes, f.credentialProbes, f.maxInFlight
}

func (f *fakeProbes) cancelled() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancelledProbes
}

type fakeProbeModel struct {
	rtmodel.RendersAllResourceContent
	f       *fakeProbes
	profile *rtmodel.ProfileConfig
}

func (fakeProbeModel) CountTokens(context.Context, []rtmodel.MessagePart) (int, error) { return 0, nil }
func (m fakeProbeModel) HandleRequest(ctx context.Context, _ *rtmodel.Request) ([]rtmodel.ModelResponsePart, error) {
	leave := m.f.enter()
	defer leave()
	m.f.mu.Lock()
	m.f.probedModels = append(m.f.probedModels, m.profile.Model)
	m.f.mu.Unlock()
	if err := m.f.wait(ctx, m.profile.Model); err != nil {
		return nil, err
	}
	return nil, m.f.answer(m.profile.Model, m.f.modelErr)
}

type fakeProbeEmbedder struct {
	f    *fakeProbes
	conf *rtmodel.EmbeddingProfileConfig
}

func (e fakeProbeEmbedder) Format() rtmodel.EmbeddingFormat {
	return rtmodel.EmbeddingFormat{Model: e.conf.Model, Dimensions: e.conf.Dimensions}
}
func (e fakeProbeEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	leave := e.f.enter()
	defer leave()
	if err := e.f.wait(ctx, e.conf.Model); err != nil {
		return nil, err
	}
	if err := e.f.answer(e.conf.Model, e.f.embedErr); err != nil {
		return nil, err
	}
	vector := e.f.vector
	if vector == nil {
		vector = make([]float32, e.conf.Dimensions)
	}
	if len(vector) != e.conf.Dimensions {
		return nil, fmt.Errorf("%w: a vector of %d dimensions, want the %d the profile states",
			rtmodel.ErrDimensionMismatch, len(vector), e.conf.Dimensions)
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = vector
	}
	return out, nil
}

// fakeProbeProvider takes its parameter rules and its embedding profile
// rules from the real provider of the same type in provider.Default, which
// graph_registry_test.go fills. A validation test through the fake
// therefore tests the provider's real rules, and only the API calls are
// fake.
type fakeProbeProvider struct {
	typ rtmodel.ProviderType
	f   *fakeProbes
}

func (p fakeProbeProvider) Type() rtmodel.ProviderType { return p.typ }
func (p fakeProbeProvider) SupportedParameters() []rtmodel.Parameter {
	params, err := provider.Default.SupportedParameters(p.typ)
	if err != nil {
		panic(err)
	}
	return params
}
func (p fakeProbeProvider) ValidateProfile(profile *rtmodel.ProfileConfig) error {
	return provider.Default.ValidateProfileConfig(p.typ, profile)
}
func (p fakeProbeProvider) NewModel(ctx context.Context, _ *fakeProbeConfig, secrets provider.Secrets, profile *rtmodel.ProfileConfig, _ rtmodel.ModelOptions) (rtmodel.Model, error) {
	if err := fakeProbeKey(ctx, secrets); err != nil {
		return nil, err
	}
	return fakeProbeModel{f: p.f, profile: profile}, nil
}
func (p fakeProbeProvider) ListModels(ctx context.Context, _ *fakeProbeConfig, secrets provider.Secrets) ([]provider.ProviderModel, error) {
	if err := fakeProbeKey(ctx, secrets); err != nil {
		return nil, err
	}
	p.f.mu.Lock()
	p.f.credentialProbes++
	p.f.mu.Unlock()
	if p.f.listErr != nil {
		return nil, p.f.listErr
	}
	return []provider.ProviderModel{{ID: "m", DisplayName: "M"}}, nil
}

// NewEmbedder builds the real provider's embedder first, which applies the
// provider's rules to the profile and calls no service, and then returns
// the fake.
func (p fakeProbeProvider) NewEmbedder(ctx context.Context, conf *fakeProbeConfig, secrets provider.Secrets, profile *rtmodel.EmbeddingProfileConfig) (rtmodel.Embedder, error) {
	raw, err := json.Marshal(conf)
	if err != nil {
		return nil, err
	}
	if _, err := provider.Default.NewEmbedder(ctx, p.typ, raw, secrets, profile); err != nil {
		return nil, err
	}
	return fakeProbeEmbedder{f: p.f, conf: profile}, nil
}
func (p fakeProbeProvider) ListEmbeddingModels(context.Context, *fakeProbeConfig, provider.Secrets) ([]provider.ProviderModel, error) {
	return nil, nil
}
func (p fakeProbeProvider) SupportedEmbeddingParameters() []rtmodel.EmbeddingParameter {
	params, _ := provider.Default.SupportedEmbeddingParameters(p.typ)
	return params
}

// newFakeProbes registers the fakes in a new registry, not in
// provider.Default, so tests that use it can run in parallel.
func newFakeProbes() *fakeProbes {
	f := &fakeProbes{registry: provider.NewRegistry()}
	provider.RegisterIn[*fakeProbeConfig](f.registry, fakeProbeProvider{typ: rtmodel.ProviderTypeAnthropic, f: f})
	provider.RegisterIn[*fakeProbeConfig](f.registry, fakeProbeProvider{typ: rtmodel.ProviderTypeOpenAI, f: f})
	provider.RegisterEmbeddingIn[*fakeProbeConfig](f.registry, fakeProbeProvider{typ: rtmodel.ProviderTypeOpenAI, f: f})
	return f
}
