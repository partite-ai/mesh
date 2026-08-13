package google

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"cloud.google.com/go/auth/credentials"
	"google.golang.org/genai"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/serializable"
	"github.com/partite-ai/mesh/pkg/trace"
)

type GoogleModel struct {
	client *genai.Client
	conf   *ModelProfileConfig
}

func NewModel(
	ctx context.Context,
	provider *ModelProviderConfig,
	profile *ModelProfileConfig,
) (*GoogleModel, error) {
	var client *genai.Client
	if provider.Gemini != nil {
		c, err := genai.NewClient(ctx, &genai.ClientConfig{
			Backend: genai.BackendGeminiAPI,
			APIKey:  provider.Gemini.ApiKey,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create Gemini client: %w", err)
		}
		client = c
	} else if provider.Vertex != nil {
		creds, err := credentials.DetectDefault(&credentials.DetectOptions{
			Scopes:          []string{"https://www.googleapis.com/auth/cloud-platform"},
			CredentialsJSON: []byte(provider.Vertex.ServiceAccountKey),
		})
		if err != nil {
			return nil, fmt.Errorf("failed to detect credentials: %w", err)
		}
		c, err := genai.NewClient(ctx, &genai.ClientConfig{
			Backend:     genai.BackendVertexAI,
			Project:     provider.Vertex.ProjectID,
			Location:    provider.Vertex.Location,
			Credentials: creds,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to create Vertex client: %w", err)
		}
		client = c
	} else {
		return nil, fmt.Errorf("no valid Google model provider configuration found")
	}
	return &GoogleModel{
		client: client,
		conf:   profile,
	}, nil
}

func (m *GoogleModel) GetConfig() any {
	return m.conf
}

func (m *GoogleModel) CountTokens(ctx context.Context, input []model.MessagePart) (int, error) {
	var encoder partEncoder
	for _, part := range input {
		part.EncodeMessagePart(&encoder)
	}
	contents, _, err := encoder.CreateRequest(ctx)
	if err != nil {
		return 0, err
	}
	resp, err := m.client.Models.CountTokens(ctx, m.conf.Model, contents, &genai.CountTokensConfig{})
	if err != nil {
		return 0, err
	}
	return int(resp.TotalTokens), nil
}

func (m *GoogleModel) HandleRequest(ctx context.Context, input []model.MessagePart) ([]model.ModelResponsePart, error) {
	trace.SetModelConfig(ctx, configuration.ModelProviderTypeGoogleGenAI, m.conf)

	var encoder partEncoder
	for _, part := range input {
		part.EncodeMessagePart(&encoder)
	}
	contents, systemContents, err := encoder.CreateRequest(ctx)
	if err != nil {
		return nil, err
	}

	config := &genai.GenerateContentConfig{
		SystemInstruction: systemContents,
		Tools: []*genai.Tool{
			{
				FunctionDeclarations: encoder.toolDefs,
			},
		},
	}

	if m.conf.MaxTokens.HasValue() {
		config.MaxOutputTokens = int32(m.conf.MaxTokens.Value())
	}

	if m.conf.Temperature.HasValue() {
		t := float32(m.conf.Temperature.Value())
		config.Temperature = &t
	}

	if m.conf.TopP.HasValue() {
		t := float32(m.conf.TopP.Value())
		config.TopP = &t
	}

	if m.conf.TopK.HasValue() {
		t := float32(m.conf.TopK.Value())
		config.TopK = &t
	}

	if m.conf.ThinkingBudgetTokens.HasValue() {
		t := int32(m.conf.ThinkingBudgetTokens.Value())
		config.ThinkingConfig = &genai.ThinkingConfig{
			ThinkingBudget: &t,
		}
	}

	config.ToolConfig = &genai.ToolConfig{
		FunctionCallingConfig: &genai.FunctionCallingConfig{
			Mode: genai.FunctionCallingConfigModeAuto,
		},
	}

	resp, err := m.client.Models.GenerateContent(ctx, m.conf.Model, contents, config)
	if err != nil {
		var aerr *genai.APIError
		if errors.As(err, &aerr) {
			switch aerr.Code {
			case http.StatusTooManyRequests:
				return nil, model.NewProviderError(err)
			default:
				if aerr.Code >= 500 {
					return nil, model.NewProviderError(err)
				}
			}
		}
		return nil, err
	}

	var response []model.ModelResponsePart
	for _, part := range resp.Candidates[0].Content.Parts {
		if part.Text != "" && !part.Thought {
			response = append(response, modelResponseText{
				part: part,
			})
		} else if part.FunctionCall != nil {
			var input serializable.VMap
			v, err := serializable.ReadDeserializedJSON(part.FunctionCall.Args)
			if err != nil {
				return nil, err
			}
			m, ok := v.(serializable.VMap)
			if !ok {
				return nil, fmt.Errorf("expected VMap, got %T", v)
			}
			input = m

			response = append(response, &modelResponseToolCall{
				id:    part.FunctionCall.ID,
				name:  part.FunctionCall.Name,
				input: input,
			})
		} else if part.Thought {
			response = append(response, modelResponseThinking{
				part: part,
			})
		} else {
			response = append(response, modelResponseOtherBlock{
				part: part,
			})
		}
	}

	trace.SetModelUsage(ctx, int64(resp.UsageMetadata.PromptTokenCount), int64(resp.UsageMetadata.CandidatesTokenCount), m.conf.Model, resp.UsageMetadata)

	return response, nil
}
