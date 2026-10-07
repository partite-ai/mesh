package rest

import (
	"bytes"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// streamResponse records what is written to it. Its fields have no lock of
// their own, so the race detector reports a write or flush that the event
// writer does not guard. It fails the test on any write or flush after the
// handler is done, which is when net/http finishes a real response.
type streamResponse struct {
	t       *testing.T
	header  http.Header
	body    bytes.Buffer
	flushes int
	done    bool
}

func (r *streamResponse) Header() http.Header { return r.header }
func (r *streamResponse) WriteHeader(int)     {}

func (r *streamResponse) Write(b []byte) (int, error) {
	if r.done {
		r.t.Errorf("wrote %q after the handler was done", b)
	}
	return r.body.Write(b)
}

func (r *streamResponse) Flush() {
	if r.done {
		r.t.Error("flushed after the handler was done")
	}
	r.flushes++
}

func TestSSEEventWriterPingsUntilClosed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &streamResponse{t: t, header: http.Header{}}
		ew := newSSEEventWriter(t.Context(), w, http.NewResponseController(w))

		time.Sleep(15 * time.Second)
		synctest.Wait()
		if err := ew.WriteEvent("1", "message", map[string]string{"a": "b"}); err != nil {
			t.Fatalf("WriteEvent() = %v", err)
		}
		ew.Flush()
		ew.Close()
		w.done = true

		// No ping writes once the writer is closed.
		time.Sleep(time.Minute)
		synctest.Wait()

		body := w.body.String()
		if want := ": ping\n\nid: 1\nevent: message\ndata: {\"a\":\"b\"}\n\n"; body != want {
			t.Errorf("body = %q, want %q", body, want)
		}
		if w.flushes != 2 {
			t.Errorf("flushed %d times, want the ping's and the handler's", w.flushes)
		}
	})
}

// A handler flushes while pings run. Run with -race: a flush outside the
// writer's lock races with the ping.
func TestSSEEventWriterFlushesWhilePinging(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := &streamResponse{t: t, header: http.Header{}}
		ew := newSSEEventWriter(t.Context(), w, http.NewResponseController(w))

		var wg sync.WaitGroup
		wg.Go(func() {
			for range 4 {
				time.Sleep(15 * time.Second)
				if err := ew.WriteEvent("", "message", "x"); err != nil {
					t.Errorf("WriteEvent() = %v", err)
				}
				ew.Flush()
			}
		})
		wg.Wait()
		ew.Close()
		w.done = true
		synctest.Wait()

		if got := strings.Count(w.body.String(), ": ping"); got == 0 {
			t.Error("no ping was written")
		}
	})
}
