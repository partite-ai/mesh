package httptransport

import (
	"context"
	"net"
	"net/http"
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
// closed, like a peer that went away without closing the connection, until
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
// goes unanswered, rather than waiting forever.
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
