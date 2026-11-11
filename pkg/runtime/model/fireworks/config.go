package fireworks

import "github.com/partite-ai/mesh/pkg/credential"

// APIKeySecret is the role of the API key in the provider's secrets.
const APIKeySecret credential.SecretRole = "apiKey"

// ModelProviderConfig is what a Fireworks provider holds besides its API
// key. AccountID is optional; when set, the model list includes the
// account's own models.
type ModelProviderConfig struct {
	AccountID string `json:"accountId,omitempty"`
}

func (c *ModelProviderConfig) Validate() error { return nil }
