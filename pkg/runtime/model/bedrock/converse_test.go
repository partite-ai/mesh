package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/serializable/serde"
	"github.com/partite-ai/mesh/pkg/trace"
	"github.com/partite-ai/optional"
)

const (
	novaID     = "us.amazon.nova-2-lite-v1:0"
	gptOSSID   = "openai.gpt-oss-120b-1:0"
	maverickID = "us.meta.llama4-maverick-17b-instruct-v1:0"
)

// converseAnswer is a Converse answer with reasoning, text, and a tool call
// whose input has several keys. gpt-oss sends reasoning with no signature.
const converseAnswer = `{"output":{"message":{"role":"assistant","content":[` +
	`{"reasoningContent":{"reasoningText":{"text":"I should look it up."}}},` +
	`{"text":"Looking it up."},` +
	`{"toolUse":{"toolUseId":"tooluse_1","name":"lookup","input":{"query":"rows","limit":5,"filters":{"status":"open","owner":"me"}}}}]}},` +
	`"stopReason":"tool_use","usage":{"inputTokens":82,"outputTokens":59,"totalTokens":141}}`

// converseServer serves the control plane and a Converse answer. The recorder
// keeps the body of each Converse request.
func converseServer(t *testing.T, answer string) (bedrockProvider, *modeltest.RequestRecorder) {
	t.Helper()
	rec := &modeltest.RequestRecorder{ContentType: "application/json", Response: answer}
	p, _ := controlPlane(t, nil, rec.ServeHTTP)
	return p, rec
}

// lastBody sends the parts to the model and returns the request body it sent.
func lastBody(t *testing.T, m model.Model, rec *modeltest.RequestRecorder, parts ...model.MessagePart) map[string]any {
	t.Helper()
	if _, err := m.HandleRequest(context.Background(), model.NewRequest(parts...)); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestConverseSendsTheProfileSettings(t *testing.T) {
	p, rec := converseServer(t, converseAnswer)
	profile := &model.ProfileConfig{Model: novaID, MaxTokens: optional.Of(256), Temperature: optional.Of(0.5), TopP: optional.Of(0.25)}
	body := lastBody(t, newTestModel(t, p, profile, model.ModelOptions{}), rec, hello())
	want := map[string]any{"maxTokens": 256.0, "temperature": 0.5, "topP": 0.25}
	if got := body["inferenceConfig"]; !reflect.DeepEqual(got, want) {
		t.Errorf("inferenceConfig = %v, want %v", got, want)
	}
	if got, ok := body["additionalModelRequestFields"]; ok {
		t.Errorf("additionalModelRequestFields = %v, want none", got)
	}
}

func TestConverseReadsTextToolUseAndReasoning(t *testing.T) {
	p, _ := converseServer(t, converseAnswer)
	m := newTestModel(t, p, &model.ProfileConfig{Model: gptOSSID}, model.ModelOptions{})
	parts, err := m.HandleRequest(context.Background(), model.NewRequest(hello()))
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 {
		t.Fatalf("got %d parts, want 3: %#v", len(parts), parts)
	}
	reasoning, ok := parts[0].(model.ModelResponsePartThinking)
	if !ok || reasoning.GetThoughts() != "I should look it up." {
		t.Errorf("part 0 = %#v, want the reasoning", parts[0])
	}
	text, ok := parts[1].(model.ModelResponsePartText)
	if !ok || text.GetText() != "Looking it up." {
		t.Errorf("part 1 = %#v, want the text", parts[1])
	}
	call, ok := parts[2].(model.ModelResponsePartToolUse)
	if !ok {
		t.Fatalf("part 2 = %#v, want a tool use", parts[2])
	}
	if call.GetToolCallID() != "tooluse_1" || call.GetToolName() != "lookup" {
		t.Errorf("tool use = %s %s, want tooluse_1 lookup", call.GetToolCallID(), call.GetToolName())
	}
	input, err := serializable.AppendRawJSON(nil, call.GetInput())
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	json.Unmarshal(input, &got)
	json.Unmarshal([]byte(`{"query":"rows","limit":5,"filters":{"status":"open","owner":"me"}}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("input = %s", input)
	}
}

func TestConverseReplaysEarlierPartsInOrder(t *testing.T) {
	p, rec := converseServer(t, converseAnswer)
	m := newTestModel(t, p, &model.ProfileConfig{Model: gptOSSID}, model.ModelOptions{})
	modeltest.CheckPromptBytesAreStable(t, m, rec, "messages")
}

// Converse leaves the cache counts out of an answer that read and wrote no
// cache. The record counts them as zero, so pricing knows the input split.
func TestConverseUsageIncludesCacheTokensInTheInputAndIsPricedByTheBaseModel(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		usage                     string
		in, read, write, out, all int
	}{
		{"cache counts", `{"inputTokens":10,"outputTokens":3,"totalTokens":20,"cacheReadInputTokens":5,"cacheWriteInputTokens":2}`, 17, 5, 2, 3, 20},
		{"no cache counts", `{"inputTokens":10,"outputTokens":3,"totalTokens":13}`, 10, 0, 0, 3, 13},
	} {
		t.Run(tc.name, func(t *testing.T) {
			answer := `{"output":{"message":{"role":"assistant","content":[{"toolUse":{"toolUseId":"tooluse_1","name":"lookup","input":{}}}]}},"stopReason":"tool_use",` +
				`"usage":` + tc.usage + `}`
			p, _ := converseServer(t, answer)
			recorder := &pricingRecorder{UsageRecorder: &modeltest.UsageRecorder{}}
			m := newTestModel(t, p, &model.ProfileConfig{Model: novaProfileARN}, model.ModelOptions{ProviderType: model.ProviderTypeBedrock, CostProvider: recorder})
			ctx := recorder.Context(t.Context())
			if _, err := m.HandleRequest(ctx, model.NewRequest(hello())); err != nil {
				t.Fatal(err)
			}
			trace.AgentError(ctx, nil, nil)
			r := recorder.LastModelTrace()
			if r == nil {
				t.Fatal("no usage record")
			}
			if !r.TokensCacheRead.HasValue() || !r.TokensCacheWrite.HasValue() {
				t.Errorf("cache read %v, cache write %v; want both counted", r.TokensCacheRead, r.TokensCacheWrite)
			}
			if r.TokensIn.Value() != tc.in || r.TokensCacheRead.Value() != tc.read || r.TokensCacheWrite.Value() != tc.write || r.TokensOut.Value() != tc.out || r.TokensTotal.Value() != tc.all {
				t.Errorf("in %v, cache read %v, cache write %v, out %v, total %v; want %d, %d, %d, %d, %d",
					r.TokensIn, r.TokensCacheRead, r.TokensCacheWrite, r.TokensOut, r.TokensTotal, tc.in, tc.read, tc.write, tc.out, tc.all)
			}
			var metadata model.ResponseMetadata
			if err := json.Unmarshal(r.Metadata.Value(), &metadata); err != nil {
				t.Fatal(err)
			}
			if metadata.RequestedModel != novaProfileARN {
				t.Errorf("RequestedModel = %q, want %q", metadata.RequestedModel, novaProfileARN)
			}
			if recorder.pricedModel != novaID {
				t.Errorf("priced model = %q, want %q", recorder.pricedModel, novaID)
			}
			if want := []string{"tool_use"}; !reflect.DeepEqual(metadata.FinishReasons, want) {
				t.Errorf("FinishReasons = %v, want %v", metadata.FinishReasons, want)
			}
		})
	}
}

func TestConversePartsRoundTripThroughTheirSerdes(t *testing.T) {
	parts := []model.ModelResponsePart{
		converseText{text: "Looking it up."},
		converseToolUse{id: "tooluse_1", name: "lookup", input: serializable.NewMap(
			serializable.ObjectProperty{Key: "query", Value: serializable.VString("rows")},
		)},
		converseReasoning{text: "I should look it up.", signature: "sig", wireID: gptOSSID},
	}
	for _, part := range parts {
		encoded, err := serde.Encode(part)
		if err != nil {
			t.Fatalf("encode %T: %v", part, err)
		}
		decoded, err := serde.Decode[model.ModelResponsePart](encoded)
		if err != nil {
			t.Fatalf("decode %T: %v", part, err)
		}
		if !reflect.DeepEqual(decoded, part) {
			t.Errorf("got %#v, want %#v", decoded, part)
		}
	}
}

// CheckUnavailableBeforeResponse starts a plain HTTP server. The bearer
// signer sends only over HTTPS, so the model signs with access keys.
func TestConverseReportsUnavailableBeforeTheResponse(t *testing.T) {
	modeltest.CheckUnavailableBeforeResponse(t, func(url string, recorder *modeltest.UsageRecorder) model.Model {
		p := bedrockProvider{endpoint: url}
		m, err := p.NewModel(context.Background(), staticKeysConfig(), staticKeysSecrets, &model.ProfileConfig{Model: novaID}, model.ModelOptions{ProviderType: model.ProviderTypeBedrock, CostProvider: recorder})
		if err != nil {
			t.Fatal(err)
		}
		return m
	})
}

// answerSchema is an output schema with one required string field.
var answerSchema = model.ToolSchemaFromSerializableType(&serializable.TMap{
	Properties: []serializable.TProperty{{Name: "answer", Type: &serializable.TString{}, Required: true}},
})

func TestConverseSendsTheOutputSchema(t *testing.T) {
	p, rec := converseServer(t, converseAnswer)
	m := newTestModel(t, p, &model.ProfileConfig{Model: novaID}, model.ModelOptions{})
	if _, err := m.HandleRequest(context.Background(), &model.Request{Parts: []model.MessagePart{hello()}, OutputSchema: answerSchema}); err != nil {
		t.Fatal(err)
	}
	var body struct {
		OutputConfig struct {
			TextFormat struct {
				Type      string
				Structure struct {
					JSONSchema struct{ Name, Schema string }
				}
			}
		}
	}
	if err := json.Unmarshal(rec.LastBody(), &body); err != nil {
		t.Fatal(err)
	}
	format := body.OutputConfig.TextFormat
	if format.Type != "json_schema" || format.Structure.JSONSchema.Name != "response" {
		t.Fatalf("textFormat = %+v, want a json_schema format named response", format)
	}
	want, err := model.JSONSchemaMap(answerSchema)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(format.Structure.JSONSchema.Schema), &got); err != nil {
		t.Fatalf("schema %q: %v", format.Structure.JSONSchema.Schema, err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("schema = %v, want %v", got, want)
	}
}

func TestConverseReturnsAToolCallAnswerToAStructuredRequestAsItIs(t *testing.T) {
	p, _ := converseServer(t, converseAnswer)
	m := newTestModel(t, p, &model.ProfileConfig{Model: gptOSSID}, model.ModelOptions{})
	parts, err := m.HandleRequest(context.Background(), &model.Request{Parts: []model.MessagePart{toolPart("lookup"), hello()}, OutputSchema: answerSchema})
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 {
		t.Fatalf("got %d parts, want the reasoning, text, and tool use: %#v", len(parts), parts)
	}
	if _, ok := parts[2].(model.ModelResponsePartToolUse); !ok {
		t.Errorf("part 2 = %#v, want a tool use", parts[2])
	}
}

func answerStructured(t *testing.T, text, stopReason string) ([]model.ModelResponsePart, error) {
	t.Helper()
	encoded, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	answer := `{"output":{"message":{"role":"assistant","content":[{"text":` + string(encoded) + `}]}},"stopReason":"` + stopReason + `","usage":{"inputTokens":1,"outputTokens":1,"totalTokens":2}}`
	p, _ := converseServer(t, answer)
	m := newTestModel(t, p, &model.ProfileConfig{Model: novaID}, model.ModelOptions{})
	return m.HandleRequest(context.Background(), &model.Request{Parts: []model.MessagePart{hello()}, OutputSchema: answerSchema})
}

func TestAStructuredAnswerIsReadFromText(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		want    map[string]string
		wantErr bool
	}{
		{"clean JSON", `{"answer":"tea"}`, map[string]string{"answer": "tea"}, false},
		{"word before the JSON", `Tokyo{"city":"Tokyo","country":"Japan"}`, map[string]string{"city": "Tokyo", "country": "Japan"}, false},
		{"text after the JSON", `{"city":"Tokyo","country":"Japan"} Hope this helps.`, map[string]string{"city": "Tokyo", "country": "Japan"}, false},
		{"no JSON", `Tokyo, Japan`, nil, true},
		{"cut-off JSON", `Tokyo{"city":"Tokyo","country":`, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parts, err := answerStructured(t, tc.text, "end_turn")
			if tc.wantErr {
				var providerErr *model.ProviderError
				if !errors.As(err, &providerErr) || !strings.Contains(err.Error(), "error reading structured output") {
					t.Fatalf("got %v, want a provider error about the structured output", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(parts) != 1 {
				t.Fatalf("got %d parts, want 1: %#v", len(parts), parts)
			}
			structured, ok := parts[0].(model.ModelResponsePartStructured)
			if !ok {
				t.Fatalf("part = %#v, want a structured part", parts[0])
			}
			for key, want := range tc.want {
				if got, _ := serializable.GetMapValue[string](structured.GetStructuredOutput(), key); got != want {
					t.Errorf("%s = %q, want %q", key, got, want)
				}
			}
		})
	}
}

// An answer the model did not finish is an error whatever it holds, with or
// without an output schema, so a tool call cut short is never run and cut
// text is never taken as the answer. Only the token limit wraps
// ErrOutputTokenLimit, because a larger limit does not help a filtered
// answer. None is a ProviderError, because asking again gets the same answer.
func TestAnUnfinishedAnswerIsAnError(t *testing.T) {
	contents := map[string]string{
		"text":     `[{"text":"{\"answer\":\"te"}]`,
		"tool use": `[{"toolUse":{"toolUseId":"t1","name":"lookup","input":{}}}]`,
	}
	stops := []struct {
		reason     string
		tokenLimit bool
	}{
		{"max_tokens", true},
		{"content_filtered", false},
		{"guardrail_intervened", false},
		{"model_context_window_exceeded", false},
	}
	for name, content := range contents {
		for _, stop := range stops {
			for _, schema := range []model.ToolSchema{nil, answerSchema} {
				t.Run(name+"/"+stop.reason+"/"+strconv.FormatBool(schema != nil), func(t *testing.T) {
					answer := `{"output":{"message":{"role":"assistant","content":` + content + `}},"stopReason":"` + stop.reason + `","usage":{"inputTokens":1,"outputTokens":1,"totalTokens":2}}`
					p, _ := converseServer(t, answer)
					m := newTestModel(t, p, &model.ProfileConfig{Model: novaID}, model.ModelOptions{})
					parts, err := m.HandleRequest(context.Background(), &model.Request{Parts: []model.MessagePart{hello()}, OutputSchema: schema})
					var providerErr *model.ProviderError
					if err == nil || parts != nil || errors.As(err, &providerErr) || errors.Is(err, model.ErrOutputTokenLimit) != stop.tokenLimit {
						t.Fatalf("got %#v, %v (%T), want a plain error, token limit = %v", parts, err, err, stop.tokenLimit)
					}
					if !strings.Contains(err.Error(), stop.reason) {
						t.Errorf("error %q does not name the stop reason", err)
					}
				})
			}
		}
	}
}
