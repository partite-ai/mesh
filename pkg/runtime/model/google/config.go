package google

import (
	"errors"

	"github.com/partite-ai/mesh/pkg/credential"
)

// GeminiAPIKeySecret is the role of the Gemini API key in the provider's
// secrets.
const GeminiAPIKeySecret credential.SecretRole = "gemini.apiKey"

// ModelProviderConfig is what a Google provider holds besides its API key:
// which API it calls. Only the Gemini API is served.
type ModelProviderConfig struct {
	Gemini *GeminiApiConfig `json:"gemini,omitempty"`
}

// GeminiApiConfig is the Gemini API, which needs nothing besides its key.
type GeminiApiConfig struct{}

// Validate requires the Gemini API.
func (c *ModelProviderConfig) Validate() error {
	if c.Gemini == nil {
		return errors.New("gemini is required")
	}
	return nil
}
