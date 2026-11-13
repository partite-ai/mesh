package particle

import (
	"io"
	"net/http"
	"strings"
	"testing"

	prt "github.com/partite-ai/particles/runtime"
)

// redirectingTransport answers the first request with a redirect to another
// host and every later one with 200, and counts the requests.
type redirectingTransport struct {
	requests int
}

func (r *redirectingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.requests++
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: req}
	if r.requests == 1 {
		resp.StatusCode = http.StatusFound
		resp.Header.Set("Location", "http://169.254.169.254/latest/meta-data/")
	}
	return resp, nil
}

// A particle's requests are made with the service's transport, and a redirect
// to a host the manifest doesn't allow is refused.
func TestAParticlesRequestsUseTheServiceTransport(t *testing.T) {
	transport := &redirectingTransport{}
	s := &Service{transport: transport}
	doer := s.particleHTTPClient(&prt.HTTPPolicy{})

	req, err := http.NewRequest(http.MethodGet, "https://api.example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = doer.Do(req)
	if !prt.IsHostNotAllowed(err) {
		t.Errorf("err = %v, want the redirect refused", err)
	}
	if transport.requests != 1 {
		t.Errorf("%d requests through the transport, want 1", transport.requests)
	}
}
