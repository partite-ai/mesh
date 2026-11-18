package webhook

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// countingOpener is a HandlerCode.OpenCode that opens code and counts the
// opens.
func countingOpener(code []byte, reads *atomic.Int32) func(context.Context) (io.ReadCloser, error) {
	return func(context.Context) (io.ReadCloser, error) {
		reads.Add(1)
		return io.NopCloser(bytes.NewReader(code)), nil
	}
}

// The code of a handler is read once, and every later request with the same
// code, from any handler, runs from what the runtime kept.
func TestHandlerCodeIsReadOnce(t *testing.T) {
	rt := newTestRuntime(t)
	script := []byte(`export function handle(request) { request.setBody('{"ok":true}'); }`)
	var reads atomic.Int32
	for range 2 {
		rh := rt.NewRequestHandler(&HandlerCode{
			Type:       configuration.WebhookHandlerTypeJavaScript,
			CodeSHA256: codeSHA256(script),
			OpenCode:   countingOpener(script, &reads),
		}, NewMemoryBudget(1024), nil)
		for range 2 {
			if rec, _ := serve(t, rh, `{}`, nil); rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
		}
	}
	if got := reads.Load(); got != 1 {
		t.Errorf("the code was read %d times, want once", got)
	}
}
