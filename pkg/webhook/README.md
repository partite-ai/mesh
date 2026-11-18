# Webhook handlers

A webhook destination can have a handler. The handler runs on each incoming
request before the mesh sees it. It can check the request, reject it, or
replace the body. Whatever body it leaves is parsed as JSON and sent to the
destination's mesh input.

A handler is JavaScript: an ES module that exports
`handle(request, config, secrets)`. It runs in a JavaScript runtime that mesh
embeds, so the only wasm mesh runs for webhooks is its own.

`handle` returns nothing to accept the request, or `{status, message}` to
reject it. The sender then gets that status and message. If `handle` throws,
the sender gets a 500 and the error is written to the log. Handlers have no
network access.

Each request a handler runs on is recorded for the destination's owner, who
reads the five newest as `recentCalls` on the destination in GraphQL. A
record has the outcome, what the sender was answered, the error or reason
the sender wasn't given, the handler's output, and the request: headers
first, then as much of the body as fits in 64 KB. `Authorization`,
`Proxy-Authorization` and `Cookie` are kept with their values redacted.
Requests refused before the handler runs are not recorded. A mesh with cloud
config doesn't store calls, since the cloud, where the owner reads them, has
no access to its data; it logs each call as one "webhook handler call" line
with the same fields instead.

Saving a handler checks its syntax and that the modules it imports exist. It
runs none of the script, so a missing `handle` or an error in the script's
top level shows only when a request runs it. Checks run one at a time on one
instance, since each takes milliseconds.

## Limits

- Request body: 1 MB, and the body a handler sets is limited to 1 MB too.
- Time: `WEBHOOK_HANDLER_CALL_TIMEOUT` (default 1s) per request, including
  loading the script. Making an instance, which on the first request
  compiles the runtime, is not counted.
- Memory: an 8 MB heap, built into the runtime. That is enough to parse a
  1 MB JSON body.
- Code: 100 KB, since the script shares the heap with the request.
- Signed data: an `ed25519` check takes the data whole, so it takes at most
  2 MB, counting the body each time it is named; more fails the request. The
  other checks hash it a segment at a time and take any amount, within the
  call's time.
- Values passed between mesh and the runtime: 2 MB in one call, such as a
  rejection message, a `console.log` line or the signed data of a check.
  More fails the request, so a handler can't make mesh hold more than that.
- Rejection message: the first 1 KB is sent, logged and recorded. A
  handler's error is cut to 16 KB, like its output.
- Stack: 256 KB. A script that recurses deeper, or a `JSON.parse` of a body
  nested too deeply, gets a `RangeError` it can catch.

Handlers run on a pool of instances shared by all handlers.
After each request the instance's memory is copied back from its starting
state, so a request sees nothing left by an earlier one, including globals.
That only works because memory is the runtime's only state: it imports
nothing but the `types` interface, which gives it its log, clock and random
bytes and keeps nothing between calls. An instance that traps or runs out of
time is closed instead. Instances are created on first use, and an instance unused for
`WEBHOOK_HANDLER_IDLE_TIMEOUT` (default 1m) is closed, so a server with no
webhook handler traffic holds none.

A handler has config and secrets, both maps of name to string. Config is
for settings, such as which events to accept, and is read back through the
configuration API. Secrets are for values such as a signing key. They are
stored as credentials, and the configuration API returns only their names,
never their values. An update changes secrets by name: a string sets one,
null deletes one, and the others keep their values.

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
`runtimes/script-webhook-handler-js.wasm.zst`. It implements the
`script-webhook-handler` world in [wit/webhook.wit](wit/webhook.wit).

- `runtimes/js` is QuickJS through rquickjs. `src/lib.rs` has the exports,
  `src/request.rs` the request and config objects, and `src/prelude.js` the
  globals, built on Rust functions in `src/natives.rs`. `Buffer` is the npm
  `buffer` package, bundled at build time.
- `runtimes/snapshot` is the Wizer tool that snapshots it.

It is built for wasm32-unknown-unknown, not a WASI target, and made a
component with `wasm-tools component new`. On WASI, QuickJS turns its stack
check off, so a deep recursion runs off the end of the stack and traps. On
wasm32-unknown-unknown the check works once a limit is set, and rquickjs
supplies the C library. Two things make that fit:

- `src/libc_alloc.rs` makes Rust allocate with the C library's `malloc`, the
  one QuickJS uses. Otherwise Rust brings its own allocator, and the heap
  headroom would belong to only one of the two.
- rquickjs expects the host to provide its clock as the import
  `env.__rquickjs_host_now_us`. `src/lib.rs` defines that function and reads
  the `types` interface's clock, so the component imports only `types`.

The runtime is snapshotted at build time with QuickJS already started and
8 MB of free heap, so an instance does not pay for startup. Memory may not
grow after an instance starts: the pool resets instances by copying memory
back, which only works while memory keeps its starting size.

Rebuild it with `make` in `runtimes/js` after changing the WIT or the
runtime. It needs rustup with the wasm32-unknown-unknown target first in
`PATH`, and `wasm-tools`. After changing the WIT, also run `go generate` in this directory.
