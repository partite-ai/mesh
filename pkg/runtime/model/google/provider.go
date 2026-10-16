package google

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/partite-ai/optional"
	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/catalog"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

type googleProvider struct{}

var (
	_ provider.Provider[*ModelProviderConfig]          = googleProvider{}
	_ provider.EmbeddingProvider[*ModelProviderConfig] = googleProvider{}
)

func init() {
	provider.Register(googleProvider{})
	provider.RegisterEmbedding(googleProvider{})
}

var supportedParameters = []model.Parameter{
	model.ParameterMaxTokens,
	model.ParameterTemperature,
	model.ParameterTopP,
	model.ParameterTopK,
	model.ParameterThinkingBudgetTokens,
	model.ParameterReasoningEffort,
	model.ParameterThinkingDisplay,
}

// acceptedEfforts are the thinking levels of Gemini 3. Gemini 3.8 Flash and
// later reject minimal.
var acceptedEfforts = []model.ReasoningEffort{"minimal", "low", "medium", "high"}

const (
	thinkingDisplaySummarized model.ThinkingDisplay = "summarized"
	thinkingDisplayOmitted    model.ThinkingDisplay = "omitted"
)

// acceptedThinkingDisplays are the displays Gemini has: thought summaries, or
// none.
var acceptedThinkingDisplays = []model.ThinkingDisplay{thinkingDisplaySummarized, thinkingDisplayOmitted}

func (googleProvider) Type() model.ProviderType               { return model.ProviderTypeGoogleGenAI }
func (googleProvider) SupportedParameters() []model.Parameter { return supportedParameters }
func (googleProvider) SecretFields() []string {
	return []string{"gemini.apiKey", "vertex.serviceAccountKey"}
}

// ValidateProfile holds the thinking settings and the sampling parameters to
// what the model's version accepts. A model ID without a version, such as one
// of another family, is held to the accepted sets only.
func (googleProvider) ValidateProfile(profile *model.ProfileConfig) error {
	if profile.ReasoningEffort.HasValue() && !slices.Contains(acceptedEfforts, profile.ReasoningEffort.Value()) {
		return fmt.Errorf("Gemini does not accept reasoningEffort %q; accepted: %v", profile.ReasoningEffort.Value(), acceptedEfforts)
	}
	if profile.ThinkingDisplay.HasValue() && !slices.Contains(acceptedThinkingDisplays, profile.ThinkingDisplay.Value()) {
		return fmt.Errorf("Gemini does not accept thinkingDisplay %q; accepted: %v", profile.ThinkingDisplay.Value(), acceptedThinkingDisplays)
	}
	if profile.ReasoningEffort.HasValue() && profile.ThinkingBudgetTokens.HasValue() {
		return errors.New("set reasoningEffort or thinkingBudgetTokens, not both")
	}
	rejected := rejectedParameters(profile.Model)
	if profile.ReasoningEffort.HasValue() && slices.Contains(rejected, model.ParameterReasoningEffort) {
		return fmt.Errorf("%s takes thinkingBudgetTokens; reasoningEffort needs Gemini 3 or later", profile.Model)
	}
	if profile.ThinkingBudgetTokens.HasValue() && slices.Contains(rejected, model.ParameterThinkingBudgetTokens) {
		return fmt.Errorf("%s takes reasoningEffort; thinkingBudgetTokens ended with Gemini 3.5", profile.Model)
	}
	if (profile.Temperature.HasValue() || profile.TopP.HasValue() || profile.TopK.HasValue()) && slices.Contains(rejected, model.ParameterTemperature) {
		return fmt.Errorf("%s does not accept temperature, topP, or topK", profile.Model)
	}
	version, ok := geminiVersion(profile.Model)
	if ok && !version.before(3, 8) && profile.ReasoningEffort.Value() == "minimal" {
		return fmt.Errorf("%s does not accept reasoningEffort minimal", profile.Model)
	}
	return nil
}

// rejectedParameters are the parameters the model's version does not take.
// Gemini before 3 has no reasoningEffort. Gemini 3.5 and later have no
// thinkingBudgetTokens, and no temperature, topP, or topK: Gemini 3 and 3.1
// accept those, but Google advises against lowering the temperature, which
// can make the model loop. A model ID without a version rejects none.
func rejectedParameters(modelID string) []model.Parameter {
	version, ok := geminiVersion(modelID)
	switch {
	case !ok:
		return nil
	case version.before(3, 0):
		return []model.Parameter{model.ParameterReasoningEffort}
	case !version.before(3, 5):
		return []model.Parameter{model.ParameterThinkingBudgetTokens, model.ParameterTemperature, model.ParameterTopP, model.ParameterTopK}
	}
	return nil
}

// geminiModelVersion is the version in a Gemini model ID: 3.8 in
// gemini-3.8-flash, 3.0 in gemini-3-flash-preview.
type geminiModelVersion struct {
	major, minor int
}

func (v geminiModelVersion) before(major, minor int) bool {
	return v.major < major || (v.major == major && v.minor < minor)
}

var geminiVersionPattern = regexp.MustCompile(`^gemini-(\d+)(?:\.(\d+))?-`)

func geminiVersion(modelID string) (geminiModelVersion, bool) {
	match := geminiVersionPattern.FindStringSubmatch(modelID)
	if match == nil {
		return geminiModelVersion{}, false
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	return geminiModelVersion{major: major, minor: minor}, true
}

// SupportedEmbeddingParameters names taskType: the embedder sends it as
// the request's task type.
func (googleProvider) SupportedEmbeddingParameters() []model.EmbeddingParameter {
	return []model.EmbeddingParameter{model.EmbeddingParameterTaskType}
}

func (googleProvider) NewModel(ctx context.Context, c *ModelProviderConfig, profile *model.ProfileConfig, options model.ModelOptions) (model.Model, error) {
	return newModel(ctx, c, profile, options)
}

func (googleProvider) NewEmbedder(ctx context.Context, c *ModelProviderConfig, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return newEmbedder(ctx, c, profile)
}

// chatAction and embedAction are the Gemini API supported actions of a
// chat model and of an embedding model.
const (
	chatAction  = "generateContent"
	embedAction = "embedContent"
)

// vertexNamePrefix starts the name of each model in the Vertex AI listing
// of Google base models. The profile holds the id after it.
const vertexNamePrefix = "publishers/google/models/"

// nonChatMarkers mark models that list generateContent but do not answer a
// chat request with text: speech, image, live audio, transcription, and
// music models. The chat listing drops an id that contains one of them.
// Source: the LiteLLM Gemini rows read 2026-10-02 whose mode is not chat or
// whose output has no text, for example gemini-2.5-flash-preview-tts,
// gemini-2.5-flash-image, gemini-2.5-flash-native-audio-latest,
// gemini-3.8-live, gemini-3.5-transcribe, and lyria-3-pro-preview.
var nonChatMarkers = []string{"tts", "image", "native-audio", "live", "transcribe", "lyria"}

// list reads every model of the backend and keeps those that providerModel
// keeps for the action.
func list(ctx context.Context, c *ModelProviderConfig, action string) ([]provider.ProviderModel, error) {
	client, err := newClient(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []provider.ProviderModel
	for m, err := range client.Models.All(ctx) {
		if err != nil {
			return nil, fmt.Errorf("list Google models: %w", err)
		}
		if info, kept := providerModel(m, action, c.Vertex != nil); kept {
			out = append(out, info)
		}
	}
	return out, nil
}

// providerModel maps one Models API entry. vertex is true when the provider
// uses Vertex AI. It returns false when the listing for action leaves the
// model out: the model does not support the action, or it is a chat
// listing and the id has a marker from nonChatMarkers. The Gemini API
// names models "models/<id>" and Vertex AI names them
// "publishers/google/models/<id>"; the profile holds "<id>".
//
// The SDK sets no supported actions and no sampling fields on a Vertex AI
// model, so vertexHasAction decides the role, and a Vertex AI model gets
// the provider list less what its version rejects, no defaults, and no
// bounds.
//
// For a chat model on the Gemini API it also reads three documented fields
// of the Model resource (ai.google.dev/api/models, read 2026-09-29):
//   - temperature, topP, and topK are "default to be used by the backend
//     while making the call to the model". The SDK fields are not pointers
//     and omit zero, so zero means absent and sets no default.
//   - maxTemperature is "The maximum temperature this model can use", so it
//     becomes the temperature bound.
//   - A model with no topK "doesn't use top-k sampling, and topK isn't
//     allowed as a generation parameter", so its list leaves out topK.
//
// A chat model's list also leaves out what its version rejects, and a
// parameter left out keeps no default.
//   - thinking says "Whether the model supports thinking features". The
//     API writes proto JSON, which leaves out a false bool, so a model
//     without it does not think and accepts no thinkingDisplay.
func providerModel(m *genai.Model, action string, vertex bool) (provider.ProviderModel, bool) {
	var id string
	if vertex {
		id = strings.TrimPrefix(m.Name, vertexNamePrefix)
		if !vertexHasAction(id, action) {
			return provider.ProviderModel{}, false
		}
	} else {
		id = strings.TrimPrefix(m.Name, "models/")
		if !slices.Contains(m.SupportedActions, action) {
			return provider.ProviderModel{}, false
		}
	}
	if action == chatAction && slices.ContainsFunc(nonChatMarkers, func(marker string) bool {
		return strings.Contains(id, marker)
	}) {
		return provider.ProviderModel{}, false
	}
	name := m.DisplayName
	if name == "" {
		name = id
	}
	info := provider.ProviderModel{ID: id, DisplayName: name}
	if action != chatAction {
		return info, true
	}
	rejected := rejectedParameters(id)
	if m.TopK == 0 && !vertex {
		rejected = append(rejected, model.ParameterTopK)
	}
	if len(rejected) > 0 {
		info.SupportedParameters = slices.DeleteFunc(slices.Clone(supportedParameters), func(p model.Parameter) bool {
			return slices.Contains(rejected, p)
		})
	}
	if vertex {
		return info, true
	}
	info.ThinkingDisplays = []model.ThinkingDisplay{}
	if m.Thinking {
		info.ThinkingDisplays = slices.Clone(acceptedThinkingDisplays)
	}
	// A parameter the model does not take keeps no default.
	if m.Temperature != 0 && !slices.Contains(rejected, model.ParameterTemperature) {
		info.Defaults.Temperature = optional.Of(widen(m.Temperature))
	}
	if m.TopP != 0 && !slices.Contains(rejected, model.ParameterTopP) {
		info.Defaults.TopP = optional.Of(widen(m.TopP))
	}
	if m.TopK != 0 && !slices.Contains(rejected, model.ParameterTopK) {
		info.Defaults.TopK = optional.Of(int(m.TopK))
	}
	if m.MaxTemperature != 0 {
		info.Bounds = map[model.Parameter]catalog.Bounds{
			model.ParameterTemperature: {Min: 0, Max: widen(m.MaxTemperature), Step: 0.01},
		}
	}
	return info, true
}

// vertexHasAction says whether a Vertex AI model supports the action. The
// Vertex AI listing reports no actions, so the id decides: a chat model
// has the prefix "gemini-" and no "embedding", and an embedding model has
// "embedding". The prefix leaves out the other Google publisher models,
// for example Imagen and Veo. Nobody has run this rule against a live
// Vertex AI listing; if the listing shows other ids, change the rule.
func vertexHasAction(id, action string) bool {
	embedding := strings.Contains(id, "embedding")
	if action == chatAction {
		return strings.HasPrefix(id, "gemini-") && !embedding
	}
	return embedding
}

// widen returns the float64 with the same shortest decimal form as v. A
// plain conversion turns the float32 0.95 into 0.949999988079071.
func widen(v float32) float64 {
	out, _ := strconv.ParseFloat(strconv.FormatFloat(float64(v), 'g', -1, 32), 64)
	return out
}

func (googleProvider) ListModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ProviderModel, error) {
	return list(ctx, c, chatAction)
}

func (googleProvider) ListEmbeddingModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ProviderModel, error) {
	return list(ctx, c, embedAction)
}
