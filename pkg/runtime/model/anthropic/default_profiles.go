package anthropic

import "github.com/partite-ai/optional"

type NamedModelProfileConfig struct {
	Name   string
	Config ModelProfileConfig
}

func CreateDefaultProfiles() []NamedModelProfileConfig {
	return []NamedModelProfileConfig{
		{
			Name: "Opus 4.7",
			Config: ModelProfileConfig{
				Model:       "claude-opus-4-7",
				MaxTokens:   128000,
				Temperature: optional.Of(0.5),
			},
		},
		{
			Name: "Sonnet 4.6",
			Config: ModelProfileConfig{
				Model:       "claude-sonnet-4-6",
				MaxTokens:   64000,
				Temperature: optional.Of(0.5),
			},
		},
		{
			Name: "Sonnet 4.6 (Thinking)",
			Config: ModelProfileConfig{
				Model:                "claude-sonnet-4-6",
				MaxTokens:            64000,
				Temperature:          optional.Of(1.0),
				ThinkingBudgetTokens: optional.Of(10000),
			},
		},
		{
			Name: "Haiku 4.5",
			Config: ModelProfileConfig{
				Model:       "claude-haiku-4-5",
				MaxTokens:   64000,
				Temperature: optional.Of(0.5),
			},
		},
		{
			Name: "Haiku 4.5 (Thinking)",
			Config: ModelProfileConfig{
				Model:                "claude-haiku-4-5",
				MaxTokens:            64000,
				Temperature:          optional.Of(1.0),
				ThinkingBudgetTokens: optional.Of(10000),
			},
		},
	}
}
