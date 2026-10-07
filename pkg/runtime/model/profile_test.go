package model

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/partite-ai/optional"
)

func TestSetParametersReturnsOnlyTheFieldsWithAValue(t *testing.T) {
	conf := ProfileConfig{
		Model:       "m",
		MaxTokens:   optional.Of(10),
		Temperature: optional.Nil[float64](),
		TopK:        optional.Of(3),
	}
	got := conf.SetParameters()
	want := []Parameter{ParameterMaxTokens, ParameterTopK}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

// Rows written by the old per-provider structs must read into the shared one.
func TestAnAnthropicRowWithAnIntegerMaxTokensReads(t *testing.T) {
	raw := `{"model":"claude-sonnet-4-6","maxTokens":64000,"thinkingBudgetTokens":10000}`
	var conf ProfileConfig
	if err := json.Unmarshal([]byte(raw), &conf); err != nil {
		t.Fatal(err)
	}
	if conf.MaxTokens.Value() != 64000 || conf.ThinkingBudgetTokens.Value() != 10000 {
		t.Fatalf("got %+v", conf)
	}
	if conf.Temperature.HasValue() {
		t.Fatal("temperature should be absent")
	}
}

func TestAnOpenAIRowWithANullMaxTokensReadsAsAbsent(t *testing.T) {
	raw := `{"model":"o3","maxTokens":null,"reasoningEffort":"high"}`
	var conf ProfileConfig
	if err := json.Unmarshal([]byte(raw), &conf); err != nil {
		t.Fatal(err)
	}
	if conf.MaxTokens.HasValue() {
		t.Fatal("maxTokens should be absent")
	}
	if conf.ReasoningEffort.Value() != ReasoningEffort("high") {
		t.Fatalf("got %q", conf.ReasoningEffort.Value())
	}
	if got := conf.SetParameters(); !reflect.DeepEqual(got, []Parameter{ParameterReasoningEffort}) {
		t.Fatalf("got %v", got)
	}
}

func TestAGoogleRowReads(t *testing.T) {
	raw := `{"model":"gemini-2.5-pro","maxTokens":null,"topK":40}`
	var conf ProfileConfig
	if err := json.Unmarshal([]byte(raw), &conf); err != nil {
		t.Fatal(err)
	}
	if conf.TopK.Value() != 40 || conf.Model != "gemini-2.5-pro" {
		t.Fatalf("got %+v", conf)
	}
}

func TestAnUnsetParameterIsOmittedWhenWritten(t *testing.T) {
	conf := ProfileConfig{Model: "m", MaxTokens: optional.Of(5)}
	out, err := json.Marshal(conf)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != `{"model":"m","maxTokens":5}` {
		t.Fatalf("got %s", out)
	}
}

func TestAnEmbeddingRowOfEachProviderReads(t *testing.T) {
	for _, raw := range []string{
		`{"model":"text-embedding-3-small","dimensions":1536,"sendDimensions":true}`,
		`{"model":"gemini-embedding-001","dimensions":768,"taskType":"RETRIEVAL_DOCUMENT"}`,
	} {
		var conf EmbeddingProfileConfig
		if err := json.Unmarshal([]byte(raw), &conf); err != nil {
			t.Fatal(err)
		}
		if conf.Model == "" || conf.Dimensions == 0 {
			t.Fatalf("got %+v from %s", conf, raw)
		}
	}
}

func TestEveryNamedReasoningEffortIsValidAndAnyOtherValueIsNot(t *testing.T) {
	for _, e := range []ReasoningEffort{ReasoningEffortNone, ReasoningEffortMinimal, ReasoningEffortLow,
		ReasoningEffortMedium, ReasoningEffortHigh, ReasoningEffortXHigh, ReasoningEffortMax} {
		if !e.Valid() {
			t.Errorf("%q.Valid() = false, want true", e)
		}
	}
	for _, e := range []ReasoningEffort{"", "adaptive", "LOW"} {
		if e.Valid() {
			t.Errorf("%q.Valid() = true, want false", e)
		}
	}
}
