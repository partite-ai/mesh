package bedrock

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"testing"
)

// runCacheMiddleware sends a request through dropTopLevelCacheWithOutputSchema
// and returns the request that the next handler saw.
func runCacheMiddleware(t *testing.T, method, path, body string) *http.Request {
	t.Helper()
	req, err := http.NewRequest(method, "https://bedrock.test"+path, bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatal(err)
	}
	var seen *http.Request
	_, err = dropTopLevelCacheWithOutputSchema(req, func(r *http.Request) (*http.Response, error) {
		seen = r
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == nil {
		t.Fatal("the next handler did not run")
	}
	return seen
}

func readBody(t *testing.T, r *http.Request) []byte {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestTheCacheMiddlewareDropsOnlyTheTopLevelCacheControlOfARequestWithASchema(t *testing.T) {
	const body = `{"model":"m","cache_control":{"type":"ephemeral"},"system":[{"type":"text","text":"s","cache_control":{"type":"ephemeral"}}],"output_config":{"format":{"type":"json_schema"}},"max_tokens":16}`
	seen := runCacheMiddleware(t, http.MethodPost, "/v1/messages", body)
	raw := readBody(t, seen)
	var got, want map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(body), &want); err != nil {
		t.Fatal(err)
	}
	delete(want, "cache_control")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("body = %s, want the request less the top-level cache_control", raw)
	}
	if seen.ContentLength != int64(len(raw)) {
		t.Errorf("ContentLength = %d, want %d", seen.ContentLength, len(raw))
	}
	again, err := seen.GetBody()
	if err != nil {
		t.Fatal(err)
	}
	if retried, _ := io.ReadAll(again); !bytes.Equal(retried, raw) {
		t.Errorf("GetBody = %s, want %s", retried, raw)
	}
}

func TestTheCacheMiddlewarePassesOtherRequestsThroughUnchanged(t *testing.T) {
	const withCache = `{"cache_control":{"type":"ephemeral"},"max_tokens":16}`
	const withSchema = `{"cache_control":{"type":"ephemeral"},"output_config":{"format":{"type":"json_schema"}}}`
	for name, tc := range map[string]struct{ method, path, body string }{
		"no output schema":  {http.MethodPost, "/v1/messages", withCache},
		"count tokens path": {http.MethodPost, "/v1/messages/count_tokens", withSchema},
		"another path":      {http.MethodPost, "/v1/models", withSchema},
		"another method":    {http.MethodGet, "/v1/messages", withSchema},
		"body is not JSON":  {http.MethodPost, "/v1/messages", "not json"},
		"no output config":  {http.MethodPost, "/v1/messages", `{"output_config":{"effort":"high"},"cache_control":{}}`},
	} {
		t.Run(name, func(t *testing.T) {
			seen := runCacheMiddleware(t, tc.method, tc.path, tc.body)
			if got := readBody(t, seen); string(got) != tc.body {
				t.Fatalf("body = %s, want %s", got, tc.body)
			}
		})
	}
}
