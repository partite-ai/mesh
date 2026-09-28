package anthropic

import "errors"

type ModelProviderConfig struct {
	ApiKey string `json:"apiKey"`
}

func (c *ModelProviderConfig) Validate() error {
	if c.ApiKey == "" {
		return errors.New("apiKey is empty")
	}
	return nil
}
