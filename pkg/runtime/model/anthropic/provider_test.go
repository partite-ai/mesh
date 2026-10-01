package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/anthropics/anthropic-sdk-go/packages/param"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func TestAnEmptyKeyDoesNotValidate(t *testing.T) {
	if err := (&ModelProviderConfig{}).Validate(); err == nil {
		t.Fatal("expected an error")
	}
	if err := (&ModelProviderConfig{ApiKey: "k"}).Validate(); err != nil {
		t.Fatal(err)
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
	m, err := p.NewModel(context.Background(), &ModelProviderConfig{ApiKey: "k"}, profile)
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
}

// modelsPage is one Models API page: an adaptive-only model with effort,
// and an old model with neither thinking nor effort.
const modelsPage = `{"data":[
{"id":"claude-opus-5","display_name":"Claude Opus 5","type":"model","created_at":"2026-07-24T00:00:00Z","max_tokens":128000,"max_input_tokens":1000000,
 "capabilities":{"thinking":{"supported":true,"types":{"adaptive":{"supported":true},"enabled":{"supported":false}}},"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":true},"high":{"supported":true},"xhigh":{"supported":true},"max":{"supported":true}}}},
{"id":"claude-3-5-haiku","display_name":"Haiku","type":"model","created_at":"2024-01-01T00:00:00Z","max_tokens":8192,"max_input_tokens":200000,
 "capabilities":{"thinking":{"supported":false,"types":{"adaptive":{"supported":false},"enabled":{"supported":false}}},"effort":{"supported":false}}}
],"has_more":false,"first_id":"claude-opus-5","last_id":"claude-3-5-haiku"}`

// TestSamplingParametersStopAtTheOpus47ReleaseDate checks the created_at
// boundary: a model released before the cutoff keeps the three sampling
// parameters, and a model released on the cutoff or after it does not. An
// epoch created_at counts as before the cutoff.
func TestSamplingParametersStopAtTheOpus47ReleaseDate(t *testing.T) {
	sampling := []model.Parameter{model.ParameterTemperature, model.ParameterTopP, model.ParameterTopK}
	cases := []struct {
		name      string
		createdAt time.Time
		keeps     bool
	}{
		{"the second before the cutoff", samplingCutoff.Add(-time.Second), true},
		{"the cutoff", samplingCutoff, false},
		{"after the cutoff", samplingCutoff.AddDate(0, 3, 0), false},
		{"the epoch", time.Unix(0, 0).UTC(), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := parametersFor(anthropic.ModelInfo{CreatedAt: c.createdAt})
			for _, p := range sampling {
				if slices.Contains(got, p) != c.keeps {
					t.Fatalf("created %s: keeps %s = %v, want %v", c.createdAt, p, !c.keeps, c.keeps)
				}
			}
		})
	}
}

func TestListingReadsCapabilitiesIntoThePerModelParameters(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, modelsPage)
	}))
	defer srv.Close()
	got, err := anthropicProvider{baseURL: srv.URL}.ListModels(context.Background(), &ModelProviderConfig{ApiKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].DisplayName != "Claude Opus 5" || got[0].Defaults.MaxTokens.Value() != 128000 {
		t.Fatalf("got %+v", got)
	}
	wantOpus := []model.Parameter{model.ParameterMaxTokens, model.ParameterReasoningEffort, model.ParameterThinkingType, model.ParameterThinkingDisplay}
	if !reflect.DeepEqual(got[0].SupportedParameters, wantOpus) {
		t.Fatalf("opus parameters %v", got[0].SupportedParameters)
	}
	if got[0].Defaults.ReasoningEffort.Value() != "medium" || got[1].Defaults.ReasoningEffort.HasValue() {
		t.Fatalf("reasoningEffort defaults %q, %q", got[0].Defaults.ReasoningEffort.Value(), got[1].Defaults.ReasoningEffort.Value())
	}
	wantHaiku := []model.Parameter{
		model.ParameterMaxTokens, model.ParameterTemperature, model.ParameterTopP, model.ParameterTopK,
	}
	if !reflect.DeepEqual(got[1].SupportedParameters, wantHaiku) {
		t.Fatalf("haiku parameters %v", got[1].SupportedParameters)
	}
}

func TestListingAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		t.Skip("ANTHROPIC_API_KEY not set")
	}
	got, err := anthropicProvider{}.ListModels(context.Background(), &ModelProviderConfig{ApiKey: key})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 || got[0].DisplayName == "" || !got[0].Defaults.MaxTokens.HasValue() {
		t.Fatalf("got %+v", got)
	}
}

// TestSamplingCutoffAgainstTheRealAPI pins samplingCutoff to the live
// service. It sends one short message with a non-default temperature to
// every listed model: a model released on or after the cutoff must return a
// 400 error, and a model released before it must not. A model the key
// cannot use (403 or 404) is skipped. Each request asks for one output
// token. The test runs only with ANTHROPIC_API_KEY set.
func TestSamplingCutoffAgainstTheRealAPI(t *testing.T) {
	key := os.Getenv("ANTHROPIC_API_KEY")
	if key == "" {
		t.Skip("ANTHROPIC_API_KEY not set")
	}
	ctx := context.Background()
	client := anthropic.NewClient(option.WithAPIKey(key))
	pager := client.Models.ListAutoPaging(ctx, anthropic.ModelListParams{})
	for pager.Next() {
		info := pager.Current()
		t.Run(info.ID, func(t *testing.T) {
			_, err := client.Messages.New(ctx, anthropic.MessageNewParams{
				Model:       anthropic.Model(info.ID),
				MaxTokens:   1,
				Temperature: param.NewOpt(0.5),
				Messages:    []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("hi"))},
			})
			var apiErr *anthropic.Error
			if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusForbidden || apiErr.StatusCode == http.StatusNotFound) {
				t.Skipf("no access: %v", err)
			}
			rejects := !info.CreatedAt.Before(samplingCutoff)
			switch {
			case rejects && err == nil:
				t.Errorf("released %s, on or after the cutoff, but accepted temperature", info.CreatedAt.Format(time.DateOnly))
			case rejects && (apiErr == nil || apiErr.StatusCode != http.StatusBadRequest):
				t.Errorf("released %s, on or after the cutoff, but the error is not a 400: %v", info.CreatedAt.Format(time.DateOnly), err)
			case !rejects && err != nil:
				t.Errorf("released %s, before the cutoff, but temperature failed: %v", info.CreatedAt.Format(time.DateOnly), err)
			}
		})
	}
	if err := pager.Err(); err != nil {
		t.Fatal(err)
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
	raw, _ := json.Marshal(&ModelProviderConfig{ApiKey: key})
	if err := provider.ProbeCredentials(ctx, model.ProviderTypeAnthropic, raw); err != nil {
		t.Fatalf("good key: %v", err)
	}

	bad := key[:len(key)-1] + flip(key[len(key)-1])
	badRaw, _ := json.Marshal(&ModelProviderConfig{ApiKey: bad})
	err := provider.ProbeCredentials(ctx, model.ProviderTypeAnthropic, badRaw)
	t.Logf("bad key: %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("bad key: %v", err)
	}

	if err := provider.ProbeModel(ctx, model.ProviderTypeAnthropic, raw,
		&model.ProfileConfig{Model: "claude-haiku-4-5", MaxTokens: optional.Of(16)}); err != nil {
		t.Fatalf("known-good profile: %v", err)
	}
	err = provider.ProbeModel(ctx, model.ProviderTypeAnthropic, raw,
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
