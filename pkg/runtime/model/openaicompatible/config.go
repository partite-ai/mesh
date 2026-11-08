package openaicompatible

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/optional"
)

// ModelProviderConfig is what a generic OpenAI-compatible provider holds: the
// base URL of the service and an optional bearer token.
type ModelProviderConfig struct {
	URL      string                    `json:"url"`
	ApiToken optional.Optional[string] `json:"apiToken"`

	// httpClient makes the requests to URL. Nil uses the SDK's client.
	httpClient *http.Client
}

func (c *ModelProviderConfig) UseHTTPClient(client *http.Client) {
	c.httpClient = client
}

func (c *ModelProviderConfig) Validate() error {
	parsed, err := url.Parse(c.URL)
	if err != nil {
		// A *url.Error repeats the raw URL, which can hold credentials.
		// Return only the cause.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("url: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("url %q must use http or https", parsed.Redacted())
	}
	if parsed.Host == "" {
		return fmt.Errorf("url %q has no host", parsed.Redacted())
	}
	return nil
}

func (c *ModelProviderConfig) token() string {
	if c.ApiToken.HasValue() {
		return c.ApiToken.Value()
	}
	return ""
}
