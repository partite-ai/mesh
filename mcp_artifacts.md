# Artifacts as MCP Resources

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

This replaces artifacts with plain MCP resources:

- **An artifact is an MCP resource, and nothing more.** A tool returns it as a
  `resource_link`, or as an embedded resource when it wants to include the
  contents. Its `mimeType` says what it is, with a vendor media type such as
  `text/vnd.example.person`. The resource carries nothing of ours.
- **An operation is an ordinary MCP tool.** The tool says in `_meta` which of its
  parameters take a resource, and of which media type. Mesh shows such a tool to
  the agent only when a resource of that type is in the conversation.
- **A resource is passed by reference.** Its URI goes to whatever tool takes it,
  on any connection. Servers that agree on a media type can share resources.

The agent sees `get_name`, not a dispatcher. The server writes plain tools and
resource links with its stock SDK. Nothing needs a Partite library any more.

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
false. A plain `resource_link` in a tool result is turned into a line of text
(`describeResourceLink` in `gateway.go`), so the agent cannot act on it.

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
[mcp_tunnel_protocol.md](mcp_tunnel_protocol.md) — removing this is what takes
the per-language surface to zero.

**Non-mesh clients see one opaque tool.** A server built this way is only
useful to mesh.

**It duplicates resources.** MCP already has a URI-named thing a client can be
handed, read, and be told has changed. An artifact is that, with operations
bolted on, and without the reading.

## Design

### Resources

A tool returns a resource the agent can act on as a `resource_link`:

```json
{
  "type": "resource_link",
  "uri": "person://1",
  "name": "Ada",
  "description": "A person. Read their name, or echo a message to them.",
  "mimeType": "text/vnd.example.person"
}
```

The spec meant `resource_link` for this: a resource the client may act on
later, which need not appear in `resources/list`. An artifact is usually short
lived and specific to one conversation, so it would not be listed.

A tool may return an embedded resource instead, when the contents are small and
useful at once.

The fields of the old description each have a home:

| Old description       | Resource                                          |
|-----------------------|---------------------------------------------------|
| `uri` of the resource | `uri`                                             |
| `prompt_instructions` | `description`                                     |
| `metadata`            | `_meta`                                           |
| `mime_type`           | `mimeType`                                        |
| `operations`          | tools that take the media type (below)            |

### Media types

A resource's `mimeType` says what it is, and how it reads. The old design used
a media type as a type tag too, but in a description inside the resource,
because the resource's own `mimeType` was taken by the
`application/x-partite-artifact` wrapper. With the artifact being the resource,
its `mimeType` is free to be the type.

A resource of a kind the server defines gets a vendor media type. A
structured-syntax suffix says how it reads, as in `application/vnd.github+json`
and `application/ld+json`:

| Media type                             | What it is                          |
|----------------------------------------|-------------------------------------|
| `text/vnd.example.person`              | a person that reads as text         |
| `application/vnd.example.person+json`  | a person that reads as JSON         |
| `application/vnd.example.session`      | a session, with nothing to read     |
| `application/pdf`, `image/png`         | what they always meant              |

The `vnd.` tree is the sanctioned place for such types, so a person type is
what media types are for, not a stretch of it. Servers that want to share
resources agree on a media type, and a name meant to be shared widely carries
the vendor's name, as `vnd.example.` does here.

### Reading a resource

A resource can be read with `resources/read`. What reading gives depends on the
resource: a document's text, a query's current results, a summary of a person.
Servers should give every resource they link a useful read where one exists,
which a resource template makes easy. What `resources/read` returns has the
resource's media type.

Some resources have nothing to read, such as a session. Reading one fails, which
the spec allows for a linked resource. Nothing marks such a resource up front:
the agent learns it the way it learns any tool cannot do something, from the
error.

### Tool annotation

A tool declares, in `_meta`, which of its parameters take a resource and which
resources each accepts:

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
    "com.partite/resources": {
      "person": "text/vnd.example.person"
    }
  }
}
```

`com.partite/resources` maps a parameter name to the media type of the
resources it takes, or to a list of them. A map rather than a single pair, so a
tool that takes two resources — `diff(left, right)` — needs no second mechanism.
Only top-level properties of the input schema can take resources. Each is a
string in the schema, and holds a reference.

A resource's media type matches a declared one when the two have the same type
and subtype, compared without case and ignoring parameters such as `charset`. A
declared `image/*` matches any image, and `*/*` any resource, so a tool that
takes any image or any PDF works the same way as one that takes a person.

`_meta` is the spec's sanctioned extension point, `com.partite/` is a permitted
vendor prefix, and a client that does not know the key ignores it.

### References

A resource is passed by reference. The value of a resource parameter is the
resource's URI, exactly as the server that returned it minted it.

**Across connections.** A reference may go to a tool on any connection that
takes its media type, not only the connection that returned it. A server that
declares a parameter taking `application/vnd.example.document+json` is saying it
can resolve the URI of any resource of that type, wherever it came from.
Servers that agree on a media type can also agree on how its URIs look, and
resolve each other's resources. A server given a URI it does not understand
answers with an ordinary tool error.

Mesh does not read a resource from one server to hand its contents to another.
The URI is the resource.

### Mesh behaviour

**Local handles.** The agent never sees a resource's URI. Mesh gives each
resource in a conversation a local handle, and keeps the map from handle to URI
and to the connection that returned it. When the agent passes a handle to a
resource parameter, mesh replaces it with the URI before the call goes out.

A handle means something only in the conversation that holds it, so it is a
capability: an agent can pass only resources it was given. A URI would be a
global name, which an agent could copy from one conversation, or invent.

A handle is a short, simple ID, numbered in the order resources enter the
conversation: `r1`, `r2`, `r3`. It looks like nothing a tool would otherwise
return, and is easy for a model to copy exactly. A URI, a UUID or a hash would
be none of those.

**Validation.** Before a call goes out, mesh checks every resource parameter:
the value must be a handle in this conversation, whose media type matches one
the parameter takes. A call that fails is answered with a tool error that names the valid
handles for that parameter, so the model can correct itself.

The tool's input schema is never rewritten per resource. An `enum` of valid
handles would change the schema with every new resource, which would invalidate
the model's cached prompt each time. The schema is also what tool calls are
routed and checked by (`ToolDefinition.Hash`), so it must stay the server's.

**Filter.** An annotated tool is offered only when the conversation holds, for
each resource parameter, at least one resource of a media type the parameter
takes. The
resource may come from any connection.

**Visibility is additive within a conversation.** Once a tool becomes visible,
it stays visible for that conversation. A tool could otherwise vanish between
the model deciding to call it and the call arriving, and a list that shrinks
invalidates the cached prompt as much as one that grows.

The set of visible tools is not stored. It is computed when it is needed, from
the conversation's resources and the tools each connection offers. The
conversation's resources only ever grow, so the set only ever grows too. It
does not depend on the history an agent sees in a turn, which may not reference
every resource an earlier turn did.

**Adding tools mid-conversation.** Tool definitions sit at the front of the
prompt, so adding one invalidates the cached prompt from the start. So when a
tool first becomes visible to an agent, mesh puts its definition in the agent's
own history, at the end of the history it is about to send. The history only
grows, so the definition stays at that point on every later call. The agent
offers it there as it is defined at the time of each call, and not at all while
it is disabled.

A tool defined after the history has begun is added there, where the model
supports it. For Claude (every model from Opus 4.8 on except Sonnet 5, behind
the `inline-tools-2026-09-15` beta), the definition becomes a `tool_addition`
block in a system message, which holds the whole definition. The tool list at
the front is unchanged, so the cache holds.
A system message may only follow a user message; a definition anywhere else, or
in a request held to an output schema, goes in the plain tool list.

Every other model gets the tool at the end of its tool list, in the order tools
became visible, and accepts one invalidation per newly visible tool. Tools that
become visible at the same point are ordered by the handle of the first
resource each takes, then in the order their connection lists them.

**Kinds of resource.** A resource is one of five kinds, and each kind decides
how it behaves:

| Kind          | What it is                                               | Mesh has its content | Its server can be asked for it | A tool can be handed its URI |
|---------------|----------------------------------------------------------|----------------------|--------------------------------|------------------------------|
| `file`        | a file a client attached to a request                    | yes                  |                                |                              |
| `tool_media`  | an image or audio block a tool returned                  | yes                  |                                |                              |
| `embedded`    | a server resource that came with its content             | yes                  | yes                            | yes                          |
| `link`        | a server resource mesh knows only by URI                 |                      | yes                            | yes                          |
| `read_result` | what one `read_resource` call read                       | yes                  |                                |                              |

The history refers to a resource only by its handle. The content of a kind
mesh has is stored once as an asset, a bag of bytes that knows nothing of
conversations; the resource is what names the asset, and what keeps it. A
sweep deletes assets no resource is held in. Every model call of a turn thus
sends the same bytes, and no checkpoint holds a copy of a file.

A tool can be handed the URI of an `embedded` resource or a `link`, from any
connection: tools may agree to share references to a thing they can each
resolve. The other kinds point into mesh, which no server can resolve.
Validation refuses a handle to one, with an error that says so. The convention
to follow if passing them comes up is ChatGPT's: a tool lists its file
parameters in `_meta["openai/fileParams"]`, and the host replaces the model's
file ID with `{ download_url, file_id, mime_type, file_name }`, where
`download_url` is a temporary download URL.

**Content for the user alone.** Content whose annotations give an audience of
`user` alone enters the conversation as a resource, and the client can fetch
it through the REST API. The model never sees it: it has no element, it is
not in the resources the agent is given, and the agent cannot read it or pass
it to a tool.

### Presentation

A resource enters the agent's context in one of two ways: in the input of a
turn, such as an image or PDF a user attached or a reference passed along a link
from another node, or in a tool result. Either way, it is rendered at the
point where it is referenced. Mesh decides what a reference must convey; each
model's encoder decides how to write it. The forms below are the common way,
which most encoders use.

**The element.** Where a resource's content isn't shown, a short piece of text
the agent refers to the resource by:

```
<resource handle="r1" kind="link" name="Ada" mime_type="text/vnd.example.person">
A person. Read their name, or echo a message to them.
Read it with read_resource.
</resource>
```

It holds the handle, never the URI, and what the resource's kind knows of it:
its kind, name, media type and description, when an embedded resource was last
changed, and for a read result which resource it read, when, and which part.
The media type is what the model matches against the tools that take it. Each
adapter renders it from these facts.

**The content.** Content is rendered once, where the resource is first referred
to in an agent's history: an attached file in the turn's input, a tool's
content in its result, a read in the read's result. A resource passed to
another node is first referred to in that node's input. Every later reference
renders the element alone. A `link` has no content mesh has, so it is always
the element alone; mesh reads nothing from a server while rendering.

Where content is shown, the summary is left out, since the model is looking at
the content. Text goes inside a short element that names its handle, and media
follows a label, as the providers' own guides recommend for documents and
images:

```
<resource handle="r1" name="main.rs">
fn main() {}
</resource>

<resource handle="r2" name="chart.png"/>
[image block]
```

| Media type                  | Block                                          |
|-----------------------------|------------------------------------------------|
| `image/png`, `image/jpeg`, `image/gif`, `image/webp` | image, after its label |
| `application/pdf`           | document, after its label                      |
| `text/*`, `application/json`, any `+json` | text, inside its element         |
| anything else               | none; the element says it cannot be shown      |

**A read result** is shown as its content alone, with no element and no label.
It is the answer to a call the model just made, so the model is never shown
its handle and may not hand it on.

**Citing what a tool returned.** The model can't see a call's id in the API's
structure, so each value of a tool's output is written in a tag that names
its call, `<tool_call_results tool_call_id="call_1">…</tool_call_results>`,
which is how the model cites it. Each value has a tag of its own, so one call's
id may appear in several, and a citation of the call holds if it holds of any
of them, with a `json_pointer` tried against each. A read result's text is in
the tag of its `read_resource` call, and is checked as that call's value. A
resource's element is never inside such a tag: a resource is cited by its
handle. So every piece of text the model may cite is in exactly one tag, and
the model cites it by copying that tag's id. A read result too large to show renders its
element, which says to read a smaller part of what it read. A model that names
one anyway, in a tool call, a response, or `read_resource`, is refused as it
is for a handle that names nothing. The same goes for a resource only for the
user.

**What the model can render** is its provider's answer, given from a resource's
media type and size before anything is read: whether it takes the type at that
place at all, and its size limits. The chat completions API holds only text in
a tool message, so a tool result's images go in a user message after the
results of all the reply's calls, each after its label, and the result says
the image follows. Behind Converse, Amazon Nova takes an image in a tool
result; the other models it serves render text alone there. Content the model
cannot render is not read, and the element says why.

**The text cap.** Text is rendered whole up to a cap, counted in estimated
tokens (a quarter of its bytes), so the same resource is treated the same
whatever the model. Over the cap, mesh renders the element alone, with the
resource's size, and never a cut-off part of it: a model given the start of a
document can reason from it without noticing the rest is missing. A read result
is exempt: the agent asked for exactly that.

All of this keeps the prompt's prefix stable. The content of the history is
bytes mesh already holds, read before the call, so every call of the turn sends
the same bytes. A tool result is appended after the history.

**Reading on demand.** Mesh offers one tool of its own,
`read_resource(handle, offset, limit)`. It becomes visible the first time a
resource enters the conversation, under the same additive rule as a server's
tools. Every read adds a `read_result` that holds exactly what it read, and its
tool result refers to it, so the read is rendered in full right there. A
resource mesh has the content of is read from that content; an embedded
resource is read from the copy the agent saw. A `link` is read with
`resources/read` on its connection. Reading the same link twice gives two read
results, since its content may have changed.

`offset` and `limit` are optional, and apply to text. `resources/read` has no
range, so mesh reads the whole resource and keeps the part asked for. A read
may return contents under other URIs, such as the files of a directory: the
contents under the URI read are the read result, and each of the others is an
`embedded` resource of the connection. A read with none under the URI read is
of a directory, and its result says what the resource holds.

**Pointing at the tools.** Mesh adds a fixed note to the description of each
resource parameter in the tool definition the model sees, such as "Takes the
handle of a text/vnd.example.person resource." The model matches it against the
media type on each resource's element. The note depends only on the tool, so it is fixed when the tool becomes visible and never changes with the
resources in context. Routing still hashes the server's own schema.

### Why this is allowed

The spec forbids the **server's** `tools/list` from varying per connection.
Nothing constrains which tools a **client** puts in a model's context, and mesh
already filters — `ConnectionToolSelector` with `NONE`, `LIST` and `PATTERN`.

So the server declares every tool statically and stays conformant, and mesh
decides what the agent sees. `invoke_partite_artifact_operation` was routing
around a restriction that never applied on our side of the wire.

### Degradation

To a client that ignores `com.partite/resources`, the server is a conventional
MCP server: tools that return resource links, resources it can read, and tools
that take a string. It works as is. That comes free rather than being a second
code path.

### Chaining

A tool that takes a resource and returns another needs nothing special. It
returns a resource link like any tool, and the new resource enters the
conversation the same way.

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
from datetime import datetime
from mcp.server.fastmcp import FastMCP
from mcp.types import ResourceLink

mcp = FastMCP("Example")

PERSON_TYPE = "text/vnd.example.person"
PERSON = {"com.partite/resources": {"person": PERSON_TYPE}}

people: dict[str, Person] = {}

def person_link(person_id: str) -> ResourceLink:
    return ResourceLink(
        type="resource_link",
        uri=f"person://{person_id}",
        name=people[person_id].name,
        description="A person. Read their name, or echo a message to them.",
        mimeType=PERSON_TYPE,
    )

def person_of(uri: str) -> Person:
    return people[uri.removeprefix("person://")]

@mcp.tool()
async def hello_world(name: str = "World") -> list[Any]:
    """Return a greeting message."""
    person_id = f"person-{len(people) + 1}"
    people[person_id] = Person(name, datetime.now())
    return [
        f"Hello, {name}! Welcome to the MCP world!",
        person_link(person_id),
    ]

@mcp.resource("person://{person_id}", mime_type=PERSON_TYPE)
def read_person(person_id: str) -> str:
    """What reading a person gives."""
    person = people[person_id]
    return f"# {person.name}\n\nGreeted at {person.greeted_at:%Y-%m-%d %H:%M}."

@mcp.tool(meta=PERSON)
def get_name(person: str) -> str:
    """Get the name of a person."""
    return person_of(person).name

@mcp.tool(meta=PERSON)
def echo(person: str, message: str) -> str:
    """Echo a message back."""
    return f"You said: {message} to {person_of(person).name}"
```

No subclass, no decorators of ours, no resolver protocol. `Person` is the
developer's own class and never appears on the wire. The resource template
makes each person readable.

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
import { ResourceTemplate } from "@modelcontextprotocol/sdk/server/mcp.js";
import type { ResourceLink } from "@modelcontextprotocol/sdk/types.js";

const PERSON_TYPE = "text/vnd.example.person";
const PERSON = { "com.partite/resources": { person: PERSON_TYPE } };

const people = new Map<string, Person>();

const personLink = (id: string): ResourceLink => ({
  type: "resource_link",
  uri: `person://${id}`,
  name: people.get(id)!.name,
  description: "A person. Read their name, or echo a message to them.",
  mimeType: PERSON_TYPE,
});

const personOf = (uri: string) => people.get(uri.replace(/^person:\/\//, ""))!;

server.registerTool("hello_world", {
  description: "Say hello to someone",
  inputSchema: { name: z.string().describe("Name of the person to greet") },
}, async ({ name }) => {
  const id = randomUUID();
  people.set(id, new Person(name, new Date()));
  return {
    content: [
      { type: "text", text: `Hello, ${name}! Welcome to the MCP world!` },
      personLink(id),
    ],
  };
});

server.registerResource(
  "person",
  new ResourceTemplate("person://{id}", { list: undefined }),
  { mimeType: PERSON_TYPE },
  async (uri) => ({
    contents: [{ uri: uri.href, mimeType: PERSON_TYPE, text: `# ${personOf(uri.href).name}` }],
  }),
);

server.registerTool("get_name", {
  description: "Get the name of a person",
  inputSchema: { person: z.string().describe("The person to read") },
  _meta: PERSON,
}, async ({ person }) => ({
  content: [{ type: "text", text: personOf(person).name }],
}));

server.registerTool("echo", {
  description: "Echo a message back",
  inputSchema: {
    person: z.string().describe("The person to echo to"),
    message: z.string().describe("Message to echo"),
  },
  _meta: PERSON,
}, async ({ person, message }) => ({
  content: [{ type: "text", text: `You said: ${message} to ${personOf(person).name}` }],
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
const personType = "text/vnd.example.person"

var personMeta = mcp.Meta{
    "com.partite/resources": map[string]any{"person": personType},
}

var people = map[string]*person{}

func personLink(id string) *mcp.ResourceLink {
    return &mcp.ResourceLink{
        URI:         "person://" + id,
        Name:        people[id].name,
        Description: "A person. Read their name, or echo a message to them.",
        MIMEType:    personType,
    }
}

func personOf(uri string) (*person, error) {
    p, ok := people[strings.TrimPrefix(uri, "person://")]
    if !ok {
        return nil, fmt.Errorf("no person %s", uri)
    }
    return p, nil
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
            personLink(id),
        },
    }, nil, nil
})

s.AddResourceTemplate(&mcp.ResourceTemplate{
    URITemplate: "person://{id}",
    Name:        "person",
    MIMEType:    personType,
}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
    p, err := personOf(req.Params.URI)
    if err != nil {
        return nil, mcp.ResourceNotFoundError(req.Params.URI)
    }
    return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
        URI: req.Params.URI, MIMEType: personType, Text: "# " + p.name,
    }}}, nil
})

type getNameArgs struct {
    Person string `json:"person" jsonschema:"the person to read"`
}

mcp.AddTool(s, &mcp.Tool{
    Name:        "get_name",
    Description: "Get the name of a person",
    Meta:        personMeta,
}, func(ctx context.Context, req *mcp.CallToolRequest, args getNameArgs) (*mcp.CallToolResult, any, error) {
    p, err := personOf(args.Person)
    if err != nil {
        return nil, nil, err
    }
    return &mcp.CallToolResult{
        Content: []mcp.Content{&mcp.TextContent{Text: p.name}},
    }, nil, nil
})
```

`AddTool` infers the input schema from `getNameArgs` and validates against it,
which the current design cannot do because it declares operation schemas
out of band.

## What this deletes and adds

Deleted in mesh:

- `toolNameInvokeArtifactOperation` and the `mcp-artifact` branch in
  `gateway.go`, with its `artifact_uri` argument construction.
- `pkg/mcp/artifact.go`: the `application/x-partite-artifact` description
  format, `operationDescription`, operation URL synthesis,
  `MessageTypeFromJSONSchema` per operation, and `mcpArtifactAdapter`.
- The `mcp-artifact` scheme registration in both runtime stores.
- `describeResourceLink` in `gateway.go`, which turns a resource link into a
  line of text.

Added in mesh:

- Reading resources: `resources/read` in `mcp-lite`, which supports only tools
  today.
- Local handles, media type matching, validation of resource parameters, the
  filter, and the stored set of visible tools.
- The element and native content blocks at the point of reference, in every
  adapter. The Anthropic adapter, which today puts artifact content at the front
  of the first message, moves it there like the others.
- `read_resource`, and the note on resource parameters.

Deleted in the libraries, everything artifact-related:

- `mcp-server-python`: `artifact.py`, and the `FastMCP` subclass whose only
  other job was transport selection.
- `mcp-server-node`: `artifact/artifact.ts`.
- `mcp-server-go`: `artifact/`, including `schema.go`, and
  `adapter/mcpgo/artifact.go`.

What a server writes instead is resource links, tools with a `_meta` key, and
optionally a resource template to make its resources readable. All of it is the
stock SDK, and only the tool annotation is ours.

## Migration

Nothing is published, and nothing uses artifacts today. `graphql-query-mcp`,
once the only consumer, no longer depends on `mcp-server-go` or returns
artifacts.

So the old shape can go at once, with no period where both are honoured.
Artifacts already stored in `conversation_artifact` carry the old operation
schemas, and can be dropped rather than migrated.

## Later

Two things are left small on purpose, to be grown from real use rather than
guessed at:

- **The text cap** is one number per resource, with a default and an override
  per agent. A cap across all the resources of a turn, or a different count per
  model, can follow if a real case needs it.
- **Mesh's own resources** are read, not passed. Passing them to a server's
  tool can follow the `openai/fileParams` convention when a use for it appears.
