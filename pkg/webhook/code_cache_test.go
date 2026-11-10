package webhook

import (
	"context"
	"net/http"
	"os"
	"sync/atomic"
	"testing"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
)

// countingLoader is a HandlerCode.LoadCode that reads code and counts the
// reads.
func countingLoader(code []byte, reads *atomic.Int32) func(context.Context) ([]byte, error) {
	return func(context.Context) ([]byte, error) {
		reads.Add(1)
		return code, nil
	}
}

// The code of a handler is read once, and every later request with the same
// code, from any handler, runs from what the runtime kept.
func TestHandlerCodeIsReadOnce(t *testing.T) {
	rt := newTestRuntime(t)
	script := []byte(`export function handle(request) { request.setBody('{"ok":true}'); }`)
	component, err := os.ReadFile("testdata/rust-handler.wasm")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		code []byte
		kind configuration.WebhookHandlerType
	}{
		{"javascript", script, configuration.WebhookHandlerTypeJavaScript},
		{"component", component, configuration.WebhookHandlerTypeWasmComponent},
	} {
		var reads atomic.Int32
		for range 2 {
			rh := rt.NewRequestHandler(&HandlerCode{
				Type:       tc.kind,
				CodeSHA256: CodeSHA256(tc.code),
				LoadCode:   countingLoader(tc.code, &reads),
				Config:     map[string]string{"token": "t1"},
			}, NewMemoryBudget(1024))
			for range 2 {
				if rec, _ := serve(t, rh, `{}`, http.Header{"X-Token": {"t1"}}); rec.Code != http.StatusOK {
					t.Fatalf("%s: status %d: %s", tc.name, rec.Code, rec.Body.String())
				}
			}
		}
		if got := reads.Load(); got != 1 {
			t.Errorf("%s: the code was read %d times, want once", tc.name, got)
		}
	}
}

// Code that does not match its digest is refused, and nothing runs.
func TestHandlerCodeThatDoesNotMatchItsDigestIsRefused(t *testing.T) {
	rt := newTestRuntime(t)
	script := []byte(`export function handle(request) {}`)
	rh := rt.NewRequestHandler(&HandlerCode{
		Type:       configuration.WebhookHandlerTypeJavaScript,
		CodeSHA256: CodeSHA256([]byte("other code")),
		LoadCode:   codeLoader(script),
	}, NewMemoryBudget(1024))
	rec, input := serve(t, rh, `{}`, nil)
	if rec.Code != http.StatusInternalServerError || input != nil {
		t.Errorf("status %d, input %v; want 500 and no call to the mesh", rec.Code, input)
	}
}
