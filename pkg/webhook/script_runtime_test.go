package webhook

import (
	"bytes"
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
	"github.com/partite-ai/mesh/pkg/webhook/gen/partite/webhook/types"
)

// onlyIdleInstance returns the one idle instance of sr, failing the test
// when sr does not hold exactly one.
func onlyIdleInstance(t *testing.T, sr *scriptRuntime) *scriptInstance {
	t.Helper()
	sr.mu.Lock()
	defer sr.mu.Unlock()
	if len(sr.idle) != 1 {
		t.Fatalf("%d idle instances, want 1", len(sr.idle))
	}
	return sr.idle[0]
}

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

// TestScriptInstanceReuseIsolation runs handlers that change global and
// built-in state on one reused instance, and checks that the next request
// and the next handler see none of it.
func TestScriptInstanceReuseIsolation(t *testing.T) {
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
	first := onlyIdleInstance(t, rt.js)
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
	if onlyIdleInstance(t, rt.js) != first {
		t.Fatal("the requests did not reuse one instance")
	}
	if first.uses != 5 {
		t.Errorf("instance uses = %d, want 5", first.uses)
	}
}

// TestScriptInstanceOutputAfterReset checks that a reused instance still
// logs, to the current request's output only.
func TestScriptInstanceOutputAfterReset(t *testing.T) {
	rt := newTestRuntime(t)
	ctx := context.Background()
	code := `export function handle(request) {
  console.log("out", new TextDecoder().decode(request.body()));
  console.error("err", new TextDecoder().decode(request.body()));
}`
	var first *scriptInstance
	for i := 0; i < 3; i++ {
		inst, err := rt.js.acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if first == nil {
			first = inst
		} else if inst != first {
			t.Fatal("the instance was not reused")
		}
		var output bytes.Buffer
		inst.output.set(&output)
		if err := inst.loadScript(ctx, []byte(code)); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf("request-%d", i)
		_, err = inst.handler.Handle(ctx,
			types.NewRequestHandleIn(inst.typesInst, &requestResource{method: http.MethodPost, body: []byte(body)}),
			types.NewConfigHandleIn(inst.typesInst, &configResource{}),
		)
		if err != nil {
			t.Fatalf("handle %d: %v", i, err)
		}
		rt.js.release(ctx, inst, true)
		got := output.String()
		for _, want := range []string{"out " + body, "err " + body} {
			if !strings.Contains(got, want) {
				t.Errorf("request %d output %q does not contain %q", i, got, want)
			}
		}
		if i > 0 && strings.Contains(got, "request-0") {
			t.Errorf("request %d output has an earlier request's output: %q", i, got)
		}
	}
}

// TestScriptInstanceAfterFailure checks what happens to an instance after
// its handler fails. A handler that throws or runs out of memory reports
// that it failed, and its instance is reset and reused. A handler that runs
// out of time is stopped, and its instance is closed. Either way the next
// request works.
func TestScriptInstanceAfterFailure(t *testing.T) {
	ctx := context.Background()
	rt, err := NewRuntime(ctx, RuntimeOptions{CallTimeout: time.Second, IdleScriptInstances: 2})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(ctx) })

	cases := []struct {
		name     string
		code     string
		wantKept bool
	}{
		{"throw", `export function handle() { throw new Error("boom"); }`, true},
		{"memory", `export function handle() { new ArrayBuffer(64 * 1024 * 1024); }`, true},
		{"loop", `export function handle() { for (;;) {} }`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if rec, _ := serve(t, newJavaScriptHandler(rt, tc.code), `{}`, nil); rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500", rec.Code)
			}
			rt.js.mu.Lock()
			idle := len(rt.js.idle)
			rt.js.mu.Unlock()
			if kept := idle > 0; kept != tc.wantKept {
				t.Errorf("instance kept = %v, want %v", kept, tc.wantKept)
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

// TestScriptInstancesClosedWhenIdle checks that idle instances are closed
// once unused since the cutoff, and that the starting memory is dropped with
// the last instance.
func TestScriptInstancesClosedWhenIdle(t *testing.T) {
	ctx := context.Background()
	rt := newTestRuntime(t)
	sr := rt.js

	var insts []*scriptInstance
	for i := 0; i < 2; i++ {
		inst, err := sr.acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		insts = append(insts, inst)
	}
	for _, inst := range insts {
		sr.release(ctx, inst, true)
	}
	older, newer := insts[0].lastUsed, insts[1].lastUsed

	sr.closeIdleSince(ctx, older)
	if n := len(sr.idle); n != 2 {
		t.Fatalf("%d idle after closing nothing, want 2", n)
	}

	sr.closeIdleSince(ctx, newer)
	if n := len(sr.idle); n != 1 || sr.idle[0] != insts[1] {
		t.Fatalf("idle = %v, want only the newer instance", sr.idle)
	}
	if sr.startingMemory == nil {
		t.Fatal("starting memory dropped while an instance is open")
	}

	sr.closeIdleSince(ctx, newer.Add(time.Nanosecond))
	if n := len(sr.idle); n != 0 {
		t.Fatalf("%d idle, want 0", n)
	}
	if sr.openInstances != 0 || sr.startingMemory != nil {
		t.Errorf("open instances = %d, starting memory kept = %v; want 0 and dropped", sr.openInstances, sr.startingMemory != nil)
	}

	// A new instance after everything was closed starts over.
	if rec, _ := serve(t, newJavaScriptHandler(rt, `export function handle() {}`), `{}`, nil); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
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

// A script that recurses too deeply gets a RangeError it can catch, and the
// instance is kept for the next request.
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
	onlyIdleInstance(t, rt.js)
}

// A sender's body nested too deeply for JSON.parse is a RangeError the
// handler can answer, not a failure of the instance.
func TestADeeplyNestedBodyIsAnsweredByTheHandler(t *testing.T) {
	rt := newTestRuntime(t)
	rh := newJavaScriptHandler(rt, `export function handle(request) {
  try { JSON.parse(new TextDecoder().decode(request.body())); }
  catch (e) { return { status: 400, message: e.name }; }
}`)
	rec, input := serve(t, rh, strings.Repeat("[", 200000)+strings.Repeat("]", 200000), nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "RangeError") {
		t.Fatalf("status %d: %s; want 400 with RangeError", rec.Code, rec.Body.String())
	}
	if input != nil {
		t.Errorf("mesh was called with %#v", input)
	}
	onlyIdleInstance(t, rt.js)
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

// A handler can use the heap the snapshot reserved: the runtime's Rust code
// and QuickJS allocate from the same one, and memory cannot grow.
func TestAHandlerCanUseItsHeap(t *testing.T) {
	rt := newTestRuntime(t)
	rh := newJavaScriptHandler(rt, `export function handle(request) {
  const parts = [];
  for (let i = 0; i < 32; i++) parts.push("x".repeat(65536));
  request.setBody(JSON.stringify({ length: String(parts.join("").length) }));
}`)
	rec, input := serve(t, rh, `{}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if got := bodyField(t, input, "length"); got != "2097152" {
		t.Errorf("length = %s, want 2097152", got)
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
