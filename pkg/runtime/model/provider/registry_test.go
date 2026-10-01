package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/openai/openai-go"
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

type fakeModel struct{ p *fakeProvider }

func (fakeModel) CountTokens(context.Context, []model.MessagePart) (int, error) { return 0, nil }
func (m fakeModel) HandleRequest(ctx context.Context, _ *model.Request) ([]model.ModelResponsePart, error) {
	m.p.requests++
	if m.p.block {
		<-ctx.Done()
		m.p.cancelled = true
		return nil, ctx.Err()
	}
	return nil, m.p.modelErr
}

type fakeProvider struct {
	typ         model.ProviderType
	params      []model.Parameter
	profileErr  error
	lastProfile *model.ProfileConfig

	modelErr  error
	listErr   error
	block     bool
	requests  int
	listings  int
	cancelled bool
}

func (p *fakeProvider) Type() model.ProviderType                   { return p.typ }
func (p *fakeProvider) SupportedParameters() []model.Parameter     { return p.params }
func (p *fakeProvider) SecretFields() []string                     { return []string{"key"} }
func (p *fakeProvider) ValidateProfile(*model.ProfileConfig) error { return p.profileErr }
func (p *fakeProvider) NewModel(_ context.Context, _ *fakeConfig, profile *model.ProfileConfig) (model.Model, error) {
	p.lastProfile = profile
	return fakeModel{p: p}, nil
}
func (p *fakeProvider) ListModels(ctx context.Context, _ *fakeConfig) ([]ModelInfo, error) {
	p.listings++
	if p.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if p.listErr != nil {
		return nil, p.listErr
	}
	return []ModelInfo{{ID: "m1", DisplayName: "M1"}}, nil
}

func newFake() (*Registry, *fakeProvider) {
	r := NewRegistry()
	p := &fakeProvider{typ: model.ProviderTypeAnthropic, params: []model.Parameter{model.ParameterMaxTokens, model.ParameterTemperature}}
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

// fakeEmbeddingProvider returns vector for every text. Like the OpenAI and
// Google embedders it compares the vector's size with the profile and
// returns ErrDimensionMismatch when they differ.
type fakeEmbeddingProvider struct {
	typ      model.ProviderType
	vector   []float32
	embedErr error
}

type fakeEmbedder struct {
	p    *fakeEmbeddingProvider
	conf *model.EmbeddingProfileConfig
}

func (e fakeEmbedder) Format() model.EmbeddingFormat {
	return model.EmbeddingFormat{Model: e.conf.Model, Dimensions: e.conf.Dimensions}
}
func (e fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if e.p.embedErr != nil {
		return nil, e.p.embedErr
	}
	if len(e.p.vector) != e.conf.Dimensions {
		return nil, fmt.Errorf("%w: a vector of %d dimensions, want the %d the profile states",
			model.ErrDimensionMismatch, len(e.p.vector), e.conf.Dimensions)
	}
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = e.p.vector
	}
	return out, nil
}

func (p *fakeEmbeddingProvider) Type() model.ProviderType { return p.typ }
func (p *fakeEmbeddingProvider) NewEmbedder(_ context.Context, _ *fakeConfig, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return fakeEmbedder{p: p, conf: profile}, nil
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

const fakeRaw = `{"key":"k"}`

func shortProbeTimeout(t *testing.T) {
	t.Helper()
	was := probeTimeout
	probeTimeout = 30 * time.Millisecond
	t.Cleanup(func() { probeTimeout = was })
}

func status(code int) error {
	return &openai.Error{
		StatusCode: code,
		Request:    httptest.NewRequest(http.MethodPost, "/v1/x", nil),
		Response:   &http.Response{StatusCode: code},
	}
}

func TestAProbeIsNilWhenTheModelAnswers(t *testing.T) {
	r, p := newFake()
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), &model.ProfileConfig{Model: "m"})
	if err != nil || p.requests != 1 {
		t.Fatalf("err %v requests %d", err, p.requests)
	}
}

func TestARejectionFailsTheProbeAndNamesTheProfile(t *testing.T) {
	r, p := newFake()
	p.modelErr = status(400)
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw),
		&model.ProfileConfig{Model: "o3", MaxTokens: optional.Of(16), Temperature: optional.Of(0.5)})
	if !errors.Is(err, ErrProbeFailed) || errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "the provider rejected the profile: model o3 with maxTokens, temperature: ") {
		t.Fatalf("got %q", err.Error())
	}
	if !errors.Is(err, p.modelErr) {
		t.Fatal("the vendor's error is not in the chain")
	}
}

func TestAProfileWithNoParametersSaysSo(t *testing.T) {
	r, p := newFake()
	p.modelErr = status(404)
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), &model.ProfileConfig{Model: "m"})
	if !strings.Contains(err.Error(), "model m with no parameters: ") {
		t.Fatalf("got %q", err.Error())
	}
}

func TestAnAnswerWithoutARejectionLeavesTheProfileUnverified(t *testing.T) {
	r, p := newFake()
	for _, cause := range []error{status(429), status(500), status(408), errors.New("dial tcp: connection refused")} {
		p.modelErr = cause
		err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), &model.ProfileConfig{Model: "m"})
		if !errors.Is(err, ErrProbeUnverified) || errors.Is(err, ErrProbeFailed) {
			t.Fatalf("%v: got %v", cause, err)
		}
	}
}

func TestAValidationErrorIsReturnedAsIs(t *testing.T) {
	r, p := newFake()
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw),
		&model.ProfileConfig{Model: "m", TopK: optional.Of(1)})
	if !errors.Is(err, ErrUnsupportedParameter) || errors.Is(err, ErrProbeFailed) || errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
	if p.requests != 0 {
		t.Fatal("the vendor was called")
	}
}

func TestTheBoundPassingLeavesTheProfileUnverifiedAndCancelsTheRequest(t *testing.T) {
	shortProbeTimeout(t)
	r, p := newFake()
	p.block = true
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), &model.ProfileConfig{Model: "m"})
	if !errors.Is(err, ErrProbeUnverified) || !p.cancelled {
		t.Fatalf("err %v cancelled %v", err, p.cancelled)
	}
}

func TestTheCallersCancellationIsReturnedUnwrapped(t *testing.T) {
	r, p := newFake()
	p.block = true
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()
	err := r.ProbeModel(ctx, model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), &model.ProfileConfig{Model: "m"})
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrProbeUnverified) || errors.Is(err, ErrProbeFailed) {
		t.Fatalf("got %v", err)
	}
}

func newFakeWithEmbedder() (*Registry, *fakeEmbeddingProvider) {
	r, _ := newFake()
	e := &fakeEmbeddingProvider{typ: model.ProviderTypeAnthropic, vector: []float32{1, 2, 3}}
	RegisterEmbeddingIn(r, e)
	return r, e
}

func TestAnEmbeddingProbeIsNilOnAMatchingVector(t *testing.T) {
	r, _ := newFakeWithEmbedder()
	err := r.ProbeEmbedder(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw),
		&model.EmbeddingProfileConfig{Model: "e", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAWrongVectorSizeFailsTheEmbeddingProbe(t *testing.T) {
	r, _ := newFakeWithEmbedder()
	err := r.ProbeEmbedder(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw),
		&model.EmbeddingProfileConfig{Model: "e", Dimensions: 4, SendDimensions: true, TaskType: "RETRIEVAL_DOCUMENT"})
	if !errors.Is(err, ErrProbeFailed) || !errors.Is(err, model.ErrDimensionMismatch) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "the provider rejected the profile: model e with dimensions 4, sendDimensions, taskType RETRIEVAL_DOCUMENT: ") {
		t.Fatalf("got %q", err.Error())
	}
}

func TestAnEmbeddingProbeClassifiesAVendorErrorLikeAModelProbe(t *testing.T) {
	r, e := newFakeWithEmbedder()
	e.embedErr = status(503)
	err := r.ProbeEmbedder(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw),
		&model.EmbeddingProfileConfig{Model: "e", Dimensions: 3})
	if !errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
}

func TestACredentialProbeIsNilWhenTheProviderLists(t *testing.T) {
	r, p := newFake()
	if err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw)); err != nil || p.listings != 1 {
		t.Fatalf("err %v listings %d", err, p.listings)
	}
}

// joinedRoutes builds the error Fireworks returns when both of its listing
// routes fail.
func joinedRoutes(documented, fallback error) error {
	return fmt.Errorf("documented route: %w; inference route: %w", documented, fallback)
}

// missingListing is the error ListChatModels returns for a 404: the
// sentinel with the vendor's text and no status.
func missingListing() error {
	return fmt.Errorf("%w: %v", ErrNoModelListing, status(404))
}

func TestARefusedListingRejectsTheCredentials(t *testing.T) {
	r, p := newFake()
	refused := &VendorStatusError{StatusCode: 401, Message: "401 Unauthorized"}
	fault := &VendorStatusError{StatusCode: 500, Message: "500 Internal Server Error"}
	for _, cause := range []error{
		status(400), status(401), status(403), status(404),
		&VendorStatusError{StatusCode: 403, Message: "no"},
		// One refusal in a joined error is enough, whatever the other
		// route said.
		joinedRoutes(refused, missingListing()),
		joinedRoutes(refused, status(500)),
		joinedRoutes(fault, status(401)),
	} {
		p.listErr = cause
		err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw))
		if !errors.Is(err, ErrCredentialsRejected) || errors.Is(err, ErrProbeUnverified) {
			t.Fatalf("%v: got %v", cause, err)
		}
		if !strings.HasPrefix(err.Error(), "the provider refused the credentials: ") {
			t.Fatalf("got %q", err.Error())
		}
	}
}

func TestAListingWithoutARefusalLeavesTheCredentialsUnverified(t *testing.T) {
	r, p := newFake()
	for _, cause := range []error{
		status(408), status(429), status(500),
		errors.New("dial tcp: connection refused"),
		missingListing(),
		joinedRoutes(&VendorStatusError{StatusCode: 500, Message: "500"}, missingListing()),
	} {
		p.listErr = cause
		err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw))
		if !errors.Is(err, ErrProbeUnverified) || errors.Is(err, ErrCredentialsRejected) {
			t.Fatalf("%v: got %v", cause, err)
		}
	}
}

func TestTheBoundPassingLeavesTheCredentialsUnverified(t *testing.T) {
	shortProbeTimeout(t)
	r, p := newFake()
	p.block = true
	err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw))
	if !errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
}

func TestACredentialProbeReturnsAConfigValidationErrorAsIs(t *testing.T) {
	r, p := newFake()
	err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(`{"key":""}`))
	if err == nil || errors.Is(err, ErrCredentialsRejected) || errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
	if p.listings != 0 {
		t.Fatal("the vendor was called")
	}
}
