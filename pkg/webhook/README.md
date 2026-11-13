# Webhook handlers

A webhook destination can have a handler. The handler runs on each incoming
request before the mesh sees it. It can check the request, reject it, or
replace the body. Whatever body it leaves is parsed as JSON and sent to the
destination's mesh input.

There are two handler types. Both implement the `webhook-handler` world in
[wit/webhook.wit](wit/webhook.wit).

- `javascript`: an ES module that exports `handle(request, config, secrets)`.
- `wasm-component`: a component that implements `webhook-handler` directly.

`handle` returns nothing to accept the request, or `{status, message}` to
reject it. The sender then gets that status and message. If `handle` throws,
the sender gets a 500 and the error is written to the log. A component reports
these as the `rejected` and `failed` cases of `handle-error`. Handlers have
no network access.

## Limits

- Request body: 1 MB, and the body a handler sets is limited to 1 MB too.
- Time: `WEBHOOK_HANDLER_CALL_TIMEOUT` (default 10s) per request, including
  loading the script.
- Memory: JavaScript handlers get an 8 MB heap, built into their runtime.
  That is enough to parse a 1 MB JSON body. Uploaded components get
  `WEBHOOK_HANDLER_MEMORY_LIMIT_MB` (default 64).
- Code: 100 KB for a JavaScript script, which shares the heap with the
  request. 5 MB for an uploaded component.

JavaScript handlers run on a pool of instances shared by all handlers.
After each request the instance's memory is copied back from its starting
state, so a request sees nothing left by an earlier one, including globals.
That only works because the runtime holds no WASI handle between requests:
it logs through the `log` function of the `types` interface and opens no
streams or files. An instance that traps or runs out of time is closed
instead. Instances are created on first use, and an instance unused for
`WEBHOOK_HANDLER_IDLE_TIMEOUT` (default 1m) is closed, so a server with no
JavaScript handler traffic holds none.

A handler has config and secrets, both maps of name to string. Config is
for settings, such as which events to accept, and is read back through the
configuration API. Secrets are for values such as a signing key. They are
stored as credentials, and the configuration API returns only their names,
never their values. An update changes secrets by name: a string sets one,
null deletes one, and the others keep their values. A component reads a
secret with `config.secret(name)`.

## The request, config and secrets objects

| | |
|---|---|
| `request.method()` | |
| `request.url()` | The full URL the sender used. |
| `request.header(name)` | First value, or `undefined`. |
| `request.headers()` | List of `[name, value]` pairs. |
| `request.body()` | A `Uint8Array`. |
| `request.setBody(body)` | Bytes, or a string, sent as UTF-8. |
| `request.verifyHmac(alg, key, signedData, expected)` | `alg` is `sha1`, `sha256` or `sha512`. |
| `request.verifySignature(alg, publicKey, signedData, signature)` | `alg` is `ed25519`, `ecdsa-p256-sha256`, `rsa-pkcs1-sha256` or `rsa-pss-sha256`. |
| `config.get(key)` | The handler's config value, or `undefined`. |
| `secrets.get(name)` | The handler's secret, or `undefined`. |

`signedData` is the list of pieces the sender signed, in order. Each piece is
`{ tag: "bytes", val: Uint8Array }` or `{ tag: "body" }`, the request body.
The signature check runs on the host, so the body is never copied into the
handler just to check it.

## JavaScript globals

Besides the language itself, handlers get `console`, `TextEncoder` and
`TextDecoder` (UTF-8 only), `atob` and `btoa`, `URL` and `URLSearchParams`,
`crypto.getRandomValues` and `crypto.randomUUID`, and `Buffer`, which can
also be imported from `buffer` or `node:buffer`. There are no other Node
modules, no timers and no `fetch`.

## Example: GitHub

```js
export function handle(request, config, secrets) {
  const header = request.header("X-Hub-Signature-256") ?? "";
  const expected = Buffer.from(header.slice(7), "hex");
  const key = new TextEncoder().encode(secrets.get("secret"));
  if (!request.verifyHmac("sha256", key, [{ tag: "body" }], expected)) {
    return { status: 401, message: "bad signature" };
  }
  const event = JSON.parse(new TextDecoder().decode(request.body()));
  request.setBody(JSON.stringify({ action: event.action }));
}
```

## Building the JavaScript runtime

The JavaScript runtime is a wasm component embedded in mesh,
`runtimes/script-webhook-handler-js.wasm.zst`. It implements
`script-webhook-handler`, which adds `load-script` to `webhook-handler`.

- `runtimes/js` is QuickJS through rquickjs. `src/lib.rs` has the exports,
  `src/request.rs` the request and config objects, and `src/prelude.js` the
  globals, built on Rust functions in `src/natives.rs`. `Buffer` is the npm
  `buffer` package, bundled at build time.
- `runtimes/snapshot` is the Wizer tool that snapshots it.

The runtime is snapshotted at build time with QuickJS already started and
8 MB of free heap, so an instance does not pay for startup. Memory may not
grow after an instance starts: the pool resets instances by copying memory
back, which only works while memory keeps its starting size.

Rebuild it with `make` in `runtimes/js` after changing the WIT or the
runtime, and rebuild `testdata/rust-handler` after changing the WIT. After
changing the WIT, also run `go generate` in this directory.
