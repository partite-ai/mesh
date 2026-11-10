package mcp

import (
	"net/http"

	"github.com/partite-ai/mesh/pkg/httptransport"
)

// HTTPHeader is one header sent on every request an HTTP connection makes. These
// are part of a connection's configuration — a tenant id, an API version, a
// routing hint — as opposed to the credentials its authentication supplies.
type HTTPHeader struct {
	Name  string
	Value string
}

// staticHeaderTransport adds a connection's configured headers to each request.
//
// A header that is already set is left alone, so whatever the connection's
// authentication put on the request always wins over configuration. That matters
// because the authorization header is set by the layer above this one, and a
// configured header must not be able to displace a token.
type staticHeaderTransport struct {
	headers      []HTTPHeader
	roundTripper http.RoundTripper
}

func (t *staticHeaderTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	roundTripper := t.roundTripper
	if roundTripper == nil {
		roundTripper = httptransport.Shared
	}
	if len(t.headers) == 0 {
		return roundTripper.RoundTrip(req)
	}

	// A RoundTripper must not modify the request it is given.
	req = req.Clone(req.Context())
	for _, header := range t.headers {
		if req.Header.Get(header.Name) == "" {
			req.Header.Set(header.Name, header.Value)
		}
	}
	return roundTripper.RoundTrip(req)
}
