package particle_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/particle"
)

// fixedResponse answers every request with one status and body, and counts
// the requests.
type fixedResponse struct {
	status   int
	body     string
	requests int
}

func (f *fixedResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	f.requests++
	return &http.Response{
		StatusCode: f.status,
		Status:     http.StatusText(f.status),
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(f.body)),
		Request:    r,
	}, nil
}

func TestAClientCredentialsGrantUsesTheGivenClient(t *testing.T) {
	transport := &fixedResponse{status: http.StatusOK, body: `{"access_token":"t","token_type":"Bearer","expires_in":3600}`}
	token, err := particle.FetchClientCredentialsToken(context.Background(), &http.Client{Transport: transport},
		particle.ClientCredentialsRequest{TokenURL: "https://auth.example.com/token", ClientID: "c", ClientSecret: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if token.AccessToken != "t" || transport.requests != 1 {
		t.Errorf("token %q after %d requests through the client, want t after 1", token.AccessToken, transport.requests)
	}
}

// A response that isn't an OAuth error, such as a page from an internal
// service, stays out of the error the caller sees.
func TestAClientCredentialsGrantErrorLeavesOutTheResponseBody(t *testing.T) {
	transport := &fixedResponse{status: http.StatusInternalServerError, body: "internal admin page: db password hunter2"}
	_, err := particle.FetchClientCredentialsToken(context.Background(), &http.Client{Transport: transport},
		particle.ClientCredentialsRequest{TokenURL: "https://auth.example.com/token", ClientID: "c", ClientSecret: "s"})
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("err = %v, want one without the response body", err)
	}
}
