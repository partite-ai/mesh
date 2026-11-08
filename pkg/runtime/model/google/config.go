package google

import "errors"

type ModelProviderConfig struct {
	Gemini *GeminiApiConfig `json:"gemini,omitempty"`
}

type GeminiApiConfig struct {
	ApiKey string `json:"apiKey"`
}

// Validate requires the Gemini API key.
func (c *ModelProviderConfig) Validate() error {
	switch {
	case c.Gemini == nil:
		return errors.New("gemini is required")
	case c.Gemini.ApiKey == "":
		return errors.New("gemini.apiKey is empty")
	}
	return nil
}
