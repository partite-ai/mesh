# Environment variables

The server reads its settings from these environment variables. A duration is written the Go way, such as `30s`, `10m` or `720h`.

The Docker image sets the paths of all data to folders in `/var/lib/partite`, and sets `CREDENTIAL_KEY_PROVIDER` to `none`.

## Server

| Variable | Description | Default |
| --- | --- | --- |
| `SERVER_PORT` | The port the server listens on. | `8080` |
| `PUBLIC_BASE_URL` | The scheme and host callers reach this server at, such as `https://mesh.example.com`. Access point URLs start with it, and those URLs are the `iss` and `aud` of the tokens access points issue. When unset, it is taken from each request. | (none) |
| `REQUIRE_AUTH` | Whether callers must send an API key. | `false` |
| `CORS_ALLOWED_ORIGINS` | Only used while `REQUIRE_AUTH` is off. Comma-separated origins whose pages may call the server from a browser, such as `https://app.example.com`. Loopback origins and `PUBLIC_BASE_URL` are always allowed. One `*` may stand for any text. Requests from other origins are refused. | (none) |
| `ALLOWED_HOSTS` | Only used while `REQUIRE_AUTH` is off. Comma-separated host names the server may be reached at, such as `mesh` from another container. `localhost`, IP addresses and the host of `PUBLIC_BASE_URL` are always allowed. Requests to other names are refused. | (none) |

## Cloud config

| Variable | Description | Default |
| --- | --- | --- |
| `CONFIGURATION_MODE` | `cloud` reads configuration from the cloud, and needs `CLOUD_API_TOKEN`. `local` keeps configuration in the local database. | `cloud` |
| `CLOUD_API_TOKEN` | Only used in `cloud` mode. The API key token the server uses to reach the cloud. The key needs the `configuration:read` and `credentials:use` scopes, and also `mesh:trace` to upload traces. | (none) |
| `CLOUD_API_KEY_ID`, `CLOUD_API_KEY_SECRET` | Deprecated: use `CLOUD_API_TOKEN`. Used together when `CLOUD_API_TOKEN` is not set. | (none) |
| `CLOUD_BASE_URL` | The URL of the cloud. Rarely needs to be set. | `https://api.partite.ai` |
| `CLOUD_TRACE_UPLOAD` | Only used in `cloud` mode, and must be `disabled` in `local` mode. `automatic` uploads traces to the cloud as they are recorded. `manual` uploads them when asked to, with `POST /traces/upload`. `disabled` keeps them only on this server. | `disabled` |
| `CLOUD_CONFIG_CACHE_TTL` | Only used in `cloud` mode. How long configuration from the cloud is used before the server asks for it again. A change made in the cloud reaches the server within about this long. While the cloud can't be reached, the last configuration it sent is used. Credentials are never kept. | `30s` |
| `CLOUD_CONFIG_STALE_WHILE_REVALIDATE` | Only used in `cloud` mode. Whether configuration older than `CLOUD_CONFIG_CACHE_TTL` is still used while it is fetched again in the background. When `false`, a request waits for the cloud's answer. | `true` |
| `CLOUD_CONFIG_CACHE_DIR` | Only used in `cloud` mode. Where configuration from the cloud is kept on disk, so a server that restarts while the cloud can't be reached keeps running. | `$HOME/.partite/cloud/configuration` |
| `PARTICLE_BLOB_CACHE_DIR` | Only used in `cloud` mode. Where particle code and webhook handler code from the cloud are cached. | `$HOME/.partite/particles/blobs` |
| `PARTICLE_BLOB_CACHE_MAX_MIB` | Only used in `cloud` mode. The most that cache holds, in MiB. | `2048` |

## Storage

| Variable | Description | Default |
| --- | --- | --- |
| `DB_URL` | The SQLite URL of the database for configuration, conversations and traces. | `file:$HOME/.partite/mesh.db` |
| `DB_POOL_SIZE` | The SQLite pool size of that database. | `10` |
| `MCP_QUEUE_DB_URL` | The SQLite URL of the database of MCP calls waiting for a tunnel relay. | `file:$HOME/.partite/mcpqueue.db` |
| `MCP_QUEUE_DB_POOL_SIZE` | The SQLite pool size of that database. | `10` |
| `CREDENTIALS_DB_URL` | Only used in `local` mode. The SQLite URL of the database for credentials: the secrets of MCP connections, particles and model providers. | `file:$HOME/.partite/credentials.db` |
| `CREDENTIAL_KEY_PROVIDER` | Only used in `local` mode. Where the key that seals stored credentials is kept: `keychain`, the operating system's keychain, or `none` to store credentials unsealed. The server doesn't start when the keychain can't be reached. | `keychain` |
| `MEMORY_DB_URL` | The SQLite URL of the database for the records of memory stores. | `file:$HOME/.partite/memory.db` |
| `BLOB_DIR` | Where content too large for the database is kept, such as large assets, particle code, webhook handler code and skill files. | `$HOME/.partite/assets` |
| `FILESTORE_ROOT_DIR` | Where the files of workspaces are kept. When unset, workspaces have no files. | (none) |
| `WORKSPACE_DOWNLOAD_LINK_TTL` | How long a link to read or write a workspace file works. | `2m` |
| `WASM_COMPILATION_CACHE_DIR` | Where compiled particles and webhook handlers are kept, so a restart doesn't compile them again. | `$HOME/.partite/wasm` |

## Retention

| Variable | Description | Default |
| --- | --- | --- |
| `CONVERSATION_RETENTION` | How long a conversation is kept after anything was last added to it. When unset, conversations are kept forever. | (none) |
| `TRACE_RETENTION` | How long a trace is kept after anything was last added to it. A trace is kept apart from its conversation. When unset, traces are kept forever. | (none) |

## Requests

| Variable | Description | Default |
| --- | --- | --- |
| `MAX_ITERATIONS_PER_REQUEST` | The most model calls one request may make. `0` means no limit. | `80` |
| `MAX_TOOL_FAILURES` | The most failed tool calls in one run of an agent. `0` means no limit. | `10` |
| `MAX_TOOL_FAILURES_PER_TOOL` | The most failed calls of one tool in one run of an agent. `0` means no limit. | `3` |
| `WORK_ITEM_WORKERS` | How many pieces of scheduled request work run at once. | `16` |
| `MCP_SESSION_CACHE_DURATION` | How long an open connection to an MCP server is kept between uses. | `30m` |

## Memory

| Variable | Description | Default |
| --- | --- | --- |
| `MEMORY_EXTRACT_WORKERS` | How many pieces of fact extraction work run at once. | `4` |
| `MEMORY_CONSOLIDATE_WORKERS` | How many consolidation passes run at once. Each pass makes several model calls. | `2` |
| `MEMORY_EMBED_WORKERS` | How many pieces of embedding work run at once. | `8` |

## Particles and webhook handlers

| Variable | Description | Default |
| --- | --- | --- |
| `PARTICLE_MEMORY_LIMIT_MB` | The most memory one particle may use, in MB. | `16` |
| `PARTICLE_TOOL_CALL_TIMEOUT` | How long one particle tool call may run its own code. Time spent waiting in HTTP, key/value and other host calls doesn't count. `0` means no limit. | `3s` |
| `WEBHOOK_HANDLER_CALL_TIMEOUT` | How long one webhook handler call may take, including loading its script. | `1s` |
| `WEBHOOK_HANDLER_MEMORY_BUDGET_MB` | How much memory the webhook handlers running at once may use between them, in MB. A request that finds no room waits a moment, and then gets a 503. | `1024` |
| `WEBHOOK_HANDLER_IDLE_INSTANCES` | How many handler instances are kept warm for reuse. | `4` |
| `WEBHOOK_HANDLER_IDLE_TIMEOUT` | How long an unused handler instance is kept. | `1m` |
