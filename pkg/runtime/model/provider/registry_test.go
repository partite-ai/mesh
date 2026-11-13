package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/openai/openai-go"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
)

type fakeConfig struct {
	Region string `json:"region"`
}

func (c *fakeConfig) Validate() error {
	if c.Region == "" {
		return errors.New("region is empty")
	}
	return nil
}

// fakeKeySecret is the role of the fake provider's key, which it reads when
// it is set.
const fakeKeySecret credential.SecretRole = "key"

var fakeSecrets = GivenSecrets{fakeKeySecret: []byte("k")}

// readFakeKey reads the fake provider's key, or "" when it is not set.
func readFakeKey(ctx context.Context, secrets Secrets) (string, error) {
	key, err := ReadSecret(ctx, secrets, fakeKeySecret)
	if errors.Is(err, credential.ErrNotFound) {
		return "", nil
	}
	return key, err
}

type fakeModel struct {
	model.RendersAllResourceContent
	p *fakeProvider
}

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
	lastKey     string

	modelErr  error
	listErr   error
	block     bool
	requests  int
	listings  int
	cancelled bool

	// models is what ListModels returns. Nil returns one model, m1.
	models []ProviderModel
}

func (p *fakeProvider) Type() model.ProviderType                   { return p.typ }
func (p *fakeProvider) SupportedParameters() []model.Parameter     { return p.params }
func (p *fakeProvider) ValidateProfile(*model.ProfileConfig) error { return p.profileErr }
func (p *fakeProvider) NewModel(ctx context.Context, _ *fakeConfig, secrets Secrets, profile *model.ProfileConfig, _ model.ModelOptions) (model.Model, error) {
	key, err := readFakeKey(ctx, secrets)
	if err != nil {
		return nil, err
	}
	p.lastKey = key
	p.lastProfile = profile
	return fakeModel{p: p}, nil
}
func (p *fakeProvider) ListModels(ctx context.Context, _ *fakeConfig, secrets Secrets) ([]ProviderModel, error) {
	if _, err := readFakeKey(ctx, secrets); err != nil {
		return nil, err
	}
	p.listings++
	if p.block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if p.listErr != nil {
		return nil, p.listErr
	}
	if p.models != nil {
		return p.models, nil
	}
	return []ProviderModel{{ID: "m1", DisplayName: "M1"}}, nil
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

func TestTheProviderProfileRuleRunsAfterTheParameterCheck(t *testing.T) {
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
		json.RawMessage(`{"region":"r"}`), fakeSecrets, &model.ProfileConfig{Model: "m", TopK: optional.Of(1)})
	if !errors.Is(err, ErrUnsupportedParameter) {
		t.Fatalf("got %v", err)
	}
	if p.lastProfile != nil {
		t.Fatal("the provider was called")
	}
}

func TestNewModelRefusesAProviderConfigThatFailsValidation(t *testing.T) {
	r, _ := newFake()
	_, err := r.NewModel(context.Background(), model.ProviderTypeAnthropic,
		json.RawMessage(`{"region":""}`), fakeSecrets, &model.ProfileConfig{Model: "m"})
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

func TestNewModelWrapsTheProvidersModelInTheTracedModel(t *testing.T) {
	r, _ := newFake()
	m, err := r.NewModel(context.Background(), model.ProviderTypeAnthropic,
		json.RawMessage(`{"region":"r"}`), fakeSecrets, &model.ProfileConfig{Model: "m"})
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
		json.RawMessage(`{"region":"r"}`), fakeSecrets, &model.EmbeddingProfileConfig{Model: "e", Dimensions: 3})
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
	models   []ProviderModel
	params   []model.EmbeddingParameter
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
func (p *fakeEmbeddingProvider) NewEmbedder(_ context.Context, _ *fakeConfig, _ Secrets, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return fakeEmbedder{p: p, conf: profile}, nil
}
func (p *fakeEmbeddingProvider) ListEmbeddingModels(context.Context, *fakeConfig, Secrets) ([]ProviderModel, error) {
	return p.models, nil
}
func (p *fakeEmbeddingProvider) SupportedEmbeddingParameters() []model.EmbeddingParameter {
	return p.params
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

const fakeRaw = `{"region":"r"}`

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
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m"})
	if err != nil || p.requests != 1 {
		t.Fatalf("err %v requests %d", err, p.requests)
	}
}

func TestAProbeIsNilWhenTheAnswerStopsAtTheTokenLimit(t *testing.T) {
	r, p := newFake()
	p.modelErr = fmt.Errorf("model response is incomplete: max_output_tokens: %w", model.ErrOutputTokenLimit)
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(64)})
	if err != nil {
		t.Fatalf("got %v", err)
	}
}

func TestARejectionFailsTheProbeAndNamesTheProfile(t *testing.T) {
	r, p := newFake()
	p.modelErr = status(400)
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets,
		&model.ProfileConfig{Model: "o3", MaxTokens: optional.Of(16), Temperature: optional.Of(0.5)})
	if !errors.Is(err, ErrProbeFailed) || errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "the provider rejected the profile: model o3 with maxTokens, temperature: ") {
		t.Fatalf("got %q", err.Error())
	}
	if !errors.Is(err, p.modelErr) {
		t.Fatal("the provider's error is not in the chain")
	}
}

func TestAProfileWithNoParametersSaysSo(t *testing.T) {
	r, p := newFake()
	p.modelErr = status(404)
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m"})
	if !strings.Contains(err.Error(), "model m with no parameters: ") {
		t.Fatalf("got %q", err.Error())
	}
}

func TestAnAnswerWithoutARejectionLeavesTheProfileUnverified(t *testing.T) {
	r, p := newFake()
	for _, cause := range []error{status(429), status(500), status(408), errors.New("dial tcp: connection refused")} {
		p.modelErr = cause
		err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m"})
		if !errors.Is(err, ErrProbeUnverified) || errors.Is(err, ErrProbeFailed) {
			t.Fatalf("%v: got %v", cause, err)
		}
	}
}

// A transient error is no rejection, also with a 4xx status such as the 424 of Amazon Bedrock.
func TestATransientErrorIsNoRejection(t *testing.T) {
	r, p := newFake()
	p.modelErr = model.NewProviderError(status(424))
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m"})
	if !errors.Is(err, ErrProbeUnverified) || errors.Is(err, ErrProbeFailed) {
		t.Fatalf("transient 424: got %v", err)
	}
	p.modelErr = status(424)
	err = r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m"})
	if !errors.Is(err, ErrProbeFailed) {
		t.Fatalf("424: got %v", err)
	}
}

func TestAValidationErrorIsReturnedAsIs(t *testing.T) {
	r, p := newFake()
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets,
		&model.ProfileConfig{Model: "m", TopK: optional.Of(1)})
	if !errors.Is(err, ErrUnsupportedParameter) || errors.Is(err, ErrProbeFailed) || errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
	if p.requests != 0 {
		t.Fatal("the provider was called")
	}
}

func TestTheBoundPassingLeavesTheProfileUnverifiedAndCancelsTheRequest(t *testing.T) {
	shortProbeTimeout(t)
	r, p := newFake()
	p.block = true
	err := r.ProbeModel(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m"})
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
	err := r.ProbeModel(ctx, model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets, &model.ProfileConfig{Model: "m"})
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
	err := r.ProbeEmbedder(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets,
		&model.EmbeddingProfileConfig{Model: "e", Dimensions: 3})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAWrongVectorSizeFailsTheEmbeddingProbe(t *testing.T) {
	r, _ := newFakeWithEmbedder()
	err := r.ProbeEmbedder(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets,
		&model.EmbeddingProfileConfig{Model: "e", Dimensions: 4, SendDimensions: true, TaskType: "RETRIEVAL_DOCUMENT"})
	if !errors.Is(err, ErrProbeFailed) || !errors.Is(err, model.ErrDimensionMismatch) {
		t.Fatalf("got %v", err)
	}
	if !strings.HasPrefix(err.Error(), "the provider rejected the profile: model e with dimensions 4, sendDimensions, taskType RETRIEVAL_DOCUMENT: ") {
		t.Fatalf("got %q", err.Error())
	}
}

func TestAnEmbeddingProbeClassifiesAProviderErrorLikeAModelProbe(t *testing.T) {
	r, e := newFakeWithEmbedder()
	e.embedErr = status(503)
	err := r.ProbeEmbedder(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets,
		&model.EmbeddingProfileConfig{Model: "e", Dimensions: 3})
	if !errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
}

func TestACredentialProbeIsNilWhenTheProviderLists(t *testing.T) {
	r, p := newFake()
	if err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets); err != nil || p.listings != 1 {
		t.Fatalf("err %v listings %d", err, p.listings)
	}
}

// joinedRoutes builds the error Fireworks returns when both of its listing
// routes fail.
func joinedRoutes(documented, fallback error) error {
	return fmt.Errorf("documented route: %w; inference route: %w", documented, fallback)
}

// missingListing is the error ListChatModels returns for a 404: the
// sentinel with the server's text and no status.
func missingListing() error {
	return fmt.Errorf("%w: %v", ErrNoModelListing, status(404))
}

func TestARefusedListingRejectsTheCredentials(t *testing.T) {
	r, p := newFake()
	refused := &HTTPStatusError{StatusCode: 401, Message: "401 Unauthorized"}
	for _, cause := range []error{
		status(400), status(401), status(403), status(404),
		&HTTPStatusError{StatusCode: 403, Message: "no"},
		// The first status in a joined error classifies it.
		joinedRoutes(refused, missingListing()),
		joinedRoutes(refused, status(500)),
		joinedRoutes(missingListing(), status(401)),
	} {
		p.listErr = cause
		err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets)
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
		joinedRoutes(&HTTPStatusError{StatusCode: 500, Message: "500"}, missingListing()),
		// The documented route's fault is the first status, so the
		// inference route's refusal does not count.
		joinedRoutes(&HTTPStatusError{StatusCode: 500, Message: "500"}, status(401)),
	} {
		p.listErr = cause
		err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets)
		if !errors.Is(err, ErrProbeUnverified) || errors.Is(err, ErrCredentialsRejected) {
			t.Fatalf("%v: got %v", cause, err)
		}
	}
}

func TestTheBoundPassingLeavesTheCredentialsUnverified(t *testing.T) {
	shortProbeTimeout(t)
	r, p := newFake()
	p.block = true
	err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets)
	if !errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
}

func TestACredentialProbeReturnsAConfigValidationErrorAsIs(t *testing.T) {
	r, p := newFake()
	err := r.ProbeCredentials(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(`{"region":""}`), fakeSecrets)
	if err == nil || errors.Is(err, ErrCredentialsRejected) || errors.Is(err, ErrProbeUnverified) {
		t.Fatalf("got %v", err)
	}
	if p.listings != 0 {
		t.Fatal("the provider was called")
	}
}

// fakeType is the type the catalog tests register.
const fakeType = model.ProviderTypeAnthropic

// catalogRegistry registers a provider and an embedding provider that both
// list models, accepts maxTokens, temperature, and topP, and gives the
// registry a catalog of rows.
func catalogRegistry(models []ProviderModel, rows ...catalog.Entry) (*Registry, *fakeProvider) {
	r := NewRegistry()
	p := &fakeProvider{
		typ:    fakeType,
		params: []model.Parameter{model.ParameterMaxTokens, model.ParameterTemperature, model.ParameterTopP},
		models: models,
	}
	RegisterIn(r, p)
	RegisterEmbeddingIn(r, &fakeEmbeddingProvider{typ: fakeType, models: models})
	r.UseCatalog(catalog.Table{Overrides: rows})
	return r, p
}

func listChat(t *testing.T, r *Registry) []ListedModel {
	t.Helper()
	got, err := r.ListModels(context.Background(), fakeType, json.RawMessage(fakeRaw), fakeSecrets)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func listEmbedding(t *testing.T, r *Registry) []ListedModel {
	t.Helper()
	got, err := r.ListEmbeddingModels(context.Background(), fakeType, json.RawMessage(fakeRaw), fakeSecrets)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func idsOf(models []ListedModel) []string {
	out := make([]string, 0, len(models))
	for _, m := range models {
		out = append(out, m.ID)
	}
	return out
}

func byID(t *testing.T, models []ListedModel, id string) ListedModel {
	t.Helper()
	for _, m := range models {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("%s is not in the listing %v", id, idsOf(models))
	return ListedModel{}
}

func TestARowWithAnotherRoleDropsTheModelFromTheListing(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{ID: "plain"}, {ID: "speech"}, {ID: "embed"}, {ID: "chat"}},
		catalog.Entry{Provider: fakeType, ID: "speech", Role: catalog.RoleOther},
		catalog.Entry{Provider: fakeType, ID: "embed", Role: catalog.RoleEmbedding},
		catalog.Entry{Provider: fakeType, ID: "chat", Role: catalog.RoleChat},
	)
	if got := idsOf(listChat(t, r)); !slices.Equal(got, []string{"plain", "chat"}) {
		t.Errorf("chat listing %v, want [plain chat]", got)
	}
	if got := idsOf(listEmbedding(t, r)); !slices.Equal(got, []string{"plain", "embed"}) {
		t.Errorf("embedding listing %v, want [plain embed]", got)
	}
}

func TestEveryModelOfAListingHasTheListingsRole(t *testing.T) {
	r, _ := catalogRegistry([]ProviderModel{{ID: "plain"}})
	if got := listChat(t, r)[0].Role; got != catalog.RoleChat {
		t.Errorf("chat listing role %q", got)
	}
	if got := listEmbedding(t, r)[0].Role; got != catalog.RoleEmbedding {
		t.Errorf("embedding listing role %q", got)
	}
}

func TestDropsNarrowTheAPIListAndTheProviderList(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{
			{ID: "api", SupportedParameters: []model.Parameter{model.ParameterMaxTokens, model.ParameterTemperature}},
			{ID: "plain"},
		},
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "", DropsParameters: []model.Parameter{model.ParameterTemperature}},
	)
	got := listChat(t, r)
	if params := byID(t, got, "api").SupportedParameters; !slices.Equal(params, []model.Parameter{model.ParameterMaxTokens}) {
		t.Errorf("api model %v, want [maxTokens]", params)
	}
	want := []model.Parameter{model.ParameterMaxTokens, model.ParameterTopP}
	if params := byID(t, got, "plain").SupportedParameters; !slices.Equal(params, want) {
		t.Errorf("plain model %v, want %v", params, want)
	}
}

func TestAnEmbeddingModelHasNoSupportedParametersAndNoBounds(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{
			ID:                  "embed",
			SupportedParameters: []model.Parameter{model.ParameterTemperature},
			Bounds:              map[model.Parameter]catalog.Bounds{model.ParameterTemperature: {Max: 1, Step: 0.1}},
		}},
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "", Bounds: map[model.Parameter]catalog.Bounds{
			model.ParameterTopP: {Max: 1, Step: 0.01},
		}},
	)
	got := listEmbedding(t, r)[0]
	if got.SupportedParameters != nil || got.Bounds != nil {
		t.Fatalf("supported %v, bounds %v; want nil for both", got.SupportedParameters, got.Bounds)
	}
}

func TestAnEmbeddingModelHasNoRequiredParametersAndNoReasoningEfforts(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{ID: "embed"}},
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "",
			RequiredParameters: []model.Parameter{model.ParameterMaxTokens},
			ReasoningEfforts:   []model.ReasoningEffort{"low"},
			Flagship:           true,
			Dimensions:         1024},
	)
	got := listEmbedding(t, r)[0]
	if got.RequiredParameters != nil || got.ReasoningEfforts != nil {
		t.Fatalf("required %v, efforts %v; want nil for both", got.RequiredParameters, got.ReasoningEfforts)
	}
	if !got.Flagship || got.Dimensions != 1024 {
		t.Fatalf("flagship %v, dimensions %d; want the row's values", got.Flagship, got.Dimensions)
	}
}

func TestAnAPIBoundReplacesTheRowBoundForThatParameterOnly(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{ID: "m", Bounds: map[model.Parameter]catalog.Bounds{
			model.ParameterTemperature: {Min: 0, Max: 1, Step: 0.01},
		}}},
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "", Bounds: map[model.Parameter]catalog.Bounds{
			model.ParameterTemperature: {Min: 0, Max: 2, Step: 0.01},
			model.ParameterTopP:        {Min: 0, Max: 1, Step: 0.01},
		}},
	)
	got := listChat(t, r)[0].Bounds
	want := map[model.Parameter]catalog.Bounds{
		model.ParameterTemperature: {Min: 0, Max: 1, Step: 0.01},
		model.ParameterTopP:        {Min: 0, Max: 1, Step: 0.01},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bounds %v, want %v", got, want)
	}
}

func TestADroppedParameterHasNoBound(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{ID: "o3"}},
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "", Bounds: map[model.Parameter]catalog.Bounds{
			model.ParameterTemperature: {Min: 0, Max: 2, Step: 0.01},
			model.ParameterTopP:        {Min: 0, Max: 1, Step: 0.01},
		}},
		catalog.Entry{Provider: fakeType, ID: "o3", DropsParameters: []model.Parameter{model.ParameterTemperature, model.ParameterTopP}},
	)
	if got := listChat(t, r)[0].Bounds; len(got) != 0 {
		t.Fatalf("bounds %v, want none for the dropped parameters", got)
	}
}

func TestDefaultsComeFromTheAPIOnly(t *testing.T) {
	apiDefaults := model.ProfileConfig{Temperature: optional.Of(1.0)}
	r, _ := catalogRegistry([]ProviderModel{{ID: "m", Defaults: apiDefaults}, {ID: "n"}})
	got := listChat(t, r)
	if !reflect.DeepEqual(byID(t, got, "m").Defaults, apiDefaults) {
		t.Errorf("m defaults %+v, want the API's", byID(t, got, "m").Defaults)
	}
	if !reflect.DeepEqual(byID(t, got, "n").Defaults, model.ProfileConfig{}) {
		t.Errorf("n defaults %+v, want none", byID(t, got, "n").Defaults)
	}
}

func TestNilEffortsStayNilAndEmptyEffortsStayEmpty(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{ID: "unknown"}, {ID: "none"}, {ID: "some"}},
		catalog.Entry{Provider: fakeType, ID: "none", ReasoningEfforts: []model.ReasoningEffort{}},
		catalog.Entry{Provider: fakeType, ID: "some", ReasoningEfforts: []model.ReasoningEffort{"low"}},
	)
	got := listChat(t, r)
	if efforts := byID(t, got, "unknown").ReasoningEfforts; efforts != nil {
		t.Errorf("unknown efforts %#v, want nil", efforts)
	}
	if efforts := byID(t, got, "none").ReasoningEfforts; efforts == nil || len(efforts) != 0 {
		t.Errorf("none efforts %#v, want an empty non-nil list", efforts)
	}
	if efforts := byID(t, got, "some").ReasoningEfforts; !slices.Equal(efforts, []model.ReasoningEffort{"low"}) {
		t.Errorf("some efforts %v, want [low]", efforts)
	}
}

func TestTheProvidersThinkingValuesWinOverTheRowAndTheRowFillsTheRest(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{
			{ID: "told", ThinkingTypes: []model.ThinkingType{"adaptive"}, ThinkingDisplays: []model.ThinkingDisplay{}},
			{ID: "untold"},
		},
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "",
			ThinkingTypes:    []model.ThinkingType{"adaptive", "disabled"},
			ThinkingDisplays: []model.ThinkingDisplay{"summarized"}},
	)
	got := listChat(t, r)
	told := byID(t, got, "told")
	if !slices.Equal(told.ThinkingTypes, []model.ThinkingType{"adaptive"}) {
		t.Errorf("told types %v, want the provider's [adaptive]", told.ThinkingTypes)
	}
	if told.ThinkingDisplays == nil || len(told.ThinkingDisplays) != 0 {
		t.Errorf("told displays %#v, want the provider's empty list", told.ThinkingDisplays)
	}
	untold := byID(t, got, "untold")
	if !slices.Equal(untold.ThinkingTypes, []model.ThinkingType{"adaptive", "disabled"}) ||
		!slices.Equal(untold.ThinkingDisplays, []model.ThinkingDisplay{"summarized"}) {
		t.Errorf("untold types %v, displays %v; want the row's", untold.ThinkingTypes, untold.ThinkingDisplays)
	}
}

func TestAnEmbeddingModelHasNoThinkingValues(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{ID: "e", ThinkingTypes: []model.ThinkingType{"adaptive"}}},
		catalog.Entry{Provider: fakeType, ID: "e", Role: catalog.RoleEmbedding,
			ThinkingDisplays: []model.ThinkingDisplay{"summarized"}},
	)
	got := byID(t, listEmbedding(t, r), "e")
	if got.ThinkingTypes != nil || got.ThinkingDisplays != nil {
		t.Fatalf("types %v, displays %v; want nil for both", got.ThinkingTypes, got.ThinkingDisplays)
	}
}

func TestTheRowsOtherFieldsReachTheListing(t *testing.T) {
	r, _ := catalogRegistry(
		[]ProviderModel{{ID: "m"}},
		catalog.Entry{Provider: fakeType, ID: "m", Flagship: true, Dimensions: 1024,
			RequiredParameters: []model.Parameter{model.ParameterMaxTokens}},
	)
	got := listChat(t, r)[0]
	if !got.Flagship || got.Dimensions != 1024 || !slices.Equal(got.RequiredParameters, []model.Parameter{model.ParameterMaxTokens}) {
		t.Fatalf("got %+v", got)
	}
}

func TestAListingLooksUpTheCatalogIDOrTheID(t *testing.T) {
	const arn = "arn:aws:bedrock:us-east-1:1:application-inference-profile/abc"
	for _, tc := range []struct{ name, listedID, catalogID, rowID string }{
		{"the catalog ID when it is set", arn, "us.x", "us.x"},
		{"the ID when the catalog ID is empty", "m", "", "m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := catalogRegistry(
				[]ProviderModel{{ID: tc.listedID, CatalogID: tc.catalogID}},
				catalog.Entry{Provider: fakeType, ID: tc.rowID, Flagship: true},
			)
			if got := listChat(t, r)[0]; got.ID != tc.listedID || !got.Flagship {
				t.Fatalf("got ID %q flagship %v; want the listed ID %q and the row of %q", got.ID, got.Flagship, tc.listedID, tc.rowID)
			}
		})
	}
}

func TestWithTheZeroTableTheListingIsTheAPIsWithTheProviderList(t *testing.T) {
	apiBounds := map[model.Parameter]catalog.Bounds{model.ParameterTemperature: {Max: 1, Step: 0.01}}
	r := NewRegistry()
	RegisterIn(r, &fakeProvider{
		typ:    fakeType,
		params: []model.Parameter{model.ParameterMaxTokens, model.ParameterTemperature},
		models: []ProviderModel{{ID: "m", DisplayName: "M", Bounds: apiBounds}},
	})
	got := listChat(t, r)
	want := []ListedModel{{
		ID:                  "m",
		DisplayName:         "M",
		Role:                catalog.RoleChat,
		SupportedParameters: []model.Parameter{model.ParameterMaxTokens, model.ParameterTemperature},
		Bounds:              apiBounds,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestProviderRowIsTheDefaultRowOnly(t *testing.T) {
	r, _ := catalogRegistry(nil,
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "", ReasoningEfforts: []model.ReasoningEffort{"low"}},
		catalog.Entry{Provider: fakeType, Prefix: true, ID: "o", Flagship: true},
		catalog.Entry{Provider: fakeType, ID: "o3", Dimensions: 3},
	)
	got, err := r.ProviderRow(fakeType)
	if err != nil {
		t.Fatal(err)
	}
	want := catalog.Entry{ReasoningEfforts: []model.ReasoningEffort{"low"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestProviderRowOfAnUnknownTypeIsAnError(t *testing.T) {
	if _, err := NewRegistry().ProviderRow(fakeType); !errors.Is(err, ErrUnknownProviderType) {
		t.Fatalf("got %v, want ErrUnknownProviderType", err)
	}
}

func TestATypeWithNoEmbeddingProviderHasNoEmbeddingParameters(t *testing.T) {
	r, _ := newFake()
	if _, err := r.SupportedEmbeddingParameters(model.ProviderTypeAnthropic); !errors.Is(err, ErrNoEmbeddingProvider) {
		t.Fatalf("got %v, want ErrNoEmbeddingProvider", err)
	}
	if _, err := r.SupportedEmbeddingParameters(model.ProviderTypeCerebras); !errors.Is(err, ErrUnknownProviderType) {
		t.Fatalf("got %v, want ErrUnknownProviderType", err)
	}
}

// Listing models stops after listTimeout when the provider gives no answer.
func TestAListingStopsAtItsTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, p := newFake()
		p.block = true
		started := time.Now()
		_, err := r.ListModels(context.Background(), model.ProviderTypeAnthropic, json.RawMessage(fakeRaw), fakeSecrets)
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) != listTimeout {
			t.Errorf("after %s: %v; want the listing stopped at %s", time.Since(started), err, listTimeout)
		}
	})
}
