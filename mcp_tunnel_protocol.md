# MCP Tunnel Protocol

This is what a **relay** speaks to a **mesh engine**.

A tunnel lets an MCP server behind a firewall serve a mesh without exposing an
inbound endpoint. The relay makes outbound connections and pulls work down them.
Nothing dials the server.

Two properties follow and shape everything below.

**Outbound only.** Every call the relay makes is an ordinary request to the same
host. One of them is held open; the rest are short.

**Queued, not dialled.** A tool call is put on a queue, not sent to a live
connection. A relay that is offline is a normal state, not an error: the call
waits, the agent run suspends, and it resumes when the relay comes back. A relay
may create a session after a long absence and immediately receive work that has
been waiting.

## Surface

| Call | Request | Identity |
|---|---|---|
| Create a session | `POST /mcp/tunnel/sessions` | `Authorization: Bearer prt_tk_…` |
| Session events | `GET /mcp/tunnel/events` | `Authorization: Session pts_…` |
| Poll for work | `POST /mcp/tunnel/work` | `Authorization: Session pts_…` |
| Close a session | `DELETE /mcp/tunnel/sessions` | `Authorization: Session pts_…` |
| Answer a delivery | `POST /mcp/tunnel/responses` | `Authorization: Receipt …` |
| Renew a lease | `POST /mcp/tunnel/leases` | `Authorization: Receipt …` |
| Release a lease | `DELETE /mcp/tunnel/leases` | `Authorization: Receipt …` |

No URL carries an identifier. Everything that names a thing — a key, a session,
a delivery — travels in `Authorization` under its own scheme, so it inherits the
redaction that proxies, tracing agents and client libraries already apply to that
header.

## Conventions

JSON field names are `snake_case`, except inside the MCP `tools` and
`capabilities` payloads, which are carried as MCP defines them.

**Durations are integer milliseconds**, in query parameters and in bodies alike,
and the field name says so. There is no duration grammar to disagree about.

This protocol is **not versioned**. A breaking change arrives as a new endpoint
rather than a negotiation, so there is no version to send and none to agree on.

## Identity

Three credentials, with different jobs.

A **tunnel key** — `prt_tk_<id>_<secret>` — is the relay's identity. It is presented
once, to create a session, and never again. It resolves to exactly one
`(connection, subscription)` pair, and the relay names neither: there is no
parameter saying which connection to serve, so there is nothing a relay can ask
for that its credential does not already grant. Several keys may name the same
subscription, which is how one is rotated or issued per relay.

A **session token** — `pts_<id>_<secret>` — names one session. It authorizes
polling, the event stream, and closing that session. It is not the relay's
identity and cannot create another session.

A **receipt** names one delivery and authorizes ending it. It is minted fresh
each time a message is delivered, is opaque, and is at most 1024 characters.
Nothing else identifies a delivery, and a receipt permits nothing else.

All three are unguessable and should be treated as secrets: not logged, not put
in URLs.

## Sessions

A session is a relay's registration: the tools it serves, what is known about it,
and a lifetime. While a session is live the engine treats its declaration as
current, and calls to the tools in it can be queued for that relay whether or not
it is reachable at that moment.

### Creating one

```
POST /mcp/tunnel/sessions
Authorization: Bearer prt_tk_…
Content-Type: application/json
```

```json
{
  "tools": { "tools": [ /* MCP tool definitions */ ] },
  "capabilities": { "tools": {}, "resources": {} },
  "client_info": { "name": "partite-mcp-relay", "version": "0.1.0" },
  "previous_session_token": "pts_…"
}
```

`tools` is **required**. It is a `tools/list` result: what this relay can serve,
exactly as the MCP server describes it. An empty list is a fine answer and says
the relay serves nothing; omitting it is refused with **400**. So is a list
over the limits under [Limits](#limits): every tool needs a name.

It is required because the declaration is the only thing that tells the engine
what exists. The engine offers those tools to agents while the relay is
disconnected — which is what lets a call be queued for a relay that is not there
— so a relay that registered without declaring would leave the engine with
nothing to queue against.

`capabilities` is optional. It is the `capabilities` object the MCP server
returned from `initialize` (or `server/discover`), as MCP defines it. The engine
keeps only the names of the capabilities declared, and uses them to decide what
the relay may be given: a relay that declares `resources` may be given
`resources/read` requests, and one that declares nothing is given tool calls
only. A capability set to `null` is not declared.

`client_info` is optional and is for operators reading a list of relays. The
engine records the rest itself: the address, the key id and label, and when the
session began.

`previous_session_token` is optional and is how a relay replaces a live session
without leaving a gap — see [Replacing a session](#replacing-a-session).

The response is **200**:

```json
{
  "session_token": "pts_…",
  "heartbeat_interval_ms": 15000
}
```

`heartbeat_interval_ms` is how often the engine will send on the event stream. It
is what a relay measures a stalled connection against: no heartbeat within
roughly that interval means the stream is dead at the network level, whatever TCP
still believes.

**401** means the key was refused — revoked, expired, or wrong. Retrying will not
help.

Creating a session is safe to retry after a **500** or a dropped connection. A
session that was created but whose token never arrived has no stream and nobody
polling it, so the engine discards it.

### Closing one

```
DELETE /mcp/tunnel/sessions
Authorization: Session pts_…
```

Answers **204**. The session ends immediately: its declaration stops being
current and its relay stops being counted as present. Do this on a clean
shutdown.

### Replacing a session

A relay changes its declaration — the server it fronts reported
`notifications/tools/list_changed`, or was redeployed — by creating a new session
and passing its current token as `previous_session_token`.

The replacement is registered before the old one is removed, so there is no
moment when the engine believes nothing is there. The engine removes the old
session only if it was created with the same tunnel key; anything else is ignored
in silence, so handing up a token that is not yours tells you nothing. It is an
opportunistic tidy-up rather than a guarantee: a session nothing hands up is
discarded on its own.

This matters because a session's declaration is what work is matched against. The
engine never sends a relay something its session did not declare — a call to a
tool it did not list, or a read when it did not declare `resources` — so work in
the new shape only arrives once the new session does.

`previous_session_token` is for replacing a **live** session. A relay that has
restarted has no live session to replace and should simply create one.

## The event stream

```
GET /mcp/tunnel/events
Authorization: Session pts_…
```

Answers **200** with `Content-Type: text/event-stream`, held open. Each event is
an `event:` name and a `data:` line of JSON.

This stream is what keeps a session alive while a relay is too busy to poll. When
it drops, the session's expiry begins.

### `heartbeat`

```
event: heartbeat
data: {}
```

Sent every `heartbeat_interval_ms`. If a relay does not receive one within
roughly that interval it should assume the stream is dead and reconnect. A
dropped stream is not a dead session: reconnecting to the same session is the
normal recovery, and only fails if the session has already ended.

### `terminated`

```
event: terminated
data: {}
```

The session is over. The engine sends this when the relay's key is revoked or
expires, and when an operator ends a session. The stream closes after it.

Create a new session. If the key is the reason, that attempt returns **401** and
the relay should stop — which is why this event carries no explanation, since
acting on it is the only way to find out anyway.

### Reconnecting

A stream ends on a redeploy, a proxy timeout, a network fault, or a `terminated`
event. Reconnect to the same session. **401** means the session has ended; create a
new one.

Work in flight is unaffected. A receipt is independent of the session it arrived
through, so a relay whose session has ended can still answer and still renew
leases for anything it is already serving.

## Polling for work

```
POST /mcp/tunnel/work?wait_ms=<int>&lease_ms=<int>
Authorization: Session pts_…
```

The request has no body. Returns at most **one** message: **200** with an
envelope, or **204** when the wait elapsed with nothing to do.

`wait_ms` is how long the engine may hold the request open before answering
**204**, so a poll with no work waiting becomes a bounded long poll. `lease_ms`
is how long the engine holds this delivery for this relay; see
[Leases](#leases). Both are optional.

Polling also keeps the session alive, so a relay that is polling is present
whether or not the engine is answering.

```json
{
  "receipt": "…",
  "conversation_id": "…",
  "lease_ms": 30000,
  "request": { "jsonrpc": "2.0", "id": "…", "method": "tools/call", "params": {} }
}
```

- `receipt` — authorizes ending this delivery, and nothing else. Do not log it.
- `conversation_id` — which conversation produced this. Informational; see
  [Conversations](#conversations).
- `lease_ms` — how long this delivery is held. The clock the engine runs started
  slightly earlier, so treat it as running from the moment the response arrived.
- `request` — the JSON-RPC request to serve. Only requests are delivered. Ids are
  unique across a session's deliveries, so several may be in flight against one
  MCP server at once. The method is `tools/call`, or `resources/read` for a relay
  whose session declared the `resources` capability.

A relay may forward the request as it stands or make the call or the read again
through an MCP client of its own. Either way it has to carry `params._meta`
across, because the engine and the MCP server agree between themselves what
travels there.

**401** means the session has ended. Create a new one.

A poll is safe to retry after a **500** or a dropped connection. Work that was
claimed but never delivered returns to the queue when its lease expires.

### Backpressure

There isn't any, and that is the point of polling. A relay asks for work when it
has somewhere to put it and does not ask when it doesn't.

A relay with one job per poll and a pool of workers wants a single poller: take a
message, hand it to a free worker, poll again; when no worker is free, stop
polling until one is. That holds two connections — the event stream and one poll
— and acquires work at one message per round trip, which is far quicker than any
tool worth tunnelling.

A message can still be lost between the engine claiming it and the relay reading
it, because the response can be cut at any point. The lease is what bounds that:
the delivery returns to the queue when it expires, so a short lease keeps a lost
message from sitting idle for long. Choose one accordingly and renew for work
that genuinely takes longer.

While a relay is not polling, the event stream is what keeps its session alive.

### Choosing `wait_ms`

The engine may answer sooner than asked, so a relay must handle a **204** at any
time rather than assuming it waited the full interval. It holds a poll for at
most 50 seconds, however long one asks for; with no `wait_ms` it waits 30. A
poll that finds nothing waits at least 1 second, however short a wait it asks
for; work that arrives in that time is answered at once.

The practical limit is whatever sits between the relay and the engine: proxies
and load balancers commonly cut idle connections at around a minute, and a poll
with no work sends nothing that would stop that. Pick a wait comfortably inside
that, and treat a cut connection as **204**.

## Answering

```
POST /mcp/tunnel/responses
Authorization: Receipt …
Content-Type: application/json
```

```json
{ "response": { "jsonrpc": "2.0", "id": "…", "result": {} } }
```

Answers **204** when the answer is recorded and the delivery is over — at which
point the relay may stop renewing and forget the work. **409** means the receipt
is not current, and **413** that the body is over 4 MiB.

The reply is the JSON-RPC response the server produced, whether that is a result
or an error. A tool that failed, or a resource that could not be read, is a
JSON-RPC error and a perfectly good answer; report it rather than leaving the
work unanswered.

Answering is safe to retry after a **500** or a dropped connection: an answer
that already landed makes the receipt no longer current, so the retry gets
**409**, which means the same thing — stop.

No session token. The receipt is enough, deliberately: a tool call may run for
minutes, and requiring a session that could end in the meantime would strand
finished work with no way to return it.

## Leases

A lease is how long the engine holds a delivered message for the relay that took
it. It starts when the poll is answered, and its length is in the envelope.

Set it per poll with `?lease_ms=`. It must be between one second and one hour;
outside that, **400**. Left unset, the engine picks a short default — around
thirty seconds, which keeps a lost delivery from sitting idle for long.

**Renew while working.** A relay serving a slow tool should renew at roughly half
the lease, so the work is not offered elsewhere while it is still being done. The
server it fronts should never have to know leases exist, though a relay that
loses a delivery may of course cancel the work downstream however that server
expects.

```
POST /mcp/tunnel/leases?lease_ms=<int>
Authorization: Receipt …
```

The request has no body. Answers **204**. The new deadline is the moment the
engine handles the request plus `lease_ms` — it is set, not added to what
remained.

```
DELETE /mcp/tunnel/leases
Authorization: Receipt …
```

The request has no body. Answers **204** and returns the work to the queue
immediately, for another relay to take now rather than when the lease would have
expired. Releasing is its own
verb so that a renewal computed as some fraction of a remaining interval can
never round down into giving the work away.

When a lease lapses and another relay takes the work, the first relay's receipt
stops working. It finds out at **409**.

A session ending — by expiry, by `DELETE`, or by termination — has no effect on
leases. They belong to receipts, not to sessions.

## Receipts

The engine mints a fresh receipt every time it delivers a message. Completing,
renewing or releasing that delivery presents the receipt, and nothing else
identifies it.

This **fences** a delivery. Claiming a message writes a new receipt, which
retires the previous one, so once another relay has taken the work the earlier
holder can no longer answer it. An expired lease on its own retires nothing —
only another relay actually taking the work does — so a relay that was merely
slow still lands its result, which is better than running the tool again.

A receipt that does not match a current delivery answers **409**, uniformly and
whatever the reason. Once a delivery is over the engine keeps no record of the
receipt that ended it, so it genuinely cannot tell a consumed receipt from one
that never existed — and the only way a relay comes to hold a receipt at all is
by being given one, so "this delivery is over" is the honest answer to every
case. Stop working on it rather than retrying.

The guarantee is therefore that **execution is at-least-once and completion is
exactly-once**. Redelivery can run a tool twice; the receipt is what stops two
answers being recorded for one piece of work. A tool that must not run twice
needs its own idempotency.

## Conversations

`conversation_id` says which conversation produced a message. The engine never
reads it back, and a relay that ignores it is correct.

Its one use is telling running instances of the fronted server apart, for a
server that holds state per conversation. Nothing in the protocol supports that:
relays compete for messages, so two relays serving one conversation means two
instances with diverging state, and nothing announces that a conversation has
ended. A relay that wants affinity anyway owns every consequence of it.

## Status codes

| Code | Meaning |
|---|---|
| 200 | Session created, event stream opened, or a message delivered. |
| 204 | Nothing to do, or the request was recorded. |
| 400 | Malformed body, missing `tools`, a tool list over the limits, or a lease out of range. |
| 401 | The key was refused, or the session has ended. |
| 403 | Stop. Do not create another session. |
| 409 | This delivery is over. Stop working on it. |
| 413 | The body is over its limit. |
| 429 | Back off for `Retry-After`, then continue. |
| 500 | A fault in the engine. Retry. |

**429** is how the engine paces a relay or a fleet — a rate limit, or a
restart where every relay would otherwise create a session in the same second.
Honour `Retry-After`; the engine varies it deliberately.

**403** is how it stops one. A relay that receives it should exit rather than
create another session.

Each endpoint above notes the codes particular to it. The table is the full set,
and any of them may arrive from any endpoint.

## Limits

| | |
|---|---|
| Session creation body | 1 MiB |
| Tools in a declaration | 1,000 |
| Tool name | 128 characters |
| One tool's name, description and schemas | 64 KiB |
| Answer body | 4 MiB |
| Receipt | 1024 characters |
| Lease | 1 second to 1 hour |

A relay should bound what it accepts from the server it fronts by the same
figure, so an application that answers with a file rather than a result fails
where its own logs will say so.

## A minimal relay

1. Inventory the server it fronts: its tools and its capabilities.
2. `POST /mcp/tunnel/sessions` with the declaration. Keep the session token.
3. Open `GET /mcp/tunnel/events` and keep it open. Reconnect if heartbeats stop.
4. Loop: `POST /mcp/tunnel/work`, hand the message to a free worker, poll again.
   Stop polling while no worker is free.
5. Answer each message with `POST /mcp/tunnel/responses`, renewing its lease
   while it is being served.
6. On `terminated`, or **401** anywhere, create a new session. On **429** wait
   out `Retry-After`. On **403** stop.
7. On shutdown, release what is unfinished and `DELETE` the session.
