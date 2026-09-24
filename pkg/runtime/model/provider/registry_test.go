package provider

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
)

type fakeConfig struct {
	Key string `json:"key"`
}

func (c *fakeConfig) Validate() error {
	if c.Key == "" {
		return errors.New("key is empty")
	}
	return nil
}

type fakeModel struct{}

func (fakeModel) CountTokens(context.Context, []model.MessagePart) (int, error) { return 0, nil }
func (fakeModel) HandleRequest(context.Context, *model.Request) ([]model.ModelResponsePart, error) {
	return nil, nil
}

type fakeProvider struct {
	typ         model.ProviderType
	params      []model.Parameter
	profileErr  error
	lastProfile *model.ProfileConfig
}

func (p *fakeProvider) Type() model.ProviderType                   { return p.typ }
func (p *fakeProvider) SupportedParameters() []model.Parameter     { return p.params }
func (p *fakeProvider) SecretFields() []string                     { return []string{"key"} }
func (p *fakeProvider) ValidateProfile(*model.ProfileConfig) error { return p.profileErr }
func (p *fakeProvider) NewModel(_ context.Context, _ *fakeConfig, profile *model.ProfileConfig) (model.Model, error) {
	p.lastProfile = profile
	return fakeModel{}, nil
}
func (p *fakeProvider) ListModels(context.Context, *fakeConfig) ([]ModelInfo, error) {
	return []ModelInfo{{ID: "m1", DisplayName: "M1"}}, nil
}

func newFake() (*Registry, *fakeProvider) {
	r := NewRegistry()
	p := &fakeProvider{typ: model.ProviderTypeAnthropic, params: []model.Parameter{model.ParameterMaxTokens}}
	RegisterIn(r, p)
	return r, p
}

func TestAnUnknownTypeIsAnError(t *testing.T) {
	r := NewRegistry()
	_, err := r.SupportedParameters(model.ProviderTypeCerebras)
	if !errors.Is(err, ErrUnknownProviderType) {
		t.Fatalf("got %v", err)
	}
}

func TestADuplicateRegistrationPanics(t *testing.T) {
	r, p := newFake()
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic")
		}
	}()
	RegisterIn(r, p)
}

func TestAnUnsupportedParameterIsRejectedByName(t *testing.T) {
	r, _ := newFake()
	err := r.ValidateProfileConfig(model.ProviderTypeAnthropic, &model.ProfileConfig{
		Model: "m", TopK: optional.Of(3),
	})
	if !errors.Is(err, ErrUnsupportedParameter) {
		t.Fatalf("got %v", err)
	}
	if got := err.Error(); got != "provider type anthropic does not accept parameter topK" {
		t.Fatalf("got %q", got)
	}
}

func TestTheVendorProfileRuleRunsAfterTheParameterCheck(t *testing.T) {
	r, p := newFake()
	p.profileErr = errors.New("maxTokens is required")
	err := r.ValidateProfileConfig(model.ProviderTypeAnthropic, &model.ProfileConfig{Model: "m"})
	if err == nil || err.Error() != "maxTokens is required" {
		t.Fatalf("got %v", err)
	}
}

func TestNewModelRefusesAProfileThatFailsValidation(t *testing.T) {
	r, p := newFake()
	_, err := r.NewModel(context.Background(), model.ProviderTypeAnthropic,
		json.RawMessage(`{"key":"k"}`), &model.ProfileConfig{Model: "m", TopK: optional.Of(1)})
	if !errors.Is(err, ErrUnsupportedParameter) {
		t.Fatalf("got %v", err)
	}
	if p.lastProfile != nil {
		t.Fatal("vendor was called")
	}
}

func TestNewModelRefusesAProviderConfigThatFailsValidation(t *testing.T) {
	r, _ := newFake()
	_, err := r.NewModel(context.Background(), model.ProviderTypeAnthropic,
		json.RawMessage(`{"key":""}`), &model.ProfileConfig{Model: "m"})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestAnEmptyProviderConfigIsAnErrorNotANilPointer(t *testing.T) {
	r, _ := newFake()
	for _, raw := range []string{"", "  ", "null"} {
		err := r.ValidateProviderConfig(model.ProviderTypeAnthropic, json.RawMessage(raw))
		if !errors.Is(err, ErrEmptyProviderConfig) {
			t.Fatalf("%q: got %v", raw, err)
		}
	}
}

func TestNewModelWrapsTheVendorModelInTheTracedModel(t *testing.T) {
	r, _ := newFake()
	m, err := r.NewModel(context.Background(), model.ProviderTypeAnthropic,
		json.RawMessage(`{"key":"k"}`), &model.ProfileConfig{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.(*traced); !ok {
		t.Fatalf("got %T", m)
	}
}

func TestATypeWithNoEmbeddingProviderDoesNotEmbed(t *testing.T) {
	r, _ := newFake()
	if r.SupportsEmbeddings(model.ProviderTypeAnthropic) {
		t.Fatal("should not embed")
	}
	_, err := r.NewEmbedder(context.Background(), model.ProviderTypeAnthropic,
		json.RawMessage(`{"key":"k"}`), &model.EmbeddingProfileConfig{Model: "e", Dimensions: 3})
	if !errors.Is(err, ErrNoEmbeddingProvider) {
		t.Fatalf("got %v", err)
	}
}

type fakeEmbeddingProvider struct{ typ model.ProviderType }

func (p *fakeEmbeddingProvider) Type() model.ProviderType { return p.typ }
func (p *fakeEmbeddingProvider) NewEmbedder(context.Context, *fakeConfig, *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return nil, errors.New("not built in this test")
}
func (p *fakeEmbeddingProvider) ListEmbeddingModels(context.Context, *fakeConfig) ([]ModelInfo, error) {
	return nil, nil
}

func TestAnEmbeddingProviderNeedsItsProviderFirst(t *testing.T) {
	r := NewRegistry()
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic")
		}
	}()
	RegisterEmbeddingIn(r, &fakeEmbeddingProvider{typ: model.ProviderTypeOpenAI})
}

func TestAnEmbeddingProviderMakesTheTypeEmbed(t *testing.T) {
	r, _ := newFake()
	RegisterEmbeddingIn(r, &fakeEmbeddingProvider{typ: model.ProviderTypeAnthropic})
	if !r.SupportsEmbeddings(model.ProviderTypeAnthropic) {
		t.Fatal("should embed")
	}
}

func TestTypesListsRegisteredTypesInIntegerOrder(t *testing.T) {
	r := NewRegistry()
	RegisterIn(r, &fakeProvider{typ: model.ProviderTypeCerebras})
	RegisterIn(r, &fakeProvider{typ: model.ProviderTypeAnthropic})
	got := r.Types()
	if len(got) != 2 || got[0] != model.ProviderTypeAnthropic || got[1] != model.ProviderTypeCerebras {
		t.Fatalf("got %v", got)
	}
}
