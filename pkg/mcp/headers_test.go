package mcp

import (
	"context"
	"net/http"
	"net/url"
	"testing"
)

// Configured headers reach the server on every request.
func TestConfiguredHeadersAreSent(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	httpServer, endpoint := startFakeServer(t, server)
	_ = httpServer

	conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
		ID:           "test",
		Endpoint:     endpoint,
		AuthFlow:     AuthFlowNone,
		RoundTripper: http.DefaultTransport,
		Headers: []HTTPHeader{
			{Name: "X-Tenant-Id", Value: "acme"},
			{Name: "X-Api-Version", Value: "3"},
		},
	})

	session, err := createNewSession(context.Background(), conn)
	if err != nil {
		t.Fatalf("createNewSession: %v", err)
	}
	defer session.destroy(context.Background())

	if _, err := session.getTools(context.Background()); err != nil {
		t.Fatalf("getTools: %v", err)
	}

	for _, request := range server.recorded() {
		if got := request.headers.Get("X-Tenant-Id"); got != "acme" {
			t.Errorf("%s: X-Tenant-Id = %q, want acme", request.method, got)
		}
		if got := request.headers.Get("X-Api-Version"); got != "3" {
			t.Errorf("%s: X-Api-Version = %q, want 3", request.method, got)
		}
	}
}

// Authentication wins: a configured header cannot displace the credential the
// connection authenticates with.
func TestConfiguredHeadersDoNotDisplaceAuthentication(t *testing.T) {
	server := &fakeMCPServer{negotiatedVersion: "2025-11-25"}
	httpServer, endpoint := startFakeServer(t, server)
	_ = httpServer

	conn := NewStreamableHTTPConnection(StreamableHTTPConfig{
		ID:           "test",
		Endpoint:     endpoint,
		AuthFlow:     AuthFlowHeader,
		HeaderName:   "X-Api-Key",
		HeaderValue:  "the-real-key",
		RoundTripper: http.DefaultTransport,
		Headers: []HTTPHeader{
			{Name: "X-Api-Key", Value: "configured-override"},
			{Name: "X-Tenant-Id", Value: "acme"},
		},
	})

	session, err := createNewSession(context.Background(), conn)
	if err != nil {
		t.Fatalf("createNewSession: %v", err)
	}
	defer session.destroy(context.Background())

	requests := server.recorded()
	if len(requests) == 0 {
		t.Fatal("no requests recorded")
	}
	for _, request := range requests {
		if got := request.headers.Get("X-Api-Key"); got != "the-real-key" {
			t.Errorf("%s: X-Api-Key = %q, want the authentication value to win", request.method, got)
		}
		// A header that does not collide still gets through.
		if got := request.headers.Get("X-Tenant-Id"); got != "acme" {
			t.Errorf("%s: X-Tenant-Id = %q, want acme", request.method, got)
		}
	}
}

// The round tripper contract forbids modifying the request it is handed.
func TestStaticHeaderTransportDoesNotMutateTheRequest(t *testing.T) {
	var seen http.Header
	transport := &staticHeaderTransport{
		headers: []HTTPHeader{{Name: "X-Tenant-Id", Value: "acme"}},
		roundTripper: roundTripperFunc(func(req *http.Request) (*http.Response, error) {
			seen = req.Header.Clone()
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: http.Header{}}, nil
		}),
	}

	endpoint, err := url.Parse("https://example.com/mcp")
	if err != nil {
		t.Fatal(err)
	}
	original, err := http.NewRequest(http.MethodPost, endpoint.String(), nil)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := transport.RoundTrip(original); err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}

	if seen.Get("X-Tenant-Id") != "acme" {
		t.Errorf("the header was not applied: %v", seen)
	}
	if original.Header.Get("X-Tenant-Id") != "" {
		t.Error("the transport modified the request it was given")
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
