package google

type NamedModelProfileConfig struct {
	Name   string
	Config ModelProfileConfig
}

func CreateDefaultProfiles() []NamedModelProfileConfig {
	return []NamedModelProfileConfig{
		{
			Name: "gemini-2.5-pro",
			Config: ModelProfileConfig{
				Model: "gemini-2.5-pro",
			},
		},
		{
			Name: "gemini-2.5-flash",
			Config: ModelProfileConfig{
				Model: "gemini-2.5-flash",
			},
		},
		{
			Name: "gemini-2.0-flash-lite",
			Config: ModelProfileConfig{
				Model: "gemini-2.0-flash-lite",
			},
		},
	}
}
