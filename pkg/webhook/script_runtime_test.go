package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/serializable"
)

func newJavaScriptHandler(rt *Runtime, code string) RequestHandler {
	return rt.NewRequestHandler(&HandlerCode{Type: configuration.WebhookHandlerTypeJavaScript, OpenCode: codeOpener([]byte(code)), CodeSHA256: codeSHA256([]byte(code))}, NewMemoryBudget(1024), nil)
}

// counterBody returns the "count" field of the body the mesh received, as
// text.
func counterBody(t *testing.T, input serializable.Value) string {
	t.Helper()
	m, ok := input.(serializable.VMap)
	if !ok {
		t.Fatalf("input = %#v, want a map", input)
	}
	v, _ := m.Get("count")
	return fmt.Sprint(v)
}

// TestCallsAreIsolated runs handlers that change global and built-in state,
// and checks that the next request and the next handler see none of it.
func TestCallsAreIsolated(t *testing.T) {
	rt := newTestRuntime(t)
	pollute := newJavaScriptHandler(rt, `export function handle(request) {
  globalThis.count = (globalThis.count ?? 0) + 1;
  const stringify = JSON.stringify;
  JSON.stringify = (v) => stringify({ ...v, leaked: true });
  request.setBody(stringify({ count: globalThis.count }));
}`)
	observer := newJavaScriptHandler(rt, `export function handle(request) {
  request.setBody(JSON.stringify({ count: globalThis.count ?? 0 }));
}`)

	_, input := serve(t, pollute, `{}`, nil)
	if got := counterBody(t, input); got != "1" {
		t.Fatalf("first count = %s, want 1", got)
	}
	for i := 0; i < 3; i++ {
		_, input = serve(t, pollute, `{}`, nil)
		if got := counterBody(t, input); got != "1" {
			t.Fatalf("count on reuse %d = %s, want 1", i, got)
		}
	}
	_, input = serve(t, observer, `{}`, nil)
	if got := counterBody(t, input); got != "0" {
		t.Errorf("observer count = %s, want 0", got)
	}
	if _, leaked := input.(serializable.VMap).Get("leaked"); leaked {
		t.Errorf("observer used the patched JSON function: %#v", input)
	}
}

// TestOutputIsTheCallsOwn checks that each call's output has its own log
// lines only.
func TestOutputIsTheCallsOwn(t *testing.T) {
	rt := newTestRuntime(t)
	code := `export function handle(request) {
  console.log("out", new TextDecoder().decode(request.body()));
  console.error("err", new TextDecoder().decode(request.body()));
}`
	for i := 0; i < 3; i++ {
		body := fmt.Sprintf(`"request-%d"`, i)
		call := recordedCall(t, rt, code, body, startsConversation("conv-1"))
		for _, want := range []string{"out " + body, "err " + body} {
			if !strings.Contains(call.Output, want) {
				t.Errorf("request %d output %q does not contain %q", i, call.Output, want)
			}
		}
		if i > 0 && strings.Contains(call.Output, "request-0") {
			t.Errorf("request %d output has an earlier request's output: %q", i, call.Output)
		}
	}
}

// TestARequestAfterAFailureWorks checks that a handler that throws, runs out
// of memory or runs out of time fails its request, and the next request
// works.
func TestARequestAfterAFailureWorks(t *testing.T) {
	ctx := context.Background()
	rt, err := NewRuntime(ctx, RuntimeOptions{CallTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(ctx) })

	cases := []struct {
		name string
		code string
	}{
		{"throw", `export function handle() { throw new Error("boom"); }`},
		{"memory", `export function handle() { new ArrayBuffer(64 * 1024 * 1024); }`},
		{"loop", `export function handle() { for (;;) {} }`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := serve(t, newJavaScriptHandler(rt, tc.code), `{}`, nil); rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500", rec.Code)
			}
			if rec, _ := serve(t, newJavaScriptHandler(rt, `export function handle() {}`), `{}`, nil); rec.Code != http.StatusOK {
				t.Fatalf("next request status = %d, want 200", rec.Code)
			}
		})
	}
}

// TestCompilingIsNotCountedInTheCallTime checks that the first request or
// validation on a new runtime has its whole time limit for the script,
// though compiling the runtime takes longer than the limit.
func TestCompilingIsNotCountedInTheCallTime(t *testing.T) {
	ctx := context.Background()
	code := `export function handle() {}`
	newRuntime := func(t *testing.T) *Runtime {
		rt, err := NewRuntime(ctx, RuntimeOptions{CallTimeout: 50 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { rt.Close(ctx) })
		return rt
	}
	t.Run("request", func(t *testing.T) {
		if rec, _ := serve(t, newJavaScriptHandler(newRuntime(t), code), `{}`, nil); rec.Code != http.StatusOK {
			t.Fatalf("status = %d (%s), want 200", rec.Code, rec.Body.String())
		}
	})
	t.Run("validation", func(t *testing.T) {
		if err := newRuntime(t).ValidateHandlerCode(ctx, configuration.WebhookHandlerTypeJavaScript, strings.NewReader(code)); err != nil {
			t.Fatal(err)
		}
	})
}

// bodyField returns a field of the body the mesh received, as text.
func bodyField(t *testing.T, input serializable.Value, name string) string {
	t.Helper()
	m, ok := input.(serializable.VMap)
	if !ok {
		t.Fatalf("input = %#v, want a map", input)
	}
	v, _ := m.Get(name)
	return fmt.Sprint(v)
}

// A script that recurses too deeply gets a RangeError it can catch.
func TestDeepRecursionIsARangeError(t *testing.T) {
	rt := newTestRuntime(t)
	rh := newJavaScriptHandler(rt, `function f(n) { return f(n + 1) + 1; }
export function handle(request) {
  try { f(0); } catch (e) { request.setBody(JSON.stringify({ caught: e.name })); }
}`)
	rec, input := serve(t, rh, `{}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := bodyField(t, input, "caught"); got != "RangeError" {
		t.Errorf("caught %s, want RangeError", got)
	}
}

// A body nested too deeply for JSON.parse fails the request. The host's
// stack runs out before QuickJS's check, so the handler can't catch it.
func TestADeeplyNestedBodyFailsTheRequest(t *testing.T) {
	rt := newTestRuntime(t)
	rh := newJavaScriptHandler(rt, `export function handle(request) {
  try { JSON.parse(new TextDecoder().decode(request.body())); }
  catch (e) { return { status: 400, message: e.name }; }
}`)
	rec, input := serve(t, rh, strings.Repeat("[", 200000)+strings.Repeat("]", 200000), nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d: %s; want 500", rec.Code, rec.Body.String())
	}
	if input != nil {
		t.Errorf("mesh was called with %#v", input)
	}
}

// A script can have an hmac checked over the body named many times; the host
// hashes each segment as it comes.
func TestAScriptCanSignTheBodyManyTimes(t *testing.T) {
	body := `{"pad":"` + strings.Repeat("x", 100000) + `"}`
	mac := hmac.New(sha256.New, []byte("key"))
	mac.Write([]byte(strings.Repeat(body, 30)))
	rt := newTestRuntime(t)
	rh := newJavaScriptHandler(rt, `export function handle(request) {
  const signedData = new Array(30).fill({ tag: "body" });
  const ok = request.verifyHmac("sha256", new TextEncoder().encode("key"), signedData, Buffer.from("`+hex.EncodeToString(mac.Sum(nil))+`", "hex"));
  request.setBody(JSON.stringify({ ok: String(ok) }));
}`)
	rec, input := serve(t, rh, body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := bodyField(t, input, "ok"); got != "true" {
		t.Errorf("verifyHmac = %s, want true", got)
	}
}

// A handler can use the heap: the runtime's Rust code and QuickJS allocate
// from the same one, which grows up to the memory limit.
func TestAHandlerCanUseItsHeap(t *testing.T) {
	rt := newTestRuntime(t)
	rh := newJavaScriptHandler(rt, `export function handle(request) {
  const parts = [];
  for (let i = 0; i < 16; i++) parts.push("x".repeat(65536));
  request.setBody(JSON.stringify({ length: String(parts.join("").length) }));
}`)
	rec, input := serve(t, rh, `{}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := bodyField(t, input, "length"); got != "1048576" {
		t.Errorf("length = %s, want 1048576", got)
	}
}

// Date reads the host's clock.
func TestDateIsTheHostClock(t *testing.T) {
	rt := newTestRuntime(t)
	rh := newJavaScriptHandler(rt, `export function handle(request) {
  request.setBody(JSON.stringify({ now: String(Date.now()) }));
}`)
	before := time.Now().UnixMilli()
	_, input := serve(t, rh, `{}`, nil)
	after := time.Now().UnixMilli()
	var now int64
	fmt.Sscan(bodyField(t, input, "now"), &now)
	if now < before || now > after {
		t.Errorf("Date.now() = %d, want between %d and %d", now, before, after)
	}
}
