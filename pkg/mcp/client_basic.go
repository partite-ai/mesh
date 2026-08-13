package mcp

import "net/http"

func NewBasicAuthenticationClient(
	username string,
	password string,
	roundTripper http.RoundTripper,
) *http.Client {
	return &http.Client{
		Transport: &basicAuthTransport{
			username:     username,
			password:     password,
			roundTripper: roundTripper,
		},
	}
}

type basicAuthTransport struct {
	username     string
	password     string
	roundTripper http.RoundTripper
}

func (t *basicAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req.SetBasicAuth(t.username, t.password)
	return t.roundTripper.RoundTrip(req)
}
