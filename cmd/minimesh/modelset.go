package main

import (
	"context"
	"fmt"
	"os"

	ant "github.com/anthropics/anthropic-sdk-go"

	"github.com/partite-ai/mesh/pkg/runtime/model"
	"github.com/partite-ai/mesh/pkg/runtime/model/anthropic"
)

type modelSet struct {
}

func (m *modelSet) ModelFor(ctx context.Context, complexity model.Complexity, tags map[string]string) model.Model {
	switch complexity {
	case model.ComplexityLow:
		return anthropic.NewModel(
			&anthropic.ModelProviderConfig{
				ApiKey: os.Getenv("ANTHROPIC_KEY"),
			},
			&anthropic.ModelProfileConfig{
				Model: string(ant.ModelClaudeHaiku4_5),
			},
		)
	case model.ComplexityMedium:
		return anthropic.NewModel(
			&anthropic.ModelProviderConfig{
				ApiKey: os.Getenv("ANTHROPIC_KEY"),
			},
			&anthropic.ModelProfileConfig{
				Model: string(ant.ModelClaudeSonnet4_0),
			},
		)
	case model.ComplexityHigh:
		return anthropic.NewModel(
			&anthropic.ModelProviderConfig{
				ApiKey: os.Getenv("ANTHROPIC_KEY"),
			},
			&anthropic.ModelProfileConfig{
				Model: string(ant.ModelClaudeOpus4_0),
			},
		)
	default:
		panic("unknown complexity level: " + fmt.Sprintf("%v", complexity))
	}
}
