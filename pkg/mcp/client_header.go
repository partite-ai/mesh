package mcp

import "net/http"

func NewHeaderAuthenticationClient(
	name string,
	value string,
	roundTripper http.RoundTripper,
) *http.Client {
	return &http.Client{
		Transport: &headerAuthTransport{
			name:         name,
			value:        value,
			roundTripper: roundTripper,
		},
	}
}

type headerAuthTransport struct {
	name         string
	value        string
	roundTripper http.RoundTripper
}

func (t *headerAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.Header.Set(t.name, t.value)
	return t.roundTripper.RoundTrip(req)
}
