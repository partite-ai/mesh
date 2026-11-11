package webhook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/partite-ai/wacogo"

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

func rustHandlerCode(t *testing.T, reads *atomic.Int32) *HandlerCode {
	t.Helper()
	component, err := os.ReadFile("testdata/rust-handler.wasm")
	if err != nil {
		t.Fatal(err)
	}
	return &HandlerCode{
		Type:       configuration.WebhookHandlerTypeWasmComponent,
		CodeSHA256: CodeSHA256(component),
		LoadCode:   countingLoader(component, reads),
		Config:     map[string]string{"token": "t1"},
	}
}

// A component the cache evicts is closed, which frees its compiled code. The
// next request for the same code compiles it again.
func TestAnEvictedComponentIsClosed(t *testing.T) {
	rt := newTestRuntime(t)
	var reads atomic.Int32
	code := rustHandlerCode(t, &reads)
	evicted, err := rt.uploadedComponent(t.Context(), code)
	if err != nil {
		t.Fatal(err)
	}

	rt.uploadedComponents.Remove(code.CodeSHA256)
	if _, err := rt.newInstance(t.Context(), evicted, io.Discard, nil); !errors.Is(err, wacogo.ErrComponentClosed) {
		t.Fatalf("instantiating the evicted component got %v, want it closed", err)
	}

	rh := rt.NewRequestHandler(code, NewMemoryBudget(1024))
	if rec, _ := serve(t, rh, `{}`, http.Header{"X-Token": {"t1"}}); rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if got := reads.Load(); got != 2 {
		t.Errorf("the code was read %d times, want once before the eviction and once after", got)
	}
}

// Requests that miss the cache for the same code at the same time compile it
// once and share it.
func TestConcurrentMissesCompileOnce(t *testing.T) {
	rt := newTestRuntime(t)
	var reads atomic.Int32
	code := rustHandlerCode(t, &reads)
	load := code.LoadCode

	const requests = 8
	got := make([]*wacogo.Component, requests)
	errs := make([]error, requests)
	synctest.Test(t, func(t *testing.T) {
		// The channel is made in the bubble, so a request waiting on it is
		// blocked as synctest.Wait sees it.
		release := make(chan struct{})
		code.LoadCode = func(ctx context.Context) ([]byte, error) {
			<-release
			return load(ctx)
		}
		var wg sync.WaitGroup
		for i := range requests {
			wg.Go(func() { got[i], errs[i] = rt.uploadedComponent(context.Background(), code) })
		}
		// Every request has missed the cache and is waiting.
		synctest.Wait()
		close(release)
		wg.Wait()
	})

	for i := range requests {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if got[i] != got[0] {
			t.Fatalf("request %d got another component", i)
		}
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("the code was read %d times, want once", n)
	}
}

// A request that waits for a compile another request started gets the
// component even when the request that started it ends first.
func TestACompileOutlivesTheRequestThatStartedIt(t *testing.T) {
	rt := newTestRuntime(t)
	var reads atomic.Int32
	code := rustHandlerCode(t, &reads)
	load := code.LoadCode

	var waitingErr error
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		code.LoadCode = func(ctx context.Context) ([]byte, error) {
			<-release
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return load(ctx)
		}
		startedCtx, cancel := context.WithCancel(context.Background())
		var wg sync.WaitGroup
		wg.Go(func() { _, _ = rt.uploadedComponent(startedCtx, code) })
		synctest.Wait()
		wg.Go(func() { _, waitingErr = rt.uploadedComponent(context.Background(), code) })
		synctest.Wait()
		cancel()
		close(release)
		wg.Wait()
	})
	if waitingErr != nil {
		t.Errorf("the waiting request got %v, want the component", waitingErr)
	}
}

// A component that is only validated is not kept.
func TestAValidatedComponentIsNotKept(t *testing.T) {
	rt := newTestRuntime(t)
	component, err := os.ReadFile("testdata/rust-handler.wasm")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.ValidateHandlerCode(t.Context(), configuration.WebhookHandlerTypeWasmComponent, component); err != nil {
		t.Fatal(err)
	}
	if n := rt.uploadedComponents.Len(); n != 0 {
		t.Errorf("the cache holds %d components after a validation, want none", n)
	}
}
