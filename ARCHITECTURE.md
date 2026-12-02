# Architecture

Partite Mesh is a server written in Go. This document is for people who work on its code. To use the mesh, see the [README](README.md) and [docs.partite.ai](https://docs.partite.ai/).

## Layers

The code has four main layers: the runtime, configuration, conversations and traces. `cmd/server` reads the [environment variables](environment_variables.md) and wires the layers together.

### Runtime

`pkg/runtime` runs meshes. It doesn't touch a database, HTTP or anything else outside the process. Everything it needs comes in through interfaces. Checkpoints and scheduled work go to a checkpointer and a dispatcher. Tool calls go to a tool executor. Model calls go to the model providers.

| Package | What it holds |
| --- | --- |
| `pkg/runtime/mesh` | The engine: agent nodes, links, prompts, tool calls and checkpoints |
| `pkg/runtime/model` | Model profiles, model sets and the provider interface. Each provider is a subpackage (`anthropic`, `openai`, `google`, `bedrock`, `fireworks`, `cerebras`, `openaicompatible`). `model/all` registers all of them. |
| `pkg/runtime/messagetype` | Typed messages, from JSON Schema |
| `pkg/runtime/grounding` | Citation checks for grounded fields |
| `pkg/runtime/task` | Client tasks and their A2UI forms |
| `pkg/runtime/skill` | Skills |
| `pkg/runtime/resource` | MCP resources that enter a conversation, and the tools that take them |
| `pkg/runtime/agentcontext` | The tools and prompt parts an agent is given beyond its own configuration |
| `pkg/runtime/checkpoint`, `conversation`, `externaltool`, `eventhooks` | The interfaces between the engine and the layers around it |

`cmd/minimesh` uses the runtime as a library, with no storage. Start there if you want to embed the runtime in your own program.

### Configuration

`pkg/datastore/configuration` stores configuration: model providers, agents, meshes and the rest. `pkg/meshgraph` builds a runtime mesh from a mesh version, and `pkg/datastore/configuration/runtime` connects the store to the runtime. `pkg/graph` serves the GraphQL API that edits configuration.

A mesh with cloud config doesn't use the configuration store. It reads its configuration from the cloud through `pkg/remotestore`, and caches it on disk.

### Conversations

`pkg/datastore/conversation` stores conversations, requests, checkpoints and scheduled work. `pkg/datastore/conversation/runtime` connects it to the runtime. A pool of workers in `cmd/server` runs the scheduled work.

`pkg/rest` serves the ways into a mesh: the Conversation API, AG-UI, meshes as MCP servers, and webhooks. The OpenAPI definition of the Conversation API is `pkg/rest/conversation_api.yml`.

### Traces

`pkg/trace` records what happens in each request. `pkg/datastore/trace` stores traces. A mesh with cloud config can also upload them to the cloud.

## Other packages

| Package | What it does |
| --- | --- |
| `pkg/mcp`, `pkg/datastore/mcpqueue` | The MCP client, its HTTP and tunnel transports, and the queue of calls waiting for a tunnel relay |
| `pkg/particle` | Runs particles: tools in WebAssembly |
| `pkg/webhook` | Runs webhook handlers in WebAssembly |
| `pkg/memory` | The memory engine, built on the mnemonic library |
| `pkg/workspace`, `pkg/filestore` | Workspaces: key-value data and files that agents keep |
| `pkg/credential`, `pkg/datastore/credential` | Secrets for reaching other systems, stored sealed. Keeps OAuth access tokens current. |
| `pkg/authz` | API keys and scopes |
| `pkg/accesspoint` | Lets callers sign in with a JWT instead of an API key |
| `pkg/boundary` | Boundaries: rules that refuse actions on a mesh |
| `pkg/retention` | Deletes conversations and traces that are kept past their retention |
| `pkg/blob`, `pkg/asset`, `pkg/artifactcache` | Stores content too large for the database |
| `pkg/transfer` | Short-lived URLs to upload and download content |
| `pkg/oauth`, `pkg/httptransport` | OAuth building blocks, and HTTP transports for calls to other services |
| `pkg/sqlite`, `pkg/datastore/tx`, `pkg/datastore/common`, `pkg/datastore/converters`, `pkg/datastore/changenotifier` | Database helpers: connections, transactions, type conversion and change notifications |
| `pkg/serializable`, `pkg/jsonpointer`, `pkg/tagparser`, `pkg/tagheader`, `pkg/sse`, `pkg/log`, `pkg/errors`, `pkg/pwhash`, `pkg/baseurl`, `pkg/middleware` | Smaller helpers |

## Storage

The server keeps its data in SQLite databases, so the storage format is open. By default they are in `~/.partite`:

| Database | What it holds |
| --- | --- |
| `mesh.db` | Configuration, conversations and traces |
| `mcpqueue.db` | Calls waiting for a tunnel relay |
| `credentials.db` | Credentials, for a locally configured mesh |
| `memory.db` | The records of memory stores |

Content too large for the database, such as large assets, particle code and skill files, is kept in files in the blob directory.

The datastores use [modelg](https://github.com/partite-ai/modelg), which generates Go code from models and SQL queries.

## Building

You need Go 1.27 or later.

```shell
go build ./...
go test ./...
```

## Releases

A stable tag, such as `v1.2.0`, builds `partite-mesh` for macOS and Linux, publishes the archives on the GitHub release, and updates the Homebrew tap `partite-ai/homebrew-tap`. A tag with a `-`, such as `v1.2.0-rc.1`, builds but publishes nothing.

To update the tap, the workflow uses a GitHub App with contents write access to `partite-ai/homebrew-tap`. Set its client ID in the Actions variable `HOMEBREW_APP_CLIENT_ID`, and its private key in the Actions secret `HOMEBREW_APP_PRIVATE_KEY`.

## Generated code

The GraphQL API and the datastores are mostly generated. Never edit the generated files by hand. Change the source and generate again.

| After you change | Run |
| --- | --- |
| The GraphQL schema (`pkg/graph/*.graphqls`) | `go generate ./pkg/graph` |
| Models or queries of a datastore | `go generate ./pkg/datastore/<name>`, for `configuration`, `conversation`, `credential`, `mcpqueue` or `trace` |
| The WIT interfaces of webhook handlers (`pkg/webhook/wit`) | `go generate ./pkg/webhook` |

`go generate ./pkg/graph` runs gqlgen with a plugin that generates the prepare methods of fields marked `@preparedOperation`. The `gqlgen` command alone doesn't.
