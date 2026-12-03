# Partite Mesh

Partite Mesh is a managed agent platform designed to make it easy to embed agentic features in your application. You define a graph of agents, the tools each agent may use, and how they pass work to each other. Your app calls the mesh over an API, so it can be in any language. The mesh handles prompts, model routing, tool calls, memory and traces.

Partite Mesh is open source. You can run it entirely self-hosted, or use the hosted service at [app.partite.ai](https://app.partite.ai). The hosted service also adds additional features such as governance, evaluation and debugging capabilities. In addition, the hosted service provides a free UI to build, test and debug meshes which can be used with a self-hosted instance.

Documentation is at [docs.partite.ai](https://docs.partite.ai/).

## Why Partite

We developed Partite out of frustration with the process of adding agentic features to an existing software stack.

A prototype is easy. Call a model API, add some glue code, and you have a demo in an afternoon.

A production feature is harder, for the same reason any engineering problem is hard: it has to take change over time into account. New requirements appear. New models are introduced. Users report errors. Models are not deterministic, so any of these changes can make the feature worse in ways that are hard to see in ordinary testing. A fix for one case can break another, and you may not find out until your users do.

Partite helps in two ways:

- **Small agents keep each change contained.** Partite Mesh borrows an idea from service meshes. Split a large task among small agents. Each agent has a short prompt, only the tools it needs, and a model that fits its job. Agents send each other typed messages, so each one knows what it gets and what it must return. When you change one agent, the other agents and their prompts stay the same, and the messages it sends must still match their schemas. So a change affects less, and when something goes wrong, it is easier to find.

- **You can measure and control each change.** Publish a change as a new version, and test it before it reaches users. Send part of the traffic to it with a route. Compare its traces and evaluation scores with the version before. Move the rest of the traffic over when the numbers are good, or roll back. Model sets let you move agents to a new model by rules, a few at a time. With versions, traces, model and traffic routing, tests and evaluations, you can ship solid agentic features without excessive effort.

We also ran into scope creep. Slow model calls and multi-step processes meant we needed a background queueing system, durable execution and streaming UI updates. Cost/intelligence tradeoffs meant we needed model routing. Memory meant vector storage and embeddings. Human interaction meant we had to be able to pause the agent loop. As we built these systems, we found ourselves becoming agent harness developers instead of delivering value to our users. Agent frameworks and direct integrations with model providers both led us down the same path: a large amount of complex agent harness code to maintain, deploy and manage.

Partite provides a full managed runtime for agents so you don't have to build these features from scratch or assemble and integrate a variety of services:

- **Background requests.** Requests run in the background, with durable execution. Your app waits for the result, polls, or streams the events. A notification channel streams many conversations in one feed.
- **Model routing.** Anthropic, OpenAI, Google Gemini, Amazon Bedrock, Fireworks, Cerebras, or any OpenAI-compatible endpoint. Model sets choose a model for each agent by rules, so you can make the cost/intelligence tradeoff agent by agent.
- **Memory.** A memory store keeps what matters across conversations. It saves conversation turns, pulls facts out of them, and merges the facts into long-term observations. Agents recall the memories of the current user, or of any other tag.
- **People in the loop.** Agents can ask the user a question or show a form, and your app shows it in its own UI. The request waits for the answer.
- **Tools over MCP.** Connect any MCP server. With a tunnel, a server with no public address, such as one on your laptop or in a private network, can serve a cloud mesh. You don't open any inbound ports. Particles are tools that run inside the mesh in a WebAssembly sandbox. Skills are instructions an agent loads when a task needs them.
- **Grounding.** Mark the fields that must come from a source. The mesh checks that the agent cites a tool result for each one, and sends back answers that don't.
- **Structured results.** Every input and output has a JSON Schema. Your app gets structured results, not text to parse.
- **Many ways in.** Call a mesh with the Conversation API, AG-UI or MCP, or start it from a webhook.
- **Versions.** Every change to an agent makes a new version. Label mesh versions such as `staging` and `prod`. Split traffic between versions with routes, for canaries.
- **Traces.** Every request is traced across agents, models and tools.
- **Evaluations.** Judges and computed metrics score requests, and rubrics turn the scores into one number. Monitors score a share of live traffic, and reports compare versions. Evaluations are part of the hosted service.
- **Configuration as code.** Manage meshes with Terraform, the CLI or the GraphQL API. Build in the UI and export to Terraform, so changes are reviewed like any other code.
- **No lock-in.** Partite Mesh is open source. Anything you build in the hosted service runs on a Partite Mesh you host yourself.

Keep business logic in your app. Give agents what they need as tools. Let the mesh run the agents.

## Getting started

### Use the hosted service

The quickest way to start is [app.partite.ai](https://app.partite.ai). Sign in with Google or GitHub. You need an API key from a model provider. There is a free plan.

Then follow [Getting Started](https://docs.partite.ai/getting-started/). It takes you from a model provider to your first mesh and your first API call. You can also describe a task and let the service create the agents and mesh for you.

### Host it yourself

You need Go 1.27 or later, Homebrew, or Docker. You can configure it in two ways.

**Configured in the cloud.** Build meshes in the hosted UI and run them on your own servers. Conversations, memory and other runtime data stay on your servers. Create an API key with the `configuration:read` and `credentials:use` scopes, then run:

```shell
CLOUD_API_TOKEN=<API key token> go run ./cmd/server
```

Traces are kept on your servers. To see them in the hosted trace viewer, also set `CLOUD_TRACE_UPLOAD=automatic`, and add the `mesh:trace` scope to the key.

**Configured locally.** Everything stays on your servers, and nothing connects to the cloud. There is no UI. Configure it with the [CLI](https://docs.partite.ai/cli/), the [Terraform provider](https://docs.partite.ai/configuration-as-code/) or the GraphQL API. A GraphQL playground is at http://localhost:8080/playground.

```shell
CONFIGURATION_MODE=local go run ./cmd/server
```

Either way, the server listens on port 8080 and keeps its data in SQLite databases in `~/.partite`. Call it with the same API as the hosted service, at `http://localhost:8080` instead of `https://api.partite.ai`.

The server doesn't check API keys unless you set `REQUIRE_AUTH=true`. Set it before you make the server reachable from other machines.

To install it with Homebrew, on macOS or Linux:

```shell
brew install partite-ai/tap/mesh
CONFIGURATION_MODE=local partite-mesh
```

`partite-mesh` takes the same settings as `go run ./cmd/server`, such as `CLOUD_API_TOKEN` for cloud config.

To run in Docker, keep its data in a volume:

```shell
docker run -p 8080:8080 -v partite-data:/var/lib/partite \
  -e CLOUD_API_TOKEN=<API key token> ghcr.io/partite-ai/mesh:beta
```

For local config, pass `-e CONFIGURATION_MODE=local` instead of the token.

The `beta` tag is the newest beta. To stay on one release, use the version of a [release](https://github.com/partite-ai/mesh/releases) without its `v`, such as `1.0.0-beta9`. The image is built for linux/amd64 and linux/arm64. To build it yourself, run `docker build -t partite-mesh .` in this repository.

[Self-Hosting](https://docs.partite.ai/self-hosting/) has more, such as how to secure the server and upload traces. [environment_variables.md](environment_variables.md) lists every setting.

## Documentation

On [docs.partite.ai](https://docs.partite.ai/):

- [Getting Started](https://docs.partite.ai/getting-started/)
- [Configuration reference](https://docs.partite.ai/configuration-reference/): agents, meshes, models, tools, memory, triggers and traces
- [Conversation API guide](https://docs.partite.ai/guides/conversation-api/) and [reference](https://docs.partite.ai/conversation-api/index.html)
- [Client tasks and AG-UI](https://docs.partite.ai/guides/client-tasks-and-ag-ui/)
- [Memory](https://docs.partite.ai/guides/memory/)
- [Message schemas and grounding](https://docs.partite.ai/message-schemas/)
- [MCP tunnel and resources](https://docs.partite.ai/mcp-tunnel-and-resources/)
- [Configuration as code](https://docs.partite.ai/configuration-as-code/)
- [Access points and boundaries](https://docs.partite.ai/configuration-reference/access/): who can call meshes, and what they can do
- [Self-hosting](https://docs.partite.ai/self-hosting/)

In this repository:

- [ARCHITECTURE.md](ARCHITECTURE.md): how the code is laid out, and how to build it and generate code
- [environment_variables.md](environment_variables.md): every setting of the server
- [mcp_tunnel_protocol.md](mcp_tunnel_protocol.md): the protocol a tunnel relay uses
- [mcp_resources.md](mcp_resources.md): how tools return resources
- [pkg/rest/conversation_api.yml](pkg/rest/conversation_api.yml): the OpenAPI definition of the Conversation API

## Versioning

We follow semantic versioning. We intend to rarely, if ever, break the GraphQL API or the Conversation API in a way that needs a new major version.

## License

[Apache License 2.0](LICENSE.md)

Control of how data is used, what models it is routed to and what processing is performed on that data is increasingly critical in today's world. We believe that only an open source platform can deliver on these ideals.

On top of the open source platform we've built a set of features to make building, testing and debugging meshes quick and easy, available as an optional hosted service. Partite Mesh will always be able to run any configuration made in the hosted service, so you can export your data and host it yourself at any time. Our proprietary work is in the areas a hosted service needs: governance, scale, multi-tenancy, high availability and disaster recovery. It builds on top of Partite Mesh through interfaces that anyone can use.

## Contributing and support

See [CONTRIBUTING.md](CONTRIBUTING.md) to contribute. Open an issue for a bug, or a discussion for a question.
