// Package httptransport makes the transports of calls to other services.
package httptransport

import (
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

// PingHTTP2 makes t ping an HTTP/2 connection that goes quiet, and close it
// when the ping is not answered.
func PingHTTP2(t *http.Transport) {
	config := http.HTTP2Config{}
	if t.HTTP2 != nil {
		config = *t.HTTP2
	}
	config.SendPingTimeout = http2PingAfter
	config.PingTimeout = http2PingTimeout
	t.HTTP2 = &config
}
