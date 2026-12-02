# Partite.ai Mesh

Partite Mesh enables quickly building robust, manageable AI features into every app.

---

## Contents

- [Overview](#overview)
- [Why Mesh?](#why-mesh)
- [Getting Started (Quick Start)](#getting-started-quick-start)
- [Core Concepts](#core-concepts)
  - [Configuration Entities](#configuration)
  - [Runtime Entities](#runtime)
- [External Tool Interaction (MCP)](#external-tool-interaction)
  - [HTTP MCP Connections](#http-mcp-connections)
  - [Server Initiated HTTP Connections](#server-initiated-http-connections)
- [Inference API](#inference-api)
- [Deployment Methods](#deployment-methods)
  - [Cloud Hosted](#cloud-hosted)
  - [Cloud Configured, Self Hosted](#cloud-configured-self-hosted)
  - [Self Hosted, Self Configured](#self-hosted-self-configured)
- [Environment Variables](#environment-variables)
- [Development Environment Setup](#development-environment-setup)
- [Architecture Overview](#architecture-overview)
- [GraphQL Schema & Code Generation](#graphql-schema--code-generation)
- [Versioning Strategy](#versioning-strategy)
- [License](#license)
- [Support & Contact](#support--contact)

---

## Overview

Getting an AI prototype working is simple: plug in to an foundation model API, maybe use a framework like LangChain, implement a bit of glue code, and within a few hours you can have a demoable AI integration.

Building a production level feature is much harder - instructions start to become more lengthy, additional tools need to be integrated, and the complexity of managing the context presented to the model in prompts explodes. As prompt token count increases, even simple changes result in dramatic changes in agent performance.

The key to creating an effective AI system is managing prompt context. It's a finely balanced task - too much information and critical instructions and data are ignored, too little and hallucinations start to creep in and destroy trust and effectiveness.

Partite Mesh tackles this problem by drawing inspiration from Service Mesh architectures. Much as well designed microservices deployments allowed for domain complexity to be encapsulated into small, independently deployable units of functionality, an Agent Mesh architecture enables complex problems to be solved using a network of cooperating AI agents, each with their own context and tools relevant to the individual task they are assigned to perform.

Each agent can use different foundation models appropriate to the complexity of the task it must perform, allowing the right cost/latency/capability for each task. Task specific instructions and tools limit prompt size and complexity to avoid prompt spaghetti. Automatic parallelization allows for problems to be completed more rapidly. Vendor independence ensures that as foundation models evolve, your AI feature can seamlessly take advantage of advances, even if they're from a different model provider than you've worked with in the past. Universal observability across MCP tools and diverse foundation models allows for easy debugging and monitoring.

---

## Why Mesh?

### The Frustration

We built Partite Mesh because we were frustrated with the state of tools for developing effective, production-grade AI systems.

Getting a prototype working is easy; building something reliable, observable, adaptable and maintainable is not. As instructions grow longer, tools are added, and context expands, small prompt edits can create outsized, unpredictable behavior changes. Token bloat leads to instruction dilution; trimming context leads to hallucinations. Managing this balance manually becomes fragile and exhausting.

### Two Common Existing Approaches (And Their Tradeoffs)

#### 1. Libraries (e.g. LangChain, Crew.AI)

Advantages:

- Quick to get a basic system running.
- High flexibility inside a familiar programming model.

Challenges:

- Ties you to the language of the library (fine if permanent, costly if not).
- Teams may need to learn a new language/runtime just for AI features.
- Operational divergence: difficult to iterate on AI content and test new models.
- Observability is often retrofitted (external services like LangSmith needed).
- Excess flexibility encourages bespoke logic where standard patterns would accelerate delivery.
- Debugging full prompt flows can be awkward because logic and glue code are interwoven.

Result: Great power for prototyping; diminishing returns for repeatable production workflows.

#### 2. Workflow Systems (e.g. n8n, Zapier)

Advantages:

- Language agnostic.
- Accessible to IT / low‑code teams.

Challenges for engineers:

- Visual boxes-and-lines diagrams become unwieldy for basic control flow (if / loops).
- Code ends up stuffed into tiny text boxes.
- Hard to unit test with modern tooling.
- Version control, code review, refactoring and CI/CD hygiene degrade.
- Reinventing what a normal codebase already gives for free.

Result: Productive for non-engineering users; friction for software teams needing disciplined evolution.

### The Pain Pattern

Across both categories:

- Scaling from prototype to production increases hidden complexity.
- Prompt context management becomes a silent liability.
- Observability of multi-agent or multi-tool flows is incomplete or fragmented.
- Vendor lock-in risk grows as more custom glue accumulates.
- Iteration slows because every architectural adjustment touches sprawling prompt or workflow state.
- As prompts and data sources grow more complex, the incidence of hallucinations or other unwanted behavior increases.

### Partite Mesh: A Third Way

Partite Mesh focuses on a single task: orchestrating AI agents and tools to solve complex problems cleanly.

Design principles:

- Language agnostic execution engine (interact via APIs; keep app logic in your app).
- Explicit, structured decomposition: a network (mesh) of cooperating agents.
- Each agent: narrowly scoped instructions, tools, memory, model selection.
- Model right-sizing: choose cheaper/faster models for simple steps, powerful ones where needed.
- Parallelization where tasks allow; containment where specialization matters.
- Typed inputs/outputs (no brittle text scraping).
- Vendor independence: seamlessly adopt new foundation models.
- Universal observability across MCP tools + heterogeneous model providers.
- Deterministic, versioned configuration enabling controlled rollout.
- Universal grounding layer flexibly enforces citations to control hallucinations.

### Configuration & Iteration Flow

You can:

- Design agents and meshes in a UI for rapid iteration.
- Export to Terraform for code review and promotion.
- Go fully code-driven via an open GraphQL API.
- Invoke inference through a simple REST API (or client libraries / OpenAI-compatible schemas).

This enables workflows like:

1. Prototype a new agent variant in a UI.
2. Export definition → commit → review.
3. Apply via Terraform to staging.
4. Promote by labeling versions (e.g. prod).
5. Observe traces; adjust model set rules as new models emerge.

### Tool & Context Integration

Tooling via MCP (plus extensions) simplifies exposing internal capabilities:

- Add context and safe operations without reinventing auth or network surfaces.
- Server Initiated HTTP mode lets internal services pull queued tasks—no inbound firewall holes.
- Local iteration becomes trivial: connect, request work, refine.

The philosophy:

- Keep business logic and domain invariants inside your main application codebase.
- Expose structured capabilities + context as tools.
- Let the mesh handle orchestration, retries, memory, prompt assembly and observability.

### Grounding & Citations

Effective mitigation of hallucinations requires the model to be accountable for where each piece of information came from. Partite Mesh includes a grounding layer that enforces structured citation of data used in responses.

Key capabilities:

- Declarative configuration: For each Agent Input Message type and for Intent / Call / Transfer Link Output Message types you can mark individual properties as "citation required". This lets you be precise: only the fields whose correctness matters must be explicitly grounded.
- Automatic tooling eligibility: Any result produced by an MCP tool invocation is automatically eligible to be cited as a source. Tools therefore become first-class evidence providers without additional wiring.
- Citation verification: When an Agent returns an output message, the grounding layer inspects cited sources and validates that each required property is actually present in the referenced source data (e.g. tool result payload, prior message, artifact metadata). Invalid or missing citations are rejected and prompted for correction.
- Optional source text checks: Beyond structural verification, you can enable content checks to ensure the value of a cited property matches (exactly or via configurable comparison) the underlying source text or data. This is useful for ensuring numbers, identifiers, and short textual facts are faithfully reproduced.
- Flexible rendering: Citations embedded in the raw model output can either be stripped before returning a response (for clean downstream consumption) or preserved so that UIs can render provenance details to users (e.g. hover to see the tool run that produced a value).
- Trace integration: Grounding results (success, mismatch, missing citation) are recorded in traces, making it easy to audit why a response was accepted or rejected and diagnose recurring hallucination patterns.

How it works at runtime:

1. Agent constructs a response message and includes citations for any properties marked as requiring grounding.
2. Mesh validates each cited source: existence, accessibility, and property presence.
3. (Optional) Mesh performs content comparison for configured properties.
4. If all required properties validate, the response proceeds; otherwise a grounding failure is logged and surfaced (behavior configurable—e.g. ask agent to correct, return error, or downgrade confidence).
5. Citations are removed or retained based on response formatting settings for the Mesh / Intent.

This grounding approach keeps prompts lightweight (the model does not need all raw data inline) while still enforcing factual linkage, and leverages the structured, typed nature of Partite Mesh messages to avoid brittle regex post-processing.

### Why This Tradeoff Works

By constraining where flexibility lives:

- Prompt scope stays small and purposeful (reducing token waste and instruction dilution).
- Complexity is partitioned across cooperating agents instead of ballooning inside a single mega-prompt.
- Model experimentation is decoupled from agent logic (model sets + rules).
- Operational maturity (versioning, auditing, rollout) mirrors established infra patterns.

In short: libraries can be too embedded; workflow systems too detached. Partite Mesh aims for the productive middle—an orchestrated, inspectable, language-neutral execution layer that lets you evolve AI systems with the same rigor as the rest of your stack.

---

## Getting Started (Quick Start)

The quickest way to try out the system is to use the hosted version available at https://app.partite.ai. This is free to use, and simply requires an Anthropic, OpenAI or Google API key to get started.

The hosted version includes support for automatically creating Meshes and Agents given a description of the task you'd like to solve, so it's a great way to see the system in action and get an agent created quickly.

For Self-Hosted deployments, see [Deployment Methods](#deployment-methods) below to get started.

---

## Core Concepts

There are several key conceptual entities within the Partite Mesh system.

### Configuration

#### Model Provider

A Model Provider represents a connection to an inference platform providing foundation models. Common model providers include Anthropic, Amazon Bedrock, Google and OpenAI.

#### Model Profile

A Model Profile represents a particular configuration of inference parameters used to initiate a request to a model provider. For example, this might include the specific model to use, thinking level, etc. Model Profiles belong to a particular Model Provider.

#### Model Set

A Model Set is used to select a Model Profile to use for a given inference request. Model Sets have a default model profile, and a collection of rules that match on Agent complexity and tags. Rules are evaluated in order, with the Model Profile associated with the first matching rule being selected. If no rules match, the default Model Profile for the Model Set is used. Model Profiles may belong to any Model Provider, allowing multiple vendors to be used for different purposes.

#### MCP Connection

An MCP Connection represents a connection to a MCP tool server. This can be HTTP, or the Partite extended Server Initiated HTTP protocol.

#### Agent

An Agent is a configuration of instructions, context and tools necessary to build a prompt for an inference request to accomplish a specific purpose. An Agent has a complexity level and tags associated which can be used by a Model Set to select the Model Profile to use for requests from the Agent. Agents have the following components configured to enable them to complete their task:

| Component                   | Description                                                                                                                                                                                                                                                                                                                                                                                                                          |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Identity                    | An optional text description of the persona the agent should assume. This is optional, but recommended.                                                                                                                                                                                                                                                                                                                              |
| Task Instructions           | Instructions for how to perform the task for which the Agent is being created.                                                                                                                                                                                                                                                                                                                                                       |
| Input Message Type          | Each Agent defines a JSON Schema for the type of message that should be used to invoke the Agent.<br><br>This can be as simple as a single string field that contains a freeform request, or a complex structured object. Defining input messages that clearly define the data required for the Agent to successfully operate can greatly improve the accuracy of the Agent when used within a Mesh, so this is a key configuration. |
| Memory Slots                | A structured variable the Agent can use to retain information across requests within the conversation or across Agents within the same request (i.e. multiple Agents can share a single memory).                                                                                                                                                                                                                                     |
| MCP Connection Associations | Selects the MCP Connections that can be invoked by this Agent.<br><br>For each MCP Connection, all tools, a specific subset of tools, or all tools matching a regular expression may be selected for use by the Agent.                                                                                                                                                                                                               |
| User Interaction Flags      | By default, Agents can only communicate with their peers within a Mesh.<br><br>Optionally, Agents can be allowed to send messages to the user, send thinking to the user and remember conversation history. User-facing tasks (including asking questions) are configured by associating Task Definitions with the Agent.                       |

Agents are versioned to allow for easy tracking of changes and controlled rollout of changes. Any change to an Agent produces a new Agent Version.

#### Mesh

The Mesh is the key component of the Partite Mesh system. A Mesh links together Agents in a structured way to accomplish a larger task than is performed by any single agent.

The essential approach to obtaining trustable, correct and useful results from an AI system is to provide the right contextual information at each step, provide the right tools to analyze or act on that information, and verify that results are grounded in the provided facts. To accomplish this, Partite Mesh structures an agentic system as a graph of interconnected components exchanging typed messages. The concept of structured message exchange is fundamental to this approach: clearly defining the desired inputs and outputs of each component in the mesh provides each agent with a clear set of goals to work towards to accomplish the overall task. Limiting the information exchanged helps to keep intermediate output constrained to a local context, avoiding context window explosion in the overall mesh.

For example, to create a system to analyze bugs reported in code and automatically produce fixes on might create separate Agents to collect information about the bug, search logs and observability tools, develop a code fix and open a PR with the fix. Each of these agents would have different tools and instructions specific to their task, and all would be linked together by a Mesh which controls the data flow and orchestration between each Agent. Limiting the scope of each Agent allows for token efficient inference, enhanced instruction following and allows for parallelization.

A Mesh is a versioned entity. Unlike Agents, a Mesh is not versioned automatically. A Mesh always has a draft version to which edits are applied. At any point, the draft version may be labelled, which produces a snapshot of the current state of the draft and gives it a stable name. This is useful for tagging for environments - for example, a Mesh could be tested and when testing passes, a label of "prod" could be applied to the current draft. Inference calls may specify a particular Mesh label to target, allowing different environments to target different mesh versions.

In addition to the contained entities below, a Mesh also has a name, description and an associated Model Set. The Model Set is used to select the specific models used for each Agent in the Mesh according to its rules. This allows for easy testing of new model configurations as newer, more powerful models become available.

A mesh consists of several types of contained entities:

| Contained Entity | Description                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Intent           | An Intent represents a message presented to the Mesh from the outside world requesting a particular task to be accomplished.<br><br>A Mesh can have multiple intents configured, each of which represents a different type of request the Mesh can accept. Each Intent is configured with two key parameters: an Agent Version to process input messages and a collection of output messages. The input message type of the selected agent version defines the structure of the input required to invoke the Mesh with this Intent. The output message types define possible responses the Mesh can produce in response to requests to this Intent. Each output message type is exposed to the Agent as a tool that can be invoked to provide results to its task. By carefully defining output message types, the Agent can be guided to produce results usable by the calling system. |
| Call Link        | A Call Link represents a connection from a source Agent to a target Agent.<br><br>A Call Link allows the source Agent to call the target Agent as a tool, and receive a result from that Agent. The Input Message Type of the target Agent defines the information the source Agent must provide for the call. On the Call Link, one or more Output Message Types are defined, each with a name and description. These are exposed as tools to the target Agent, allowing each Output Message Type to provide guidance on when and how the target Agent should provide results to the source Agent.                                                                                                                                                                                                                                                                                     |
| Transfer Link    | A Transfer Link represents a connection from a source Agent to a target Agent.<br><br>A Transfer Link allows the source Agent to delegate its responsibilities to the target Agent. Control never transfers back to the source Agent, any response tools that were exposed to the source Agent are instead exposed to the target Agent. This is useful for implementing patterns such as a router, which passes control to one of several sub-agents depending on the content of the user message.                                                                                                                                                                                                                                                                                                                                                                                      |

#### API Key

An API Key allows programmatic interaction with the Partite Mesh system via the API. Creating a key returns a token of the form `prt_ak_<key ID>_<secret>`, which callers send as `Authorization: Bearer <token>`. The token is shown only on key creation, and a hash of the secret is stored in the data store. Sending the key ID and secret as basic authentication still works but is deprecated. Keys may have different permissions attached:

| Permission            | Description                                                                                                                   |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| Read Configuration    | Allows reading all configuration                                                                                              |
| Write Configuration   | Allows writing all configuration                                                                                              |
| Converse              | Allows invoking inference APIs to converse with a configured Mesh                                                             |
| Trace                 | Allows fetching trace information from conversations                                                                          |
| Access MCP Connection | Allows connecting to a specific or all Server Initiated HTTP MCP Connection to retrieve requests and submit execution results |

#### Webhook Destination

A Webhook Destination provides a URL that can accept a POST to trigger a conversation. This is useful for Meshes that operate autonomously in response to external events. The Destination is configured with a target Mesh, optionally a version label and an Intent name. When the webhook receives a POST, it will invoke the Mesh with the specified Intent. The body of the POST must match the Input Message Type of the Agent associated with the Intent. A Webhook Destination does not require authentication to invoke, but does contain a unique key within the URL.

### Runtime

#### Conversation

The key entity at inference time is a Conversation. A Conversation consists of a series of related Requests a Mesh responds to. Memory and Artifacts are attached to a Conversation, and Agents can optionally remember the history of all interactions within the scope of the Conversation.

#### Request

A single Request within a conversation. One top level Request may result in the invocation of an arbitrary number of Agents within a Mesh as Agents decide to call other agents or transfer control. Ultimately, a Request receives a response from the Mesh. Prior to a Response being available, various outputs such a intermediate thinking or progress messages or questions to the user may become available.

#### Artifact

An Artifact represents a blob of data that is stored outside of the text of the Conversation. It could be an image or document, or a large data set that should not be placed directly into the context window of the agent. Artifacts are contextually exposed to the models depending on their data type and operations available on them to avoid overwhelming the context window. For example, an MCP tool could expose a SQL result set containing a large amount of data as an artifact, an supply along with the data tools the model can use to extract subsets of the information or summarize the data. This allows for intelligently manipulating data that exceeds the maximum context window size, much as a human analyst would use graphs, summary statistics and other tools to understand a large data set that is too large to comprehend by simply examining the data. A special type of Artifact that may be attached to a Conversation is an Asset, which is a document or image that that model should have access to.

#### Memory Value

A value attached to the Conversation or Request stored by an Agent according to the definition provided in a Memory Slot.

#### Checkpoint

Any time a pause occurs in the execution of a Mesh (for example, calling a tool or sub-agent, or transferring control) a Checkpoint is created to track the state of the execution at that point in time. This allows the conversation to be resumed asynchronously or on a different node if running in a HA configuration.

### Schemas

All messages between Mesh components are structured using a subset of JSON Schema, with some Partite Mesh specific extensions and limitations.

#### Restrictions

- The root type of all messages exchanged is an object. Each object may have one or more fields defined.

- Each field MUST contain a description. This is more strict than base JSON schema, but is essential for the LLM to be able to populate the field correctly.

- One-of, Any-of, references and other complex structures are not supported. Providing overly complex schemas tends to make model output less accurate. Also, this limitation assists in ensuring that the messages can be accurately presented to any LLM, some of which have strong restrictions on what subset of JSON Schema is supported.

#### Extensions

- Any field of an object may have an `x-partite-grounding-config` property applied to it to configure grounding for that field. This object has the following properties:

  - `enabled`: A boolean that enables or disables grounding for this field. Defaults to `true` if the `x-partite-grounding-config` object is present.
  - `minimumCitationCount`: An integer specifying the minimum number of citations required for this field.
  - `validateText`: A boolean that, if true, requires the mesh to validate that the value of the cited property matches the underlying source text or data verbatim.
  - `preserveCitations`: A boolean that, if true, preserves the citation information in the final output.

  When grounding is enabled for a field, a specific set of instructions to inject grounding XML tags is applied to the object.

- A schema may define a field that references an artifact. To do this, the schema specifies the field type as `object`, with a `format` property of `x-partite-ref`. When a message containing a reference is sent to the model, information about the referenced artifact is provided to the model as well. For example, if a message references an image artifact the image will be provided to the model to refer to. If the artifact is provided by a tool, the artifact metadata and operations that can be performed on that artifact are exposed to the model. This approach allows for even non-textual data to participate in the typed message exchange system, and agents to control what artifacts are exposed to other agents.

---

## External Tool Interaction

[MCP](https://modelcontextprotocol.io/) is used as the universal communication protocol for tools. Partite Mesh supports MCP servers which can be invoked over HTTP (Cloud and Self Hosted configurations), STDIO (Self Hosted configurations only) and a custom extension to the MCP specification known as Server Initiated HTTP.

### HTTP MCP Connections

Partite Mesh supports HTTP connections to MCP servers using either Basic authentication, Header authentication where arbitrary HTTP headers are supplied, or OAuth. For OAuth, both client credentials and Authorization Code flows are supported. When using the Authorization Code flow, the server must support Dynamic Client registration.

### Server Initiated HTTP Connections

Server-Inititated HTTP is a firewall and cluster friendly approach to implementing an MCP server. Rather than expose a server that listens on HTTP and awaits calls from agents, server initiated HTTP turns this around and has a MCP server providing tools query agents for work that needs to be performed.

This approach allows for existing products to easily expose tools for AI agents to interact with - no new endpoints, OAuth authentication schemes, inbound holes in firewalls or load balancers to distribute requests for HA or performance are needed. Just create a connection in Partite Mesh, and then connect to it in your code. Partite queues up requests and dispatches them to tools as tools connect and request work. This provides a much simpler development experience: want to iterate on building a tool in your local dev environment? No need to run a Partite server or configure some server to connect to your developer machine, just connect to an existing one and request tasks.

See [the specification in this repository](server_initiated_http.md) for details of the protocol. We also provide client implementations for several languages (currently Go, Python and Javascript) which allow for simply using this protocol.

---

## Inference API

The Inference API is a REST API clients use to start Conversations with a Mesh and send them messages. The OpenAPI description is [`pkg/rest/conversation_api.yml`](pkg/rest/conversation_api.yml) (also published at [docs](https://docs.partite.ai/conversation-api/index.html)).

`{conversation_id}` in a path is a conversation ID, or `extid=` followed by the percent-encoded external ID the conversation was created with.

- Start a conversation - `POST /conversations`  
  The body names the target: `route_id`, or `mesh` with its `id` and exactly one of `version`, `version_label` or `draft: true`. It may also set `external_id`, `tags`, `notification_channel` and `tracing`, and send the first message as `intent` and `input`.
- Get a conversation - `GET /conversations/{conversation_id}`
- List the intents it accepts - `GET /conversations/{conversation_id}/intents`
- Send a message - `POST /conversations/{conversation_id}/requests`  
  The body is `{"intent": ..., "input": {...}, "tags": [...]}`. `intent` can be left out when the mesh has one intent.
- List its requests - `GET /conversations/{conversation_id}/requests`
- Get a request - `GET /conversations/{conversation_id}/requests/{request_id}`
- Stream a request's events - `GET /conversations/{conversation_id}/requests/{request_id}/events`
- Cancel a request - `POST /conversations/{conversation_id}/requests/{request_id}/cancel`
- Complete or cancel a task - `POST /conversations/{conversation_id}/requests/{request_id}/tasks/{task_id}/complete` and `.../cancel`
- Add files, or list what the conversation holds - `POST` and `GET /conversations/{conversation_id}/resources`

To attach files to a message, send `multipart/form-data` with the JSON body in a part named `params` and each file in a part named `attachments`. The input refers to a file as `{"$ref": "attachment://<filename>"}`.

The two POSTs that send a message, and getting a request, answer in the form the client asks for:

- By default, the answer is the request as JSON, at once. Its `status` is `running`, `waiting` (on a task in `tasks`), `completed` (with `response`), `failed` (with `error`) or `cancelled`.
- With `?wait=N`, the answer waits until the request leaves `running`, for up to N seconds (at most 50).
- With `Accept: text/event-stream` or `Accept: application/jsonl`, a POST answers with the new request's events. A stream that drops is resumed with `GET .../requests/{request_id}/events` and `Last-Event-ID`.

Every stream starts with a `started` event that names the conversation and the request. The events that follow are:

- `task` - the Agent wants the user to do a task. Its data carries the `type` (the name of the Task Definition, such as the built-in `ask_question`, `pick_one`, `multi_select` or `confirmation`), the `input` the Agent supplied, an `output_schema`, the JSON Schema of the output that completes the task, and `presentations`, ways a client can show the task, such as an A2UI form. The event's `id` is the task's ID.
- `task_response` - a task was completed or cancelled.
- `message` - a progress message from the Agent to show the user.
- `thinking` - the Agent's thinking, to show or log.
- `response` - the final response to the request.
- `error` - the request failed. In SSE its event name is `request_error`, because a browser's `EventSource` also fires `error` when the connection drops.
- `cancelled` - the request was cancelled.

`response`, `error` and `cancelled` end the request and its stream.

For example, to ask and wait for the answer:

```
curl -H 'Authorization: Bearer <api key>' -H 'Content-Type: application/json' \
  -d '{"mesh": {"id": "cmsh_...", "version_label": "prod"}, "input": {"question": "hi"}}' \
  'https://api.partite.ai/conversations?wait=50'
```

Errors are `application/problem+json` documents; `param` names the input a problem is with.

---

## Deployment Methods

The system can be deployed in a few ways, in roughly increasing order of effort and data sovereignty.

### Cloud Hosted

Use the hosted version available at https://app.partite.ai. All configuration, runtime and trace data is hosted in the cloud, and usage limits apply to the free plan. Sign in is simple - just sign up with a Google or Github account.

### Cloud Configured, Self Hosted

Use the hosted UI available at https://app.partite.ai to create your configuration, but run the execution engine locally. In this approach you would log in to the hosted UI using a Google or Github account, and create your configuration, as well as an API Key with permission to read configuration. Then, run the engine locally using a command like:

#### Go

```shell
CLOUD_API_TOKEN="<your cloud API key token>" go run ./cmd/server
```

#### Docker

```shell
docker run -e "CLOUD_API_TOKEN=<your cloud API key token>" -p 8080:8080 ghcr.io/partite-ai/mesh:latest
```

The engine will connect to your cloud account and fetch all configuration, but all runtime data will be stored locally in a SQLite database and not transmitted to the cloud server. In this mode, the trace UI is not currently available, but we plan to offer an option to transmit trace data to the cloud for analysis in the near future.

### Self Hosted, Self Configured

In this mode, all data is stored in your environment, and no connection to the cloud is required. There is no UI available in this mode, so you will need ti use either the GraphQL Configuration API or the Terraform provider to configure the system. To run in this mode:

```shell
CONFIGURATION_MODE=local go run ./cmd/server
```

#### Homebrew

On macOS or Linux, install and run Mesh directly:

```shell
brew install partite-ai/tap/partite-mesh
CONFIGURATION_MODE=local partite-mesh
```

The server listens on port 8080 by default and stores data under `~/.partite`.
See the environment variables below for configuration, including credential
storage. Stop the server with Ctrl+C.

For maintainers: stable tags publish standalone archives and update the Homebrew
tap. Configure the `HOMEBREW_APP_CLIENT_ID` Actions repository variable and
`HOMEBREW_APP_PRIVATE_KEY` Actions repository secret in this repository. The
GitHub App must have contents write access to `partite-ai/homebrew-tap`.

#### Docker

```shell
docker run -e "CONFIGURATION_MODE=local" -p 8080:8080 ghcr.io/partite-ai/mesh:latest
```

All data will be stored locally. If running in docker you may wish to mount `/var/lib/partite` to a local directory so that your config is preserved between runs.

A GraphQL playground is exposed at `http://localhost:8080/playground` where you can explore the GraphQL API used to configure the system.

---

## Environment Variables

When running the server locally, the following environment variables are used for configuration:

| Variable                 | Description                                                                                                                                                                                    | Default                           |
| ------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------- |
| `SERVER_PORT`            | The port the server listens on.                                                                                                                                                                | `8080`                            |
| `CONFIGURATION_MODE`     | Either `cloud` or `local`. Controls whether configuration is loaded from the cloud or from the local database. In `cloud` mode, `CLOUD_API_TOKEN` must be defined. | `cloud`                           |
| `CLOUD_API_TOKEN`        | Only has an effect in `cloud` mode. The API key token used to connect to the cloud server. The key needs the `configuration:read` and `credentials:use` scopes. | (none)                            |
| `CLOUD_API_KEY_ID`       | Deprecated: use `CLOUD_API_TOKEN`. The API key ID, used with `CLOUD_API_KEY_SECRET` when `CLOUD_API_TOKEN` is not set. | (none)                            |
| `CLOUD_API_KEY_SECRET`   | Deprecated: use `CLOUD_API_TOKEN`. The API key secret, used with `CLOUD_API_KEY_ID` when `CLOUD_API_TOKEN` is not set. | (none)                            |
| `CLOUD_BASE_URL`         | The base URL used to connect to a cloud server. Rarely needs to be set.                                                                                                                        | `https://api.partite.ai`          |
| `CLOUD_CONFIG_CACHE_TTL` | Only has an effect in `cloud` mode. How long configuration the cloud sent is used before the cloud is asked again. A change made in the cloud reaches the mesh within about this long. While the cloud can't be reached, the last configuration it sent is used. Credentials are never kept. | `30s`                             |
| `CLOUD_CONFIG_STALE_WHILE_REVALIDATE` | Only has an effect in `cloud` mode. Whether configuration older than `CLOUD_CONFIG_CACHE_TTL` is still used while it is fetched again in the background. When `false`, a request waits for the cloud's answer. | `true`                            |
| `CLOUD_CONFIG_CACHE_DIR` | Only has an effect in `cloud` mode. Where configuration the cloud sent is kept on disk, so a mesh that restarts while the cloud can't be reached keeps running. | `$HOME/.partite/cloud/configuration` |
| `PUBLIC_BASE_URL`        | The scheme and host callers reach this server at, such as `https://mesh.example.com`. Access point URLs start with it, and are the `iss` and `aud` of the tokens access points issue. Unset, they are taken from each request. | (none)                            |
| `DB_URL`                 | The SQLite URL to use for configuration and runtime data.                                                                                                                                      | `file:$HOME/.partite/mesh.db`     |
| `DB_POOL_SIZE`           | The SQLite pool size to use.                                                                                                                                                                   | `10`                              |
| `MCP_QUEUE_DB_URL`       | The SQLite URL to use for MCP queued messages.                                                                                                                                                 | `file:$HOME/.partite/mcpqueue.db` |
| `MCP_QUEUE_DB_POOL_SIZE` | The SQLite pool size to use for MCP queued messages.                                                                                                                                           | `10`                              |
| `CREDENTIALS_DB_URL`     | Only has an effect in `local` mode. The SQLite URL to use for credentials: MCP connection, particle and model provider secrets.                                                                | `file:$HOME/.partite/credentials.db` |
| `CREDENTIAL_KEY_PROVIDER` | Only has an effect in `local` mode. Where the key that seals stored credentials is kept: `keychain`, the operating system's, or `none` to store them unsealed. The server does not start when the keychain cannot be reached. | `keychain`                        |
| `REQUIRE_AUTH`           | Whether authentication via API Keys is required to invoke the API.                                                                                                                             | `false`                           |
| `CORS_ALLOWED_ORIGINS`   | Only has an effect while `REQUIRE_AUTH` is off. Comma-separated origins, besides loopback ones and `PUBLIC_BASE_URL`, whose pages may call the server from a browser, such as `https://app.example.com`. One `*` may stand for any text. Requests from other origins are refused. | (none)                            |
| `ALLOWED_HOSTS`          | Only has an effect while `REQUIRE_AUTH` is off. Comma-separated host names, besides `localhost`, IP addresses and the host of `PUBLIC_BASE_URL`, the server may be reached at, such as `mesh` from another container. Requests to other names are refused. | (none)                            |

Variables with (none) as default must be supplied when their mode/conditions apply.

---

## Development Environment Setup

The only requirement for running Partite Mesh is a working Go environment of version 1.25 or greater.

---

## Architecture Overview

Partite Mesh is a server, written in Go, that implements an Agent Mesh system. The code is conceptually divided into several key subsystems:

### Runtime

The runtime system in `pkg/runtime` and sub-folders implements the core mesh execution engine. It's completely agnostic of any sort of external communication including persistence and tool calling. Even foundation model interaction is pluggable, although common implementations are provided in `pkg/runtime/model/*` which do interact with the network if used. If you wanted to use this project as a pure library, this would be the place to start, see `cmd/minimesh` for an example implementation of this.

### Configuration

The configuration system implements a persistent configuration of a mesh (`pkg/datastore/configuration`), as well as adapters to connect this configuration to the runtime engine (`pkg/datastore/configuration/runtime`). There is also a GraphQL API to manipulate the configuration implemented in `pkg/graph`. The GraphQL API is implemented using [gqlgen](https://gqlgen.com/), and much of the code is generated from the GraphQL schema.

### Conversation

The conversation system implements persistence for multi-turn conversations with attached artifacts and memories (`pkg/datastore/conversation`), as well as adapters to plug this into the runtime engine (`pkg/datastore/conversation/runtime`). This layer also implements a REST API to initiate, receive responses from, and submit follow ups to conversations (`pkg/rest`).

### Trace

The trace system captures detailed observability data (`pkg/trace`) and persists this data for later analysis and playback (`pkg/datastore/trace`).

### Server

`cmd/server` parses configuration and wires together all other layers to expose an agent mesh server.

### Auxiliary packages

- `pkg/authz` interfaces and basic implementations for api key authorization
- `pkg/baseurl` computes base URLs as part of web requests and exposes these in a context for use deeper in the stack
- MCP (`pkg/mcp` and `pkg/datastore/mcpqueue`) implement MCP client capabilities including server initiated http
- Data store helpers (`pkg/sqlite`, `pkg/datastore/common`, `pkg/datastore/converters`, `pkg/datastore/tx`) implement database helpers to convert data types, expose functions to sql, and manage transactions.
- `pkg/errors` - helpers to implement standard error interfaces and types
- `pkg/jsonpointer` - JSON Pointer evaluation library
- `pkg/log` - Logging helpers
- `pkg/pwhash` - Password hashing utilities
- `pkg/serializable` - Data model for structured serializable data that can be flexibly serialized to representations such as JSON and XML
- `pkg/sse` - Server Sent Events implementation
- `pkg/tagparser` - Streaming parser for XML-like tags embedded in text

When running as a server, Partite Mesh persists data using SQLite databases for an open storage format. For persistence, Mesh utilizes [ModelG](https://github.com/partite-ai/modelg), a code generation layer for binding structs and query methods to SQL queries. Much of the code within the `pkg/datastore` and `pkg/graph` folders is generated by `ModelG` and `gqlgen` respectively.

---

## GraphQL Schema & Code Generation

The GraphQL API and database access layers rely heavily on code generation. After making a change in either, you will need to regenerate the corresponding code.

To generate the GraphQL code after changing the schema, run `go generate ./pkg/graph`. It runs gqlgen with the plugin that generates the prepare methods of fields marked `@preparedOperation`, which the `gqlgen` command alone does not.

To generate database code after changing models or queries, run `go generate ./pkg/datastore/configuration`, `go generate ./pkg/datastore/conversation`, or `go generate ./pkg/datastore/mcpqueue` as appropriate.

---

## Versioning Strategy

We follow semantic versioning. It is our intent to rarely, if ever, break API compatibility for either the GraphQL or Conversation APIs in such a way that would require a new major version.

---

## License

We believe that it's critical that all of the pieces needed to execute a mesh should be freely available, including source code, to ensure the following:

- Data Privacy - having source available is critical to ensure that your data remains yours and be able to verify where your data is sent and used.
- Technology Assurance - we never want you to be in a position where you're "trapped" - unable to continue leveraging your investment due to a licensing change or a change in our business.

To achieve these goals, Partite Mesh is licensed under the [Apache License 2.0](LICENSE.md).

At the same time, we've invested heavily in building Partite Mesh, and we'd like to build a sustainable business around it that will enable the project to grow and thrive. This means that not all of the code we develop will be released in source code form.

We believe that the best way to accomplish this goal is to offer a proprietary, cloud hosted version of the software with a UI to configure, debug and iterate on Meshes and Agents. The intent is that the open source components of the project will always have the full ability to execute any configuration created in the cloud version. This prevents us from performing any sort of rug pull or lock-in approach, and ensures that if you use the cloud version you always have the option to export your data and go self-hosted. We will invest in proprietary extensions to the core engine in governance, control plane functionality and areas needed for a cloud hosted service: scalability, multi-tenancy, disaster recovery, high availability, etc. These extensions will plug into the core engine using interfaces and extension points that are available to all.

---

## Support & Contact

We want to help! Please open an issue for any bug reports or a discussion for any support requests.
