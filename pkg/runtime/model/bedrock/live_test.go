package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrock"
	"github.com/aws/aws-sdk-go-v2/service/bedrock/types"
	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/asset/assettest"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/modeltest"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
	"github.com/partite-ai/mesh/pkg/runtime/resource"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

const (
	liveNovaProfileID = "us.amazon.nova-2-lite-v1:0"
	liveHaikuID       = "us.anthropic.claude-haiku-4-5-20251001-v1:0"
)

// liveConfig returns the provider config of the live tests and its API key,
// or skips the test if BEDROCK_REGION or BEDROCK_API_KEY is not set.
func liveConfig(t *testing.T) (*ModelProviderConfig, provider.GivenSecrets) {
	t.Helper()
	region, key := os.Getenv("BEDROCK_REGION"), os.Getenv("BEDROCK_API_KEY")
	if region == "" || key == "" {
		t.Skip("BEDROCK_REGION and BEDROCK_API_KEY not set")
	}
	return &ModelProviderConfig{Region: region}, provider.GivenSecrets{APIKeySecret: []byte(key)}
}

// This test spends one chat listing and one embedding listing on the account
// of BEDROCK_API_KEY.
func TestListingAgainstTheRealAPI(t *testing.T) {
	config, secrets := liveConfig(t)
	raw := rawConfig(config)
	ctx := context.Background()

	chat, err := provider.ListModels(ctx, model.ProviderTypeBedrock, raw, secrets)
	if err != nil {
		t.Fatal(err)
	}
	var claude, converse int
	for _, m := range chat {
		if IsClaude(m.ID) {
			claude++
		} else {
			converse++
		}
	}
	t.Logf("chat listing: %d models, %d Claude, %d Converse", len(chat), claude, converse)
	if claude == 0 || converse == 0 {
		t.Fatalf("got %d Claude and %d Converse models, want at least one of each", claude, converse)
	}

	embedding, err := provider.ListEmbeddingModels(ctx, model.ProviderTypeBedrock, raw, secrets)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("embedding listing: %d models", len(embedding))
	if len(embedding) == 0 {
		t.Fatal("the embedding listing is empty")
	}
}

// This test spends one listing, two generations of up to 16 tokens each, and
// two short embeddings on the account of BEDROCK_API_KEY. A rejected key
// spends nothing.
func TestProbesAgainstTheRealAPI(t *testing.T) {
	config, secrets := liveConfig(t)
	ctx := context.Background()
	raw := rawConfig(config)

	if err := provider.ProbeCredentials(ctx, model.ProviderTypeBedrock, raw, secrets); err != nil {
		t.Fatalf("good key: %v", err)
	}

	key := string(secrets[APIKeySecret])
	bad := provider.GivenSecrets{APIKeySecret: []byte(key[:len(key)-1] + flip(key[len(key)-1]))}
	err := provider.ProbeCredentials(ctx, model.ProviderTypeBedrock, raw, bad)
	t.Logf("bad key: %v", err)
	if !errors.Is(err, provider.ErrCredentialsRejected) {
		t.Fatalf("bad key: %v", err)
	}

	for _, id := range []string{liveHaikuID, liveNovaProfileID} {
		profile := &model.ProfileConfig{Model: id, MaxTokens: optional.Of(16)}
		if err := provider.ProbeModel(ctx, model.ProviderTypeBedrock, raw, secrets, profile); err != nil {
			t.Errorf("model %s: %v", id, err)
		}
	}

	for _, e := range []struct {
		id         string
		dimensions int
	}{{"amazon.titan-embed-text-v2:0", 1024}, {"us.cohere.embed-v4:0", 1536}} {
		profile := &model.EmbeddingProfileConfig{Model: e.id, Dimensions: e.dimensions}
		if err := provider.ProbeEmbedder(ctx, model.ProviderTypeBedrock, raw, secrets, profile); err != nil {
			t.Errorf("embedder %s: %v", e.id, err)
		}
	}
}

// flip returns a character that differs from c.
func flip(c byte) string {
	if c == 'a' {
		return "b"
	}
	return "a"
}

// This test spends one listing and one generation of up to 16 tokens on the
// account of BEDROCK_ACCESS_KEY_ID. It needs BEDROCK_REGION too.
func TestStaticKeysAgainstTheRealAPI(t *testing.T) {
	region := os.Getenv("BEDROCK_REGION")
	id, secret := os.Getenv("BEDROCK_ACCESS_KEY_ID"), os.Getenv("BEDROCK_SECRET_ACCESS_KEY")
	if region == "" || id == "" || secret == "" {
		t.Skip("BEDROCK_REGION, BEDROCK_ACCESS_KEY_ID and BEDROCK_SECRET_ACCESS_KEY not set")
	}
	raw := rawConfig(&ModelProviderConfig{Region: region, StaticKeys: &StaticKeysConfig{AccessKeyID: id}})
	secrets := provider.GivenSecrets{SecretAccessKeySecret: []byte(secret)}
	if err := provider.ProbeCredentials(context.Background(), model.ProviderTypeBedrock, raw, secrets); err != nil {
		t.Fatal(err)
	}
	profile := &model.ProfileConfig{Model: liveHaikuID, MaxTokens: optional.Of(16)}
	if err := provider.ProbeModel(context.Background(), model.ProviderTypeBedrock, raw, secrets, profile); err != nil {
		t.Errorf("model %s: %v", liveHaikuID, err)
	}
}

// This test creates an application inference profile on the account of
// BEDROCK_API_KEY, and deletes it when the test ends. It spends one listing
// of each kind, the profile calls, and one 16-token generation. The key needs
// the permission to create and delete inference profiles.
func TestAnApplicationProfileAgainstTheRealAPI(t *testing.T) {
	config, secrets := liveConfig(t)
	ctx := context.Background()
	p := bedrockProvider{}
	creds, err := readCredentials(ctx, config, secrets)
	if err != nil {
		t.Fatal(err)
	}
	client := p.controlClient(creds)

	system, err := listProfiles(ctx, client, types.InferenceProfileTypeSystemDefined)
	if err != nil {
		t.Fatal(err)
	}
	var sourceARN string
	for _, profile := range system {
		if aws.ToString(profile.InferenceProfileId) == liveNovaProfileID {
			sourceARN = aws.ToString(profile.InferenceProfileArn)
		}
	}
	if sourceARN == "" {
		t.Skipf("the account lists no system profile %s", liveNovaProfileID)
	}

	created, err := client.CreateInferenceProfile(ctx, &bedrock.CreateInferenceProfileInput{
		InferenceProfileName: aws.String(fmt.Sprintf("mesh-live-test-%d", time.Now().Unix())),
		ModelSource:          &types.InferenceProfileModelSourceMemberCopyFrom{Value: sourceARN},
	})
	if err != nil {
		t.Fatal(err)
	}
	arn := aws.ToString(created.InferenceProfileArn)
	t.Cleanup(func() {
		_, err := client.DeleteInferenceProfile(context.Background(), &bedrock.DeleteInferenceProfileInput{InferenceProfileIdentifier: aws.String(arn)})
		if err != nil {
			t.Errorf("delete profile %s: %v", arn, err)
		}
	})
	t.Logf("created %s", arn)

	listed, err := p.ListModels(ctx, config, secrets)
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(listed, func(m provider.ProviderModel) bool { return m.ID == arn })
	if index < 0 {
		t.Fatalf("the listing does not hold %s", arn)
	}
	if got := listed[index].CatalogID; got != liveNovaProfileID {
		t.Errorf("catalog ID = %q, want %q", got, liveNovaProfileID)
	}

	profile := &model.ProfileConfig{Model: arn, MaxTokens: optional.Of(16)}
	if err := provider.ProbeModel(ctx, model.ProviderTypeBedrock, rawConfig(config), secrets, profile); err != nil {
		t.Fatalf("probe by ARN: %v", err)
	}
}

// numberPattern skips the date field of a dated model ID.
var numberPattern = regexp.MustCompile(`^\d{1,2}$`)

func versionOf(rules string) []int {
	var out []int
	for _, field := range strings.Split(rules, "-") {
		if numberPattern.MatchString(field) {
			n, _ := strconv.Atoi(field)
			out = append(out, n)
		}
	}
	return out
}

func newestFirst(listed []provider.ListedModel) []string {
	var ids []string
	for _, m := range listed {
		if IsClaude(m.ID) && !isARN(m.ID) {
			ids = append(ids, m.ID)
		}
	}
	slices.SortStableFunc(ids, func(a, b string) int {
		return slices.Compare(versionOf(anthropicModelID(b)), versionOf(anthropicModelID(a)))
	})
	return ids
}

func answerText(parts []model.ModelResponsePart) string {
	var out strings.Builder
	for _, part := range parts {
		if text, ok := part.(model.ModelResponsePartText); ok {
			out.WriteString(text.GetText())
		}
	}
	return out.String()
}

func describe(parts []model.ModelResponsePart) string {
	var out []string
	for _, part := range parts {
		switch p := part.(type) {
		case model.ModelResponsePartText:
			out = append(out, fmt.Sprintf("text(%q)", p.GetText()))
		case model.ModelResponsePartThinking:
			out = append(out, fmt.Sprintf("thinking(%d chars)", len(p.GetThoughts())))
		case model.ModelResponsePartToolUse:
			out = append(out, "tool_use("+p.GetToolName()+")")
		case model.ModelResponsePartStructured:
			out = append(out, "structured")
		default:
			out = append(out, fmt.Sprintf("%T", part))
		}
	}
	return strings.Join(out, " ")
}

// liveCall is a model of the parity test together with the usage it records.
type liveCall struct {
	t        *testing.T
	recorder *modeltest.UsageRecorder
	model    model.Model
}

func newLiveCall(t *testing.T, config *ModelProviderConfig, secrets provider.Secrets, profile *model.ProfileConfig) *liveCall {
	t.Helper()
	recorder := &modeltest.UsageRecorder{}
	options := model.ModelOptions{ProviderType: model.ProviderTypeBedrock, CostProvider: recorder}
	m, err := bedrockProvider{}.NewModel(context.Background(), config, secrets, profile, options)
	if err != nil {
		t.Fatalf("new model: %v", err)
	}
	logged, _ := json.Marshal(profile)
	t.Logf("request settings: %s", logged)
	return &liveCall{t: t, recorder: recorder, model: m}
}

// send is try that stops the test on error.
func (c *liveCall) send(request *model.Request) ([]model.ModelResponsePart, model.Usage) {
	c.t.Helper()
	parts, usage, err := c.try(request)
	if err != nil {
		c.t.Fatalf("request failed: %v", err)
	}
	return parts, usage
}

// try makes one request, logs the response, and returns the parts and the
// usage of the response, or the error of the request. It clears the recorder
// first, so the usage is the usage of this request only.
func (c *liveCall) try(request *model.Request) ([]model.ModelResponsePart, model.Usage, error) {
	c.t.Helper()
	c.recorder.Record = nil
	ctx := c.recorder.Context(context.Background())
	parts, err := c.model.HandleRequest(ctx, request)
	if err != nil {
		trace.AgentError(ctx, parts, err)
		return nil, model.Usage{}, err
	}
	trace.AgentEnd(ctx, parts)
	var usage model.Usage
	if c.recorder.Record != nil && c.recorder.Record.Metadata.HasValue() {
		var metadata model.ResponseMetadata
		if err := json.Unmarshal(c.recorder.Record.Metadata.Value(), &metadata); err != nil {
			c.t.Fatalf("read response metadata: %v", err)
		}
		usage = metadata.Usage
	}
	logged, _ := json.Marshal(usage)
	c.t.Logf("response: %s", describe(parts))
	c.t.Logf("usage: %s", logged)
	return parts, usage, nil
}

var queryToolSchema = objectSchema{
	"type":                 "object",
	"properties":           map[string]any{"query": map[string]any{"type": "string"}},
	"required":             []any{"query"},
	"additionalProperties": false,
}

func toolNamed(parts []model.ModelResponsePart, name string) bool {
	for _, part := range parts {
		if use, ok := part.(model.ModelResponsePartToolUse); ok && use.GetToolName() == name {
			return true
		}
	}
	return false
}

// This test spends about 20 short generations on the account of
// BEDROCK_API_KEY. The prompt caching subtest sends an 8000-token prompt twice.
func TestClaudeParityAgainstTheRealAPI(t *testing.T) {
	config, secrets := liveConfig(t)
	ctx := context.Background()
	raw := rawConfig(config)

	listed, err := provider.ListModels(ctx, model.ProviderTypeBedrock, raw, secrets)
	if err != nil {
		t.Fatal(err)
	}
	var chosen *provider.ListedModel
	for _, id := range newestFirst(listed) {
		probe := &model.ProfileConfig{Model: id, MaxTokens: optional.Of(1)}
		if err := provider.ProbeModel(ctx, model.ProviderTypeBedrock, raw, secrets, probe); err != nil {
			t.Logf("%s does not answer: %v", id, err)
			continue
		}
		chosen = &listed[slices.IndexFunc(listed, func(m provider.ListedModel) bool { return m.ID == id })]
		break
	}
	if chosen == nil {
		t.Skip("the account can call no Claude model")
	}
	id := chosen.ID
	rules := anthropicModelID(id)
	t.Logf("parity model: %s (rules %s)", id, rules)

	base := func() *model.ProfileConfig {
		return &model.ProfileConfig{Model: id, MaxTokens: optional.Of(2048)}
	}
	call := func(t *testing.T, profile *model.ProfileConfig) *liveCall {
		return newLiveCall(t, config, secrets, profile)
	}
	ask := func(text string) *model.Request { return model.NewRequest(userPart(text)) }
	needThinkingType := func(t *testing.T, thinkingType model.ThinkingType) {
		if !slices.Contains(anthropic.RulesFor(rules).ThinkingTypes(), thinkingType) {
			t.Skipf("needs a Claude model that takes thinking type %s", thinkingType)
		}
	}
	needThinkingDisplay := func(t *testing.T, display model.ThinkingDisplay) {
		if !slices.Contains(anthropic.RulesFor(rules).ThinkingDisplays(), display) {
			t.Skipf("needs a Claude model that takes thinking display %s", display)
		}
	}

	for _, thinkingType := range []model.ThinkingType{"adaptive", "enabled", "disabled", "between_tools"} {
		t.Run("thinking "+string(thinkingType), func(t *testing.T) {
			needThinkingType(t, thinkingType)
			profile := base()
			profile.ThinkingType = optional.Of(thinkingType)
			if thinkingType == "enabled" {
				profile.ThinkingBudgetTokens = optional.Of(1024)
			}
			parts, _ := call(t, profile).send(ask("What is 17 times 23? Answer with the number."))
			if !strings.Contains(answerText(parts), "391") {
				t.Errorf("the answer lacks 391: %s", describe(parts))
			}
		})
	}

	for _, display := range []model.ThinkingDisplay{"summarized", "omitted", "updates"} {
		t.Run("display "+string(display), func(t *testing.T) {
			needThinkingDisplay(t, display)
			profile := base()
			profile.ThinkingType = optional.Of(model.ThinkingType("adaptive"))
			profile.ThinkingDisplay = optional.Of(display)
			parts, _ := call(t, profile).send(ask("What is 17 times 23? Answer with the number."))
			if answerText(parts) == "" {
				t.Errorf("the response has no text: %s", describe(parts))
			}
		})
	}

	// The listing and the model rules hold the documented effort levels, not
	// the levels of one model. So the effort subtests try each documented
	// level, and skip a level that the model rejects as not supported.
	efforts := chosen.ReasoningEfforts
	if efforts == nil {
		for _, effort := range []model.ReasoningEffort{
			model.ReasoningEffortLow, model.ReasoningEffortMedium, model.ReasoningEffortHigh,
			model.ReasoningEffortXHigh, model.ReasoningEffortMax,
		} {
			profile := base()
			profile.ReasoningEffort = optional.Of(effort)
			if anthropic.RulesFor(rules).Validate(profile) == nil {
				efforts = append(efforts, effort)
			}
		}
	}
	for _, effort := range efforts {
		t.Run("effort "+string(effort), func(t *testing.T) {
			profile := base()
			profile.ReasoningEffort = optional.Of(effort)
			parts, _, err := call(t, profile).try(ask("Name the capital of France in one word."))
			if err != nil && strings.Contains(err.Error(), "does not support effort level") {
				t.Skipf("needs a Claude model that takes effort %s: %v", effort, err)
			}
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			if answerText(parts) == "" {
				t.Errorf("the response has no text: %s", describe(parts))
			}
		})
	}

	t.Run("prompt caching", func(t *testing.T) {
		system := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 700)
		system = fmt.Sprintf("Run %d. %s", time.Now().UnixNano(), system)
		c := call(t, base())
		request := func() *model.Request {
			return model.NewRequest(model.NewSystemInstructionsPart("rules", system), userPart("Say ok."))
		}
		_, first := c.send(request())
		if first.CacheWriteTokens != nil {
			t.Logf("first call wrote %d cache tokens", *first.CacheWriteTokens)
		}
		_, second := c.send(request())
		if second.CacheReadTokens == nil || *second.CacheReadTokens <= 0 {
			t.Errorf("the second call read no cache tokens")
		}
	})

	t.Run("structured output", func(t *testing.T) {
		parts, _ := call(t, base()).send(&model.Request{
			Parts:        []model.MessagePart{userPart("Which city is the capital of France?")},
			OutputSchema: citySchema,
		})
		var structured int
		for _, part := range parts {
			if _, ok := part.(model.ModelResponsePartStructured); ok {
				structured++
			}
		}
		if structured != 1 {
			t.Errorf("got %d structured parts, want 1", structured)
		}
	})

	t.Run("tool call", func(t *testing.T) {
		parts, _ := call(t, base()).send(model.NewRequest(
			model.NewToolDefinitionPart("lookup", "Looks up a fact.", queryToolSchema),
			userPart("Use the lookup tool to find the height of Mount Everest."),
		))
		if !toolNamed(parts, "lookup") {
			t.Errorf("the model did not call lookup: %s", describe(parts))
		}
	})

	t.Run("tool added between turns", func(t *testing.T) {
		if !anthropic.RulesFor(rules).TakesToolChanges() {
			t.Skip("needs a Claude model that takes tools added between turns")
		}
		c := call(t, base())
		first, _ := c.send(model.NewRequest(
			model.NewToolDefinitionPart("lookup", "Looks up a fact.", queryToolSchema),
			userPart("Reply with the word ready. Do not call a tool."),
		))
		history := []model.MessagePart{
			model.NewToolDefinitionPart("lookup", "Looks up a fact.", queryToolSchema),
			userPart("Reply with the word ready. Do not call a tool."),
		}
		for _, part := range first {
			history = append(history, part)
		}
		history = append(history,
			model.NewToolDefinitionPart("translate", "Translates a word into French.", queryToolSchema),
			userPart("Use the translate tool on the word cheese."),
		)
		parts, _ := c.send(model.NewRequest(history...))
		if !toolNamed(parts, "translate") {
			t.Errorf("the model did not call translate: %s", describe(parts))
		}
	})

	t.Run("streaming", func(t *testing.T) {
		parts, _ := call(t, base()).send(ask("Count from 1 to 20, separated by spaces."))
		if !strings.Contains(answerText(parts), "20") {
			t.Errorf("the stream ended before 20: %s", describe(parts))
		}
	})

	t.Run("usage fields", func(t *testing.T) {
		_, usage := call(t, base()).send(ask("Say ok."))
		if usage.InputTokens == nil || *usage.InputTokens <= 0 {
			t.Errorf("input tokens = %v", usage.InputTokens)
		}
		if usage.OutputTokens == nil || *usage.OutputTokens <= 0 {
			t.Errorf("output tokens = %v", usage.OutputTokens)
		}
	})
}

// This test spends one generation of up to 2048 output tokens on the account
// of BEDROCK_API_KEY. A model that rejects the output configuration fails the
// test with the error of AWS.
func TestConverseStructuredOutputAgainstTheRealAPI(t *testing.T) {
	config, secrets := liveConfig(t)
	raw := rawConfig(config)
	ctx := context.Background()
	schema := objectSchema{
		"type": "object",
		"properties": map[string]any{
			"city":    map[string]any{"type": "string"},
			"country": map[string]any{"type": "string"},
		},
		"required":             []any{"city", "country"},
		"additionalProperties": false,
	}

	m, err := provider.NewModel(ctx, model.ProviderTypeBedrock, raw, secrets, &model.ProfileConfig{Model: gptOSSID, MaxTokens: optional.Of(2048)})
	if err != nil {
		t.Fatalf("new model: %v", err)
	}
	parts, err := m.HandleRequest(ctx, &model.Request{
		Parts:        []model.MessagePart{userPart("Name one city and the country it is in.")},
		OutputSchema: schema,
	})
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	t.Logf("response: %s", describe(parts))

	var structured []model.ModelResponsePartStructured
	for _, part := range parts {
		if p, ok := part.(model.ModelResponsePartStructured); ok {
			structured = append(structured, p)
		}
	}
	if len(structured) != 1 {
		t.Fatalf("got %d structured parts, want 1: %s", len(structured), describe(parts))
	}
	value := structured[0].GetStructuredOutput()
	encoded, err := serializable.AppendRawJSON(nil, value)
	if err != nil {
		t.Errorf("encode structured value: %v", err)
	}
	t.Logf("structured value: %s", encoded)
	for _, field := range []string{"city", "country"} {
		if got, _ := serializable.GetMapValue[string](value, field); got == "" {
			t.Errorf("field %q is empty or not a string", field)
		}
	}
}

// onePagePDF returns a valid one-page PDF that shows the text, with a
// cross-reference table that matches the object offsets.
func onePagePDF(text string) []byte {
	stream := "BT /F1 18 Tf 72 720 Td (" + text + ") Tj ET"
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var out strings.Builder
	out.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return []byte(out.String())
}

// This test spends one generation of up to 256 tokens on the account of
// BEDROCK_API_KEY. A rejected request fails the test with the error of AWS.
func TestClaudeReadsAPDFAgainstTheRealAPI(t *testing.T) {
	config, secrets := liveConfig(t)
	raw := rawConfig(config)
	ctx := context.Background()

	m, err := provider.NewModel(ctx, model.ProviderTypeBedrock, raw, secrets, &model.ProfileConfig{Model: liveHaikuID, MaxTokens: optional.Of(256)})
	if err != nil {
		t.Fatalf("new model: %v", err)
	}

	pdf := &assettest.Asset{AssetID: "a1", Name: "note.pdf", MediaType: "application/pdf", Data: onePagePDF("The code word is PINEAPPLE.")}
	resources := model.NewResources([]resource.Handle{resource.NewHandle("r1", resource.NewFile(pdf))}, m.ResourceContentRenderMode)
	input := model.NewUserMessagePart(serializable.NewMap(
		serializable.ObjectProperty{Key: "question", Value: serializable.VString("What is the code word in the attached PDF? Answer with the word only.")},
		serializable.ObjectProperty{Key: "pdf", Value: resource.Reference("r1")},
	))
	if err := resources.LoadContent(ctx, []model.MessagePart{input}); err != nil {
		t.Fatal(err)
	}

	parts, err := m.HandleRequest(ctx, model.NewRequest(model.NewResourcesPart(resources), input))
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}
	t.Logf("response: %s", describe(parts))
	if !strings.Contains(strings.ToUpper(answerText(parts)), "PINEAPPLE") {
		t.Errorf("the answer lacks PINEAPPLE: %s", describe(parts))
	}
}
