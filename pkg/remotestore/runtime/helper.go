package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

type remoteStoreClient struct {
	baseURL      *url.URL
	apiKeyID     string
	apiKeySecret string
}

// statusError is a response from the remote store that was not 200 OK.
type statusError struct {
	code int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("error fetching: received status code %d", e.code)
}

type requestInfo struct {
	Path   string
	Query  url.Values
	Header http.Header
	Target any
}

func (ri requestInfo) toURL(base *url.URL) string {
	u := base.JoinPath(ri.Path)
	u.RawQuery = ri.Query.Encode()
	return u.String()
}

func (c *remoteStoreClient) Get(ctx context.Context, r requestInfo) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.toURL(c.baseURL), nil)
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}
	req.SetBasicAuth(c.apiKeyID, c.apiKeySecret)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("error fetching: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return &statusError{code: resp.StatusCode}
	}

	if err := json.NewDecoder(resp.Body).Decode(r.Target); err != nil {
		return fmt.Errorf("error decoding response body: %w", err)
	}
	return nil
}

// GetRaw is Get without JSON decoding — used for endpoints that return raw
// bytes (e.g. particle artifact tarballs).
func (c *remoteStoreClient) GetRaw(ctx context.Context, r requestInfo) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.toURL(c.baseURL), nil)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}
	req.SetBasicAuth(c.apiKeyID, c.apiKeySecret)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error fetching: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("error fetching: received status code %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response body: %w", err)
	}
	return body, nil
}

func (c *remoteStoreClient) Post(ctx context.Context, r requestInfo, body any) error {
	var bodyContent io.Reader
	if body != nil {
		jsonBody, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("error marshalling body: %w", err)
		}
		bodyContent = bytes.NewReader(jsonBody)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.toURL(c.baseURL), bodyContent)
	if err != nil {
		return fmt.Errorf("error creating request: %w", err)
	}
	req.SetBasicAuth(c.apiKeyID, c.apiKeySecret)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("error posting data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("error posting data: received status code %d", resp.StatusCode)
	}

	if r.Target != nil {
		if err := json.NewDecoder(resp.Body).Decode(r.Target); err != nil {
			return fmt.Errorf("error decoding response body: %w", err)
		}
	}

	return nil
}
