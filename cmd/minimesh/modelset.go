package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	ant "github.com/anthropics/anthropic-sdk-go"

	"github.com/partite-ai/optional"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
	"github.com/partite-ai/mesh/pkg/runtime/model/provider"
)

type modelSet struct{}

func (m *modelSet) ModelFor(ctx context.Context, complexity model.Complexity, tags map[string]string) model.Model {
	var name string
	switch complexity {
	case model.ComplexityLow:
		name = string(ant.ModelClaudeHaiku4_5)
	case model.ComplexityMedium:
		name = string(ant.ModelClaudeSonnet5)
	case model.ComplexityHigh:
		name = string(ant.ModelClaudeOpus5)
	default:
		panic("unknown complexity level: " + fmt.Sprintf("%v", complexity))
	}
	secrets := provider.GivenSecrets{anthropic.APIKeySecret: []byte(os.Getenv("ANTHROPIC_KEY"))}
	chatModel, err := provider.NewModel(ctx, model.ProviderTypeAnthropic, json.RawMessage(`{}`), secrets, &model.ProfileConfig{
		Model:     name,
		MaxTokens: optional.Of(64000),
	})
	if err != nil {
		panic(err)
	}
	return chatModel
}
