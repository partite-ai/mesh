package cerebras

import "github.com/partite-ai/mesh/pkg/credential"

// APIKeySecret is the role of the API key in the provider's secrets.
const APIKeySecret credential.SecretRole = "apiKey"

// ModelProviderConfig is what a Cerebras provider holds besides its API key:
// nothing.
type ModelProviderConfig struct{}

func (c *ModelProviderConfig) Validate() error { return nil }
