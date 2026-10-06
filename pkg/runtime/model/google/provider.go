package google

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

type googleProvider struct{}

var (
	_ provider.Provider[*ModelProviderConfig]          = googleProvider{}
	_ provider.EmbeddingProvider[*ModelProviderConfig] = googleProvider{}
)

func init() {
	provider.Register[*ModelProviderConfig](googleProvider{})
	provider.RegisterEmbedding[*ModelProviderConfig](googleProvider{})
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
	version, ok := geminiVersion(profile.Model)
	if !ok {
		return nil
	}
	if profile.ReasoningEffort.HasValue() && version.before(3, 0) {
		return fmt.Errorf("%s takes thinkingBudgetTokens; reasoningEffort needs Gemini 3 or later", profile.Model)
	}
	if !version.before(3, 5) {
		if profile.ThinkingBudgetTokens.HasValue() {
			return fmt.Errorf("%s takes reasoningEffort; thinkingBudgetTokens ended with Gemini 3.5", profile.Model)
		}
		// Gemini 3 and 3.1 accept them, but Google advises against lowering
		// the temperature, which can make the model loop.
		if profile.Temperature.HasValue() || profile.TopP.HasValue() || profile.TopK.HasValue() {
			return fmt.Errorf("%s does not accept temperature, topP, or topK", profile.Model)
		}
	}
	if !version.before(3, 8) && profile.ReasoningEffort.Value() == "minimal" {
		return fmt.Errorf("%s does not accept reasoningEffort minimal", profile.Model)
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

func (googleProvider) NewModel(ctx context.Context, c *ModelProviderConfig, profile *model.ProfileConfig) (model.Model, error) {
	return newModel(ctx, c, profile)
}

func (googleProvider) NewEmbedder(ctx context.Context, c *ModelProviderConfig, profile *model.EmbeddingProfileConfig) (model.Embedder, error) {
	return newEmbedder(ctx, c, profile)
}

// list reads every model of the backend and keeps those that support the
// action. The API names models "models/<id>"; the profile holds "<id>".
func list(ctx context.Context, c *ModelProviderConfig, action string) ([]provider.ModelInfo, error) {
	client, err := newClient(ctx, c)
	if err != nil {
		return nil, err
	}
	var out []provider.ModelInfo
	for m, err := range client.Models.All(ctx) {
		if err != nil {
			return nil, fmt.Errorf("list Google models: %w", err)
		}
		if !slices.Contains(m.SupportedActions, action) {
			continue
		}
		id := strings.TrimPrefix(m.Name, "models/")
		name := m.DisplayName
		if name == "" {
			name = id
		}
		out = append(out, provider.ModelInfo{ID: id, DisplayName: name})
	}
	return out, nil
}

func (googleProvider) ListModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ModelInfo, error) {
	return list(ctx, c, "generateContent")
}

func (googleProvider) ListEmbeddingModels(ctx context.Context, c *ModelProviderConfig) ([]provider.ModelInfo, error) {
	return list(ctx, c, "embedContent")
}
