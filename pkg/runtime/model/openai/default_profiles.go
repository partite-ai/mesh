package openai

type NamedModelProfileConfig struct {
	Name   string
	Config ModelProfileConfig
}

func CreateDefaultProfiles() []NamedModelProfileConfig {
	return []NamedModelProfileConfig{
		{
			Name: "o4-mini",
			Config: ModelProfileConfig{
				Model: "o4-mini",
			},
		},
		{
			Name: "o3",
			Config: ModelProfileConfig{
				Model: "o3",
			},
		},
		{
			Name: "o3-pro",
			Config: ModelProfileConfig{
				Model: "o3-pro",
			},
		},
		{
			Name: "o3-mini",
			Config: ModelProfileConfig{
				Model: "o3-mini",
			},
		},
		{
			Name: "o1",
			Config: ModelProfileConfig{
				Model: "o1",
			},
		},
		{
			Name: "o1-pro",
			Config: ModelProfileConfig{
				Model: "o1-pro",
			},
		},
		{
			Name: "gpt-4.1",
			Config: ModelProfileConfig{
				Model: "gpt-4.1",
			},
		},
		{
			Name: "gpt-4.1-mini",
			Config: ModelProfileConfig{
				Model: "gpt-4.1-mini",
			},
		},
		{
			Name: "gpt-4.1-nano",
			Config: ModelProfileConfig{
				Model: "gpt-4.1-nano",
			},
		},
		{
			Name: "gpt-4o",
			Config: ModelProfileConfig{
				Model: "gpt-4o",
			},
		},
		{
			Name: "gpt-4o-mini",
			Config: ModelProfileConfig{
				Model: "gpt-4o-mini",
			},
		},
	}
}
