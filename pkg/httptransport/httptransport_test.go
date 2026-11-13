package httptransport

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// pipeListener hands the server the far end of each connection the client
// dials.
type pipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.conns:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

// stalledConn stops carrying anything in either direction once stall is
// closed, like a peer that stopped responding without closing the connection, until
// release is closed.
type stalledConn struct {
	net.Conn
	stall, release chan struct{}
}

func (c *stalledConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	select {
	case <-c.stall:
		<-c.release
		return 0, net.ErrClosed
	default:
	}
	return n, err
}

func (c *stalledConn) Write(p []byte) (int, error) {
	select {
	case <-c.stall:
		<-c.release
		return 0, net.ErrClosed
	default:
	}
	return c.Conn.Write(p)
}

// A call on an HTTP/2 connection whose peer stops answering fails once a ping
// is not answered, rather than waiting forever.
func TestACallOnADeadHTTP2ConnectionFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stall, release := make(chan struct{}), make(chan struct{})
		listener := &pipeListener{conns: make(chan net.Conn, 1), closed: make(chan struct{})}
		var protocols http.Protocols
		protocols.SetUnencryptedHTTP2(true)

		called := make(chan struct{})
		server := &http.Server{
			Protocols: &protocols,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(called)
				<-r.Context().Done()
			}),
		}
		go server.Serve(listener)

		transport := New()
		transport.Protocols = &protocols
		transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
			client, far := net.Pipe()
			listener.conns <- &stalledConn{Conn: far, stall: stall, release: release}
			return client, nil
		}

		failed := make(chan error, 1)
		go func() {
			req, _ := http.NewRequest(http.MethodGet, "http://peer/", nil)
			resp, err := transport.RoundTrip(req)
			if err == nil {
				resp.Body.Close()
			}
			failed <- err
		}()
		<-called
		start := time.Now()
		close(stall)

		if err := <-failed; err == nil {
			t.Error("the call succeeded, want it to fail")
		}
		if waited := time.Since(start); waited > http2PingAfter+http2PingTimeout {
			t.Errorf("the call failed after %v, want at most %v", waited, http2PingAfter+http2PingTimeout)
		}

		close(release)
		transport.CloseIdleConnections()
		server.Close()
	})
}

// A response body is limited, except an event stream, which is read an event
// at a time.
func TestLimitResponseBodies(t *testing.T) {
	for contentType, wantLimited := range map[string]bool{"application/json": true, "text/event-stream; charset=utf-8": false} {
		inner := roundTripFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {contentType}},
				Body:       io.NopCloser(strings.NewReader(strings.Repeat("x", 11))),
			}, nil
		})
		resp, err := LimitResponseBodies(inner, 10).RoundTrip(httptest.NewRequest(http.MethodGet, "http://example.com", nil))
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		if limited := err != nil; limited != wantLimited {
			t.Errorf("%s: read %d bytes, err %v; want limited %v", contentType, len(body), err, wantLimited)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
