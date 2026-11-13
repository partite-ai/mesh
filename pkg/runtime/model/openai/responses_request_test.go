package openai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/openai/openai-go/responses"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func outputItem(t *testing.T, raw string) responses.ResponseOutputItemUnion {
	t.Helper()
	var item responses.ResponseOutputItemUnion
	if err := json.Unmarshal([]byte(raw), &item); err != nil {
		t.Fatal(err)
	}
	return item
}

// A request that asks for no summary gets a reasoning item with an empty
// summary, which reads as no thoughts.
func TestThoughtsJoinTheSummaries(t *testing.T) {
	empty := modelResponseThinking{part: outputItem(t, `{"id":"rs_1","type":"reasoning","summary":[]}`)}
	if got := empty.GetThoughts(); got != "" {
		t.Errorf("empty summary = %q", got)
	}
	two := modelResponseThinking{part: outputItem(t, `{"id":"rs_1","type":"reasoning","summary":[{"type":"summary_text","text":"a"},{"type":"summary_text","text":"b"}]}`)}
	if got := two.GetThoughts(); got != "a\n\nb" {
		t.Errorf("two summaries = %q", got)
	}
}

func TestTextJoinsTheContentParts(t *testing.T) {
	text := modelResponseText{part: outputItem(t, `{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"a","annotations":[]},{"type":"output_text","text":"b","annotations":[]}]}`)}
	if got := text.GetText(); got != "ab" {
		t.Errorf("text = %q", got)
	}
	empty := modelResponseText{part: outputItem(t, `{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[]}`)}
	if got := empty.GetText(); got != "" {
		t.Errorf("empty message = %q", got)
	}
}

func recordedModel(t *testing.T, response string, conf *model.ProfileConfig) (model.Model, *modeltest.RequestRecorder) {
	t.Helper()
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: response}
	srv := httptest.NewServer(rec)
	t.Cleanup(srv.Close)
	m, err := openAIProvider{baseURL: srv.URL}.NewModel(context.Background(), &ModelProviderConfig{}, provider.GivenSecrets{APIKeySecret: []byte("k")}, conf, model.ModelOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return m, rec
}

// A request stores nothing, asks for the encrypted reasoning, asks for
// summaries under display summarized, and holds structured output strictly.
func TestRequestSettings(t *testing.T) {
	answer := `{"id":"resp_1","object":"response","created_at":1,"status":"completed","model":"m","output":[
{"id":"msg_1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"{\"city\":\"Paris\"}","annotations":[]}]}
],"parallel_tool_calls":true,"tool_choice":"auto","tools":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0}}}`
	m, rec := recordedModel(t, answer, &model.ProfileConfig{Model: "gpt-6-astra", ThinkingDisplay: optional.Of(thinkingDisplaySummarized)})
	_, err := m.HandleRequest(context.Background(), &model.Request{
		Parts:        []model.MessagePart{model.NewUserMessagePart(serializable.VString("where?"))},
		OutputSchema: cityOutputSchema{},
	})
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Store     *bool    `json:"store"`
		Include   []string `json:"include"`
		Reasoning struct {
			Summary string `json:"summary"`
		} `json:"reasoning"`
		Text struct {
			Format struct {
				Strict bool `json:"strict"`
			} `json:"format"`
		} `json:"text"`
	}
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Store == nil || *body.Store {
		t.Errorf("store = %v, want false", body.Store)
	}
	if len(body.Include) != 1 || body.Include[0] != "reasoning.encrypted_content" {
		t.Errorf("include = %v", body.Include)
	}
	if body.Reasoning.Summary != "auto" {
		t.Errorf("reasoning.summary = %q, want auto", body.Reasoning.Summary)
	}
	if !body.Text.Format.Strict {
		t.Error("structured output is not strict")
	}
}

type cityOutputSchema struct{}

func (cityOutputSchema) EncodeJSONSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"city": map[string]any{"type": "string"}},
		"required":             []any{"city"},
		"additionalProperties": false,
	}
}

func TestAnIncompleteResponseIsAnError(t *testing.T) {
	cut := `{"id":"resp_1","object":"response","created_at":1,"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"model":"m","output":[
{"id":"rs_1","type":"reasoning","summary":[]}
],"parallel_tool_calls":true,"tool_choice":"auto","tools":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":1}}}`
	m, _ := recordedModel(t, cut, &model.ProfileConfig{Model: "gpt-6-astra"})
	_, err := m.HandleRequest(context.Background(), model.NewRequest(model.NewUserMessagePart(serializable.VString("go"))))
	if err == nil || !strings.Contains(err.Error(), "max_output_tokens") || !errors.Is(err, model.ErrOutputTokenLimit) {
		t.Fatalf("err = %v, want an incomplete response error at the token limit", err)
	}
}

// A reasoning item is sent back with its encrypted content. One stored without
// it refers to a response OpenAI no longer keeps, so it is left out.
func TestReasoningItemsWithoutEncryptedContentAreLeftOut(t *testing.T) {
	m, rec := recordedModel(t, toolCallResponse, &model.ProfileConfig{Model: "gpt-6-astra"})
	question := model.NewUserMessagePart(serializable.VString("hi"))
	history := []model.MessagePart{
		question,
		modelResponseThinking{part: outputItem(t, `{"id":"rs_old","type":"reasoning","summary":[]}`)},
		modelResponseThinking{part: outputItem(t, `{"id":"rs_new","type":"reasoning","summary":[],"encrypted_content":"enc"}`)},
		modelResponseText{part: outputItem(t, `{"id":"msg_1","type":"message","status":"completed","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Looking.","annotations":[]}]}`)},
	}
	if _, err := m.HandleRequest(context.Background(), model.NewRequest(history...)); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Input []map[string]any `json:"input"`
	}
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	var reasoningIDs []string
	for _, item := range body.Input {
		switch item["type"] {
		case "reasoning":
			reasoningIDs = append(reasoningIDs, fmt.Sprint(item["id"]))
			if item["encrypted_content"] != "enc" {
				t.Errorf("reasoning item went back as %v", item)
			}
		case "message":
			if item["role"] == "assistant" && item["phase"] != "commentary" {
				t.Errorf("assistant message lost its phase: %v", item)
			}
		}
	}
	if strings.Join(reasoningIDs, ",") != "rs_new" {
		t.Errorf("reasoning items sent = %v, want rs_new alone", reasoningIDs)
	}
}

// A tool output with an image is a list of content items. One with text only
// stays a string.
func TestToolOutputCarriesImages(t *testing.T) {
	resources := model.NewResources([]resource.Handle{
		resource.NewHandle("r1", resource.NewToolMedia(assettest.New("a1", "image/png", []byte("png")), "conn", false)),
	}, resourceContentRenderMode)
	withImage := model.NewToolOutputPart("call_1", []serializable.Value{serializable.VString("a chart"), resource.Reference("r1")}, false)
	if err := resources.LoadContent(context.Background(), []model.MessagePart{withImage}); err != nil {
		t.Fatal(err)
	}

	var encoder partEncoder
	model.NewResourcesPart(resources).EncodeMessagePart(&encoder)
	withImage.EncodeMessagePart(&encoder)
	encoder.EncodeToolOutput("call_2", []serializable.Value{serializable.VString("plain")}, false)
	params, err := encoder.CreateRequest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	var items []struct {
		CallID string          `json:"call_id"`
		Output json.RawMessage `json:"output"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %s", raw)
	}
	var withImageItems []map[string]any
	if err := json.Unmarshal(items[0].Output, &withImageItems); err != nil {
		t.Fatalf("output with an image is not a list: %s", items[0].Output)
	}
	if len(withImageItems) != 3 || withImageItems[0]["type"] != "input_text" || withImageItems[1]["type"] != "input_text" || withImageItems[2]["type"] != "input_image" ||
		!strings.HasPrefix(fmt.Sprint(withImageItems[2]["image_url"]), "data:image/png;base64,") {
		t.Errorf("output = %s", items[0].Output)
	}
	var plain string
	if err := json.Unmarshal(items[1].Output, &plain); err != nil || !strings.Contains(plain, "plain") {
		t.Errorf("text-only output = %s, want a string", items[1].Output)
	}
}

func TestValidateProfile(t *testing.T) {
	for _, c := range []struct {
		name    string
		profile model.ProfileConfig
		wantErr string
	}{
		{"temperature with the effort unset", model.ProfileConfig{Model: "gpt-6-astra", Temperature: optional.Of(0.5)}, ""},
		{"temperature at effort medium", model.ProfileConfig{Model: "gpt-6-astra", Temperature: optional.Of(0.5), ReasoningEffort: optional.Of(model.ReasoningEffort("medium"))}, "reasoningEffort none"},
		{"top_p at effort low", model.ProfileConfig{Model: "gpt-5.6-terra", TopP: optional.Of(0.9), ReasoningEffort: optional.Of(model.ReasoningEffort("low"))}, "reasoningEffort none"},
		{"temperature at effort none", model.ProfileConfig{Model: "gpt-6-luna", Temperature: optional.Of(0.5), ReasoningEffort: optional.Of(model.ReasoningEffort("none"))}, ""},
		{"temperature on a model that does not reason", model.ProfileConfig{Model: "gpt-4.1", Temperature: optional.Of(0.5)}, ""},
		{"summaries", model.ProfileConfig{Model: "gpt-6-astra", ThinkingDisplay: optional.Of(thinkingDisplaySummarized)}, ""},
		{"updates", model.ProfileConfig{Model: "gpt-6-astra", ThinkingDisplay: optional.Of(model.ThinkingDisplay("updates"))}, "thinkingDisplay"},
		{"summaries on a model that does not reason", model.ProfileConfig{Model: "gpt-4.1", ThinkingDisplay: optional.Of(thinkingDisplaySummarized)}, "does not reason"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := openAIProvider{}.ValidateProfile(&c.profile)
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("error = %v, want one containing %q", err, c.wantErr)
			}
		})
	}
}
