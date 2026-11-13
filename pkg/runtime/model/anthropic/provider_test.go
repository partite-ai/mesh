package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/credential"
	"github.com/partite-ai/mesh/pkg/log"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestAProviderWithNoKeyIsRefused(t *testing.T) {
	_, err := anthropicProvider{}.NewModel(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{},
		&model.ProfileConfig{Model: "claude-haiku-4-5", MaxTokens: optional.Of(16)}, model.ModelOptions{})
	if !errors.Is(err, credential.ErrNotFound) || !strings.Contains(err.Error(), "apiKey is not set") {
		t.Fatalf("got %v, want apiKey not set", err)
	}
}

// The ANTHROPIC_* variables belong to whoever runs the binary. A provider's
// requests are sent to the Anthropic API with only its own key.
func TestTheClientIgnoresTheEnvironment(t *testing.T) {
	t.Setenv("ANTHROPIC_BASE_URL", "http://operator.example")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "operator-token")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Operator: yes")

	var sent *http.Request
	stop := errors.New("stop")
	client := newClient("tenant-key", option.WithMaxRetries(0),
		option.WithMiddleware(func(r *http.Request, _ option.MiddlewareNext) (*http.Response, error) {
			sent = r
			return nil, stop
		}))
	if _, err := client.Models.List(t.Context(), anthropic.ModelListParams{}); !errors.Is(err, stop) {
		t.Fatalf("List() = %v, want the middleware's error", err)
	}

	if sent.URL.Host != "api.anthropic.com" {
		t.Errorf("host = %q, want api.anthropic.com", sent.URL.Host)
	}
	if got := sent.Header.Get("X-Api-Key"); got != "tenant-key" {
		t.Errorf("X-Api-Key = %q, want tenant-key", got)
	}
	if got := sent.Header.Get("Authorization"); got != "" {
		t.Errorf("Authorization = %q, want none", got)
	}
	if got := sent.Header.Get("X-Operator"); got != "" {
		t.Errorf("X-Operator = %q, want none", got)
	}
}

func TestAProfileNeedsMaxTokens(t *testing.T) {
	p := anthropicProvider{}
	if err := p.ValidateProfile(&model.ProfileConfig{Model: "m"}); err == nil {
		t.Fatal("expected an error")
	}
	if err := p.ValidateProfile(&model.ProfileConfig{Model: "m", MaxTokens: optional.Of(1024)}); err != nil {
		t.Fatal(err)
	}
}

func TestReasoningEffortIsCheckedAgainstTheAcceptedSet(t *testing.T) {
	p := anthropicProvider{}
	for _, ok := range []string{"low", "medium", "high", "xhigh", "max"} {
		profile := &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(1024), ReasoningEffort: optional.Of(model.ReasoningEffort(ok))}
		if err := p.ValidateProfile(profile); err != nil {
			t.Fatalf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"none", "minimal"} {
		profile := &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(1024), ReasoningEffort: optional.Of(model.ReasoningEffort(bad))}
		if err := p.ValidateProfile(profile); err == nil {
			t.Fatalf("%s should be rejected", bad)
		}
	}
}

// stream is the smallest Messages API event stream that yields one text
// block. The SDK accumulates it into a message with one part.
const stream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":1}}

event: message_stop
data: {"type":"message_stop"}

`

func TestReasoningEffortGoesOutAsOutputConfigEffort(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		json.Unmarshal(raw, &body)
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, stream)
	}))
	defer srv.Close()
	p := anthropicProvider{baseURL: srv.URL}
	profile := &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(16), ReasoningEffort: optional.Of(model.ReasoningEffort("xhigh"))}
	m, err := p.NewModel(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")}, profile, model.ModelOptions{})
	if err != nil {
		t.Fatal(err)
	}
	parts, err := m.HandleRequest(context.Background(), model.NewRequest(model.NewUserMessagePart(serializable.VString("hi"))))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 1 {
		t.Fatalf("got %d parts", len(parts))
	}
	outputConfig, _ := body["output_config"].(map[string]any)
	if outputConfig["effort"] != "xhigh" {
		t.Fatalf("output_config = %v", body["output_config"])
	}
	if body["model"] != profile.Model {
		t.Fatalf("model = %v, want %s", body["model"], profile.Model)
	}
}

// modelsPage is one Models API page: two adaptive-only models with effort,
// and an old model with neither thinking nor effort.
const modelsPage = `{"data":[
{"id":"claude-opus-5","display_name":"Claude Opus 5","type":"model","created_at":"2026-07-24T00:00:00Z","max_tokens":128000,"max_input_tokens":1000000,
 "capabilities":{"thinking":{"supported":true,"types":{"adaptive":{"supported":true},"enabled":{"supported":false}}},"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true}}}},
{"id":"claude-haiku-5-5","display_name":"Claude Haiku 5.5","type":"model","created_at":"2026-10-07T00:00:00Z","max_tokens":128000,"max_input_tokens":1000000,
 "capabilities":{"thinking":{"supported":true,"types":{"adaptive":{"supported":true},"enabled":{"supported":false}}},"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true}}}},
{"id":"claude-3-5-haiku","display_name":"Haiku","type":"model","created_at":"2024-01-01T00:00:00Z","max_tokens":8192,"max_input_tokens":200000,
 "capabilities":{"thinking":{"supported":false,"types":{"adaptive":{"supported":false},"enabled":{"supported":false}}},"effort":{"supported":false}}}
],"has_more":false,"first_id":"claude-opus-5","last_id":"claude-3-5-haiku"}`

func TestListingReadsCapabilitiesIntoThePerModelParameters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, modelsPage)
	}))
	defer srv.Close()
	got, err := anthropicProvider{baseURL: srv.URL}.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].DisplayName != "Claude Opus 5" {
		t.Fatalf("got %+v", got)
	}
	// Opus has adaptive thinking only and the effort capability.
	wantOpus := []model.Parameter{
		model.ParameterMaxTokens, model.ParameterTemperature, model.ParameterTopP, model.ParameterTopK,
		model.ParameterReasoningEffort, model.ParameterThinkingType, model.ParameterThinkingDisplay,
	}
	if !reflect.DeepEqual(got[0].SupportedParameters, wantOpus) {
		t.Fatalf("opus parameters %v", got[0].SupportedParameters)
	}
	wantHaiku := []model.Parameter{
		model.ParameterMaxTokens, model.ParameterTemperature, model.ParameterTopP, model.ParameterTopK,
	}
	if !reflect.DeepEqual(got[2].SupportedParameters, wantHaiku) {
		t.Fatalf("haiku parameters %v", got[2].SupportedParameters)
	}
}

func TestListingReadsThinkingValuesPerModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, modelsPage)
	}))
	defer srv.Close()
	got, err := anthropicProvider{baseURL: srv.URL}.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")})
	if err != nil {
		t.Fatal(err)
	}
	summaryOrNothing := []model.ThinkingDisplay{thinkingDisplaySummarized, thinkingDisplayOmitted}
	for _, c := range []struct {
		id       string
		types    []model.ThinkingType
		displays []model.ThinkingDisplay
	}{
		// The API reports no enabled thinking for either 5-series model.
		{"claude-opus-5", []model.ThinkingType{thinkingTypeAdaptive, thinkingTypeDisabled}, summaryOrNothing},
		{"claude-haiku-5-5", []model.ThinkingType{thinkingTypeAdaptive, thinkingTypeDisabled}, summaryOrNothing},
		{"claude-3-5-haiku", []model.ThinkingType{}, []model.ThinkingDisplay{}},
	} {
		i := slices.IndexFunc(got, func(m provider.ProviderModel) bool { return m.ID == c.id })
		if i < 0 {
			t.Fatalf("%s is not listed", c.id)
		}
		if !reflect.DeepEqual(got[i].ThinkingTypes, c.types) {
			t.Errorf("%s types %#v, want %#v", c.id, got[i].ThinkingTypes, c.types)
		}
		if !reflect.DeepEqual(got[i].ThinkingDisplays, c.displays) {
			t.Errorf("%s displays %#v, want %#v", c.id, got[i].ThinkingDisplays, c.displays)
		}
	}
}

func TestListingAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		t.Skip("ANTHROPIC_API_KEY not set")
	}
	got, err := anthropicProvider{}.ListModels(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte(key)})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].DisplayName == "" || got[0].SupportedParameters == nil {
		t.Fatalf("got %+v", got)
	}
}

// This test spends one listing and one short generation on the account of
// ANTHROPIC_API_KEY.
func TestProbesAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		t.Skip("ANTHROPIC_API_KEY not set")
	}
	ctx := context.Background()
	raw := json.RawMessage(`{}`)
	secrets := provider.GivenSecrets{APIKeySecret: []byte(key)}
	if err := provider.ProbeCredentials(ctx, model.ProviderTypeAnthropic, raw, secrets); err != nil {
		t.Fatalf("good key: %v", err)
	}

	bad := key[:len(key)-1] + flip(key[len(key)-1])
	err := provider.ProbeCredentials(ctx, model.ProviderTypeAnthropic, raw, provider.GivenSecrets{APIKeySecret: []byte(bad)})
	t.Logf("bad key: %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("bad key: %v", err)
	}

	if err := provider.ProbeModel(ctx, model.ProviderTypeAnthropic, raw, secrets,
		&model.ProfileConfig{Model: "claude-haiku-4-5", MaxTokens: optional.Of(16)}); err != nil {
		t.Fatalf("known-good profile: %v", err)
	}
	err = provider.ProbeModel(ctx, model.ProviderTypeAnthropic, raw, secrets,
		&model.ProfileConfig{Model: "no-such-model", MaxTokens: optional.Of(16)})
	t.Logf("unknown model: %v", err)
	if !errors.Is(err, provider.ErrProbeFailed) {
		t.Fatalf("unknown model: %v", err)
	}
}

// flip returns another character of the same class, so a key stays the
// same length and shape and differs in one position.
func flip(c byte) string {
	if c == 'a' {
		return "b"
	}
	return "a"
}

func TestTheRulesOfAModelThatAlwaysThinksRejectThinkingOffForAnyProfileModel(t *testing.T) {
	profile := &model.ProfileConfig{Model: "claude-sonnet-4-5", ThinkingType: optional.Of(model.ThinkingType("disabled")), MaxTokens: optional.Of(16)}
	if err := RulesFor("claude-sonnet-4-5").Validate(profile); err != nil {
		t.Fatalf("an older-generation rule should accept thinkingType disabled: %v", err)
	}
	err := RulesFor("claude-sonnet-5-5").Validate(profile)
	if err == nil {
		t.Fatal("a model that always thinks should reject thinkingType disabled")
	}
	if !strings.Contains(err.Error(), "claude-sonnet-5-5") || strings.Contains(err.Error(), "claude-sonnet-4-5") {
		t.Fatalf("the error should name the rules ID, not the profile model: %v", err)
	}
}

func TestSupportedParametersReturnsACopy(t *testing.T) {
	first := SupportedParameters()
	first[0] = "changed"
	if second := SupportedParameters(); second[0] != model.ParameterMaxTokens {
		t.Fatalf("the result shares storage with the package list: %v", second)
	}
}

// A request the API refuses is logged by its shape, never by what the
// conversation says.
func TestARefusedRequestIsLoggedWithoutItsContent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"prompt is too long"}}`)
	}))
	defer srv.Close()
	p := anthropicProvider{baseURL: srv.URL}
	profile := &model.ProfileConfig{Model: "m", MaxTokens: optional.Of(16)}
	m, err := p.NewModel(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")}, profile, model.ModelOptions{})
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	ctx := log.WithLogger(context.Background(), slog.New(slog.NewTextHandler(&logs, nil)))
	_, err = m.HandleRequest(ctx, model.NewRequest(model.NewUserMessagePart(serializable.VString("my account number is 1234"))))
	if err == nil {
		t.Fatal("HandleRequest succeeded, want the API's refusal")
	}
	if strings.Contains(logs.String(), "1234") {
		t.Errorf("the log has the conversation in it:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), "messages=1") {
		t.Errorf("the log does not say how many messages were sent:\n%s", logs.String())
	}
}
