package openaicompatible

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/partite-ai/mesh/pkg/credential"
)

// APITokenSecret is the role of the bearer token in the provider's secrets.
// The token is optional.
const APITokenSecret credential.SecretRole = "apiToken"

// ModelProviderConfig is what a generic OpenAI-compatible provider holds
// besides its token: the base URL of the service.
type ModelProviderConfig struct {
	URL string `json:"url"`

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
	// Errors from the service repeat the URL, and request outputs carry them.
	if parsed.User != nil {
		return fmt.Errorf("url %q can't hold credentials; give the token as apiToken", parsed.Redacted())
	}
	return nil
}
