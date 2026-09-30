# MCP Artifacts

Status: proposed. Companion to [mcp_tunnel_protocol.md](mcp_tunnel_protocol.md).

## Summary

An artifact is a reference a tool returns instead of a result, so the agent can
do further work on the thing rather than receive all of it. A session it acts on.
A document it searches instead of reading whole. A query it counts, filters, then
reads once the result set is small enough to be worth reading.

Today a tool returns an artifact that carries its own list of operations, and the
agent invokes them through one synthetic tool,
`invoke_partite_artifact_operation`, with the operation name as a string
argument.

This replaces that indirection. Operations become **ordinary MCP tools**,
annotated in `_meta` to say which artifact type they act on and which parameter
takes the reference. Mesh shows such a tool to the agent only when a matching
artifact is in the conversation's context.

The agent sees `get_name`, not a dispatcher. The server writes plain tools with
its stock SDK. Nothing about artifacts needs a Partite library any more.

## What exists today

A tool returns an embedded resource whose `mimeType` is
`application/x-partite-artifact` and whose `text` is a JSON description:

```json
{
  "mime_type": "application/x-person",
  "prompt_instructions": "...",
  "metadata": { },
  "operations": [
    {
      "name": "getName",
      "description": "Get the name of the person",
      "input_schema": { "type": "object", "properties": { } }
    }
  ]
}
```

The resource's `uri` is the server's own — `person://1`. Mesh rewrites it to
`mcp-artifact://{connectionID}/{uri}` for its internal handle, and synthesizes an
operation URL per operation with the operation name as a fragment. Calling one
goes out as `invoke_partite_artifact_operation` with `artifact_uri` and the
operation name.

MCP artifacts never carry content: `mcpArtifactAdapter.HasContent` returns
false. Content is an asset concern, not an artifact one, and is out of scope
here.

To support that, each library has to register the synthetic tool, dispatch it,
generate schemas for operations the SDK never sees, and wrap or subclass the
server to do it. That is `artifact/schema.go` at 150 lines, the `FastMCP`
subclass whose constructor injects the tool, `registerArtifactTools`, and
`adapter/mcpgo/artifact.go`.

## Problems

**The agent reasons through an indirection.** It does not choose between
`get_name` and `echo`. It chooses `invoke_partite_artifact_operation` and then
gets the operation right as a string, with the arguments for that operation
nested inside a generic parameter. Every model does this worse than picking a
tool.

**Operation schemas bypass the SDK.** They are declared in our JSON rather than
through the SDK's tool registration, so they get none of its schema inference,
none of its input validation, and no schema-aware handling in any client.

**It is the reason the libraries are not thin.** Artifacts are 27% of
`mcp-server-go`, 39% of `mcp-server-node` and about half of
`mcp-server-python`, and they are the part that forces a server wrapper. See
[mcp_tunnel_protocol.md](mcp_tunnel_protocol.md) — removing this is what takes the per-language
surface to zero.

**Non-mesh clients see one opaque tool.** A server built this way is only
useful to mesh.

## Design

### Tool annotation

A tool declares, in `_meta`, which of its parameters take artifact references
and what type each accepts:

```json
{
  "name": "get_name",
  "description": "Get the name of a person",
  "inputSchema": {
    "type": "object",
    "properties": {
      "person": { "type": "string", "description": "The person to read" }
    },
    "required": ["person"]
  },
  "_meta": {
    "com.partite/artifact": {
      "parameters": { "person": "application/x-person" }
    }
  }
}
```

`parameters` maps a parameter name to the artifact mime type it accepts. A map
rather than a single pair, so a tool that takes two artifacts — `diff(left,
right)` — needs no second mechanism.

The mime type is the discriminator. Artifacts already carry one and it is
already used as a type tag, `application/x-person` being no one's media type, so
this avoids inventing a second type system alongside it.

`_meta` is the spec's sanctioned extension point, `com.partite/` is a permitted
vendor prefix, and a client that does not know the key ignores it.

### Artifact content

The embedded resource stays. The description loses operation schemas and gains
an optional list of tool names:

```json
{
  "mime_type": "application/x-person",
  "prompt_instructions": "A person. Read their name, or echo a message to them.",
  "metadata": { },
  "operations": ["get_name", "echo"]
}
```

`operations` is optional and narrows the set. The annotation gives the
type-level answer — every tool that accepts `application/x-person` — and an
instance may say that only some of them currently apply. A server that does not
need per-instance variation omits it.

The `uri` stays the server's own. Mesh keeps its `mcp-artifact://` rewrite
internal and passes the server's URI back when calling a tool, so a server
resolves exactly the identifier it minted.

### Mesh behaviour

`agent_node.go` already computes `visibleArtifactHandles` — the artifacts
actually referenced in the current conversation state, not merely every artifact
ever created — by intersecting `convo.GetArtifacts(ctx)` with the references it
collects from `convoState`. Both that and the tool list are assembled in
`callAgent` and passed into the same `agent.Request`.

Four things to add:

1. **Filter.** An annotated tool is offered only when the context holds an
   artifact of every mime type its `parameters` declare.
2. **Bind the argument.** Rewrite that parameter's schema to an `enum` of the
   URIs actually present, or a `const` when there is exactly one. Mesh knows the
   answer, so the model should not be guessing it. This removes the stale or
   invented handle, which is the main failure mode of the handle pattern.
3. **Intersect.** Where an instance lists `operations`, offer only the
   annotated tools it names.
4. **Reorder.** Tools are built at `agent_node.go:139` and
   `visibleArtifactHandles` at line 182, so filtering needs the artifacts
   resolved first.

**Visibility is additive within a conversation.** Once a tool becomes visible it
stays visible for that conversation. Tool definitions sit near the front of the
prompt, so a list that grows and shrinks invalidates the model's cached prefix at
the most expensive point, and a tool could otherwise vanish between the model
deciding to call it and the call arriving.

### Why this is allowed

The spec forbids the **server's** `tools/list` from varying per connection.
Nothing constrains which tools a **client** puts in a model's context, and mesh
already filters — `ConnectionToolSelector` with `NONE`, `LIST` and `PATTERN`.

So the server declares every tool statically and stays conformant, and mesh
decides what the agent sees. `invoke_partite_artifact_operation` was routing
around a restriction that never applied on our side of the wire.

### Degradation

The tools are ordinary tools taking a string. A client that ignores
`com.partite/artifact` sees a conventional handle-style server and works. That
comes free rather than being a second code path.

### Chaining

A tool that accepts an artifact and returns another needs nothing special. It
returns an embedded resource like any tool, and the new artifact enters the
context the same way.

## Code

The person example from each library's existing sample, before and after.

### Python

Today, on `partite_mcp`:

```python
from partite_mcp import FastMCP, operation

mcp = FastMCP("Example")

@mcp.tool()
async def hello_world(name: str = "World") -> list[Any]:
    """Return a greeting message."""
    return [
        f"Hello, {name}! Welcome to the MCP world!",
        ExampleArtifact.create_person(name, datetime.now()),
    ]

@mcp.artifact_type(url_scheme="person", mime_type="application/x-person")
class ExampleArtifact:
    @staticmethod
    def resolve(id: str) -> ExampleArtifact: ...

    @operation(name="getName", description="Get the name of the person")
    def get_name(self) -> str:
        return self.name

    @operation(name="echo", description="Echo a message back")
    def echo(self, message: str) -> str:
        return f"You said: {message} to {self.name}"
```

Proposed, on the official SDK. `FastMCP.tool` takes `meta` as of `mcp` 1.23:

```python
import json
from datetime import datetime
from mcp.server.fastmcp import FastMCP
from mcp.types import EmbeddedResource, TextResourceContents

mcp = FastMCP("Example")

PERSON = {"com.partite/artifact": {"parameters": {"person": "application/x-person"}}}

people: dict[str, Person] = {}

def person_artifact(person_id: str) -> EmbeddedResource:
    return EmbeddedResource(
        type="resource",
        resource=TextResourceContents(
            uri=f"person://{person_id}",
            mimeType="application/x-partite-artifact",
            text=json.dumps({
                "mime_type": "application/x-person",
                "prompt_instructions": "A person. Read their name, or echo to them.",
            }),
        ),
    )

@mcp.tool()
async def hello_world(name: str = "World") -> list[Any]:
    """Return a greeting message."""
    person_id = f"person-{len(people) + 1}"
    people[person_id] = Person(name, datetime.now())
    return [
        f"Hello, {name}! Welcome to the MCP world!",
        person_artifact(person_id),
    ]

@mcp.tool(meta=PERSON)
def get_name(person: str) -> str:
    """Get the name of a person."""
    return people[person].name

@mcp.tool(meta=PERSON)
def echo(person: str, message: str) -> str:
    """Echo a message back."""
    return f"You said: {message} to {people[person].name}"
```

No subclass, no decorators of ours, no resolver protocol. `Person` is the
developer's own class and never appears on the wire.

### Node

Today, on our `artifact.ts`:

```ts
import { createArtifact, operation, registerArtifactTools } from "../artifact/artifact.js";

registerArtifactTools(server, artifactResolver);

// inside the resolver:
const artifact = createArtifact({
  url: `person://${id}`,
  mimeType: "application/x-person",
  operations: [
    operation({ name: "getName", description: "...", callback: person.getName }),
    operation({
      name: "echo",
      description: "Echo a message back",
      inputSchema: { message: z.string().describe("Message to echo") },
      callback: person.echo,
    }),
  ],
});
```

Proposed, on the official SDK:

```ts
import { z } from "zod";
import { randomUUID } from "node:crypto";
import type { EmbeddedResource } from "@modelcontextprotocol/sdk/types.js";

const PERSON = {
  "com.partite/artifact": { parameters: { person: "application/x-person" } },
};

const people = new Map<string, Person>();

const personArtifact = (id: string): EmbeddedResource => ({
  type: "resource",
  resource: {
    uri: `person://${id}`,
    mimeType: "application/x-partite-artifact",
    text: JSON.stringify({
      mime_type: "application/x-person",
      prompt_instructions: "A person. Read their name, or echo to them.",
    }),
  },
});

server.registerTool("hello_world", {
  description: "Say hello to someone",
  inputSchema: { name: z.string().describe("Name of the person to greet") },
}, async ({ name }) => {
  const id = randomUUID();
  people.set(id, new Person(name, new Date()));
  return {
    content: [
      { type: "text", text: `Hello, ${name}! Welcome to the MCP world!` },
      personArtifact(id),
    ],
  };
});

server.registerTool("get_name", {
  description: "Get the name of a person",
  inputSchema: { person: z.string().describe("The person to read") },
  _meta: PERSON,
}, async ({ person }) => ({
  content: [{ type: "text", text: people.get(person)!.name }],
}));

server.registerTool("echo", {
  description: "Echo a message back",
  inputSchema: {
    person: z.string().describe("The person to echo to"),
    message: z.string().describe("Message to echo"),
  },
  _meta: PERSON,
}, async ({ person, message }) => ({
  content: [{ type: "text", text: `You said: ${message} to ${people.get(person)!.name}` }],
}));
```

One thing to verify before writing this up as documentation: the SDK pinned in
`mcp-server-node` is 1.12.1, whose `registerTool` config accepts `description`,
`inputSchema`, `outputSchema` and `annotations` but **not** `_meta`, even though
the `Tool` type itself carries `_meta` as a passthrough field. Newer versions are
expected to accept it. If a target version does not, the fallback is a
`ListToolsRequestSchema` handler on `server.server` that adds `_meta` to the
tools it returns, which is ugly enough that it is worth pinning a version that
does not need it.

### Go

Today, on `mcp-server-go` with `mark3labs/mcp-go`:

```go
mcpgo.AddArtifactTool(s, resolver)

art, err := artifact.NewArtifact(
    &url.URL{Scheme: "person", Host: id},
    "application/x-person",
    artifact.WithOperation("get_name", "Gets the name of the person", ea.GetName),
    artifact.WithOperation("echo", "Echoes a message back", ea.Echo),
)
```

Proposed, on the official SDK:

```go
var personMeta = mcp.Meta{
    "com.partite/artifact": map[string]any{
        "parameters": map[string]any{"person": "application/x-person"},
    },
}

var people = map[string]*person{}

func personArtifact(id string) *mcp.EmbeddedResource {
    desc, _ := json.Marshal(map[string]any{
        "mime_type":           "application/x-person",
        "prompt_instructions": "A person. Read their name, or echo to them.",
    })
    return &mcp.EmbeddedResource{
        Resource: &mcp.ResourceContents{
            URI:      "person://" + id,
            MIMEType: "application/x-partite-artifact",
            Text:     string(desc),
        },
    }
}

type helloArgs struct {
    Name string `json:"name" jsonschema:"name of the person to greet"`
}

mcp.AddTool(s, &mcp.Tool{
    Name:        "hello_world",
    Description: "Say hello to someone",
}, func(ctx context.Context, req *mcp.CallToolRequest, args helloArgs) (*mcp.CallToolResult, any, error) {
    id := strconv.Itoa(len(people) + 1)
    people[id] = &person{name: args.Name, greetedAt: time.Now()}
    return &mcp.CallToolResult{
        Content: []mcp.Content{
            &mcp.TextContent{Text: fmt.Sprintf("Hello, %s! Welcome to the MCP world!", args.Name)},
            personArtifact(id),
        },
    }, nil, nil
})

type getNameArgs struct {
    Person string `json:"person" jsonschema:"the person to read"`
}

mcp.AddTool(s, &mcp.Tool{
    Name:        "get_name",
    Description: "Get the name of a person",
    Meta:        personMeta,
}, func(ctx context.Context, req *mcp.CallToolRequest, args getNameArgs) (*mcp.CallToolResult, any, error) {
    p, ok := people[args.Person]
    if !ok {
        return nil, nil, fmt.Errorf("person %s not found", args.Person)
    }
    return &mcp.CallToolResult{
        Content: []mcp.Content{&mcp.TextContent{Text: p.name}},
    }, nil, nil
})
```

`AddTool` infers the input schema from `getNameArgs` and validates against it,
which the current design cannot do because it declares operation schemas
out of band.

## What this deletes

In mesh:

- `toolNameInvokeArtifactOperation` and the `mcp-artifact` branch in
  `gateway.go`, with its `artifact_uri` argument construction.
- The operation half of `pkg/mcp/artifact.go`: `operationDescription`,
  operation URL synthesis, `MessageTypeFromJSONSchema` per operation, and
  `mcpArtifactAdapter.Operations`.
- The `mcp-artifact` scheme registration in both runtime stores.

In the libraries, everything artifact-related:

- `mcp-server-python`: `artifact.py`, and the `FastMCP` subclass whose only
  other job was transport selection.
- `mcp-server-node`: `artifact/artifact.ts`.
- `mcp-server-go`: `artifact/`, including `schema.go`, and
  `adapter/mcpgo/artifact.go`.

What survives is the artifact description itself — mime type, prompt
instructions, metadata, and the optional operation name list — which is data a
developer can write by hand in any language.

## Migration

Nothing is published. The only consumer is `graphql-query-mcp`, which registers
artifact tools through `mcp-server-go`.

The two shapes can coexist during the change: mesh can keep honouring
`operations` with schemas while also honouring the annotation, since they are
distinguishable by whether the list holds objects or strings. Given the single
in-house consumer it is probably not worth the branch.

## Open questions

**Instance-level argument beyond the reference.** Today an operation URL can
carry state in its fragment. Annotated tools take only the artifact URI, so an
operation that needs additional per-instance context must get it from what the
URI resolves to. That is likely fine, but it is the one expressiveness loss and
worth checking against `graphql-query-mcp`'s real usage before committing.

**Whether `prompt_instructions` still earns its place.** With operations as
first-class tools carrying their own descriptions, much of what these
instructions explained is now in the tool list. They may still be worth keeping
for describing the artifact itself.

**Artifact type identity.** Mime type is used as the discriminator here. It
works and avoids a second type system, but `application/x-search-query` is a
stretch of what media types are for. A separate `type` field is the alternative.
