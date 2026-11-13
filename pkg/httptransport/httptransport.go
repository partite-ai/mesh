// Package httptransport makes the transports of calls to other services.
package httptransport

import (
	"mime"
	"net/http"
	"time"
)

// An HTTP/2 connection that has received nothing for http2PingAfter is pinged,
// and closed when the ping is not answered within http2PingTimeout. TCP
// keepalive finds a dead peer too, but through a proxy it only reaches the
// proxy.
const (
	http2PingAfter   = 30 * time.Second
	http2PingTimeout = 15 * time.Second
)

// Shared is the transport of calls that are not given one.
var Shared = New()

// New returns a transport with the settings of http.DefaultTransport that also
// pings its HTTP/2 connections.
func New() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	PingHTTP2(t)
	return t
}

// LimitResponseBodies returns a transport over inner, or over Shared when
// inner is nil, that fails the read of a response body once it passes
// maxBytes. A client that reads a body whole would otherwise hold whatever a
// server sends, and the transport undoes gzip before the body is read, so the
// limit is on what the client reads. An event stream stays open and is read
// an event at a time, so it is not limited.
func LimitResponseBodies(inner http.RoundTripper, maxBytes int64) http.RoundTripper {
	if inner == nil {
		inner = Shared
	}
	return responseBodyLimit{inner: inner, maxBytes: maxBytes}
}

type responseBodyLimit struct {
	inner    http.RoundTripper
	maxBytes int64
}

func (t responseBodyLimit) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.inner.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mediaType != "text/event-stream" {
		resp.Body = http.MaxBytesReader(nil, resp.Body, t.maxBytes)
	}
	return resp, nil
}

// PingHTTP2 makes t ping an HTTP/2 connection that has received nothing for
// a while, and close it when the ping is not answered.
func PingHTTP2(t *http.Transport) {
	config := http.HTTP2Config{}
	if t.HTTP2 != nil {
		config = *t.HTTP2
	}
	config.SendPingTimeout = http2PingAfter
	config.PingTimeout = http2PingTimeout
	t.HTTP2 = &config
}
