package fireworks

import "errors"

// ModelProviderConfig is what a Fireworks provider holds. AccountID is
// optional; when set, the model list includes the account's own models.
type ModelProviderConfig struct {
	ApiKey    string `json:"apiKey"`
	AccountID string `json:"accountId,omitempty"`
}

func (c *ModelProviderConfig) Validate() error {
	if c.ApiKey == "" {
		return errors.New("apiKey is empty")
	}
	return nil
}
