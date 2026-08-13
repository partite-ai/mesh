package openaicompatible

import "github.com/partite-ai/optional"

type ModelProviderConfig struct {
	URL      string                    `json:"url"`
	ApiToken optional.Optional[string] `json:"apiToken"`
}
