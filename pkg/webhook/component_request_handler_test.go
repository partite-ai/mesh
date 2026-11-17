package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/partite-ai/mesh/pkg/baseurl"
	"github.com/partite-ai/mesh/pkg/datastore/configuration"
	"github.com/partite-ai/mesh/pkg/runtime/conversation"
	"github.com/partite-ai/mesh/pkg/serializable"
)

// githubStyleJS checks a GitHub style signature with the key in its secrets,
// and wraps the payload in the input the mesh expects, with a value from its
// config.
const githubStyleJS = `
export function handle(request, config, secrets) {
  const header = request.header("X-Hub-Signature-256") ?? "";
  if (!header.startsWith("sha256=")) {
    return { status: 401, message: "missing signature" };
  }
  const expected = hexToBytes(header.slice(7));
  const key = new TextEncoder().encode(secrets.get("secret"));
  if (!request.verifyHmac("sha256", key, [{ tag: "body" }], expected)) {
    return { status: 401, message: "bad signature" };
  }
  const event = JSON.parse(new TextDecoder().decode(request.body()));
  const input = {
    action: event.action, method: request.method(), url: request.url(),
    source: config.get("source"), secretInConfig: config.get("secret") !== undefined,
  };
  request.setBody(new TextEncoder().encode(JSON.stringify(input)));
}

function hexToBytes(hex) {
  const out = new Uint8Array(hex.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(hex.slice(i * 2, i * 2 + 2), 16);
  }
  return out;
}
`

func newTestRuntime(t *testing.T) *Runtime {
	t.Helper()
	ctx := context.Background()
	rt, err := NewRuntime(ctx, RuntimeOptions{
		CallTimeout:         30 * time.Second,
		MemoryLimitMB:       64,
		IdleScriptInstances: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close(ctx) })
	return rt
}

// codeOpener returns a HandlerCode.OpenCode that opens code.
func codeOpener(code []byte) func(context.Context) (io.ReadCloser, error) {
	return func(context.Context) (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(code)), nil }
}

// codeSHA256 is the digest a handler's code is kept under.
func codeSHA256(code []byte) string {
	sum := sha256.Sum256(code)
	return hex.EncodeToString(sum[:])
}

func sign(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// serve sends body to a handler and returns the response and the input the
// mesh would have received, or nil when the mesh was not called.
func serve(t *testing.T, rh RequestHandler, body string, header http.Header) (*httptest.ResponseRecorder, serializable.Value) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "https://hooks.example.com/webhooks/abc?x=1", strings.NewReader(body))
	for name, values := range header {
		req.Header[name] = values
	}
	rec := httptest.NewRecorder()
	var input serializable.Value
	baseurl.BaseURLMiddleware(nil, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rh.HandleRequest(w, r, func(v serializable.Value) (conversation.Conversation, conversation.RequestID, error) {
			input = v
			return nil, "req-1", nil
		})
	})).ServeHTTP(rec, req)
	return rec, input
}

func TestJavaScriptHandler(t *testing.T) {
	rt := newTestRuntime(t)
	code := []byte(githubStyleJS)
	rh := rt.NewRequestHandler(&HandlerCode{
		Type:       configuration.WebhookHandlerTypeJavaScript,
		OpenCode:   codeOpener(code),
		CodeSHA256: codeSHA256(code),
		Config:     map[string]string{"source": "github"},
		Secrets:    map[string]string{"secret": "s3cret"},
	}, NewMemoryBudget(1024))

	body := `{"action":"opened"}`

	t.Run("accepts and transforms", func(t *testing.T) {
		rec, input := serve(t, rh, body, http.Header{"X-Hub-Signature-256": {sign("s3cret", body)}})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %q", rec.Code, rec.Body.String())
		}
		inputMap, ok := input.(serializable.VMap)
		if !ok {
			t.Fatalf("input = %#v, want a map", input)
		}
		want := map[string]serializable.Value{
			"action": serializable.VString("opened"),
			"method": serializable.VString("POST"),
			"url":    serializable.VString("https://hooks.example.com/webhooks/abc?x=1"),
			"source": serializable.VString("github"),
			// A secret is not config.
			"secretInConfig": serializable.VBool(false),
		}
		for key, value := range want {
			if got, _ := inputMap.Get(key); got != value {
				t.Errorf("input[%q] = %#v, want %#v", key, got, value)
			}
		}
	})

	t.Run("rejects a bad signature", func(t *testing.T) {
		rec, input := serve(t, rh, body, http.Header{"X-Hub-Signature-256": {sign("wrong", body)}})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "bad signature") {
			t.Errorf("body = %q, want the rejection message", rec.Body.String())
		}
		if input != nil {
			t.Errorf("mesh was called with %#v", input)
		}
	})
}

func TestJavaScriptHandlerThrows(t *testing.T) {
	rt := newTestRuntime(t)
	code := []byte(`export function handle() { throw new Error("boom"); }`)
	rh := rt.NewRequestHandler(&HandlerCode{
		Type:       configuration.WebhookHandlerTypeJavaScript,
		OpenCode:   codeOpener(code),
		CodeSHA256: codeSHA256(code),
	}, NewMemoryBudget(1024))
	rec, input := serve(t, rh, `{}`, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if input != nil {
		t.Errorf("mesh was called with %#v", input)
	}
}

func TestValidateHandlerCode(t *testing.T) {
	rt := newTestRuntime(t)
	ctx := context.Background()

	if err := rt.ValidateHandlerCode(ctx, configuration.WebhookHandlerTypeJavaScript, strings.NewReader(githubStyleJS)); err != nil {
		t.Errorf("valid script: %v", err)
	}
	if err := rt.ValidateHandlerCode(ctx, configuration.WebhookHandlerTypeJavaScript, strings.NewReader(`export function handle( {`)); err == nil {
		t.Error("script with a syntax error passed validation")
	}
	if err := rt.ValidateHandlerCode(ctx, configuration.WebhookHandlerTypeJavaScript, strings.NewReader(`export const x = 1;`)); err == nil {
		t.Error("script without handle passed validation")
	}
	if err := rt.ValidateHandlerCode(ctx, configuration.WebhookHandlerTypeWasmComponent, strings.NewReader("not wasm")); err == nil {
		t.Error("invalid component passed validation")
	}
}

// Code that can run has been read to the end, so a caller can hash it as it
// is checked.
func TestValidatedCodeIsReadToTheEnd(t *testing.T) {
	rt := newTestRuntime(t)
	component, err := os.ReadFile("testdata/rust-handler.wasm")
	if err != nil {
		t.Fatal(err)
	}
	for handlerType, code := range map[configuration.WebhookHandlerType][]byte{
		configuration.WebhookHandlerTypeJavaScript:    []byte(githubStyleJS),
		configuration.WebhookHandlerTypeWasmComponent: component,
	} {
		content := bytes.NewReader(code)
		if err := rt.ValidateHandlerCode(t.Context(), handlerType, content); err != nil {
			t.Fatalf("%s: %v", handlerType, err)
		}
		if content.Len() != 0 {
			t.Errorf("%s: %d bytes were left unread", handlerType, content.Len())
		}
	}
}

// TestJavaScriptGlobals checks the globals the javascript runtime adds to
// the language. Each value the handler computes is sent to the mesh and
// compared here.
func TestJavaScriptGlobals(t *testing.T) {
	rt := newTestRuntime(t)
	code := `import { Buffer as ImportedBuffer } from "node:buffer";
export function handle(request) {
  const url = new URL("/hooks/a?b=1&c=two", "https://example.com:8443");
  url.searchParams.append("d", "x y");
  const params = new URLSearchParams({ z: "1", a: "2" });
  params.sort();
  request.setBody(JSON.stringify({
    text: new TextDecoder().decode(new TextEncoder().encode("héllo")),
    base64: btoa("hi") + " " + atob("aGk="),
    buffer: Buffer.from("hello").toString("hex") + " " + Buffer.from("aGk=", "base64").toString(),
    importedBuffer: ImportedBuffer === Buffer,
    href: url.href,
    host: url.host,
    pathname: url.pathname,
    b: url.searchParams.get("b"),
    params: params.toString(),
    canParse: URL.canParse("not a url"),
    uuid: /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(crypto.randomUUID()),
    randomValues: crypto.getRandomValues(new Uint32Array(4)).length,
    random: Math.random(),
  }));
  console.log("logged", { ok: true });
}`
	rh := rt.NewRequestHandler(&HandlerCode{Type: configuration.WebhookHandlerTypeJavaScript, OpenCode: codeOpener([]byte(code)), CodeSHA256: codeSHA256([]byte(code))}, NewMemoryBudget(1024))
	rec, input := serve(t, rh, `{}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	got, ok := input.(serializable.VMap)
	if !ok {
		t.Fatalf("input = %#v", input)
	}
	want := map[string]string{
		"text":           "héllo",
		"base64":         "aGk= hi",
		"buffer":         "68656c6c6f hi",
		"importedBuffer": "true",
		"href":           "https://example.com:8443/hooks/a?b=1&c=two&d=x+y",
		"host":           "example.com:8443",
		"pathname":       "/hooks/a",
		"b":              "1",
		"params":         "a=2&z=1",
		"canParse":       "false",
		"uuid":           "true",
		"randomValues":   "4",
	}
	for key, value := range want {
		v, _ := got.Get(key)
		if fmt.Sprint(v) != value {
			t.Errorf("%s = %v, want %s", key, v, value)
		}
	}

	// The instance is reset to the snapshot after each request. Math.random
	// must still differ between requests.
	first, _ := got.Get("random")
	_, input = serve(t, rh, `{}`, nil)
	second, _ := input.(serializable.VMap).Get("random")
	if fmt.Sprint(first) == fmt.Sprint(second) {
		t.Errorf("Math.random returned %v in two requests", first)
	}
}

// TestJavaScriptLoadError checks that an error while loading a script is
// reported with a stack trace that names the script handler.js.
func TestJavaScriptLoadError(t *testing.T) {
	rt := newTestRuntime(t)
	code := "function f() { null.x }\nf();\nexport function handle() {}"
	err := rt.ValidateHandlerCode(context.Background(), configuration.WebhookHandlerTypeJavaScript, strings.NewReader(code))
	if err == nil {
		t.Fatal("script that throws while loading passed validation")
	}
	for _, want := range []string{"TypeError", "at f (/handler.js:1:", "/handler.js:2:"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not contain %q", err, want)
		}
	}
}

func TestWasmComponentHandler(t *testing.T) {
	rt := newTestRuntime(t)
	code, err := os.ReadFile("testdata/rust-handler.wasm")
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.ValidateHandlerCode(context.Background(), configuration.WebhookHandlerTypeWasmComponent, bytes.NewReader(code)); err != nil {
		t.Fatalf("validate: %v", err)
	}
	rh := rt.NewRequestHandler(&HandlerCode{
		Type:       configuration.WebhookHandlerTypeWasmComponent,
		OpenCode:   codeOpener(code),
		CodeSHA256: codeSHA256(code),
		Config:     map[string]string{"token": "t1"},
	}, NewMemoryBudget(1024))

	rec, input := serve(t, rh, `{"a":1}`, http.Header{"X-Token": {"t1"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %q", rec.Code, rec.Body.String())
	}
	inputMap, ok := input.(serializable.VMap)
	if !ok {
		t.Fatalf("input = %#v, want a map", input)
	}
	if _, ok := inputMap.Get("payload"); !ok {
		t.Errorf("input has no payload: %#v", input)
	}

	rec, input = serve(t, rh, `{"a":1}`, http.Header{"X-Token": {"wrong"}})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if input != nil {
		t.Errorf("mesh was called with %#v", input)
	}
}
