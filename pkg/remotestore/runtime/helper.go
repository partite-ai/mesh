package runtime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// requestTimeout bounds one request to the cloud, other than a download of
// artifact bytes.
const requestTimeout = 30 * time.Second

// maxErrorBodyBytes bounds how much of an error answer is read.
const maxErrorBodyBytes = 64 << 10

// artifactDownloadTimeout bounds one download of artifact bytes, which can be
// large.
const artifactDownloadTimeout = 5 * time.Minute

type remoteStoreClient struct {
	baseURL  *url.URL
	apiToken string
	// cache keeps the responses of Get, or is nil to fetch each one.
	cache *ConfigCache
}

// statusError is a response from the remote store that was not 200 OK.
// A statusError is an answer other than 200. body is the start of the
// answer to a post.
type statusError struct {
	code int
	body []byte
}

func (e *statusError) Error() string {
	return fmt.Sprintf("error fetching: received status code %d", e.code)
}

type requestInfo struct {
	Path   string
	Query  url.Values
	Header http.Header
	Target any
	// Timeout bounds a Post in place of requestTimeout, when it is set.
	Timeout time.Duration
}

func (ri requestInfo) toURL(base *url.URL) string {
	u := base.JoinPath(ri.Path)
	u.RawQuery = ri.Query.Encode()
	return u.String()
}

func (c *remoteStoreClient) Get(ctx context.Context, r requestInfo) error {
	var body []byte
	var err error
	if c.cache == nil {
		body, err = c.getJSON(ctx, r)
	} else {
		body, err = c.cache.response(ctx, c.cacheKey(r), func(ctx context.Context) ([]byte, error) {
			return c.getJSON(ctx, r)
		})
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, r.Target); err != nil {
		return fmt.Errorf("error decoding response body: %w", err)
	}
	return nil
}

// cacheKey is what the response to r is kept under. It holds a hash of the API
// token, so a mesh given a token of another organization never uses what was
// kept for the first.
func (c *remoteStoreClient) cacheKey(r requestInfo) string {
	token := sha256.Sum256([]byte(c.apiToken))
	return hex.EncodeToString(token[:]) + " " + r.toURL(c.baseURL)
}

// getJSON fetches the JSON body of the response to r.
func (c *remoteStoreClient) getJSON(ctx context.Context, r requestInfo) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.toURL(c.baseURL), nil)
	if err != nil {
		return nil, fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("error fetching: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{code: resp.StatusCode}
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("error reading response body: %w", err)
	}
	if !json.Valid(body) {
		return nil, errors.New("error decoding response body: not JSON")
	}
	return body, nil
}

// Download returns the body of a GET of r, for endpoints that return raw
// bytes, such as particle artifacts. Closing it ends the request.
func (c *remoteStoreClient) Download(ctx context.Context, r requestInfo) (io.ReadCloser, error) {
	ctx, cancel := context.WithTimeout(ctx, artifactDownloadTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.toURL(c.baseURL), nil)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("error creating request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("error fetching: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("error fetching: received status code %d", resp.StatusCode)
	}
	return downloadBody{ReadCloser: resp.Body, cancel: cancel}, nil
}

// downloadBody is the body of a download, which ends its request when closed.
type downloadBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b downloadBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

func (c *remoteStoreClient) Post(ctx context.Context, r requestInfo, body any) error {
	timeout := requestTimeout
	if r.Timeout > 0 {
		timeout = r.Timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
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
	req.Header.Set("Authorization", "Bearer "+c.apiToken)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("error posting data: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		return &statusError{code: resp.StatusCode, body: body}
	}

	if r.Target != nil {
		if err := json.NewDecoder(resp.Body).Decode(r.Target); err != nil {
			return fmt.Errorf("error decoding response body: %w", err)
		}
	}

	return nil
}
